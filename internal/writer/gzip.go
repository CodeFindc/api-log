package writer

import (
	"bufio"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"io"
	"os"
)

// rotateCompressionLevel is the gzip level the day-cross rotation
// runs at. v0.1.0–v0.1.2 used the zero default (gzip.DefaultCompression
// via gzip.NewWriter; in practice this is level 6) for rotation, which
// was fine. Level 6 is the right balance — rotation runs in a
// background goroutine off the writer hot path, so the modest extra
// CPU buys 20–30% smaller files on JSONL (which is highly redundant
// text). v0.1.3 makes the choice explicit so future tuning has a
// single named knob.
const rotateCompressionLevel = gzip.BestCompression - 3 // = 6

// gzIndexChunkBytes is the uncompressed target size per RFC 1952 gzip
// member when rotating a .jsonl file into .jsonl.gz. Splitting on line
// boundaries every ~2 MiB keeps the output 100% compatible with standard
// gunzip/zcat/rg -z while allowing the read API to seek to the nearest
// member via the .jsonl.gz.idx sidecar and decompress < 2 MiB instead
// of scanning the entire file from byte 0.
var gzIndexChunkBytes int64 = 2 << 20

// gzIndexMagic identifies the binary sidecar index format (version 1).
// Layout: 8-byte header followed by N big-endian (uint64 uncomp, uint64 comp)
// 16-byte pairs sorted by uncompressed offset ascending.
var gzIndexMagic = [8]byte{'A', 'P', 'I', 'L', 'O', 'G', 'I', 1}

type gzIndexEntry struct {
	UncompressedOffset int64
	CompressedOffset   int64
}

type countingWriter struct {
	w io.Writer
	n int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

// newGzWriter is split into its own file so the gzip stdlib import lives
// behind a typed surface — makes it easy to swap to klauspost/compress
// later for speed without touching writer.go.
//
// Compression level: rotateCompressionLevel (6). The writer's hot path
// never gzips — rotation runs in a separate background goroutine
// (writer.go compressInPlace), so the CPU cost is bounded and not on
// the request critical path.
func newGzWriter(w io.Writer) io.WriteCloser {
	// NewWriterLevel only errors on out-of-range level; the named
	// constant above is in-range so the error path is unreachable.
	// Fall back to NewWriter if a future refactor passes an invalid
	// level — better a working binary than a panic.
	gz, err := gzip.NewWriterLevel(w, rotateCompressionLevel)
	if err != nil {
		return gzip.NewWriter(w)
	}
	return gz
}

// compressChunkedGzip compresses a line-oriented JSONL stream into
// concatenated RFC 1952 gzip members (each ~chunkBytes uncompressed,
// aligned on '\n' boundaries) and returns the member offset table.
func compressChunkedGzip(src io.Reader, dst io.Writer, chunkBytes int64) ([]gzIndexEntry, error) {
	if chunkBytes <= 0 {
		chunkBytes = 2 << 20
	}
	br := bufio.NewReaderSize(src, 256*1024)
	cw := &countingWriter{w: dst}

	var (
		entries            []gzIndexEntry
		uncompressedOffset int64
		memberBytes        int64
		gz                 io.WriteCloser
	)

	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 {
			if gz == nil {
				entries = append(entries, gzIndexEntry{
					UncompressedOffset: uncompressedOffset,
					CompressedOffset:   cw.n,
				})
				gz = newGzWriter(cw)
			}
			if _, werr := gz.Write(line); werr != nil {
				_ = gz.Close()
				return nil, werr
			}
			n := int64(len(line))
			uncompressedOffset += n
			memberBytes += n
			if memberBytes >= chunkBytes {
				if cerr := gz.Close(); cerr != nil {
					return nil, cerr
				}
				gz = nil
				memberBytes = 0
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			if gz != nil {
				_ = gz.Close()
			}
			return nil, err
		}
	}

	if gz != nil {
		if err := gz.Close(); err != nil {
			return nil, err
		}
	} else if len(entries) == 0 {
		// Empty input: emit a single valid empty gzip member.
		entries = append(entries, gzIndexEntry{UncompressedOffset: 0, CompressedOffset: 0})
		emptyGz := newGzWriter(cw)
		if err := emptyGz.Close(); err != nil {
			return nil, err
		}
	}

	return entries, nil
}

// writeGzIndex atomically writes the binary offset index to idxPath.
func writeGzIndex(idxPath string, entries []gzIndexEntry) error {
	buf := make([]byte, len(gzIndexMagic)+len(entries)*16)
	copy(buf[:len(gzIndexMagic)], gzIndexMagic[:])
	off := len(gzIndexMagic)
	for _, e := range entries {
		binary.BigEndian.PutUint64(buf[off:off+8], uint64(e.UncompressedOffset))
		binary.BigEndian.PutUint64(buf[off+8:off+16], uint64(e.CompressedOffset))
		off += 16
	}
	tmpPath := idxPath + ".tmp"
	if err := os.WriteFile(tmpPath, buf, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, idxPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}
