package policy

import (
	"testing"
	"time"
)

func TestEngineBlockAndPriority(t *testing.T) {
	e, err := NewEngine([]Rule{
		{ID: "rl-1", Enabled: true, IP: "192.168.110.*", Model: "gpt-4o", Action: ActionRateLimit, RPMLimit: 10},
		{ID: "blk-1", Enabled: true, IP: "192.168.110.50", Model: "gpt-4o", Action: ActionBlock},
		{ID: "disabled-1", Enabled: false, IP: "*", Model: "*", Action: ActionBlock},
	})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)

	// Block beats rate_limit for 192.168.110.50 (with ephemeral port stripped).
	dec := e.Evaluate("192.168.110.50:54321", "gpt-4o", now)
	if dec.Allowed || dec.Action != ActionBlock || dec.RuleID != "blk-1" {
		t.Fatalf("got %+v, want block by blk-1", dec)
	}

	// Other model for same IP is allowed.
	dec2 := e.Evaluate("192.168.110.50:54321", "claude-sonnet-4-5", now)
	if !dec2.Allowed {
		t.Fatalf("expected allowed for non-matching model, got %+v", dec2)
	}

	// Unmatched IP skips body read via HasRulesForIP.
	has, needsModel := e.HasRulesForIP("10.0.0.1:1234")
	if has || needsModel {
		t.Fatalf("HasRulesForIP(10.0.0.1) = (%v, %v), want (false, false)", has, needsModel)
	}
}

func TestEngineSlidingWindowRateLimit(t *testing.T) {
	e, err := NewEngine([]Rule{
		{ID: "rl-cidr", Enabled: true, IP: "192.168.110.0/24", Model: "claude-*", Action: ActionRateLimit, RPMLimit: 2},
		{ID: "rl-loose", Enabled: true, IP: "*", Model: "*", Action: ActionRateLimit, RPMLimit: 10},
	})
	if err != nil {
		t.Fatal(err)
	}
	t0 := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)

	// Strictest limit (2) applies: 1st and 2nd allowed, 3rd rejected.
	if d := e.Evaluate("192.168.110.25:50001", "claude-sonnet-4-5", t0); !d.Allowed {
		t.Fatalf("req 1 should be allowed: %+v", d)
	}
	if d := e.Evaluate("192.168.110.25:50002", "claude-sonnet-4-5", t0.Add(10*time.Second)); !d.Allowed {
		t.Fatalf("req 2 should be allowed: %+v", d)
	}
	d3 := e.Evaluate("192.168.110.25:50003", "claude-sonnet-4-5", t0.Add(20*time.Second))
	if d3.Allowed || d3.Action != ActionRateLimit || d3.RuleID != "rl-cidr" || d3.RetryAfterSec < 39 {
		t.Fatalf("req 3 = %+v, want rate_limit by rl-cidr with RetryAfterSec>=39", d3)
	}

	// After 61 seconds, first timestamp expires and request is allowed again.
	if d := e.Evaluate("192.168.110.25:50004", "claude-sonnet-4-5", t0.Add(61*time.Second)); !d.Allowed {
		t.Fatalf("req 4 after window slide should be allowed: %+v", d)
	}
}

func TestExtractRequestModel(t *testing.T) {
	if got := ExtractRequestModel("/v1/chat/completions", []byte(`{"model":"gpt-4o","messages":[]}`)); got != "gpt-4o" {
		t.Errorf("json model = %q, want gpt-4o", got)
	}
	if got := ExtractRequestModel("/v1beta/models/gemini-2.5-pro:streamGenerateContent?alt=sse", nil); got != "gemini-2.5-pro" {
		t.Errorf("gemini model = %q, want gemini-2.5-pro", got)
	}
}
