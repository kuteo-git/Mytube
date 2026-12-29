package usecase

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/lucnguyen/local-youtube/services/catalog/internal/domain"
)

type fakeEvictionRepo struct {
	videos  map[string]domain.CachedVideo
	evicted []string
	err     error
}

func (f *fakeEvictionRepo) CachedVideos(_ context.Context, ids []string) (map[string]domain.CachedVideo, error) {
	out := map[string]domain.CachedVideo{}
	for _, id := range ids {
		if v, ok := f.videos[id]; ok {
			out[id] = v
		}
	}
	return out, f.err
}

func (f *fakeEvictionRepo) MarkEvicted(_ context.Context, videoID string) error {
	f.evicted = append(f.evicted, videoID)
	return nil
}

// fakeClips is a clips service, its files in the cache.
type fakeClips struct {
	c     *cache
	spare []domain.SpareClip
	err   error
}

func (f *fakeClips) Spare(context.Context) ([]domain.SpareClip, error) { return f.spare, f.err }

func (f *fakeClips) Evict(_ context.Context, id string) error {
	for _, path := range []string{"short/" + id + ".mp4", "clip-" + id} {
		if err := os.RemoveAll(filepath.Join(f.c.root, path)); err != nil {
			return err
		}
	}
	return nil
}

type cache struct {
	t     *testing.T
	root  string
	repo  *fakeEvictionRepo
	clips *fakeClips
	now   time.Time
	// Of the last sweep.
	ofClips int64
}

// clip is a short video of 100 bytes, its words 100 more, that may go.
func (c *cache) clip(id string, days float64, seen bool) {
	c.file("short/"+id+".mp4", days)
	c.file("clip-"+id+"/clip.en.vtt", days)
	c.clips.spare = append(c.clips.spare, domain.SpareClip{
		ID: id, Bytes: 100, UsedAt: c.now.Add(-time.Duration(days * 24 * float64(time.Hour))), Seen: seen,
	})
}

func newCache(t *testing.T, videos ...domain.CachedVideo) *cache {
	c := &cache{t: t, root: t.TempDir(), repo: &fakeEvictionRepo{videos: map[string]domain.CachedVideo{}}, now: time.Now()}
	c.clips = &fakeClips{c: c}
	for _, v := range videos {
		c.repo.videos[v.ID] = v
	}
	return c
}

// file writes 100 bytes last used `days` ago, its folder dated the same.
func (c *cache) file(path string, days float64) {
	c.t.Helper()
	full := filepath.Join(c.root, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		c.t.Fatal(err)
	}
	if err := os.WriteFile(full, make([]byte, 100), 0o644); err != nil {
		c.t.Fatal(err)
	}
	at := c.now.Add(-time.Duration(days * 24 * float64(time.Hour)))
	for _, p := range []string{full, filepath.Dir(full)} {
		if err := os.Chtimes(p, at, at); err != nil {
			c.t.Fatal(err)
		}
	}
}

func (c *cache) sweep(budget int64) (freed, used int64) {
	c.t.Helper()
	e := NewEvictor(c.repo, c.clips, c.root, func() (int64, error) { return budget, nil }, slog.New(slog.DiscardHandler))
	freed, err := e.SweepOnce(context.Background())
	if err != nil {
		c.t.Fatal(err)
	}
	usage := e.Usage()
	c.ofClips = usage.Clips
	return freed, usage.Used
}

func (c *cache) want(present bool, paths ...string) {
	c.t.Helper()
	for _, p := range paths {
		if _, err := os.Stat(filepath.Join(c.root, p)); (err == nil) != present {
			c.t.Errorf("%s: present = %v, want %v", p, err == nil, present)
		}
	}
}

func TestEveryKindOfFileSharesOneBudgetAndTheOldestGoesFirst(t *testing.T) {
	c := newCache(t, domain.CachedVideo{ID: "aaaaaaaaaaa", MediaPath: "aaaaaaaaaaa/1080p.mp4"}, domain.CachedVideo{ID: "bbbbbbbbbbb"})
	c.file("aaaaaaaaaaa/1080p.mp4", 9)
	c.file("bbbbbbbbbbb/narration-tts/x.wav", 8)
	c.file("thumbnails/ccccccccccc.jpg", 7)
	c.file("bbbbbbbbbbb/storyboard/0.webp", 6)
	c.file("bbbbbbbbbbb/1080p.mp4.en.vtt", 5)
	c.file("channels/UCaaaaaaaaaaaaaaaaaaaaaa/avatar.jpg", 4)
	c.file("chapters/0123456789abcdef.json", 3)
	c.file("voice-samples/0123456789012345678901234567890123456789.wav", 2)

	if freed, used := c.sweep(800); freed != 0 || used != 800 {
		t.Fatalf("at its budget: freed %d, used %d", freed, used)
	}
	// 790 is past; a tenth under is 711.
	if freed, used := c.sweep(790); freed != 100 || used != 700 {
		t.Fatalf("freed %d, used %d", freed, used)
	}
	c.want(false, "aaaaaaaaaaa")
	if len(c.repo.evicted) != 1 || c.repo.evicted[0] != "aaaaaaaaaaa" {
		t.Fatalf("marked %v", c.repo.evicted)
	}
	c.sweep(400)
	c.want(false, "bbbbbbbbbbb/narration-tts", "thumbnails/ccccccccccc.jpg", "bbbbbbbbbbb/storyboard", "bbbbbbbbbbb")
	c.want(true, "channels/UCaaaaaaaaaaaaaaaaaaaaaa/avatar.jpg", "chapters/0123456789abcdef.json")
	c.sweep(1)
	c.want(false, "channels/UCaaaaaaaaaaaaaaaaaaaaaa", "chapters/0123456789abcdef.json", "voice-samples/0123456789012345678901234567890123456789.wav")
}

func TestAClipSomebodySawGoesBeforeAnythingElse(t *testing.T) {
	c := newCache(t, domain.CachedVideo{ID: "aaaaaaaaaaa", MediaPath: "aaaaaaaaaaa/1080p.mp4"})
	c.file("aaaaaaaaaaa/1080p.mp4", 90)
	c.clip("71", 0.06, true)
	c.clip("72", 2, true)
	c.clip("73", 5, false)

	if freed, used := c.sweep(700); freed != 0 || used != 700 || c.ofClips != 600 {
		t.Fatalf("at the budget: freed %d, used %d, %d of clips", freed, used, c.ofClips)
	}
	if freed, used := c.sweep(600); freed != 200 || used != 500 || c.ofClips != 400 {
		t.Fatalf("freed %d, used %d, %d of clips", freed, used, c.ofClips)
	}
	c.want(false, "short/72.mp4", "clip-72")
	c.clips.spare = []domain.SpareClip{c.clips.spare[0], c.clips.spare[2]}
	c.sweep(400)
	c.want(false, "short/71.mp4")
	c.want(true, "aaaaaaaaaaa/1080p.mp4", "short/73.mp4")
}

func TestAClipNobodySawGoesInItsTurn(t *testing.T) {
	c := newCache(t, domain.CachedVideo{ID: "aaaaaaaaaaa", MediaPath: "aaaaaaaaaaa/1080p.mp4"}, domain.CachedVideo{ID: "bbbbbbbbbbb", MediaPath: "bbbbbbbbbbb/1080p.mp4"})
	c.file("aaaaaaaaaaa/1080p.mp4", 9)
	c.clip("71", 5, false)
	c.file("bbbbbbbbbbb/1080p.mp4", 3)
	c.sweep(350)
	c.want(false, "aaaaaaaaaaa")
	c.want(true, "short/71.mp4", "bbbbbbbbbbb/1080p.mp4")
	c.sweep(200)
	c.want(false, "short/71.mp4")
	c.want(true, "bbbbbbbbbbb/1080p.mp4")
}

func TestAClipThatMayNotGoIsCountedAndStays(t *testing.T) {
	c := newCache(t)
	c.clip("71", 90, true)
	c.clips.spare = nil
	if freed, used := c.sweep(1); freed != 0 || used != 200 {
		t.Fatalf("freed %d, used %d", freed, used)
	}
}

func TestVideosAreNotRemovedForClipsNobodyCanAskAbout(t *testing.T) {
	c := newCache(t, domain.CachedVideo{ID: "aaaaaaaaaaa", MediaPath: "aaaaaaaaaaa/1080p.mp4"})
	c.file("aaaaaaaaaaa/1080p.mp4", 90)
	c.clips.err = errors.New("the clips service is down")
	e := NewEvictor(c.repo, c.clips, c.root, func() (int64, error) { return 1, nil }, slog.New(slog.DiscardHandler))

	c.clip("71", 1, true)
	if _, err := e.SweepOnce(context.Background()); err == nil {
		t.Error("swept without asking about the clips")
	}
	c.want(true, "aaaaaaaaaaa/1080p.mp4")

	// A server with no clips has nobody to ask.
	if err := errors.Join(os.RemoveAll(filepath.Join(c.root, "short")), os.RemoveAll(filepath.Join(c.root, "clip-71"))); err != nil {
		t.Fatal(err)
	}
	if _, err := e.SweepOnce(context.Background()); err != nil {
		t.Error(err)
	}
	c.want(false, "aaaaaaaaaaa")
}

func TestWatchingKeepsAVideosOldFiles(t *testing.T) {
	c := newCache(t, domain.CachedVideo{ID: "aaaaaaaaaaa", LastAccessed: time.Now().Add(-24 * time.Hour)})
	c.file("aaaaaaaaaaa/narration-tts/x.wav", 90)
	c.file("aaaaaaaaaaa/1080p.mp4.en.vtt", 90)
	c.file("thumbnails/ccccccccccc.jpg", 30)
	c.sweep(250)
	c.want(true, "aaaaaaaaaaa/narration-tts/x.wav", "aaaaaaaaaaa/1080p.mp4.en.vtt")
	c.want(false, "thumbnails/ccccccccccc.jpg")
}

func TestWhatWasUsedInTheLastHoursIsNeverRemoved(t *testing.T) {
	c := newCache(t, domain.CachedVideo{ID: "aaaaaaaaaaa", MediaPath: "aaaaaaaaaaa/1080p.mp4", LastAccessed: time.Now()})
	c.file("aaaaaaaaaaa/1080p.mp4", 90)
	c.file("thumbnails/ccccccccccc.jpg", 0.05)
	if freed, _ := c.sweep(1); freed != 0 {
		t.Fatalf("freed %d of what is in use", freed)
	}
}

func TestASavedVideosFileStaysAndIsCounted(t *testing.T) {
	c := newCache(t, domain.CachedVideo{ID: "aaaaaaaaaaa", MediaPath: "aaaaaaaaaaa/1080p.mp4", Pinned: true})
	c.file("aaaaaaaaaaa/1080p.mp4", 90)
	c.file("aaaaaaaaaaa/narration-tts/x.wav", 80)
	if _, used := c.sweep(1); used != 100 {
		t.Fatalf("used %d", used)
	}
	c.want(true, "aaaaaaaaaaa/1080p.mp4")
	c.want(false, "aaaaaaaaaaa/narration-tts")
}

func TestAFilmLosesItsClipsAndKeepsWhatPlexGave(t *testing.T) {
	c := newCache(t, domain.CachedVideo{ID: "plex-1035", Film: true})
	for _, name := range []string{"film.en.vtt", "film.json", "still.jpg", "narration-tts/x.wav"} {
		c.file("plex-1035/"+name, 90)
	}
	c.sweep(1)
	c.want(true, "plex-1035/film.en.vtt", "plex-1035/film.json", "plex-1035/still.jpg")
	c.want(false, "plex-1035/narration-tts")
}

func TestWhatIsNotTheCachesIsCountedAndLeftAlone(t *testing.T) {
	c := newCache(t, domain.CachedVideo{ID: "aaaaaaaaaaa"})
	own := []string{"Screenshots/1080p.mp4", "taxes.pdf", "thumbnails/notes.txt", "channels/mine/avatar.jpg", "aaaaaaaaaaa/notes.txt"}
	for _, path := range own {
		c.file(path, 900)
	}
	if freed, used := c.sweep(1); freed != 0 || used != 500 {
		t.Fatalf("freed %d, used %d", freed, used)
	}
	c.want(true, own...)
}

func TestNothingIsRemovedWhenWhatIsKnownCannotBeTrusted(t *testing.T) {
	c := newCache(t)
	c.file("thumbnails/ccccccccccc.jpg", 900)
	budget := func(n int64, err error) func() (int64, error) { return func() (int64, error) { return n, err } }
	quiet := slog.New(slog.DiscardHandler)

	if _, err := NewEvictor(c.repo, c.clips, c.root, budget(1, errors.New("bad file")), quiet).SweepOnce(context.Background()); err == nil {
		t.Error("swept to a budget it could not read")
	}
	if _, err := NewEvictor(c.repo, c.clips, filepath.Join(c.root, "unplugged"), budget(1, nil), quiet).SweepOnce(context.Background()); err == nil {
		t.Error("an unplugged drive read as an empty cache")
	}
	c.repo.err = errors.New("database down")
	if _, err := NewEvictor(c.repo, c.clips, c.root, budget(1, nil), quiet).SweepOnce(context.Background()); err == nil {
		t.Error("swept without the catalog")
	}
	c.want(true, "thumbnails/ccccccccccc.jpg")
}
