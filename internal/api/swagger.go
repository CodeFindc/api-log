package api

import (
	_ "embed"
	"net/http"
)

//go:embed swagger/openapi.json
var swaggerOpenAPIJSON []byte

//go:embed swagger/swagger-ui.css
var swaggerUICSS []byte

//go:embed swagger/swagger-ui-bundle.js
var swaggerUIBundleJS []byte

// swaggerIndexHTML renders Swagger UI using relative local asset paths so it
// works 100% offline (no external CDN) and behind any reverse-proxy prefix.
const swaggerIndexHTML = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>api-log Swagger Docs</title>
  <link rel="stylesheet" href="./swagger-ui.css">
  <style>
    body { margin: 0; background: #fafafa; }
  </style>
</head>
<body>
  <div id="swagger-ui"></div>
  <script src="./swagger-ui-bundle.js"></script>
  <script>
    window.onload = function () {
      window.ui = SwaggerUIBundle({
        url: './openapi.json',
        dom_id: '#swagger-ui',
        deepLinking: true,
        presets: [SwaggerUIBundle.presets.apis],
        layout: 'BaseLayout',
        persistAuthorization: true
      });
    };
  </script>
</body>
</html>
`

// registerSwaggerRoutes mounts offline Swagger UI and OpenAPI 3.0.3 spec
// under /docs/ outside authMW (browser loads UI assets unauthenticated;
// interactive API calls still require the Bearer token via Authorize).
func registerSwaggerRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /docs", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/docs/", http.StatusFound)
	})
	mux.HandleFunc("GET /docs/{$}", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(swaggerIndexHTML))
	})
	mux.HandleFunc("GET /docs/openapi.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(swaggerOpenAPIJSON)
	})
	mux.HandleFunc("GET /docs/swagger-ui.css", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(swaggerUICSS)
	})
	mux.HandleFunc("GET /docs/swagger-ui-bundle.js", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(swaggerUIBundleJS)
	})
}
