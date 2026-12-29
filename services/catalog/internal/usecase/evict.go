package usecase

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync/atomic"
	"time"

	"github.com/lucnguyen/local-youtube/internal/mediaroot"
	"github.com/lucnguyen/local-youtube/services/catalog/internal/domain"
)

const (
	// A budget lowered in Settings is acted on within a minute; otherwise the
	// folder is walked every quarter of an hour.
	budgetCheckEvery = time.Minute
	sweepEvery       = 15 * time.Minute
	// What was written or watched this recently may be in use.
	inUseFor = 3 * time.Hour
)

// Evictor keeps everything under MEDIA_ROOT within one budget, removing what
// was used longest ago first. All of it can be had again: videos, pictures,
// captions and storyboards from YouTube, translations and speech by making
// them anew.
//
// Only what is recognised is ever removed. MEDIA_ROOT is a path typed by hand
// and may hold somebody's own files, so the rest is counted and left alone.
type Evictor struct {
	repo   domain.EvictionRepository
	clips  domain.Clips
	root   string
	budget func() (int64, error)
	logger *slog.Logger
	now    func() time.Time
	// Of the last sweep.
	used, ofClips atomic.Int64
}

func NewEvictor(repo domain.EvictionRepository, clips domain.Clips, mediaRoot string, budget func() (int64, error), logger *slog.Logger) *Evictor {
	return &Evictor{repo: repo, clips: clips, root: mediaRoot, budget: budget, logger: logger, now: time.Now}
}

// Usage is what the last sweep left on the disk, and the budget now.
func (e *Evictor) Usage() domain.CacheUsage {
	budget, _ := e.budget()
	return domain.CacheUsage{Used: e.used.Load(), Clips: e.ofClips.Load(), Budget: budget}
}

func (e *Evictor) Run(ctx context.Context) {
	ticker := time.NewTicker(budgetCheckEvery)
	defer ticker.Stop()

	var sweptAt time.Time
	var sweptTo int64
	for {
		budget, err := e.budget()
		switch {
		case err != nil:
			e.logger.Error("cache budget unreadable, nothing swept", "error", err)
		case budget != sweptTo || e.now().Sub(sweptAt) >= sweepEvery:
			sweptAt, sweptTo = e.now(), budget
			if freed, err := e.SweepOnce(ctx); err != nil {
				e.logger.Error("cache sweep", "error", err)
			} else if freed > 0 {
				e.logger.Info("cache sweep freed space", "bytes", freed, "used", e.used.Load(), "budget", budget)
			}
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// SweepOnce brings the cache back under its budget, and a tenth below it, so
// the next file written does not start another sweep.
func (e *Evictor) SweepOnce(ctx context.Context) (int64, error) {
	budget, err := e.budget()
	if err != nil {
		return 0, err
	}
	items, used, ofClips, err := e.scan(ctx)
	if err != nil {
		return 0, err
	}
	e.used.Store(used)
	e.ofClips.Store(ofClips)
	if used <= budget {
		return 0, nil
	}
	if ofClips > 0 {
		clips, err := e.spareClips(ctx)
		if err != nil {
			return 0, err
		}
		items = append(items, clips...)
	}

	slices.SortFunc(items, func(a, b cacheItem) int {
		if a.spent != b.spent {
			if a.spent {
				return -1
			}
			return 1
		}
		return a.usedAt.Compare(b.usedAt)
	})
	target := budget / 10 * 9
	var freed, freedClips int64
	for _, item := range items {
		if used-freed <= target || ctx.Err() != nil {
			break
		}
		if !item.spent && e.now().Sub(item.usedAt) < inUseFor {
			break
		}
		if err := e.remove(ctx, item); err != nil {
			// One bad path must not stop the sweep, or it would let the disk
			// fill anyway.
			e.logger.Warn("remove from cache", "path", item.name(), "error", err)
			continue
		}
		freed += item.bytes
		if item.clip != "" {
			freedClips += item.bytes
		}
	}
	e.used.Store(used - freed)
	e.ofClips.Store(ofClips - freedClips)
	if used-freed > budget {
		e.logger.Warn("cache still over budget: the rest is in use, saved, or not the cache's",
			"used", used-freed, "budget", budget)
	}
	return freed, nil
}

// spareClips is the short videos that may go, each with its words.
func (e *Evictor) spareClips(ctx context.Context) ([]cacheItem, error) {
	spare, err := e.clips.Spare(ctx)
	if err != nil {
		return nil, fmt.Errorf("ask which clips may go: %w", err)
	}
	items := make([]cacheItem, len(spare))
	for i, c := range spare {
		words := treeBytes(filepath.Join(e.root, mediaroot.ClipFolder(c.ID)))
		items[i] = cacheItem{clip: c.ID, bytes: c.Bytes + words, usedAt: c.UsedAt, spent: c.Seen}
	}
	return items, nil
}

func (e *Evictor) remove(ctx context.Context, item cacheItem) error {
	if item.clip != "" {
		return e.clips.Evict(ctx, item.clip)
	}
	for _, path := range item.paths {
		if err := os.RemoveAll(path); err != nil {
			return err
		}
	}
	if item.mediaOf != "" {
		if err := e.repo.MarkEvicted(ctx, item.mediaOf); err != nil {
			// The bytes are gone either way, and playing the video corrects
			// its row (the gateway's checkMedia).
			e.logger.Warn("mark evicted", "video", item.mediaOf, "error", err)
		}
	}
	// Refused unless empty. An empty folder left behind reads as a video whose
	// captions were already fetched.
	_ = os.Remove(filepath.Dir(item.paths[0]))
	return nil
}

// cacheItem is what is removed together, because part of it is no use without
// the rest: a storyboard's sheets, a video's clips.
type cacheItem struct {
	paths  []string
	bytes  int64
	usedAt time.Time
	// mediaOf is the video whose downloaded file this is.
	mediaOf string
	// clip is the short video this is, for the clips service to remove.
	clip string
	// spent is of no more use to anybody, and goes before what is.
	spent bool
}

func (i cacheItem) name() string {
	if i.clip != "" {
		return mediaroot.ClipFolder(i.clip)
	}
	return i.paths[0]
}

func (i *cacheItem) add(path string, bytes int64, at time.Time) {
	i.paths = append(i.paths, path)
	i.bytes += bytes
	if at.After(i.usedAt) {
		i.usedAt = at
	}
}

var (
	thumbnailName = regexp.MustCompile(`^[A-Za-z0-9_-]{11}\.jpg$`)
	sampleName    = regexp.MustCompile(`^[0-9a-f]{40}\.wav$`)
	chaptersName  = regexp.MustCompile(`^[0-9a-f]{16}\.json$`)
	channelName   = regexp.MustCompile(`^UC[A-Za-z0-9_-]{22}$`)
	artworkName   = regexp.MustCompile(`^(avatar|banner)\.jpg$`)
	// The file itself, and what an abandoned download leaves beside it.
	mediaName = regexp.MustCompile(`^(\d+p\.(mp4|f\d+\.\w+|temp\.mp4)(\.part|\.ytdl)?|audio\.m4a)$`)
	textName  = regexp.MustCompile(`^(.+\.vtt|narration\.vi\.json|narration-cues\.json|\.cold-translated)$`)
)

// scan reads the whole folder: what may be removed but for the short videos,
// how much there is of everything, and how much of that is theirs.
func (e *Evictor) scan(ctx context.Context) (items []cacheItem, used, ofClips int64, err error) {
	entries, err := os.ReadDir(e.root)
	if err != nil {
		return nil, 0, 0, err
	}
	var folders []string
	for _, entry := range entries {
		path := filepath.Join(e.root, entry.Name())
		if _, words := mediaroot.ClipID(entry.Name()); words || entry.Name() == mediaroot.ClipsFolder {
			ofClips += treeBytes(path)
			continue
		}
		switch {
		case !entry.IsDir():
			used += treeBytes(path)
		case entry.Name() == "thumbnails":
			used += e.files(path, thumbnailName, &items)
		case entry.Name() == "voice-samples":
			used += e.files(path, sampleName, &items)
		case entry.Name() == "chapters":
			used += e.files(path, chaptersName, &items)
		case entry.Name() == "channels":
			channels, err := os.ReadDir(path)
			if err != nil {
				return nil, 0, 0, err
			}
			for _, channel := range channels {
				dir := filepath.Join(path, channel.Name())
				if channel.IsDir() && channelName.MatchString(channel.Name()) {
					used += e.files(dir, artworkName, &items)
				} else {
					used += treeBytes(dir)
				}
			}
		default:
			folders = append(folders, entry.Name())
		}
	}

	// A folder is a video's only when the catalog has that video: "Screenshots"
	// is eleven characters too.
	videos, err := e.repo.CachedVideos(ctx, folders)
	if err != nil {
		return nil, 0, 0, err
	}
	for _, name := range folders {
		if ctx.Err() != nil {
			return nil, 0, 0, ctx.Err()
		}
		dir := filepath.Join(e.root, name)
		video, known := videos[name]
		if !known {
			used += treeBytes(dir)
			continue
		}
		used += e.videoFolder(dir, video, &items)
	}
	return items, used + ofClips, ofClips, nil
}

// files adds each file of dir whose name is known as an item of its own.
func (e *Evictor) files(dir string, known *regexp.Regexp, items *[]cacheItem) int64 {
	var used int64
	entries, _ := os.ReadDir(dir)
	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if !info.Mode().IsRegular() || !known.MatchString(entry.Name()) {
			used += treeBytes(path)
			continue
		}
		var item cacheItem
		item.add(path, info.Size(), info.ModTime())
		*items = append(*items, item)
		used += info.Size()
	}
	return used
}

func (e *Evictor) videoFolder(dir string, video domain.CachedVideo, items *[]cacheItem) int64 {
	var used int64
	var media, text cacheItem
	first := len(*items)
	entries, _ := os.ReadDir(dir)
	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		info, err := entry.Info()
		if err != nil {
			continue
		}
		size := treeBytes(path)
		used += size
		switch name := entry.Name(); {
		case entry.IsDir() && (name == "narration-tts" || name == "storyboard"):
			// The folder's own date: starting a narration moves it, and its
			// clips keep theirs.
			var item cacheItem
			item.add(path, size, info.ModTime())
			*items = append(*items, item)
		case !info.Mode().IsRegular() || video.Film:
			// A film's pictures and subtitles are copied out of Plex for the
			// whole library at every sync, so removing them only has them made
			// again a quarter of an hour later.
		case mediaName.MatchString(name):
			media.add(path, size, info.ModTime())
		case textName.MatchString(name):
			text.add(path, size, info.ModTime())
		}
	}

	if len(media.paths) > 0 && !video.Pinned {
		if video.MediaPath != "" {
			media.mediaOf = video.ID
		}
		*items = append(*items, media)
	}
	if len(text.paths) > 0 {
		*items = append(*items, text)
	}
	// Watched is used, whatever the files' dates say.
	for i := first; i < len(*items); i++ {
		if item := &(*items)[i]; video.LastAccessed.After(item.usedAt) {
			item.usedAt = video.LastAccessed
		}
	}
	return used
}

func treeBytes(path string) int64 {
	var total int64
	_ = filepath.WalkDir(path, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrPermission) && d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !d.IsDir() {
			if info, err := d.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}
