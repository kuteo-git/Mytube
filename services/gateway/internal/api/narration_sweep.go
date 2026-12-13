package api

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// narrationClipMaxAge is how long a video's spoken clips are kept after it
// was last narrated. The clips are uncompressed WAV and were 211 GB of the
// media disk when it filled (2026-12-13); the catalog's eviction never saw
// them, because it counts only the files the catalogue records. The
// translations beside them are kept: they are text, and the expensive part.
// A video narrated again after this re-synthesises its lines.
const narrationClipMaxAge = 30 * 24 * time.Hour

// narrationSweepEvery is how often the clips are looked over.
const narrationSweepEvery = 24 * time.Hour

// markNarrationClipsUsed dates a video's clip folder to now. A folder's own
// time moves only when a clip is added, so a video read again entirely from
// clips already made would otherwise look unused and be swept mid-viewing.
func markNarrationClipsUsed(root, videoID string, now time.Time) {
	dir, err := safeVideoDir(root, videoID)
	if err != nil {
		return
	}
	_ = os.Chtimes(filepath.Join(dir, narrationTTSDir), now, now)
}

// sweepNarrationClips removes every video's clip folder last used more than
// maxAge before now, except those a pass is narrating (active).
func sweepNarrationClips(root string, now time.Time, maxAge time.Duration, active func(videoID string) bool) (removed int, freed int64, err error) {
	videos, err := os.ReadDir(root)
	if err != nil {
		return 0, 0, err
	}
	for _, v := range videos {
		if !v.IsDir() || active(v.Name()) {
			continue
		}
		dir := filepath.Join(root, v.Name(), narrationTTSDir)
		info, err := os.Stat(dir)
		if err != nil || now.Sub(info.ModTime()) <= maxAge {
			continue
		}
		size := folderBytes(dir)
		if err := os.RemoveAll(dir); err != nil {
			continue
		}
		removed++
		freed += size
	}
	return removed, freed, nil
}

func folderBytes(dir string) int64 {
	var total int64
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, err := d.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}

// RunNarrationClipSweep removes clips unused for narrationClipMaxAge, once a
// day, until ctx ends.
func (g *Gateway) RunNarrationClipSweep(ctx context.Context) {
	for {
		removed, freed, err := sweepNarrationClips(g.mediaRoot, time.Now(), narrationClipMaxAge, g.narration.active)
		if err != nil {
			g.logger.Warn("narration clip sweep", "error", err)
		} else if removed > 0 {
			g.logger.Info("narration clips swept", "videos", removed, "freedBytes", freed)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(narrationSweepEvery):
		}
	}
}
