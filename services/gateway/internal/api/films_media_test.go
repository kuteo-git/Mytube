package api

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
	"github.com/lucnguyen/local-youtube/services/gateway/internal/plex"
)

type extractCall struct {
	src  string
	outs []subtitleOut
}

// newFilmGateway is a gateway with a film library and a media root of its own,
// whose ffmpeg writes one cue naming the track it was asked for.
func newFilmGateway(t *testing.T) (*Gateway, *fakeLibrary, *filmCatalog, *[]extractCall) {
	t.Helper()
	root := t.TempDir()
	lib := newFakeLibrary("/Volumes/Data/Plex")
	cat := newFilmCatalog()
	var mu sync.Mutex
	var calls []extractCall
	g := &Gateway{
		catalog:   cat,
		logger:    discardLogger(),
		mediaRoot: root,
		devUserID: "u_test",
		extractSubtitles: func(_ context.Context, src string, outs []subtitleOut) error {
			mu.Lock()
			calls = append(calls, extractCall{src: src, outs: outs})
			mu.Unlock()
			for _, o := range outs {
				cue := "WEBVTT\n\n00:00:00.007 --> 00:00:00.007\nheader\n\n00:00:05.000 --> 00:00:08.000\n" + filepath.Base(o.Path) + "\n"
				if err := os.WriteFile(o.Path, []byte(cue), 0o644); err != nil {
					return err
				}
			}
			return nil
		},
	}
	g.useFilms(lib)
	t.Cleanup(g.films().sweeps.Wait)
	return g, lib, cat, &calls
}

func sub(id int, lang string, opts ...func(*plex.Stream)) plex.Stream {
	s := plex.Stream{ID: id, Type: plex.StreamSubtitle, Codec: "srt", Language: lang, Index: id, Display: lang + " (SRT)"}
	for _, o := range opts {
		o(&s)
	}
	return s
}

func forced(s *plex.Stream)    { s.Forced = true }
func byDefault(s *plex.Stream) { s.Default = true }
func picture(s *plex.Stream)   { s.Codec = "pgs" }
func beside(file string) func(*plex.Stream) {
	return func(s *plex.Stream) { s.External, s.File, s.Index = true, file, -1 }
}

func streamIDs(streams []plex.Stream) []int {
	var out []int
	for _, s := range streams {
		out = append(out, s.ID)
	}
	return out
}

func TestOnlyVietnameseAndEnglishAreReadOutOfAFile(t *testing.T) {
	got := streamIDs(filmSubtitleTracks([]plex.Stream{sub(3, "en"), sub(4, "ar"), sub(5, "zh"), sub(6, "vi"), sub(7, "fr")}))
	if len(got) != 2 || got[0] != 6 || got[1] != 3 {
		t.Fatalf("tracks = %v, want Vietnamese then English", got)
	}
}

func TestAFileWithNeitherLanguageStillGivesNarrationSomethingToTranslate(t *testing.T) {
	got := streamIDs(filmSubtitleTracks([]plex.Stream{sub(4, "zh", picture), sub(5, "ko"), sub(6, "ja")}))
	if len(got) != 1 || got[0] != 5 {
		t.Fatalf("tracks = %v, want the first text track", got)
	}
}

func TestPictureSubtitlesCannotBecomeText(t *testing.T) {
	if got := filmSubtitleTracks([]plex.Stream{sub(4, "vi", picture)}); len(got) != 0 {
		t.Fatalf("a PGS track was chosen: %v", streamIDs(got))
	}
}

func TestWithinALanguage(t *testing.T) {
	cases := []struct {
		name    string
		streams []plex.Stream
		want    int
	}{
		{"a full track beats a forced one", []plex.Stream{sub(3, "vi", forced), sub(4, "vi")}, 4},
		{"the default beats the first", []plex.Stream{sub(3, "vi"), sub(4, "vi", byDefault)}, 4},
		{"the first when nothing else decides", []plex.Stream{sub(3, "vi"), sub(4, "vi")}, 3},
		{"a file beside the video beats one inside it", []plex.Stream{sub(3, "vi", byDefault), sub(9, "vi", beside("/Volumes/Data/Plex/movie/a.vi.srt"))}, 9},
	}
	for _, c := range cases {
		got := streamIDs(filmSubtitleTracks(c.streams))
		if len(got) != 1 || got[0] != c.want {
			t.Errorf("%s: got %v, want %d", c.name, got, c.want)
		}
	}
}

func TestInstantCuesAreDropped(t *testing.T) {
	in := "WEBVTT\n\n00:00.007 --> 00:00.007\nheader one\n\n00:00.007 --> 00:00.007\n<b>header two</b>\n\n04:15.017 --> 04:17.057\nI lost this dagger.\n"
	got := string(dropInstantCues([]byte(in)))
	if strings.Contains(got, "header") || !strings.Contains(got, "I lost this dagger.") || !strings.HasPrefix(got, "WEBVTT") {
		t.Fatalf("got %q", got)
	}
}

func TestOnlyFilesInsideTheLibraryAreRead(t *testing.T) {
	roots := []string{"/Volumes/Data/Plex/movie"}
	for path, want := range map[string]bool{
		"/Volumes/Data/Plex/movie/a.mkv":          true,
		"/Volumes/Data/Plex/movie/../../../etc/x": false,
		"/Volumes/Data/Plex/movies-other/a.mkv":   false,
		"/Volumes/Data/Plex/movie":                false,
	} {
		if insideRoots(path, roots) != want {
			t.Errorf("insideRoots(%q) = %v", path, !want)
		}
	}
}

func TestASyncWritesEveryMovieAndEpisodeIntoTheCatalog(t *testing.T) {
	g, _, cat, _ := newFilmGateway(t)
	if _, err := g.syncFilms(context.Background()); err != nil {
		t.Fatal(err)
	}
	g.films().sweeps.Wait()
	if len(cat.videos) != 5 {
		t.Fatalf("rows = %d, want 2 movies and 3 episodes", len(cat.videos))
	}
	movie, ep := cat.videos["plex-868"], cat.videos["plex-294"]
	if movie.GetKind() != catalogv1.VideoKind_VIDEO_KIND_MOVIE || movie.GetThumbnailPath() != "plex-868/backdrop.jpg" || movie.GetDurationSeconds() != 7200 {
		t.Fatalf("movie row = %+v", movie)
	}
	if ep.GetKind() != catalogv1.VideoKind_VIDEO_KIND_EPISODE || ep.GetChannel().GetId() != "plex-284" || ep.GetThumbnailPath() != "plex-294/still.jpg" {
		t.Fatalf("episode row = %+v", ep)
	}
	if ep.GetMediaState() != catalogv1.MediaState_MEDIA_STATE_READY {
		t.Fatalf("an episode is not playable: %v", ep.GetMediaState())
	}
	if show := cat.channels["plex-284"]; show.GetName() != "Trò Chơi Vương Quyền" || show.GetAvatarPath() != "plex-284/poster.jpg" {
		t.Fatalf("show channel = %+v", show)
	}
	if lib := cat.channels["plex-library-1"]; lib.GetName() != "Phim ảnh" {
		t.Fatalf("library channel = %+v", lib)
	}
}

func TestSubtitlesAreReadOnceAndRecorded(t *testing.T) {
	g, lib, cat, calls := newFilmGateway(t)
	lib.withStreams("868", sub(3, "en"), sub(5, "vi"), sub(4, "zh"))
	ctx := context.Background()
	if _, err := g.syncFilms(ctx); err != nil {
		t.Fatal(err)
	}
	g.films().sweeps.Wait()
	got, err := g.ensureFilmSubtitles(ctx, "868")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Language != "vi" || got[1].Language != "en" {
		t.Fatalf("subtitles = %+v", got)
	}
	vi, err := os.ReadFile(filepath.Join(g.mediaRoot, "plex-868", "film.vi.vtt"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(vi), "header") {
		t.Fatalf("the instant cue was kept: %q", vi)
	}
	if rows := cat.subtitles["plex-868"]; len(rows) != 2 || rows[0].GetPath() != "plex-868/film.vi.vtt" {
		t.Fatalf("catalog subtitles = %+v", rows)
	}
	if _, err := os.Stat(filepath.Join(g.mediaRoot, "plex-868", "film.vi.vtt.part")); err == nil {
		t.Fatal("a .part file was left behind")
	}

	before := len(*calls)
	if _, err := g.ensureFilmSubtitles(ctx, "868"); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != before {
		t.Fatal("the same file was read twice")
	}
}

func TestASubtitleGoneFromTheDiskIsReadAgain(t *testing.T) {
	g, lib, _, _ := newFilmGateway(t)
	lib.withStreams("868", sub(3, "en"))
	ctx := context.Background()
	if _, err := g.syncFilms(ctx); err != nil {
		t.Fatal(err)
	}
	g.films().sweeps.Wait()
	if _, err := g.ensureFilmSubtitles(ctx, "868"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(g.mediaRoot, "plex-868", "film.en.vtt")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := g.ensureFilmSubtitles(ctx, "868"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("the marker's word was taken for a file that is gone:", err)
	}
}

func TestASubtitleAddedBesideAFilmIsReadOnTheNextPass(t *testing.T) {
	g, lib, cat, calls := newFilmGateway(t)
	lib.withStreams("868", sub(3, "en"))
	ctx := context.Background()
	if _, err := g.syncFilms(ctx); err != nil {
		t.Fatal(err)
	}
	g.films().sweeps.Wait()
	if _, err := g.ensureFilmSubtitles(ctx, "868"); err != nil {
		t.Fatal(err)
	}

	sidecar := "/Volumes/Data/Plex/movie/13 Giờ.vi.srt"
	lib.withStreams("868", sub(3, "en"), sub(11253, "vi", beside(sidecar)))
	got, err := g.ensureFilmSubtitles(ctx, "868")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Language != "vi" {
		t.Fatalf("subtitles = %+v", got)
	}
	last := (*calls)[len(*calls)-1]
	var fromSidecar bool
	for _, o := range last.outs {
		fromSidecar = fromSidecar || o.Source == sidecar
	}
	if !fromSidecar {
		t.Fatalf("the sidecar was not read: %+v", last.outs)
	}
	if len(cat.subtitles["plex-868"]) != 2 {
		t.Fatalf("catalog subtitles = %+v", cat.subtitles["plex-868"])
	}
}

func TestASidecarOutsideTheLibraryIsNotRead(t *testing.T) {
	g, lib, _, calls := newFilmGateway(t)
	lib.withStreams("868", sub(11253, "vi", beside("/etc/passwd")))
	ctx := context.Background()
	if _, err := g.syncFilms(ctx); err != nil {
		t.Fatal(err)
	}
	g.films().sweeps.Wait()
	if _, err := g.ensureFilmSubtitles(ctx, "868"); err != nil {
		t.Fatal(err)
	}
	for _, c := range *calls {
		for _, o := range c.outs {
			if o.Source == "/etc/passwd" {
				t.Fatal("a file outside the library was read")
			}
		}
	}
}

func TestArtworkIsFetchedOncePerPicture(t *testing.T) {
	g, lib, _, _ := newFilmGateway(t)
	ctx := context.Background()
	ix, err := g.syncFilms(ctx)
	if err != nil {
		t.Fatal(err)
	}
	g.films().sweeps.Wait()
	for _, it := range ix.artworkItems() {
		if err := g.ensureFilmArt(ctx, it); err != nil {
			t.Fatal(err)
		}
	}
	first := len(lib.images)
	for _, want := range []string{"plex-868/poster.jpg", "plex-868/backdrop.jpg", "plex-284/poster.jpg", "plex-293/poster.jpg", "plex-294/still.jpg"} {
		if _, err := os.Stat(filepath.Join(g.mediaRoot, want)); err != nil {
			t.Errorf("%s missing", want)
		}
	}
	for _, it := range ix.artworkItems() {
		if err := g.ensureFilmArt(ctx, it); err != nil {
			t.Fatal(err)
		}
	}
	if len(lib.images) != first {
		t.Fatalf("fetched %d pictures again", len(lib.images)-first)
	}
}

func TestAPicturePlexCannotServeFallsBackAndIsNotAskedForAgain(t *testing.T) {
	g, lib, _, _ := newFilmGateway(t)
	lib.missing = map[string]bool{"/library/metadata/868/art/1": true, "/library/metadata/294/thumb/1": true}
	ctx := context.Background()
	ix, err := g.syncFilms(ctx)
	if err != nil {
		t.Fatal(err)
	}
	g.films().sweeps.Wait()
	lib.images = nil
	movie, _ := ix.item("868")
	ep, _ := ix.item("294")
	ep.ShowArt = "/library/metadata/284/art/1"
	for _, it := range []plex.Item{movie, ep} {
		if err := g.ensureFilmArt(ctx, it); err != nil {
			t.Fatal(err)
		}
	}
	backdrop, _ := os.ReadFile(filepath.Join(g.mediaRoot, "plex-868", "backdrop.jpg"))
	still, _ := os.ReadFile(filepath.Join(g.mediaRoot, "plex-294", "still.jpg"))
	if string(backdrop) != "jpeg:/library/metadata/868/thumb/1" || string(still) != "jpeg:/library/metadata/284/art/1" {
		t.Fatalf("backdrop %q, still %q", backdrop, still)
	}
	asked := len(lib.images)
	for _, it := range []plex.Item{movie, ep} {
		if err := g.ensureFilmArt(ctx, it); err != nil {
			t.Fatal(err)
		}
	}
	if len(lib.images) != asked {
		t.Fatalf("asked again: %v", lib.images[asked:])
	}
}
