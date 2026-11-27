package api

import (
	"compress/gzip"
	"io"
	"net/http"
	"strings"
	"sync"
)

var apiGzipPool = sync.Pool{
	New: func() any {
		// BestSpeed (level 1) compresses repetitive LLM JSON traces ~8x-15x
		// at 3-4x the throughput of level 6, keeping API CPU overhead minimal.
		w, err := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
		if err != nil {
			return gzip.NewWriter(io.Discard)
		}
		return w
	},
}

// gzipMW transparently compresses API responses when the client advertises
// Accept-Encoding: gzip. It skips endpoints whose payloads are already
// compressed or streaming (ZIP export, binary media attachments, SSE replay).
func gzipMW(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if shouldSkipGzip(r.URL.Path) || !acceptsGzip(r.Header.Get("Accept-Encoding")) {
			next.ServeHTTP(w, r)
			return
		}

		w.Header().Add("Vary", "Accept-Encoding")
		gw := &gzipResponseWriter{ResponseWriter: w}
		defer gw.Close()

		next.ServeHTTP(gw, r)
	})
}

func shouldSkipGzip(path string) bool {
	if path == "/api/export" {
		return true
	}
	if strings.HasPrefix(path, "/api/media/") {
		return true
	}
	if strings.HasSuffix(path, "/replay") {
		return true
	}
	return false
}

// acceptsGzip reports whether an Accept-Encoding header permits gzip
// (i.e. contains "gzip" without an explicit q=0 rejection).
func acceptsGzip(header string) bool {
	if header == "" {
		return false
	}
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		semi := strings.IndexByte(part, ';')
		coding := part
		params := ""
		if semi >= 0 {
			coding = strings.TrimSpace(part[:semi])
			params = strings.TrimSpace(part[semi+1:])
		}
		if !strings.EqualFold(coding, "gzip") {
			continue
		}
		if isZeroQ(params) {
			return false
		}
		return true
	}
	return false
}

func isZeroQ(params string) bool {
	for _, p := range strings.Split(params, ";") {
		p = strings.TrimSpace(p)
		if !strings.HasPrefix(strings.ToLower(p), "q=") {
			continue
		}
		v := strings.TrimSpace(p[2:])
		if v == "0" || v == "0.0" || v == "0.00" || v == "0.000" {
			return true
		}
	}
	return false
}

type gzipResponseWriter struct {
	http.ResponseWriter
	gz          *gzip.Writer
	wroteHeader bool
	bypass      bool
}

func (g *gzipResponseWriter) WriteHeader(code int) {
	if g.wroteHeader {
		return
	}
	g.wroteHeader = true

	// Do not compress bodyless responses or responses already encoded upstream.
	if code < http.StatusOK || code == http.StatusNoContent || code == http.StatusNotModified ||
		g.Header().Get("Content-Encoding") != "" {
		g.bypass = true
		g.ResponseWriter.WriteHeader(code)
		return
	}

	g.Header().Del("Content-Length")
	g.Header().Set("Content-Encoding", "gzip")
	gz := apiGzipPool.Get().(*gzip.Writer)
	gz.Reset(g.ResponseWriter)
	g.gz = gz
	g.ResponseWriter.WriteHeader(code)
}

func (g *gzipResponseWriter) Write(p []byte) (int, error) {
	if !g.wroteHeader {
		g.WriteHeader(http.StatusOK)
	}
	if g.bypass || g.gz == nil {
		return g.ResponseWriter.Write(p)
	}
	return g.gz.Write(p)
}

func (g *gzipResponseWriter) Flush() {
	if g.gz != nil {
		_ = g.gz.Flush()
	}
	if f, ok := g.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (g *gzipResponseWriter) Unwrap() http.ResponseWriter {
	return g.ResponseWriter
}

func (g *gzipResponseWriter) Close() {
	if g.gz == nil {
		return
	}
	_ = g.gz.Close()
	g.gz.Reset(io.Discard)
	apiGzipPool.Put(g.gz)
	g.gz = nil
}
