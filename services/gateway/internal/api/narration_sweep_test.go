package api

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// clipsAged lays down one video's clips and a translation beside them, with
// the clip folder last used `age` before now.
func clipsAged(t *testing.T, root, videoID string, now time.Time, age time.Duration) string {
	t.Helper()
	dir := filepath.Join(root, videoID, narrationTTSDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.wav"), make([]byte, 1000), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, videoID, narrationCacheFile), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	at := now.Add(-age)
	if err := os.Chtimes(dir, at, at); err != nil {
		t.Fatal(err)
	}
	return dir
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func TestClipsUnusedForThirtyDaysAreRemovedAndTheTranslationKept(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	old := clipsAged(t, root, "old", now, 31*24*time.Hour)
	fresh := clipsAged(t, root, "fresh", now, 29*24*time.Hour)

	removed, freed, err := sweepNarrationClips(root, now, 30*24*time.Hour, func(string) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	if exists(old) {
		t.Fatal("clips unused for 31 days were kept")
	}
	if !exists(fresh) {
		t.Fatal("clips used 29 days ago were removed")
	}
	if !exists(filepath.Join(root, "old", narrationCacheFile)) {
		t.Fatal("the translation went with the clips")
	}
	if removed != 1 || freed != 1000 {
		t.Fatalf("removed %d, freed %d; want 1, 1000", removed, freed)
	}
}

func TestClipsOfAVideoBeingNarratedAreKeptHoweverOld(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	dir := clipsAged(t, root, "playing", now, 90*24*time.Hour)

	if _, _, err := sweepNarrationClips(root, now, 30*24*time.Hour, func(id string) bool { return id == "playing" }); err != nil {
		t.Fatal(err)
	}
	if !exists(dir) {
		t.Fatal("the clips of a running pass were removed")
	}
}

func TestNarratingAgainCountsAsUse(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	dir := clipsAged(t, root, "again", now, 31*24*time.Hour)

	markNarrationClipsUsed(root, "again", now)

	if _, _, err := sweepNarrationClips(root, now, 30*24*time.Hour, func(string) bool { return false }); err != nil {
		t.Fatal(err)
	}
	if !exists(dir) {
		t.Fatal("clips narrated again today were removed")
	}
}
