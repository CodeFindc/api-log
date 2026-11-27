package writer

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/2nd1st/api-log/internal/storage"
)

func TestCompressInPlaceChunkedGzipAndIndex(t *testing.T) {
	origChunk := gzIndexChunkBytes
	gzIndexChunkBytes = 512
	t.Cleanup(func() { gzIndexChunkBytes = origChunk })

	dir := t.TempDir()
	plainPath := filepath.Join(dir, "abcd1234.jsonl")

	var orig bytes.Buffer
	for i := 0; i < 20; i++ {
		line := fmt.Sprintf(`{"id":"trace-%02d","body":%q}`+"\n", i, strings.Repeat("a", 120))
		orig.WriteString(line)
	}
	if err := os.WriteFile(plainPath, orig.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := compressInPlace(nil, storage.FileID{}, plainPath); err != nil {
		t.Fatalf("compressInPlace: %v", err)
	}

	// Plain file should be removed; .gz and .gz.idx should exist.
	if _, err := os.Stat(plainPath); !os.IsNotExist(err) {
		t.Fatalf("expected plain file removed, stat err=%v", err)
	}
	gzPath := plainPath + ".gz"
	idxPath := gzPath + ".idx"

	// Standard gzip.NewReader must transparently decompress all members.
	f, err := os.Open(gzPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gzr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(gzr)
	_ = gzr.Close()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, orig.Bytes()) {
		t.Fatalf("decompressed content mismatch: got %d bytes, want %d bytes", len(got), orig.Len())
	}

	// Verify .idx header and multiple monotonically increasing entries.
	idxBytes, err := os.ReadFile(idxPath)
	if err != nil {
		t.Fatalf("read idx: %v", err)
	}
	if !bytes.Equal(idxBytes[:len(gzIndexMagic)], gzIndexMagic[:]) {
		t.Fatalf("bad idx magic: %x", idxBytes[:len(gzIndexMagic)])
	}
	body := idxBytes[len(gzIndexMagic):]
	if len(body)%16 != 0 {
		t.Fatalf("idx body len %d not multiple of 16", len(body))
	}
	nEntries := len(body) / 16
	if nEntries < 2 {
		t.Fatalf("expected multiple gzip members, got %d index entries", nEntries)
	}
	var prevU, prevC uint64
	for i := 0; i < nEntries; i++ {
		u := binary.BigEndian.Uint64(body[i*16 : i*16+8])
		c := binary.BigEndian.Uint64(body[i*16+8 : i*16+16])
		if i == 0 && (u != 0 || c != 0) {
			t.Fatalf("first entry = (%d, %d), want (0, 0)", u, c)
		}
		if i > 0 && (u <= prevU || c <= prevC) {
			t.Fatalf("non-monotonic entry %d: (%d, %d) after (%d, %d)", i, u, c, prevU, prevC)
		}
		prevU, prevC = u, c
	}
}
