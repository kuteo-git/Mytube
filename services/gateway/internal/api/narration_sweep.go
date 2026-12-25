package api

import (
	"os"
	"path/filepath"
	"time"
)

// markNarrationClipsUsed dates a video's clip folder to now. A folder's own
// time moves only when a clip is added, so a video read again entirely from
// clips already made would otherwise look unused to the catalog's cache sweep.
func markNarrationClipsUsed(root, videoID string, now time.Time) {
	dir, err := safeVideoDir(root, videoID)
	if err != nil {
		return
	}
	_ = os.Chtimes(filepath.Join(dir, narrationTTSDir), now, now)
}
