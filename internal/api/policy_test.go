package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/2nd1st/api-log/internal/counters"
	"github.com/2nd1st/api-log/internal/policy"
	"github.com/2nd1st/api-log/internal/store/sqlite"
)

func TestPolicyEndpointsCRUDAndStats(t *testing.T) {
	dir := t.TempDir()
	store, err := sqlite.Open(filepath.Join(dir, "index.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	model := "gpt-4o"
	if err := store.AppendTrace(sqlite.Row{
		ID:          "p-stat-1",
		TsStart:     time.Now().UTC().Add(-20 * time.Second),
		TsEnd:       time.Now().UTC().Add(-19 * time.Second),
		Client:      "192.168.110.50:55555",
		Method:      "POST",
		Path:        "/v1/chat/completions",
		Status:      200,
		Model:       &model,
		KeyHash:     "aaaaaaaaaaaaaaaa",
		JSONLPath:   filepath.Join(dir, "2026-11-27", "aaaaaaaa.jsonl"),
		JSONLOffset: 0,
	}, nil); err != nil {
		t.Fatal(err)
	}

	eng, err := policy.NewEngine(nil)
	if err != nil {
		t.Fatal(err)
	}

	mux := NewMux(Deps{
		Store:         store,
		Counters:      counters.New(),
		AdminToken:    "tok",
		DataDir:       dir,
		PolicyEnabled: true,
		PolicyEngine:  eng,
	})

	do := func(method, target string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, target, &buf)
		req.Header.Set("Authorization", "Bearer tok")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	// 1. GET /api/policies/stats returns 1 row for 192.168.110.50 / gpt-4o.
	rec := do(http.MethodGet, "/api/policies/stats?minutes=60", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("stats status = %d: %s", rec.Code, rec.Body.String())
	}
	var statsResp struct {
		Stats []sqlite.IPModelRateStat `json:"stats"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &statsResp); err != nil {
		t.Fatal(err)
	}
	if len(statsResp.Stats) != 1 || statsResp.Stats[0].IP != "192.168.110.50" || statsResp.Stats[0].Model != "gpt-4o" {
		t.Fatalf("unexpected stats: %+v", statsResp.Stats)
	}

	// 2. POST /api/config/policies creates a block rule and reloads engine.
	rec = do(http.MethodPost, "/api/config/policies", policy.Rule{
		ID:      "rule-1",
		Enabled: true,
		IP:      "192.168.110.50",
		Model:   "gpt-4o",
		Action:  policy.ActionBlock,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("post policy = %d: %s", rec.Code, rec.Body.String())
	}
	if eng.ActiveRuleCount() != 1 {
		t.Fatalf("engine ActiveRuleCount = %d, want 1", eng.ActiveRuleCount())
	}
	if dec := eng.Evaluate("192.168.110.50:1234", "gpt-4o", time.Now()); dec.Allowed {
		t.Fatal("expected engine to block after POST")
	}

	// 3. DELETE /api/config/policies/rule-1 removes rule and reloads engine.
	rec = do(http.MethodDelete, "/api/config/policies/rule-1", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete policy = %d: %s", rec.Code, rec.Body.String())
	}
	if eng.ActiveRuleCount() != 0 {
		t.Fatalf("engine ActiveRuleCount = %d, want 0", eng.ActiveRuleCount())
	}
}

func TestPolicyEndpointsDisabledByDefault(t *testing.T) {
	mux := NewMux(Deps{
		Counters:      counters.New(),
		AdminToken:    "tok",
		PolicyEnabled: false,
	})
	req := httptest.NewRequest(http.MethodGet, "/api/policies/stats", nil)
	req.Header.Set("Authorization", "Bearer tok")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("disabled /api/policies/stats = %d, want 404", rec.Code)
	}
}
