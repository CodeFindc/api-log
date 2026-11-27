package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSwaggerDocsEnabledAndOffline(t *testing.T) {
	mux := NewMux(Deps{
		AdminToken:     "secret",
		SwaggerEnabled: true,
	})

	// 1. /docs redirects to /docs/.
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/docs", nil))
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/docs/" {
		t.Fatalf("GET /docs = %d Location=%q, want 302 /docs/", rec.Code, rec.Header().Get("Location"))
	}

	// 2. /docs/ serves HTML referencing only local relative assets (no external CDN).
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/docs/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /docs/ = %d, want 200", rec.Code)
	}
	html := rec.Body.String()
	if !strings.Contains(html, "./swagger-ui.css") || !strings.Contains(html, "./swagger-ui-bundle.js") || !strings.Contains(html, "./openapi.json") {
		t.Fatalf("GET /docs/ HTML missing local asset refs: %s", html)
	}
	if strings.Contains(html, "http://") || strings.Contains(html, "https://") {
		t.Fatalf("GET /docs/ HTML must not reference external URLs for offline use: %s", html)
	}

	// 3. /docs/openapi.json is valid OpenAPI 3.0.3 JSON with key endpoints.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/docs/openapi.json", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /docs/openapi.json = %d, want 200", rec.Code)
	}
	var spec map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &spec); err != nil {
		t.Fatalf("openapi.json invalid JSON: %v", err)
	}
	if spec["openapi"] != "3.0.3" {
		t.Errorf("openapi version = %v, want 3.0.3", spec["openapi"])
	}
	paths, _ := spec["paths"].(map[string]any)
	for _, p := range []string{"/healthz", "/api/traces", "/api/traces/{id}", "/api/sessions", "/api/export"} {
		if _, ok := paths[p]; !ok {
			t.Errorf("openapi.json missing path %q", p)
		}
	}

	// 4. Embedded CSS and JS bundles are served non-empty.
	for _, asset := range []struct {
		path string
		ct   string
	}{
		{"/docs/swagger-ui.css", "text/css"},
		{"/docs/swagger-ui-bundle.js", "application/javascript"},
	} {
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, asset.path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", asset.path, rec.Code)
		}
		if !strings.Contains(rec.Header().Get("Content-Type"), asset.ct) {
			t.Errorf("GET %s Content-Type = %q, want %q", asset.path, rec.Header().Get("Content-Type"), asset.ct)
		}
		if rec.Body.Len() < 1000 {
			t.Errorf("GET %s body too small (%d bytes)", asset.path, rec.Body.Len())
		}
	}
}

func TestSwaggerDocsDisabled(t *testing.T) {
	mux := NewMux(Deps{
		AdminToken:     "secret",
		SwaggerEnabled: false,
	})

	for _, path := range []string{"/docs", "/docs/", "/docs/openapi.json", "/docs/swagger-ui-bundle.js"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("disabled GET %s = %d, want 404", path, rec.Code)
		}
	}
}
