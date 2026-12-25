package api

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestNarratingAgainCountsAsUse(t *testing.T) {
	root, now := t.TempDir(), time.Now().Truncate(time.Second)
	dir := filepath.Join(root, "again", narrationTTSDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	old := now.Add(-90 * 24 * time.Hour)
	if err := os.Chtimes(dir, old, old); err != nil {
		t.Fatal(err)
	}
	markNarrationClipsUsed(root, "again", now)
	info, err := os.Stat(dir)
	if err != nil || !info.ModTime().Equal(now) {
		t.Fatalf("dated %v, %v; want %v", info.ModTime(), err, now)
	}
}
