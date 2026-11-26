// Client classification uses named header fields only, no body sniffing:
// a specific taxonomy table for known LLM clients/SDKs first, followed by a
// deterministic RFC 9110 User-Agent product-token fallback so arbitrary
// clients carrying a User-Agent are not dropped into the NULL bucket.
//
// First match wins. ClientInfo zero value means no client header was present.

package parser

import (
	"strings"

	"github.com/2nd1st/api-log/internal/trace"
)

// ClientInfo is the result of ExtractClient. Both fields nil when no
// rule matches; Version nil when the matched rule's discriminator
// doesn't expose a version.
type ClientInfo struct {
	Kind    *string
	Version *string
}

// ExtractClient runs the taxonomy classifier against h, falling back to the
// leading User-Agent product token when no specific rule matches. It never
// panics — a nil or empty header map yields the zero ClientInfo.
func ExtractClient(h trace.Headers) ClientInfo {
	if len(h) == 0 {
		return ClientInfo{}
	}

	// 1. claude-code-desktop: Anthropic-Client-Platform=desktop_app
	//    AND Anthropic-Beta contains a claude-code-* token.
	if strings.EqualFold(headerGetFold(h, "Anthropic-Client-Platform"), "desktop_app") &&
		hasClaudeCodeBeta(headerGetFold(h, "Anthropic-Beta")) {
		ver := headerGetFold(h, "Anthropic-Client-Version")
		return clientInfo("claude-code-desktop", ver)
	}

	ua := headerGetFold(h, "User-Agent")

	// 2. claude-cli: UA ^claude-cli/
	if ver, ok := uaSuffix(ua, "claude-cli/"); ok {
		return clientInfo("claude-cli", ver)
	}

	// 3-6. x-stainless-* SDK rules.
	pkgVer := headerGetFold(h, "x-stainless-package-version")
	runtime := strings.ToLower(headerGetFold(h, "x-stainless-runtime"))
	if pkgVer != "" {
		pkg, ver := splitPackageVersion(pkgVer)
		switch pkg {
		case "anthropic":
			switch runtime {
			case "python":
				return clientInfo("anthropic-sdk-python", ver)
			case "node":
				return clientInfo("anthropic-sdk-ts", ver)
			}
		case "openai":
			switch runtime {
			case "python":
				return clientInfo("openai-sdk-python", ver)
			case "node":
				return clientInfo("openai-sdk-ts", ver)
			}
		}
	}

	// 6b. Official OpenAI / Anthropic SDK User-Agent shapes where
	//     x-stainless-package-version carries a bare version without "pkg@".
	if info, ok := matchOfficialSDKUA(ua); ok {
		return info
	}

	// 7a. codex-tui: UA ^codex-tui/  (OpenAI's terminal UI for codex)
	//      Must come BEFORE the codex-cli rule so the more specific prefix
	//      wins.
	if ver, ok := uaSuffix(ua, "codex-tui/"); ok {
		return clientInfo("codex-tui", ver)
	}

	// 7b. codex-cli: UA ^codex/ or ^codex_cli_rs/
	if ver, ok := uaSuffix(ua, "codex/"); ok {
		return clientInfo("codex-cli", ver)
	}
	if ver, ok := uaSuffix(ua, "codex_cli_rs/"); ok {
		return clientInfo("codex-cli", ver)
	}

	// 8a. opencode-tui: UA ^opencode-tui/  (parallel to codex-tui shape).
	if ver, ok := uaSuffix(ua, "opencode-tui/"); ok {
		return clientInfo("opencode-tui", ver)
	}

	// 8b. opencode-cli: UA ^opencode/
	if ver, ok := uaSuffix(ua, "opencode/"); ok {
		return clientInfo("opencode-cli", ver)
	}

	// 9. browser: UA starts with Mozilla/ (no version captured).
	if strings.HasPrefix(ua, "Mozilla/") {
		kind := "browser"
		return ClientInfo{Kind: &kind}
	}

	// 10. go-http-client: UA ^Go-http-client/
	if ver, ok := uaSuffix(ua, "Go-http-client/"); ok {
		return clientInfo("go-http-client", ver)
	}

	// 11. curl: UA ^curl/  (generic HTTP-client baseline; covers smoke
	//     tests and health probes. Placed after go-http-client so the
	//     "specific clients first, generic fallbacks last" invariant is
	//     preserved.)
	if ver, ok := uaSuffix(ua, "curl/"); ok {
		return clientInfo("curl", ver)
	}

	// 12. Generic RFC 9110 User-Agent product-token fallback: preserve the
	//     client's declared product name (and optional version) rather than
	//     dropping recognized User-Agent headers to NULL.
	return parseGenericUA(ua)
}

// matchOfficialSDKUA matches standard OpenAI and Anthropic SDK User-Agent
// strings like "OpenAI/Python 1.55.0", "AsyncOpenAI/Python 1.55.0",
// "OpenAI/JS 4.73.1", "Anthropic/Python 0.39.0", "Anthropic/JS 0.27.0".
func matchOfficialSDKUA(ua string) (ClientInfo, bool) {
	rules := []struct {
		prefix string
		kind   string
	}{
		{"OpenAI/Python", "openai-sdk-python"},
		{"AsyncOpenAI/Python", "openai-sdk-python"},
		{"OpenAI/JS", "openai-sdk-ts"},
		{"OpenAI/TS", "openai-sdk-ts"},
		{"Anthropic/Python", "anthropic-sdk-python"},
		{"AsyncAnthropic/Python", "anthropic-sdk-python"},
		{"Anthropic/JS", "anthropic-sdk-ts"},
		{"Anthropic/TS", "anthropic-sdk-ts"},
	}
	for _, r := range rules {
		if !strings.HasPrefix(ua, r.prefix) {
			continue
		}
		rest := ua[len(r.prefix):]
		if rest != "" && rest[0] != ' ' && rest[0] != '\t' && rest[0] != '/' {
			continue
		}
		ver := strings.TrimSpace(strings.TrimPrefix(rest, "/"))
		if i := strings.IndexAny(ver, " \t"); i >= 0 {
			ver = ver[:i]
		}
		return clientInfo(r.kind, ver), true
	}
	return ClientInfo{}, false
}

// parseGenericUA extracts the leading product token (and optional "/version")
// from an RFC 9110 User-Agent string, preserving the original casing of the
// product name. Returns the zero ClientInfo when ua is empty or starts with
// a comment/slash with no product name.
func parseGenericUA(ua string) ClientInfo {
	ua = strings.TrimSpace(ua)
	if ua == "" || ua[0] == '(' {
		return ClientInfo{}
	}
	tok := ua
	if i := strings.IndexAny(tok, " \t"); i >= 0 {
		tok = tok[:i]
	}
	if slash := strings.IndexByte(tok, '/'); slash >= 0 {
		name := tok[:slash]
		ver := tok[slash+1:]
		if name == "" {
			return ClientInfo{}
		}
		return clientInfo(name, ver)
	}
	return clientInfo(tok, "")
}

// uaSuffix returns the trimmed version substring after prefix (which
// must end with "/") when ua starts with prefix. The boolean is true
// when the prefix matched, regardless of whether the version is empty —
// the caller decides whether an empty version is acceptable.
//
// When the trimmed suffix is empty we still return ok=true so that a
// bare "claude-cli/" UA still classifies as claude-cli (Version nil).
func uaSuffix(ua, prefix string) (string, bool) {
	if !strings.HasPrefix(ua, prefix) {
		return "", false
	}
	rest := strings.TrimSpace(ua[len(prefix):])
	// Cut at first whitespace so " 1.2.3 (extra)" -> "1.2.3".
	if i := strings.IndexAny(rest, " \t"); i >= 0 {
		rest = rest[:i]
	}
	return rest, true
}

// hasClaudeCodeBeta reports whether the comma-separated Anthropic-Beta
// header contains any token starting with "claude-code-".
func hasClaudeCodeBeta(beta string) bool {
	if beta == "" {
		return false
	}
	for _, tok := range strings.Split(beta, ",") {
		if strings.HasPrefix(strings.TrimSpace(tok), "claude-code-") {
			return true
		}
	}
	return false
}

// splitPackageVersion splits "<pkg>@<ver>" on the first "@". Returns
// ("", "") when the input has no "@" or starts with "@".
func splitPackageVersion(v string) (pkg, ver string) {
	i := strings.IndexByte(v, '@')
	if i <= 0 {
		return "", ""
	}
	return v[:i], v[i+1:]
}

// clientInfo builds a ClientInfo with a non-nil Kind and a Version
// pointer that is nil when ver is empty.
func clientInfo(kind, ver string) ClientInfo {
	out := ClientInfo{Kind: &kind}
	if ver != "" {
		out.Version = &ver
	}
	return out
}
