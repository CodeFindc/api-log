// Upstream request-ID extraction: deterministic copy of named response-header
// fields emitted by upstream gateways and LLM providers. Pure function of
// resp.headers; SQLite columns derived from this output are rebuildable from
// JSONL by replaying the same extractor.

package parser

import (
	"net/http"
	"strings"

	"github.com/2nd1st/api-log/internal/trace"
)

// upstreamRequestIDHeaders defines the deterministic lookup priority.
// X-Oneapi-Request-Id is checked first so when api-log sits in front of
// new-api / one-api, the gateway's own request_id wins even if an upstream
// provider also echoed X-Request-Id or Request-Id.
var upstreamRequestIDHeaders = []string{
	"X-Oneapi-Request-Id",
	"X-Request-Id",
	"Request-Id",
}

// ExtractUpstreamRequestID returns the first non-empty upstream request ID
// found in response headers h, or nil when none of the known headers is
// present. Nil stays distinct from an empty string so SQLite stores NULL.
func ExtractUpstreamRequestID(h trace.Headers) *string {
	if len(h) == 0 {
		return nil
	}
	for _, name := range upstreamRequestIDHeaders {
		if v := headerGetFold(h, name); v != "" {
			return &v
		}
	}
	return nil
}

// headerGetFold checks canonical lookup first (O(1) on live http.Header),
// falling back to a case-insensitive key scan so traces unmarshaled from
// JSONL with non-canonical header casing still match deterministically.
func headerGetFold(h trace.Headers, name string) string {
	if v := strings.TrimSpace(http.Header(h).Get(name)); v != "" {
		return v
	}
	for k, vs := range h {
		if !strings.EqualFold(k, name) {
			continue
		}
		for _, raw := range vs {
			if v := strings.TrimSpace(raw); v != "" {
				return v
			}
		}
	}
	return ""
}
