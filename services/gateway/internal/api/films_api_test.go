package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lucnguyen/local-youtube/services/gateway/internal/plex"
)

func filmRequest(t *testing.T, g *Gateway, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("X-User-Id", "u_test")
	rec := httptest.NewRecorder()
	g.Routes().ServeHTTP(rec, req)
	return rec
}

func decodeFilm[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%v: %s", err, rec.Body.String())
	}
	return out
}

func shelfKeys(home filmHomeDTO) []string {
	var keys []string
	for _, s := range home.Shelves {
		keys = append(keys, s.Key)
	}
	return keys
}

func cardIDs(cards []filmCardDTO) string {
	var ids []string
	for _, c := range cards {
		ids = append(ids, c.ID)
	}
	return strings.Join(ids, ",")
}

func TestAHouseholdWithoutPlexHasNoFilmLibrary(t *testing.T) {
	g := &Gateway{logger: discardLogger()}
	if rec := filmRequest(t, g, "GET", "/api/films", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("status %d", rec.Code)
	}
}

func TestTheTabIsALibraryShelfPerPlexLibrary(t *testing.T) {
	g, _, _, _ := newFilmGateway(t)
	home := decodeFilm[filmHomeDTO](t, filmRequest(t, g, "GET", "/api/films", ""))
	if got := strings.Join(shelfKeys(home), ","); got != "section-1,section-2" {
		t.Fatalf("shelves = %s: nothing watched yet, so no Continue watching", got)
	}
	movies := home.Shelves[0]
	if movies.Kind != "movies" || cardIDs(movies.Items) != "plex-923,plex-868" {
		t.Fatalf("movies shelf = %+v, want newest added first", movies)
	}
	if got := strings.Join(movies.Items[1].Genres, ","); got != "Phim Hành Động,Phim Chiến Tranh" {
		t.Fatalf("movie genres = %q: a library's page groups its rows by them", got)
	}
	show := home.Shelves[1].Items[0]
	if show.Genres == nil {
		t.Fatalf("show genres are null, want a list")
	}
	if show.Kind != "show" || show.SeasonCount != 2 || show.EpisodeCount != 3 || show.UnwatchedCount != 3 || show.PosterPath != "plex-284/poster.jpg" {
		t.Fatalf("show card = %+v", show)
	}
}

func TestContinueWatchingHoldsWhatIsHalfWatchedAndTheNextEpisode(t *testing.T) {
	g, _, cat, _ := newFilmGateway(t)
	now := time.Date(2026, 12, 12, 20, 0, 0, 0, time.UTC)
	cat.watch("plex-868", 0.5, 3600, now.Add(-time.Hour))
	cat.watch("plex-294", 0.99, 3500, now)
	home := decodeFilm[filmHomeDTO](t, filmRequest(t, g, "GET", "/api/films", ""))
	cont := home.Shelves[0]
	if cont.Kind != "continue" || cardIDs(cont.Items) != "plex-295,plex-868" {
		t.Fatalf("continue = %s, want the episode after the finished one, then the movie watched before it", cardIDs(cont.Items))
	}
	ep := cont.Items[0]
	if ep.Kind != "episode" || ep.ShowID != "plex-284" || ep.Season != 2 || ep.Episode != 2 || ep.Progress != 0 {
		t.Fatalf("episode card = %+v", ep)
	}
	if ep.ThumbnailPath != "plex-295/still.jpg" || cont.Items[1].ThumbnailPath != "plex-868/backdrop.jpg" || cont.Items[1].DurationSeconds != 7200 {
		t.Fatalf("cards carry no row to queue: %+v", cont.Items)
	}
	if cont.Items[1].Progress != 0.5 {
		t.Fatalf("movie progress = %v", cont.Items[1].Progress)
	}
}

func TestAFinishedShowAndAFinishedMovieLeaveContinueWatching(t *testing.T) {
	g, _, cat, _ := newFilmGateway(t)
	now := time.Now()
	cat.watch("plex-868", 0.97, 7000, now)
	cat.watch("plex-304", 0.99, 3500, now)
	home := decodeFilm[filmHomeDTO](t, filmRequest(t, g, "GET", "/api/films", ""))
	if home.Shelves[0].Kind == "continue" {
		t.Fatalf("continue = %s", cardIDs(home.Shelves[0].Items))
	}
}

func TestNextUpFollowsTheLastEpisodeWatchedNotTheFurthest(t *testing.T) {
	eps := []plex.Item{{Key: "1"}, {Key: "2"}, {Key: "3"}}
	now := time.Now()
	states := map[string]filmState{
		"plex-3": {fraction: 1, lastWatched: now.Add(-time.Hour)},
		"plex-1": {fraction: 0.4, position: 600, lastWatched: now},
	}
	got, st, ok := nextUp(eps, states)
	if !ok || got.Key != "1" || st.position != 600 {
		t.Fatalf("next = %v %+v %v, want the episode being rewatched, at its place", got.Key, st, ok)
	}
}

func TestGenreShelvesNeedThreeTitles(t *testing.T) {
	ix := &filmIndex{
		movies: []plex.Item{{Genres: []string{"Hành Động", "Hài"}}, {Genres: []string{"Hành Động"}}, {Genres: []string{"Hành Động", "Hài"}}},
		shows:  []plex.Item{{Genres: []string{"Chính Kịch"}}},
	}
	if got := strings.Join(topGenres(ix), ","); got != "Hành Động" {
		t.Fatalf("genres = %s", got)
	}
}

func TestAShelfOpensWhole(t *testing.T) {
	g, _, _, _ := newFilmGateway(t)
	shelf := decodeFilm[filmShelfDTO](t, filmRequest(t, g, "GET", "/api/films/shelf?key=section-1", ""))
	if shelf.Total != 2 || len(shelf.Items) != 2 {
		t.Fatalf("shelf = %+v", shelf)
	}
	if rec := filmRequest(t, g, "GET", "/api/films/shelf?key=nope", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("status %d", rec.Code)
	}
}

func TestSearchIgnoresAccents(t *testing.T) {
	g, _, _, _ := newFilmGateway(t)
	for query, want := range map[string]string{
		"tro choi":     "plex-284",
		"TRÒ CHƠI":     "plex-284",
		"ke toan":      "plex-923",
		"mat danh ke":  "plex-923",
		"giờ":          "plex-868",
		"nothing here": "",
		"":             "",
	} {
		out := decodeFilm[map[string][]filmCardDTO](t, filmRequest(t, g, "GET", "/api/films/search?q="+strings.ReplaceAll(query, " ", "+"), ""))
		if got := cardIDs(out["items"]); got != want {
			t.Errorf("search %q = %q, want %q", query, got, want)
		}
	}
}

func TestDLetterFolds(t *testing.T) {
	if foldVietnamese("Đường Đua") != "duong dua" {
		t.Fatal(foldVietnamese("Đường Đua"))
	}
}

func TestAShowsPagePlaysItsNextEpisode(t *testing.T) {
	g, _, cat, _ := newFilmGateway(t)
	cat.watch("plex-294", 0.99, 3500, time.Now())
	d := decodeFilm[filmDetailDTO](t, filmRequest(t, g, "GET", "/api/films/plex-284", ""))
	if d.Kind != "show" || len(d.Seasons) != 2 {
		t.Fatalf("detail = %+v", d)
	}
	if s := d.Seasons[0]; s.Number != 2 || len(s.Episodes) != 2 || !s.Episodes[0].Watched || s.Episodes[1].Watched {
		t.Fatalf("season 2 = %+v", s)
	}
	if d.Play.VideoID != "plex-295" || d.Play.Resume || d.Play.Season != 2 || d.Play.Episode != 2 {
		t.Fatalf("play = %+v", d.Play)
	}
	if d.Watched {
		t.Fatal("a show with episodes left is not watched")
	}
}

func TestAnUnwatchedShowStartsAtItsFirstEpisode(t *testing.T) {
	g, _, _, _ := newFilmGateway(t)
	d := decodeFilm[filmDetailDTO](t, filmRequest(t, g, "GET", "/api/films/plex-284", ""))
	if d.Play.VideoID != "plex-294" {
		t.Fatalf("play = %+v", d.Play)
	}
}

func TestAMoviesPageResumesAndListsItsTracks(t *testing.T) {
	g, lib, cat, _ := newFilmGateway(t)
	lib.withStreams("868",
		plex.Stream{ID: 1, Type: plex.StreamVideo, Display: "1080p (HEVC Main 10)"},
		plex.Stream{ID: 2, Type: plex.StreamAudio, Display: "English (EAC3 5.1)"},
		plex.Stream{ID: 3, Type: plex.StreamSubtitle, Display: "Tiếng Việt (SRT)"},
	)
	cat.watch("plex-868", 0.5, 3600, time.Now())
	d := decodeFilm[filmDetailDTO](t, filmRequest(t, g, "GET", "/api/films/plex-868", ""))
	if !d.Play.Resume || d.Play.PositionSeconds != 3600 || d.Play.VideoID != "plex-868" {
		t.Fatalf("play = %+v", d.Play)
	}
	if d.Media.Video != "1080p (HEVC Main 10)" || len(d.Media.Audio) != 1 || len(d.Media.Subtitles) != 1 {
		t.Fatalf("media = %+v", d.Media)
	}
	if d.BackdropPath != "plex-868/backdrop.jpg" {
		t.Fatalf("backdrop = %q", d.BackdropPath)
	}
}

func TestAnEpisodesPageIsItsOwnWithItsShowsSeasons(t *testing.T) {
	g, lib, _, _ := newFilmGateway(t)
	show := lib.full["284"]
	show.Cast = []plex.Person{{Name: "Emilia Clarke", Role: "Daenerys"}}
	show.Ratings = []plex.Rating{{Source: plex.RatingIMDb, Value: 9.2}}
	lib.full["284"] = show
	ep := lib.full["295"]
	ep.Summary = "Arya meets a stranger."
	lib.full["295"] = ep

	d := decodeFilm[filmDetailDTO](t, filmRequest(t, g, "GET", "/api/films/plex-295", ""))
	if d.Kind != "episode" || d.Title != "Tập 295" || d.Summary != "Arya meets a stranger." {
		t.Fatalf("page = %+v", d)
	}
	if d.ShowID != "plex-284" || d.ShowTitle != "Trò Chơi Vương Quyền" {
		t.Fatalf("show = %q %q", d.ShowID, d.ShowTitle)
	}
	if len(d.Cast) != 1 || len(d.Ratings) != 1 || len(d.Genres) != 1 {
		t.Fatalf("the show's facts were not lent: cast %v ratings %v genres %v", d.Cast, d.Ratings, d.Genres)
	}
	if len(d.Seasons) != 2 || len(d.Seasons[0].Episodes) != 2 {
		t.Fatalf("seasons = %+v", d.Seasons)
	}
	if d.Play.VideoID != "plex-295" || d.Play.Season != 2 || d.Play.Episode != 2 {
		t.Fatalf("play = %+v", d.Play)
	}
}

func TestASeasonHasNoPageOfItsOwn(t *testing.T) {
	g, _, _, _ := newFilmGateway(t)
	if rec := filmRequest(t, g, "GET", "/api/films/plex-293", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("status %d", rec.Code)
	}
}

func TestDeletingAFilmTakesItOffTheDiskAndTheTab(t *testing.T) {
	g, lib, _, _ := newFilmGateway(t)
	if rec := filmRequest(t, g, "DELETE", "/api/films/plex-923", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("status %d", rec.Code)
	}
	if len(lib.deleted) != 1 || lib.deleted[0] != "923" {
		t.Fatalf("deleted %v", lib.deleted)
	}
	if rec := filmRequest(t, g, "GET", "/api/films/plex-923", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("a deleted movie still has a page: %d", rec.Code)
	}
	if rec := filmRequest(t, g, "DELETE", "/api/films/plex-284", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("a whole show was deletable: %d", rec.Code)
	}
	if rec := filmRequest(t, g, "DELETE", "/api/films/plex-304", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("an episode: %d", rec.Code)
	}
}

func TestMarkingASeasonWatchedMarksItsEpisodes(t *testing.T) {
	g, _, cat, _ := newFilmGateway(t)
	if rec := filmRequest(t, g, "POST", "/api/films/plex-293/watched", `{"watched":true}`); rec.Code != http.StatusNoContent {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if cat.progress["plex-294"].GetWatchProgress() != 1 || cat.progress["plex-295"].GetWatchProgress() != 1 || cat.progress["plex-304"] != nil {
		t.Fatalf("progress = %v", cat.progress)
	}
	if rec := filmRequest(t, g, "POST", "/api/films/plex-284/watched", `{"watched":false}`); rec.Code != http.StatusNoContent {
		t.Fatalf("status %d", rec.Code)
	}
	if len(cat.progress) != 0 || len(cat.forgotten) != 3 {
		t.Fatalf("progress = %v, forgotten = %v", cat.progress, cat.forgotten)
	}
}

func TestAFilmStreamsItsFileAndOpensInVietnamese(t *testing.T) {
	g, lib, _, _ := newFilmGateway(t)
	lib.withStreams("868",
		plex.Stream{ID: 10, Type: plex.StreamAudio, Index: 1, Language: "en", Display: "English (EAC3 5.1)", Default: true, Codec: "truehd"},
		plex.Stream{ID: 11, Type: plex.StreamAudio, Index: 2, Language: "vi", Title: "Thuyết minh (TTS)", Display: "Tiếng Việt (OPUS Stereo)"},
	)
	out := decodeFilm[struct {
		Local *sourceDTO     `json:"local"`
		Film  *filmStreamDTO `json:"film"`
	}](t, filmRequest(t, g, "GET", "/api/videos/plex-868/stream", ""))
	if out.Local == nil || out.Local.URL != "/api/films/plex-868/file" || !out.Local.Seekable {
		t.Fatalf("local = %+v", out.Local)
	}
	if out.Film == nil || out.Film.AudioID != 11 || len(out.Film.Audio) != 2 {
		t.Fatalf("film = %+v", out.Film)
	}
	if en := out.Film.Audio[0]; en.Codec != "truehd" {
		t.Fatalf("a track does not say its codec, which the phone needs: %+v", en)
	}
	if vi := out.Film.Audio[1]; vi.Position != 1 || vi.Label != "Thuyết minh (TTS)" {
		t.Fatalf("vietnamese track = %+v", vi)
	}
	lang := decodeFilm[map[string]string](t, filmRequest(t, g, "GET", "/api/videos/plex-868/spoken-language", ""))
	if lang["language"] != "vi" {
		t.Fatalf("spoken = %v: a film opened in Vietnamese opens with narration off", lang)
	}
}

func TestAFilmGoneFromPlexIsUnavailable(t *testing.T) {
	g, _, _, _ := newFilmGateway(t)
	out := decodeFilm[streamDTO](t, filmRequest(t, g, "GET", "/api/videos/plex-999/stream", ""))
	if out.Unavailable == nil || out.Unavailable.Reason != "removed" || out.Local != nil {
		t.Fatalf("stream = %+v", out)
	}
}

func TestAFilmFileIsServedWithRanges(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "movie"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "movie", "13 Giờ.mkv"), []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	lib := newFakeLibrary(root)
	g := &Gateway{catalog: newFilmCatalog(), logger: discardLogger(), mediaRoot: t.TempDir(),
		extractSubtitles: func(context.Context, string, []subtitleOut) error { return nil }}
	g.useFilms(lib)
	t.Cleanup(g.films().sweeps.Wait)
	req := httptest.NewRequest("GET", "/api/films/plex-868/file", nil)
	req.Header.Set("Range", "bytes=2-5")
	rec := httptest.NewRecorder()
	g.Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusPartialContent || rec.Body.String() != "2345" {
		t.Fatalf("status %d body %q", rec.Code, rec.Body.String())
	}
}

// The picture's positions are all VLC seeks by, and it reads every other
// track's before the first frame.
func TestAFilmIsServedWithOnlyThePicturesIndex(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "movie"), 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.ReadFile("testdata/two-tracks.mkv")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "movie", "13 Giờ.mkv")
	if err := os.WriteFile(path, file, 0o644); err != nil {
		t.Fatal(err)
	}
	g := &Gateway{catalog: newFilmCatalog(), logger: discardLogger(), mediaRoot: t.TempDir(),
		extractSubtitles: func(context.Context, string, []subtitleOut) error { return nil }}
	g.useFilms(newFakeLibrary(root))
	t.Cleanup(g.films().sweeps.Wait)
	got := filmRequest(t, g, "GET", "/api/films/plex-868/file", "").Body.Bytes()

	subtitlePosition := []byte{0xF7, 0x81, 0x02} // CueTrack 2
	index := bytes.LastIndex(file, []byte{0x1C, 0x53, 0xBB, 0x6B})
	if !bytes.Contains(file[index:], subtitlePosition) {
		t.Fatal("the file's index names only one track: nothing was tried")
	}
	if len(got) != len(file) || !bytes.Equal(got[:index], file[:index]) {
		t.Fatalf("the film changed before its index: %d bytes, was %d", len(got), len(file))
	}
	if bytes.Contains(got[index:], subtitlePosition) {
		t.Fatal("the index still holds the subtitle's positions")
	}
	if kept, err := os.ReadFile(path); err != nil || !bytes.Equal(kept, file) {
		t.Fatal("the film on disk was changed")
	}
}

func TestAFileOutsideTheLibraryIsNotServed(t *testing.T) {
	g, lib, _, _ := newFilmGateway(t)
	lib.mu.Lock()
	it := lib.full["868"]
	it.Media = []plex.Media{{Parts: []plex.Part{{ID: 1, File: "/etc/passwd"}}}}
	lib.full["868"] = it
	lib.mu.Unlock()
	if rec := filmRequest(t, g, "GET", "/api/films/plex-868/file", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("status %d", rec.Code)
	}
}

func TestATranscodeAsksForItsQualityAndTrack(t *testing.T) {
	g, lib, _, _ := newFilmGateway(t)
	lib.withStreams("868", plex.Stream{ID: 11, Type: plex.StreamAudio, Index: 1, Language: "vi"})
	if rec := filmRequest(t, g, "GET", "/api/films/plex-868/hls/start.m3u8?height=360", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("an unoffered height: status %d", rec.Code)
	}
	if rec := filmRequest(t, g, "GET", "/api/films/plex-868/hls/start.m3u8?height=720&audio=99", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("a track the file lacks: status %d", rec.Code)
	}
	rec := filmRequest(t, g, "GET", "/api/films/plex-868/hls/start.m3u8?height=720&audio=11", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "session/mytube-") {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	if len(lib.selected) != 1 || lib.selected[0] != [2]int{100, 11} {
		t.Fatalf("selected = %v", lib.selected)
	}
	if s := lib.started[0]; s.ItemKey != "868" || s.Height != 720 || s.MaxBitrate != 4000 {
		t.Fatalf("transcode = %+v", s)
	}
	seg := filmRequest(t, g, "GET", "/api/films/plex-868/hls/session/mytube-1/base/00001.ts", "")
	if seg.Body.String() != "ts:session/mytube-1/base/00001.ts" {
		t.Fatalf("segment = %q", seg.Body.String())
	}
}

func TestOriginalCopiesWhatTheBrowserDecodesAndConvertsTheRest(t *testing.T) {
	cases := []struct {
		quality, codec string
		hevc           bool
		copy, isHEVC   bool
		height         int
	}{
		{"original", "h264", false, true, false, 2160},
		{"original", "hevc", true, true, true, 2160},
		{"original", "hevc", false, false, false, 1080},
		{"original", "av1", true, false, false, 1080},
		{"720", "h264", true, false, false, 720},
	}
	for _, c := range cases {
		got, ok := filmTranscode(c.quality, c.hevc, c.codec)
		if !ok || got.CopyVideo != c.copy || got.HEVC != c.isHEVC || got.Height != c.height {
			t.Errorf("%s %s hevc=%v: %+v", c.quality, c.codec, c.hevc, got)
		}
	}
	if _, ok := filmTranscode("360", true, "h264"); ok {
		t.Error("360 was offered")
	}
}

func TestTheWebAsksForOriginalAndStopsItsStream(t *testing.T) {
	g, lib, _, _ := newFilmGateway(t)
	lib.withStreams("868", plex.Stream{ID: 5, Type: plex.StreamVideo, Codec: "hevc"}, plex.Stream{ID: 11, Type: plex.StreamAudio, Index: 1})
	if rec := filmRequest(t, g, "GET", "/api/films/plex-868/hls/start.m3u8?quality=original&hevc=1", ""); rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	if s := lib.started[0]; !s.CopyVideo || !s.HEVC || s.ItemKey != "868" {
		t.Fatalf("transcode = %+v", s)
	}
	if rec := filmRequest(t, g, "GET", "/api/films/plex-868/hls/start.m3u8?quality=original", ""); rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	if s := lib.started[1]; s.CopyVideo || s.Height != 1080 {
		t.Fatalf("without HEVC = %+v", s)
	}
	if rec := filmRequest(t, g, "POST", "/api/films/hls/stop", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("stop status %d", rec.Code)
	}
	if len(lib.stopped) != 2 || lib.stopped[1] != lib.started[1].Session {
		t.Fatalf("stopped %v, want the first replaced and the second stopped", lib.stopped)
	}
	if rec := filmRequest(t, g, "POST", "/api/films/hls/stop", ""); rec.Code != http.StatusNoContent || len(lib.stopped) != 2 {
		t.Fatalf("a second stop: status %d, stopped %v", rec.Code, lib.stopped)
	}
}

func TestAStopForTheLastFilmLeavesTheNextOnePlaying(t *testing.T) {
	g, lib, _, _ := newFilmGateway(t)
	if rec := filmRequest(t, g, "GET", "/api/films/plex-923/hls/start.m3u8?quality=720", ""); rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	filmRequest(t, g, "POST", "/api/films/hls/stop?film=plex-868", "")
	if len(lib.stopped) != 0 {
		t.Fatalf("a stop for another film ended this one: %v", lib.stopped)
	}
	filmRequest(t, g, "POST", "/api/films/hls/stop?film=plex-923", "")
	if len(lib.stopped) != 1 || lib.stopped[0] != lib.started[0].Session {
		t.Fatalf("stopped %v", lib.stopped)
	}
}

func TestUpNextAfterAnEpisodeIsTheRestOfTheShow(t *testing.T) {
	g, _, _, _ := newFilmGateway(t)
	out := decodeFilm[feedResponse](t, filmRequest(t, g, "GET", "/api/videos/plex-294/up-next", ""))
	if len(out.Videos) != 2 || out.Videos[0].ID != "plex-295" || out.Videos[1].ID != "plex-304" {
		t.Fatalf("up next = %+v", out.Videos)
	}
	if v := out.Videos[1]; v.Kind != "episode" || v.Season != 3 || v.Episode != 1 {
		t.Fatalf("row = %+v", v)
	}
}

func TestUpNextAfterAMovieSharesItsGenres(t *testing.T) {
	g, _, _, _ := newFilmGateway(t)
	out := decodeFilm[feedResponse](t, filmRequest(t, g, "GET", "/api/videos/plex-868/up-next", ""))
	if len(out.Videos) != 1 || out.Videos[0].ID != "plex-923" || out.Videos[0].Kind != "movie" {
		t.Fatalf("up next = %+v", out.Videos)
	}
}

func TestFilmsTeachTheRankerNothing(t *testing.T) {
	g := &Gateway{logger: discardLogger()}
	// recsys is nil: a film's signal reaching it would panic.
	g.recordSignal("u_test", 0, "plex-868", "", 1)
}

func TestAMemberWatchesOneTranscodeAtATime(t *testing.T) {
	g, _, _, _ := newFilmGateway(t)
	lib := g.films().lib.(*fakeLibrary)
	start := func(user string) {
		req := httptest.NewRequest("GET", "/api/films/plex-868/hls/start.m3u8?height=480", nil)
		req.Header.Set("X-User-Id", user)
		rec := httptest.NewRecorder()
		g.Routes().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d", rec.Code)
		}
	}
	start("u_a")
	start("u_b")
	if len(lib.stopped) != 0 {
		t.Fatalf("another member's transcode was stopped: %v", lib.stopped)
	}
	start("u_a")
	if len(lib.stopped) != 1 || lib.stopped[0] != lib.started[0].Session {
		t.Fatalf("stopped %v, want the first member's first session", lib.stopped)
	}
}

func TestAMemberInEnglishReadsTheLibraryInEnglish(t *testing.T) {
	g, lib, _, _ := newFilmGateway(t)
	lib.english["plex://movie/m868"] = plex.Item{Title: "13 Hours", OriginalTitle: "13 Hours: The Secret Soldiers of Benghazi",
		Summary: "Six soldiers hold a compound.", Genres: []string{"Action", "War"}}
	if _, err := g.syncFilms(context.Background()); err != nil {
		t.Fatal(err)
	}
	g.films().sweeps.Wait()

	inEnglish := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("X-User-Id", "u_test")
		req.Header.Set("Accept-Language", "en")
		rec := httptest.NewRecorder()
		g.Routes().ServeHTTP(rec, req)
		return rec
	}
	d := decodeFilm[filmDetailDTO](t, inEnglish("/api/films/plex-868"))
	if d.Title != "13 Hours" || d.Summary != "Six soldiers hold a compound." || len(d.Genres) != 2 || d.Genres[0] != "Action" {
		t.Fatalf("detail in english = %+v", d)
	}
	found := decodeFilm[map[string][]filmCardDTO](t, inEnglish("/api/films/search?q=13%20gio"))["items"]
	if len(found) != 1 || found[0].Title != "13 Hours" {
		t.Fatalf("the household's own title found nothing in english: %+v", found)
	}
	if own := decodeFilm[filmDetailDTO](t, filmRequest(t, g, "GET", "/api/films/plex-868", "")); own.Title != "13 Giờ" {
		t.Fatalf("the library's own language = %q", own.Title)
	}
	if _, err := os.Stat(filepath.Join(g.mediaRoot, filmEnglishFile)); err != nil {
		t.Fatalf("the english titles were not kept: %v", err)
	}
	asked := len(lib.english)
	delete(lib.english, "plex://movie/m868")
	g.films().english = filmEnglish{}
	if d := decodeFilm[filmDetailDTO](t, inEnglish("/api/films/plex-868")); d.Title != "13 Hours" || asked != 1 {
		t.Fatalf("a restart forgot the english titles: %+v", d)
	}
}

func TestUpNextAfterAnEpisodeIsInTheMembersLanguage(t *testing.T) {
	g, lib, _, _ := newFilmGateway(t)
	lib.listed["2"][0].GUID = "plex://show/s284"
	lib.full["284"] = lib.listed["2"][0]
	for i := range lib.episodes["284"] {
		lib.episodes["284"][i].GUID = "plex://episode/e" + lib.episodes["284"][i].Key
	}
	lib.english["plex://show/s284"] = plex.Item{Title: "Game of Thrones"}
	lib.english["plex://episode/e295"] = plex.Item{Title: "The Night Lands", Summary: "Arya meets a stranger."}
	if _, err := g.syncFilms(context.Background()); err != nil {
		t.Fatal(err)
	}
	g.films().sweeps.Wait()

	req := httptest.NewRequest("GET", "/api/videos/plex-294/up-next", nil)
	req.Header.Set("X-User-Id", "u_test")
	req.Header.Set("Accept-Language", "en")
	rec := httptest.NewRecorder()
	g.Routes().ServeHTTP(rec, req)
	out := decodeFilm[feedResponse](t, rec)
	if len(out.Videos) != 2 {
		t.Fatalf("up next = %+v", out.Videos)
	}
	if v := out.Videos[0]; v.Title != "The Night Lands" || v.Description != "Arya meets a stranger." || v.Channel.Name != "Game of Thrones" {
		t.Fatalf("an episode in english = %q / %q / %q", v.Title, v.Description, v.Channel.Name)
	}
	if v := out.Videos[1]; v.Title != "Tập 304" || v.Channel.Name != "Game of Thrones" {
		t.Fatalf("an episode with no english title = %q / %q", v.Title, v.Channel.Name)
	}
	own := decodeFilm[feedResponse](t, filmRequest(t, g, "GET", "/api/videos/plex-294/up-next", ""))
	if own.Videos[0].Channel.Name == "Game of Thrones" {
		t.Fatalf("the library's own language was written over")
	}
}
