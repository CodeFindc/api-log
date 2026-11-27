package storage

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestDeleteIfIdleRemovesGzIndexSidecar(t *testing.T) {
	dir := t.TempDir()
	dateDir := filepath.Join(dir, "2026-06-01")
	if err := os.MkdirAll(dateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	fid := FileID{DataDir: dir, Date: "2026-06-01", KeyHash8: "a1b2c3d4"}
	gzPath := fid.CanonicalPath() + ".gz"
	idxPath := gzPath + ".idx"

	if err := os.WriteFile(gzPath, []byte("fake-gz"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(idxPath, []byte("fake-idx"), 0o600); err != nil {
		t.Fatal(err)
	}

	coord, err := New(Config{DataDir: dir}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	ok, err := coord.deleteIfIdle(context.Background(), fid)
	if err != nil || !ok {
		t.Fatalf("deleteIfIdle = (%v, %v), want (true, nil)", ok, err)
	}
	if _, err := os.Stat(gzPath); !os.IsNotExist(err) {
		t.Errorf("expected %s deleted, stat err=%v", gzPath, err)
	}
	if _, err := os.Stat(idxPath); !os.IsNotExist(err) {
		t.Errorf("expected %s deleted, stat err=%v", idxPath, err)
	}
}
