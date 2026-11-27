package api

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
)

// gzIndexMagic must match internal/writer/gzip.go's sidecar index header.
var gzIndexMagic = [8]byte{'A', 'P', 'I', 'L', 'O', 'G', 'I', 1}

// readJSONLLine reads one JSONL line at the given uncompressed offset
// from a .jsonl or .jsonl.gz file, per ARCHITECTURE § 6.3.
//
// For plain .jsonl: os.Open + Seek(offset) + bufio.ReadBytes('\n').
// For .jsonl.gz: if a chunked sidecar index (<path>.idx) is present,
// seeks directly to the nearest gzip member's compressed offset and
// only decompresses the intra-member delta (< 2 MiB); otherwise falls
// back to sequential gzip decompression from byte 0.
//
// If `path` does not exist as-is, we try path+".gz" (handles the case
// where the SQLite row was written before rotation but the file has
// since been gzipped). If neither exists, returns an error.
func readJSONLLine(path string, offset int64) (json.RawMessage, error) {
	if strings.HasSuffix(path, ".gz") {
		return readJSONLFromGz(path, offset)
	}

	line, err := readJSONLFromPlain(path, offset)
	if err == nil {
		return line, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}

	// Plain file missing — try gzipped sibling.
	gzPath := path + ".gz"
	line, gzErr := readJSONLFromGz(gzPath, offset)
	if gzErr == nil {
		return line, nil
	}
	if errors.Is(gzErr, os.ErrNotExist) {
		return nil, fmt.Errorf("neither %s nor %s.gz exists", path, path)
	}
	return nil, gzErr
}

func readJSONLFromPlain(path string, offset int64) (json.RawMessage, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return nil, fmt.Errorf("seek to %d: %w", offset, err)
	}
	return readOneLine(f)
}

func readJSONLFromGz(path string, offset int64) (json.RawMessage, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	skip := offset
	if offset > 0 {
		if uncompOff, compOff, ok := lookupGzIndex(path+".idx", offset); ok && uncompOff > 0 {
			if _, serr := f.Seek(compOff, io.SeekStart); serr == nil {
				skip = offset - uncompOff
			}
		}
	}

	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, fmt.Errorf("open gzip: %w", err)
	}
	defer func() { _ = gz.Close() }()
	if skip > 0 {
		if _, err := io.CopyN(io.Discard, gz, skip); err != nil {
			return nil, fmt.Errorf("advance to offset %d in %s: %w", offset, path, err)
		}
	}
	return readOneLine(gz)
}

// lookupGzIndex reads the optional binary sidecar index for a multi-member
// .jsonl.gz file and returns the largest (uncompressedOffset, compressedOffset)
// pair with uncompressedOffset <= target. Returns ok=false if the index is
// absent, unreadable, or malformed so callers fall back to sequential scan.
func lookupGzIndex(idxPath string, target int64) (uncompOff, compOff int64, ok bool) {
	data, err := os.ReadFile(idxPath)
	if err != nil || len(data) < len(gzIndexMagic)+16 {
		return 0, 0, false
	}
	if !bytes.Equal(data[:len(gzIndexMagic)], gzIndexMagic[:]) {
		return 0, 0, false
	}
	body := data[len(gzIndexMagic):]
	if len(body)%16 != 0 {
		return 0, 0, false
	}
	n := len(body) / 16
	// Binary search for the first entry whose uncompressedOffset > target.
	i := sort.Search(n, func(idx int) bool {
		u := int64(binary.BigEndian.Uint64(body[idx*16 : idx*16+8]))
		return u > target
	})
	if i == 0 {
		return 0, 0, false
	}
	pos := (i - 1) * 16
	u := int64(binary.BigEndian.Uint64(body[pos : pos+8]))
	c := int64(binary.BigEndian.Uint64(body[pos+8 : pos+16]))
	if u < 0 || c < 0 || u > target {
		return 0, 0, false
	}
	return u, c, true
}

func readOneLine(r io.Reader) (json.RawMessage, error) {
	br := bufio.NewReaderSize(r, 64*1024)
	line, err := br.ReadBytes('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	// Strip trailing newline.
	if len(line) > 0 && line[len(line)-1] == '\n' {
		line = line[:len(line)-1]
	}
	if len(line) == 0 {
		return nil, errors.New("empty line at offset")
	}
	return json.RawMessage(line), nil
}
