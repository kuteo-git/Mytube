package plex

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakePlex answers from JSON captured off the household's Plex Media Server
// (1.43.2), trimmed to a few items.
func fakePlex(t *testing.T) (*Client, *[]string) {
	t.Helper()
	routes := map[string]string{
		"/library/sections":               "sections.json",
		"/library/sections/1/all":         "movies.json",
		"/library/sections/2/all":         "shows.json",
		"/library/metadata/868":           "movie.json",
		"/library/metadata/284":           "show.json",
		"/library/metadata/284/children":  "seasons.json",
		"/library/metadata/284/allLeaves": "episodes.json",
		"/library/metadata/294":           "episode.json",
	}
	var mu sync.Mutex
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.Method+" "+r.URL.Path)
		mu.Unlock()
		if r.Header.Get("X-Plex-Token") != "secret" || r.URL.Query().Get("X-Plex-Token") != "" {
			http.Error(w, "token belongs in the header", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/video/:/transcode/universal/decision":
			w.Write([]byte(`{}`))
			return
		case "/video/:/transcode/universal/start.m3u8":
			w.Write([]byte("#EXTM3U\nsession/" + r.URL.Query().Get("session") + "/base/index.m3u8\n"))
			return
		}
		name, ok := routes[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		body, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return New(srv.URL, "secret"), &asked
}

func TestNoServerNamedIsNoLibrary(t *testing.T) {
	if New("", "secret") != nil || New("http://plex", "") != nil {
		t.Fatal("a half-configured client was built")
	}
}

func TestSectionsAreTheMovieAndShowLibrariesWithTheirFolders(t *testing.T) {
	c, _ := fakePlex(t)
	got, err := c.Sections(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Kind != KindMovie || got[1].Kind != KindShow {
		t.Fatalf("sections = %+v", got)
	}
	if got[0].Roots[0] != "/Volumes/Data/Plex/movie" || got[1].Roots[0] != "/Volumes/Data/Plex/tvshow" {
		t.Fatalf("roots = %v / %v", got[0].Roots, got[1].Roots)
	}
}

func TestAMovieInFull(t *testing.T) {
	c, _ := fakePlex(t)
	m, err := c.Item(context.Background(), "868")
	if err != nil {
		t.Fatal(err)
	}
	if m.Kind != KindMovie || m.Title != "13 Giờ: Lính Ngầm Benghazi" || m.Year != 2016 {
		t.Fatalf("movie = %q %q %d", m.Kind, m.Title, m.Year)
	}
	if m.ContentRating != "C18" {
		t.Fatalf("content rating %q, want the country prefix gone", m.ContentRating)
	}
	if m.GUID != "plex://movie/5d776b59ad5437001f79c6f8" {
		t.Fatalf("guid %q, beside Plex's list of outside ids", m.GUID)
	}
	if m.Duration != 8669813*time.Millisecond {
		t.Fatalf("duration %v", m.Duration)
	}
	if len(m.Cast) == 0 || m.Cast[0].Name != "John Krasinski" || m.Cast[0].Role != "Jack Silva" || !strings.HasPrefix(m.Cast[0].Photo, "https://") {
		t.Fatalf("cast = %+v", m.Cast)
	}
	if len(m.Directors) != 1 || m.Directors[0] != "Michael Bay" {
		t.Fatalf("directors = %v", m.Directors)
	}
	want := map[RatingSource]float64{RatingIMDb: 7.3, RatingCritics: 5.1, RatingAudience: 8.3, RatingTMDb: 7.3}
	if len(m.Ratings) != len(want) {
		t.Fatalf("ratings = %+v", m.Ratings)
	}
	for _, r := range m.Ratings {
		if want[r.Source] != r.Value {
			t.Fatalf("rating %s = %v, want %v", r.Source, r.Value, want[r.Source])
		}
	}

	part, ok := m.FirstPart()
	if !ok || part.ID != 1825 || !strings.HasSuffix(part.File, ".mkv") {
		t.Fatalf("part = %+v", part)
	}
	var audio, subs []Stream
	for _, s := range part.Streams {
		switch s.Type {
		case StreamAudio:
			audio = append(audio, s)
		case StreamSubtitle:
			subs = append(subs, s)
		}
	}
	if len(audio) != 2 || audio[0].Language != "en" || audio[1].Language != "vi" || audio[1].Title != "Thuyết minh (TTS)" || audio[1].Index != 6 {
		t.Fatalf("audio = %+v", audio)
	}
	if len(subs) != 3 || subs[2].Language != "vi" || subs[2].Index != 5 || subs[2].External {
		t.Fatalf("subtitles = %+v", subs)
	}
}

func TestAnEpisodeKnowsItsShowAndSeason(t *testing.T) {
	c, _ := fakePlex(t)
	eps, err := c.Episodes(context.Background(), "284")
	if err != nil {
		t.Fatal(err)
	}
	e := eps[0]
	if e.Kind != KindEpisode || e.Season != 2 || e.Index != 1 || e.ShowKey != "284" || e.SeasonKey != "293" || e.ShowTitle != "Trò Chơi Vương Quyền" {
		t.Fatalf("episode = %+v", e)
	}
	seasons, err := c.Seasons(context.Background(), "284")
	if err != nil {
		t.Fatal(err)
	}
	if seasons[0].Kind != KindSeason || seasons[0].Index != 2 || seasons[0].EpisodeCount != 10 || seasons[0].ShowKey != "284" {
		t.Fatalf("season = %+v", seasons[0])
	}
}

func TestAnUnknownItemIsNotFound(t *testing.T) {
	c, _ := fakePlex(t)
	if _, err := c.Item(context.Background(), "999999"); err != ErrNotFound {
		t.Fatalf("err = %v", err)
	}
}

func TestATranscodeIsDecidedBeforeItStarts(t *testing.T) {
	c, asked := fakePlex(t)
	body, err := c.StartTranscode(context.Background(), Transcode{ItemKey: "868", Session: "s1", Width: 1280, Height: 720, MaxBitrate: 4000})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "session/s1/base/index.m3u8") {
		t.Fatalf("playlist = %q", body)
	}
	got := strings.Join(*asked, ",")
	if got != "GET /video/:/transcode/universal/decision,GET /video/:/transcode/universal/start.m3u8" {
		t.Fatalf("asked %s", got)
	}
}

func TestATranscodeFileStaysInsideTheSession(t *testing.T) {
	c, _ := fakePlex(t)
	for _, rest := range []string{"../../library/sections", "start.m3u8", "session/../../x"} {
		if _, err := c.TranscodeFile(context.Background(), rest); err != ErrNotFound {
			t.Fatalf("%q was fetched: %v", rest, err)
		}
	}
}

func TestATitleIsAskedForInAnotherLanguageByItsGUID(t *testing.T) {
	c, _ := fakePlex(t)
	var got *http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		w.Write([]byte(`{"MediaContainer":{"Metadata":[{"guid":"plex://movie/66769afa344c86f27f2d808d","type":"movie",` +
			`"title":"Blades of the Guardians","originalTitle":"镖人：风起大漠","summary":"Dao Ma, a bounty hunter.",` +
			`"Genre":[{"tag":"Action"},{"tag":"Martial Arts"}]}]}}`))
	}))
	t.Cleanup(srv.Close)
	c.provider = srv.URL

	it, err := c.Localized(context.Background(), "plex://movie/66769afa344c86f27f2d808d", "en")
	if err != nil {
		t.Fatal(err)
	}
	if it.Title != "Blades of the Guardians" || it.Summary != "Dao Ma, a bounty hunter." || len(it.Genres) != 2 {
		t.Fatalf("item = %+v", it)
	}
	if got.URL.Path != "/library/metadata/66769afa344c86f27f2d808d" || got.Header.Get("X-Plex-Language") != "en" ||
		got.Header.Get("X-Plex-Token") != "secret" || got.URL.RawQuery != "" {
		t.Fatalf("asked %s %v", got.URL, got.Header)
	}
	if _, err := c.Localized(context.Background(), "local://868", "en"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a title Plex's agent did not match was asked for: %v", err)
	}
}

func TestACopyIsDeclaredAsIOSAndAsksForHEVCOnlyWhenTheBrowserHasIt(t *testing.T) {
	converted := Transcode{ItemKey: "868", Session: "s", Width: 1920, Height: 1080, MaxBitrate: 8000}.query("c")
	if converted.Get("directStream") != "0" || converted.Get("X-Plex-Platform") != "Chrome" || converted.Has("X-Plex-Client-Profile-Extra") {
		t.Fatalf("converted = %v", converted)
	}
	h264 := Transcode{ItemKey: "868", Session: "s", Width: 3840, Height: 2160, MaxBitrate: 200000, CopyVideo: true}.query("c")
	if h264.Get("directStream") != "1" || h264.Get("X-Plex-Platform") != "iOS" || h264.Has("X-Plex-Client-Profile-Extra") {
		t.Fatalf("copied H.264 = %v", h264)
	}
	hevc := Transcode{ItemKey: "921", Session: "s", Width: 3840, Height: 2160, MaxBitrate: 200000, CopyVideo: true, HEVC: true}.query("c")
	if !strings.Contains(hevc.Get("X-Plex-Client-Profile-Extra"), "videoCodec=hevc") {
		t.Fatalf("copied HEVC = %v", hevc)
	}
}
