package api

import (
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGzipMiddlewareAndExclusions(t *testing.T) {
	srv, store, w, _ := newTestServer(t, "tok-gzip")
	enqueueTrace(t, w, "tr-gz-1", "aaaaaaaa11111111", []map[string]any{
		{"role": "user", "content": strings.Repeat("hello world ", 200)},
	})
	waitForRows(t, store, 1)

	client := &http.Client{
		Transport: &http.Transport{
			// Disable transparent auto-decompression so we can inspect
			// Content-Encoding and raw wire bytes directly.
			DisableCompression: true,
		},
	}

	// 1. With Accept-Encoding: gzip -> compressed response.
	req, _ := http.NewRequest("GET", srv.URL+"/api/traces/tr-gz-1", nil)
	req.Header.Set("Authorization", "Bearer tok-gzip")
	req.Header.Set("Accept-Encoding", "gzip, deflate")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", got)
	}
	if !strings.Contains(resp.Header.Get("Vary"), "Accept-Encoding") {
		t.Errorf("Vary header missing Accept-Encoding: %q", resp.Header.Get("Vary"))
	}
	rawGz, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	gzr, err := gzip.NewReader(strings.NewReader(string(rawGz)))
	if err != nil {
		t.Fatalf("gzip.NewReader: %v", err)
	}
	plain, err := io.ReadAll(gzr)
	_ = gzr.Close()
	if err != nil {
		t.Fatalf("decompress: %v", err)
	}
	if len(rawGz) >= len(plain) {
		t.Errorf("expected compressed size (%d) < plain size (%d)", len(rawGz), len(plain))
	}
	var parsed map[string]any
	if err := json.Unmarshal(plain, &parsed); err != nil {
		t.Fatalf("invalid JSON after gunzip: %v", err)
	}
	if parsed["row"] == nil || parsed["trace"] == nil {
		t.Fatalf("missing row/trace in response: %v", parsed)
	}

	// 2. With gzip;q=0 -> uncompressed response.
	req2, _ := http.NewRequest("GET", srv.URL+"/api/traces/tr-gz-1", nil)
	req2.Header.Set("Authorization", "Bearer tok-gzip")
	req2.Header.Set("Accept-Encoding", "gzip;q=0")
	resp2, err := client.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	if got := resp2.Header.Get("Content-Encoding"); got != "" {
		t.Errorf("expected no Content-Encoding for gzip;q=0, got %q", got)
	}

	// 3. /api/export is excluded (already ZIP).
	req3, _ := http.NewRequest("GET", srv.URL+"/api/export", nil)
	req3.Header.Set("Authorization", "Bearer tok-gzip")
	req3.Header.Set("Accept-Encoding", "gzip")
	resp3, err := client.Do(req3)
	if err != nil {
		t.Fatal(err)
	}
	defer resp3.Body.Close()
	if got := resp3.Header.Get("Content-Encoding"); got != "" {
		t.Errorf("expected no Content-Encoding for /api/export, got %q", got)
	}
}

func TestReadJSONLFromChunkedGzAndFallback(t *testing.T) {
	dir := t.TempDir()
	gzPath := filepath.Join(dir, "sample.jsonl.gz")
	idxPath := gzPath + ".idx"

	// Build a 3-member gzip file where each member holds 2 JSONL lines.
	type rec struct {
		line   string
		offset int64
	}
	var recs []rec
	type idxEntry struct {
		u int64
		c int64
	}
	var idxEntries []idxEntry

	f, err := os.Create(gzPath)
	if err != nil {
		t.Fatal(err)
	}
	var uncompOff int64
	for member := 0; member < 3; member++ {
		compOff, err := f.Seek(0, io.SeekCurrent)
		if err != nil {
			t.Fatal(err)
		}
		idxEntries = append(idxEntries, idxEntry{u: uncompOff, c: compOff})
		gz := gzip.NewWriter(f)
		for j := 0; j < 2; j++ {
			id := fmt.Sprintf("m%d-l%d", member, j)
			line := fmt.Sprintf(`{"id":%q,"payload":%q}`, id, strings.Repeat("x", 128)) + "\n"
			recs = append(recs, rec{line: strings.TrimSuffix(line, "\n"), offset: uncompOff})
			if _, err := gz.Write([]byte(line)); err != nil {
				t.Fatal(err)
			}
			uncompOff += int64(len(line))
		}
		if err := gz.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	// Write sidecar index.
	idxBuf := make([]byte, len(gzIndexMagic)+len(idxEntries)*16)
	copy(idxBuf[:len(gzIndexMagic)], gzIndexMagic[:])
	for i, e := range idxEntries {
		off := len(gzIndexMagic) + i*16
		binary.BigEndian.PutUint64(idxBuf[off:off+8], uint64(e.u))
		binary.BigEndian.PutUint64(idxBuf[off+8:off+16], uint64(e.c))
	}
	if err := os.WriteFile(idxPath, idxBuf, 0o600); err != nil {
		t.Fatal(err)
	}

	// Verify indexed seek reads every line accurately.
	for _, r := range recs {
		got, err := readJSONLLine(gzPath, r.offset)
		if err != nil {
			t.Fatalf("indexed read at %d: %v", r.offset, err)
		}
		if string(got) != r.line {
			t.Fatalf("indexed read at %d = %s, want %s", r.offset, got, r.line)
		}
	}

	// Remove .idx and verify fallback sequential decompression still works.
	if err := os.Remove(idxPath); err != nil {
		t.Fatal(err)
	}
	for _, r := range recs {
		got, err := readJSONLLine(gzPath, r.offset)
		if err != nil {
			t.Fatalf("fallback read at %d: %v", r.offset, err)
		}
		if string(got) != r.line {
			t.Fatalf("fallback read at %d = %s, want %s", r.offset, got, r.line)
		}
	}
}
