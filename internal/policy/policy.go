// Package policy implements hot-reloadable IP × Model access control
// (block + per-minute sliding-window rate limiting) for api-log.
//
// Hot-path cost:
//   - When no rules are enabled or the client IP does not match any active
//     rule, HasRulesForIP returns (false, false) without touching r.Body.
//   - Only when an active rule matches the client IP and requires a model
//     check does the caller read the request body to extract the model name.
package policy

import (
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	ActionBlock     = "block"
	ActionRateLimit = "rate_limit"
)

// Rule is one IP × Model policy entry persisted in runtime_overrides.json.
type Rule struct {
	ID        string `json:"id"`
	Enabled   bool   `json:"enabled"`
	IP        string `json:"ip"`                  // exact IP, prefix*, CIDR, or *
	Model     string `json:"model"`               // exact model, prefix*, or *
	Action    string `json:"action"`              // "block" | "rate_limit"
	RPMLimit  int    `json:"rpm_limit,omitempty"` // >0 when Action == "rate_limit"
	Note      string `json:"note,omitempty"`
	CreatedAt string `json:"created_at,omitempty"`
}

// Decision is the result of Engine.Evaluate.
type Decision struct {
	Allowed       bool
	Action        string // "" | "block" | "rate_limit"
	RuleID        string
	RPMLimit      int
	RetryAfterSec int
	Message       string
}

type compiledRule struct {
	rule        Rule
	ipAll       bool
	ipExact     string
	ipPrefix    string
	ipCIDR      *net.IPNet
	modelAll    bool
	modelExact  string
	modelPrefix string
}

type snapshot struct {
	rules []compiledRule
}

// Engine evaluates incoming requests against compiled rules using an atomic
// snapshot and a concurrency-safe 60-second sliding-window rate limiter.
type Engine struct {
	snap atomic.Pointer[snapshot]

	mu      sync.Mutex
	windows map[string][]int64 // key = ip+"\x00"+model -> sorted unix-ms timestamps
	lastGC  int64
}

// NewEngine creates an Engine loaded with initial rules.
func NewEngine(rules []Rule) (*Engine, error) {
	e := &Engine{
		windows: make(map[string][]int64),
	}
	if err := e.Reload(rules); err != nil {
		return nil, err
	}
	return e, nil
}

// ValidateRules validates a slice of rules without mutating any engine.
func ValidateRules(rules []Rule) error {
	_, err := compileRules(rules)
	return err
}

// Reload validates, compiles, and atomically swaps the active rule set.
func (e *Engine) Reload(rules []Rule) error {
	compiled, err := compileRules(rules)
	if err != nil {
		return err
	}
	e.snap.Store(&snapshot{rules: compiled})
	return nil
}

// ActiveRuleCount returns the number of enabled rules currently loaded.
func (e *Engine) ActiveRuleCount() int {
	if e == nil {
		return 0
	}
	s := e.snap.Load()
	if s == nil {
		return 0
	}
	return len(s.rules)
}

// HasRulesForIP reports whether any enabled rule matches clientAddr, and
// whether at least one matching rule inspects the model name (not "*").
// Callers use this to skip request-body buffering on unmatched IPs.
func (e *Engine) HasRulesForIP(clientAddr string) (hasAny bool, needsModel bool) {
	if e == nil {
		return false, false
	}
	s := e.snap.Load()
	if s == nil || len(s.rules) == 0 {
		return false, false
	}
	ip := StripClientPort(clientAddr)
	parsedIP := net.ParseIP(ip)
	for i := range s.rules {
		cr := &s.rules[i]
		if !cr.matchesIP(ip, parsedIP) {
			continue
		}
		hasAny = true
		if !cr.modelAll {
			needsModel = true
			return true, true
		}
	}
	return hasAny, needsModel
}

// Evaluate checks clientAddr and model against all enabled rules at time now.
// Conflict resolution:
//  1. Any matching "block" rule wins over "rate_limit" rules.
//  2. Among multiple matching "rate_limit" rules, the strictest (lowest
//     rpm_limit) wins.
func (e *Engine) Evaluate(clientAddr, model string, now time.Time) Decision {
	if e == nil {
		return Decision{Allowed: true}
	}
	s := e.snap.Load()
	if s == nil || len(s.rules) == 0 {
		return Decision{Allowed: true}
	}

	ip := StripClientPort(clientAddr)
	parsedIP := net.ParseIP(ip)
	modelNorm := strings.TrimSpace(model)

	var strictestRL *compiledRule
	for i := range s.rules {
		cr := &s.rules[i]
		if !cr.matchesIP(ip, parsedIP) || !cr.matchesModel(modelNorm) {
			continue
		}
		if cr.rule.Action == ActionBlock {
			return Decision{
				Allowed: false,
				Action:  ActionBlock,
				RuleID:  cr.rule.ID,
				Message: fmt.Sprintf("access to model %q is blocked for IP %s by policy %s", displayModel(modelNorm), ip, cr.rule.ID),
			}
		}
		if cr.rule.Action == ActionRateLimit {
			if strictestRL == nil || cr.rule.RPMLimit < strictestRL.rule.RPMLimit {
				strictestRL = cr
			}
		}
	}

	if strictestRL == nil {
		return Decision{Allowed: true}
	}

	allowed, retryAfter := e.allowSlidingWindow(ip, modelNorm, strictestRL.rule.RPMLimit, now)
	if !allowed {
		return Decision{
			Allowed:       false,
			Action:        ActionRateLimit,
			RuleID:        strictestRL.rule.ID,
			RPMLimit:      strictestRL.rule.RPMLimit,
			RetryAfterSec: retryAfter,
			Message:       fmt.Sprintf("rate limit exceeded (%d req/min) for IP %s on model %q by policy %s", strictestRL.rule.RPMLimit, ip, displayModel(modelNorm), strictestRL.rule.ID),
		}
	}
	return Decision{Allowed: true}
}

func (e *Engine) allowSlidingWindow(ip, model string, limit int, now time.Time) (bool, int) {
	nowMs := now.UTC().UnixMilli()
	cutoff := nowMs - 60_000
	key := ip + "\x00" + strings.ToLower(model)

	e.mu.Lock()
	defer e.mu.Unlock()

	// Periodic GC of idle keys every 60s to keep memory bounded.
	if nowMs-e.lastGC > 60_000 {
		for k, ts := range e.windows {
			if len(ts) == 0 || ts[len(ts)-1] <= cutoff {
				delete(e.windows, k)
			}
		}
		e.lastGC = nowMs
	}

	ts := e.windows[key]
	// Prune timestamps older than 60s.
	drop := 0
	for drop < len(ts) && ts[drop] <= cutoff {
		drop++
	}
	if drop > 0 {
		ts = append(ts[:0], ts[drop:]...)
	}

	if len(ts) >= limit {
		e.windows[key] = ts
		oldestMs := ts[0]
		waitMs := (oldestMs + 60_000) - nowMs
		retrySec := int((waitMs + 999) / 1000)
		if retrySec < 1 {
			retrySec = 1
		}
		return false, retrySec
	}

	ts = append(ts, nowMs)
	e.windows[key] = ts
	return true, 0
}

func compileRules(rules []Rule) ([]compiledRule, error) {
	seen := make(map[string]struct{}, len(rules))
	out := make([]compiledRule, 0, len(rules))
	for i, r := range rules {
		id := strings.TrimSpace(r.ID)
		if id == "" {
			return nil, fmt.Errorf("rule[%d]: id is required", i)
		}
		if _, dup := seen[id]; dup {
			return nil, fmt.Errorf("rule[%d]: duplicate id %q", i, id)
		}
		seen[id] = struct{}{}

		ipPat := strings.TrimSpace(r.IP)
		if ipPat == "" {
			return nil, fmt.Errorf("rule %q: ip is required", id)
		}
		modelPat := strings.TrimSpace(r.Model)
		if modelPat == "" {
			return nil, fmt.Errorf("rule %q: model is required", id)
		}
		switch r.Action {
		case ActionBlock:
		case ActionRateLimit:
			if r.RPMLimit <= 0 {
				return nil, fmt.Errorf("rule %q: rpm_limit must be > 0 for rate_limit", id)
			}
		default:
			return nil, fmt.Errorf("rule %q: unsupported action %q (want block or rate_limit)", id, r.Action)
		}

		cr := compiledRule{rule: r}
		cr.rule.ID = id
		cr.rule.IP = ipPat
		cr.rule.Model = modelPat

		switch {
		case ipPat == "*":
			cr.ipAll = true
		case strings.Contains(ipPat, "/"):
			_, ipNet, err := net.ParseCIDR(ipPat)
			if err != nil {
				return nil, fmt.Errorf("rule %q: invalid ip CIDR %q: %w", id, ipPat, err)
			}
			cr.ipCIDR = ipNet
		case strings.HasSuffix(ipPat, "*"):
			cr.ipPrefix = strings.TrimSuffix(ipPat, "*")
		default:
			cr.ipExact = StripClientPort(ipPat)
		}

		modelLower := strings.ToLower(modelPat)
		switch {
		case modelLower == "*":
			cr.modelAll = true
		case strings.HasSuffix(modelLower, "*"):
			cr.modelPrefix = strings.TrimSuffix(modelLower, "*")
		default:
			cr.modelExact = modelLower
		}

		if r.Enabled {
			out = append(out, cr)
		}
	}
	return out, nil
}

func (cr *compiledRule) matchesIP(ip string, parsed net.IP) bool {
	if cr.ipAll {
		return true
	}
	if cr.ipCIDR != nil {
		return parsed != nil && cr.ipCIDR.Contains(parsed)
	}
	if cr.ipPrefix != "" {
		return strings.HasPrefix(ip, cr.ipPrefix)
	}
	return ip == cr.ipExact
}

func (cr *compiledRule) matchesModel(model string) bool {
	if cr.modelAll {
		return true
	}
	if model == "" {
		return false
	}
	ml := strings.ToLower(model)
	if cr.modelPrefix != "" {
		return strings.HasPrefix(ml, cr.modelPrefix)
	}
	return ml == cr.modelExact
}

// StripClientPort strips an ephemeral :port suffix from "192.168.1.50:54321"
// or "[::1]:54321", returning the bare IP string.
func StripClientPort(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if host, _, err := net.SplitHostPort(s); err == nil {
		return host
	}
	s = strings.TrimPrefix(s, "[")
	s = strings.TrimSuffix(s, "]")
	return s
}

// ExtractRequestModel extracts the target model name from an LLM API request
// without parsing full message arrays:
//  1. Top-level JSON `"model"` field (OpenAI Chat/Responses, Anthropic Messages).
//  2. Gemini URL path `/models/<model>:<action>` fallback.
func ExtractRequestModel(path string, body []byte) string {
	if len(body) > 0 {
		var envelope struct {
			Model string `json:"model"`
		}
		if err := json.Unmarshal(body, &envelope); err == nil && strings.TrimSpace(envelope.Model) != "" {
			return strings.TrimSpace(envelope.Model)
		}
	}
	// Gemini path pattern: /v1beta/models/gemini-2.5-pro:streamGenerateContent
	if idx := strings.Index(path, "/models/"); idx >= 0 {
		rest := path[idx+len("/models/"):]
		if q := strings.IndexByte(rest, '?'); q >= 0 {
			rest = rest[:q]
		}
		if colon := strings.IndexByte(rest, ':'); colon > 0 {
			return strings.TrimSpace(rest[:colon])
		}
		if slash := strings.IndexByte(rest, '/'); slash > 0 {
			return strings.TrimSpace(rest[:slash])
		}
		return strings.TrimSpace(rest)
	}
	return ""
}

func displayModel(m string) string {
	if m == "" {
		return "(unknown)"
	}
	return m
}
