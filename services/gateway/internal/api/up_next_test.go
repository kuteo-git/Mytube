package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"

	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
	"github.com/lucnguyen/local-youtube/gen/go/catalog/v1/catalogv1connect"
	ingestv1 "github.com/lucnguyen/local-youtube/gen/go/ingest/v1"
	"github.com/lucnguyen/local-youtube/gen/go/ingest/v1/ingestv1connect"
	recsysv1 "github.com/lucnguyen/local-youtube/gen/go/recsys/v1"
	"github.com/lucnguyen/local-youtube/gen/go/recsys/v1/recsysv1connect"
)

// panelIngest answers RelatedVideos with the pages a test sets, by token.
type panelIngest struct {
	ingestv1connect.IngestServiceClient
	mu      sync.Mutex
	pages   map[string]*ingestv1.RelatedVideosResponse
	fail    error
	asked   []string
	stored  [][]string
	ensured []string
}

func (i *panelIngest) EnsureVideo(_ context.Context, req *connect.Request[ingestv1.EnsureVideoRequest]) (*connect.Response[ingestv1.EnsureVideoResponse], error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.ensured = append(i.ensured, req.Msg.GetUrl())
	return connect.NewResponse(&ingestv1.EnsureVideoResponse{}), nil
}

func (i *panelIngest) RelatedVideos(_ context.Context, req *connect.Request[ingestv1.RelatedVideosRequest]) (*connect.Response[ingestv1.RelatedVideosResponse], error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.asked = append(i.asked, req.Msg.GetVideoId()+"@"+req.Msg.GetPageToken())
	if i.fail != nil {
		return nil, i.fail
	}
	page, ok := i.pages[req.Msg.GetPageToken()]
	if !ok {
		page = &ingestv1.RelatedVideosResponse{}
	}
	return connect.NewResponse(page), nil
}

func (i *panelIngest) AddRelatedVideos(_ context.Context, req *connect.Request[ingestv1.AddRelatedVideosRequest]) (*connect.Response[ingestv1.AddRelatedVideosResponse], error) {
	var ids []string
	for _, v := range req.Msg.GetVideos() {
		ids = append(ids, v.GetId())
	}
	i.stored = append(i.stored, ids)
	return connect.NewResponse(&ingestv1.AddRelatedVideosResponse{VideoIds: ids}), nil
}

// panelCatalog holds the video being watched and whatever the test says the
// catalogue has, with this profile's progress and reactions.
type panelCatalog struct {
	catalogv1connect.CatalogServiceClient
	current  *catalogv1.Video
	progress map[string]float32
	disliked map[string]bool
}

func (c *panelCatalog) GetVideo(_ context.Context, req *connect.Request[catalogv1.GetVideoRequest]) (*connect.Response[catalogv1.GetVideoResponse], error) {
	if c.current == nil || req.Msg.GetVideoId() != c.current.GetId() {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("no such video"))
	}
	return connect.NewResponse(&catalogv1.GetVideoResponse{Video: c.current}), nil
}

func (c *panelCatalog) BatchGetVideos(_ context.Context, req *connect.Request[catalogv1.BatchGetVideosRequest]) (*connect.Response[catalogv1.BatchGetVideosResponse], error) {
	var out []*catalogv1.Video
	for _, id := range req.Msg.GetVideoIds() {
		p, held := c.progress[id]
		if !held {
			continue
		}
		state := &catalogv1.VideoUserState{WatchProgress: p, Reaction: catalogv1.Reaction_REACTION_NONE}
		if c.disliked[id] {
			state.Reaction = catalogv1.Reaction_REACTION_DISLIKE
		}
		out = append(out, &catalogv1.Video{Id: id, Title: "held " + id, Channel: &catalogv1.Channel{Id: "ch"}, UserState: state})
	}
	return connect.NewResponse(&catalogv1.BatchGetVideosResponse{Videos: out}), nil
}

// rankerOnly answers up next from the library, and says it was asked.
type rankerOnly struct {
	recsysv1connect.RecommendationServiceClient
	asked int
}

func (r *rankerOnly) GetUpNext(context.Context, *connect.Request[recsysv1.GetUpNextRequest]) (*connect.Response[recsysv1.GetUpNextResponse], error) {
	r.asked++
	return connect.NewResponse(&recsysv1.GetUpNextResponse{Videos: []*recsysv1.RankedVideo{{VideoId: "lib1"}}}), nil
}

func suggestion(id, title, channel string) *ingestv1.ExternalVideo {
	return &ingestv1.ExternalVideo{
		Id: id, Title: title, ChannelId: channel, ChannelName: "Channel " + channel,
		DurationSeconds: 2700, ThumbnailUrl: "https://i.ytimg.com/vi/" + id + "/hq.jpg",
		SourceUrl: "https://www.youtube.com/watch?v=" + id,
	}
}

type panelGateway struct {
	g       *Gateway
	ingest  *panelIngest
	catalog *panelCatalog
	ranker  *rankerOnly
}

func newPanelGateway(current *catalogv1.Video, first ...*ingestv1.ExternalVideo) *panelGateway {
	ingest := &panelIngest{pages: map[string]*ingestv1.RelatedVideosResponse{
		"": {Videos: first, NextPageToken: "PAGE2"},
	}}
	catalog := &panelCatalog{current: current, progress: map[string]float32{"lib1": 0}, disliked: map[string]bool{}}
	ranker := &rankerOnly{}
	g := &Gateway{
		logger: discardLogger(), devUserID: "u_default",
		ingest: ingest, catalog: catalog, recsys: ranker, related: newRelatedCache(time.Now),
	}
	return &panelGateway{g: g, ingest: ingest, catalog: catalog, ranker: ranker}
}

func (p *panelGateway) upNext(t *testing.T, query string) feedResponse {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/videos/ep1/up-next"+query, nil)
	req.Header.Set("X-User-Id", "u_luc")
	rec := httptest.NewRecorder()
	p.g.Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var out feedResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func ids(videos []videoDTO) string {
	var out []string
	for _, v := range videos {
		out = append(out, v.ID)
	}
	return strings.Join(out, ",")
}

func drama(episode int) *catalogv1.Video {
	return &catalogv1.Video{
		Id: "ep1", Title: "[THUYẾT MINH] Cốc Vũ - Tập " + string(rune('0'+episode)) + " | Tỉnh Bách Nhiên",
		Channel: &catalogv1.Channel{Id: "youku", Name: "YOUKU Vietnam"},
	}
}

// The panel in YouTube's order: a row the catalogue holds as the catalogue
// draws it, a row it does not as a suggestion with its address, never the
// video being watched, and a token that asks YouTube for the next page.
func TestUpNextIsYouTubesPanel(t *testing.T) {
	p := newPanelGateway(&catalogv1.Video{Id: "ep1", Title: "A talk", Channel: &catalogv1.Channel{Id: "ted"}},
		suggestion("ep1", "the same video again", "ted"),
		suggestion("sci", "A science video", "veritasium"),
		suggestion("held", "In the library", "ch"),
	)
	p.catalog.progress["held"] = 0.3

	out := p.upNext(t, "")

	if got := ids(out.Videos); got != "sci,held" {
		t.Fatalf("rows = %s, want sci,held", got)
	}
	sci, held := out.Videos[0], out.Videos[1]
	if sci.InLibrary || sci.SourceURL != "https://www.youtube.com/watch?v=sci" ||
		sci.ThumbnailPath != "https://i.ytimg.com/vi/sci/hq.jpg" || sci.Channel.ID != "veritasium" {
		t.Errorf("suggestion = %+v, want an openable row read off YouTube", sci)
	}
	if !held.InLibrary || held.Title != "held held" || held.UserState == nil {
		t.Errorf("held = %+v, want the catalogue's row with this profile's state", held)
	}
	if out.NextPageToken != "yt.PAGE2" {
		t.Errorf("NextPageToken = %q, want yt.PAGE2", out.NextPageToken)
	}
	if p.ranker.asked != 0 {
		t.Errorf("the ranker was asked %d times", p.ranker.asked)
	}
}

func TestUpNextAsksYouTubeForTheNextPage(t *testing.T) {
	p := newPanelGateway(drama(1), suggestion("a", "A", "x"))
	p.ingest.pages["PAGE2"] = &ingestv1.RelatedVideosResponse{Videos: []*ingestv1.ExternalVideo{suggestion("b", "B", "x")}}

	out := p.upNext(t, "?pageToken=yt.PAGE2")

	if ids(out.Videos) != "b" || out.NextPageToken != "" {
		t.Errorf("page 2 = %s next %q, want b and the end", ids(out.Videos), out.NextPageToken)
	}
	if got := strings.Join(p.ingest.asked, " "); got != "ep1@PAGE2" {
		t.Errorf("ingest asked %s, want ep1@PAGE2", got)
	}
}

// The second episode first: YouTube's order put another drama and a re-upload
// of the same series (another channel, its own numbering) above it.
func TestUpNextPutsTheNextEpisodeFirst(t *testing.T) {
	p := newPanelGateway(drama(1),
		suggestion("other", "Phạt Tội 2 Tập 01 | Đệ tử rơi lầu", "iqiyi"),
		suggestion("reup2", "[THUYẾT MINH] Cốc Vũ - Tập 2 | Tỉnh Bách Nhiên", "reuploads"),
		suggestion("ep3", "[THUYẾT MINH] Cốc Vũ - Tập 3 | Tỉnh Bách Nhiên", "youku"),
		suggestion("ep2", "[THUYẾT MINH] Cốc Vũ - Tập 02 | Tỉnh Bách Nhiên", "youku"),
	)

	if got := ids(p.upNext(t, "").Videos); got != "ep2,other,reup2,ep3" {
		t.Errorf("rows = %s, want the channel's own second episode first", got)
	}
}

// Watched through, a suggestion goes to the end, and the episode after it is
// next; an episode the page lacks is not stepped past.
func TestUpNextStepsOverWatchedEpisodesButNotMissingOnes(t *testing.T) {
	p := newPanelGateway(drama(1),
		suggestion("other", "Something else", "iqiyi"),
		suggestion("ep2", "[THUYẾT MINH] Cốc Vũ - Tập 2", "youku"),
		suggestion("ep3", "[THUYẾT MINH] Cốc Vũ - Tập 3", "youku"),
	)
	p.catalog.progress["ep2"] = 0.95
	if got := ids(p.upNext(t, "").Videos); got != "ep3,other,ep2" {
		t.Errorf("rows = %s, want the third episode first and the watched second last", got)
	}

	seen := newPanelGateway(drama(1),
		suggestion("watched", "Watched already", "iqiyi"),
		suggestion("other", "Something else", "iqiyi"),
	)
	seen.catalog.progress["watched"] = 0.9
	if got := ids(seen.upNext(t, "").Videos); got != "other,watched" {
		t.Errorf("rows = %s, want what was watched through last", got)
	}

	gap := newPanelGateway(drama(1),
		suggestion("other", "Something else", "iqiyi"),
		suggestion("ep3", "[THUYẾT MINH] Cốc Vũ - Tập 3", "youku"),
	)
	if got := ids(gap.upNext(t, "").Videos); got != "other,ep3" {
		t.Errorf("rows = %s, want YouTube's order when the second episode is not on the page", got)
	}
}

func TestUpNextLeavesOutWhatThisProfileDisliked(t *testing.T) {
	p := newPanelGateway(drama(1), suggestion("a", "A", "x"), suggestion("b", "B", "x"))
	p.catalog.progress["a"] = 0
	p.catalog.disliked["a"] = true

	if got := ids(p.upNext(t, "").Videos); got != "b" {
		t.Errorf("rows = %s, want the disliked row left out", got)
	}
}

func TestUpNextAnswersFromTheLibraryWhenYouTubeDoesNot(t *testing.T) {
	failing := newPanelGateway(drama(1))
	failing.ingest.fail = errors.New("innertube is down")
	if got := ids(failing.upNext(t, "").Videos); got != "lib1" || failing.ranker.asked != 1 {
		t.Errorf("rows = %s (ranker asked %d), want the library's answer", got, failing.ranker.asked)
	}

	empty := newPanelGateway(drama(1))
	if got := ids(empty.upNext(t, "").Videos); got != "lib1" {
		t.Errorf("an empty panel gave %s, want the library's answer", got)
	}

	// A later page that fails ends the list: the ranker's first page would
	// repeat what the rail already shows.
	later := newPanelGateway(drama(1), suggestion("a", "A", "x"))
	later.ingest.fail = errors.New("innertube is down")
	if out := later.upNext(t, "?pageToken=yt.PAGE2"); len(out.Videos) != 0 || later.ranker.asked != 0 {
		t.Errorf("failed page 2 = %s (ranker asked %d), want an empty end", ids(out.Videos), later.ranker.asked)
	}
}

func TestUpNextFromThisChannelIsTheLibrarys(t *testing.T) {
	p := newPanelGateway(drama(1), suggestion("a", "A", "x"))

	if got := ids(p.upNext(t, "?channel=youku").Videos); got != "lib1" || len(p.ingest.asked) != 0 {
		t.Errorf("rows = %s (YouTube asked %v), want the ranker's channel list", got, p.ingest.asked)
	}
}

// One request to YouTube for the rail, autoplay and a speaker; but an empty
// answer is not kept, or a passing refusal would hold for six hours.
func TestUpNextKeepsAPageButNotAnEmptyOne(t *testing.T) {
	p := newPanelGateway(drama(1), suggestion("a", "A", "x"))
	p.upNext(t, "")
	p.upNext(t, "")
	if len(p.ingest.asked) != 1 {
		t.Errorf("YouTube asked %d times, want 1", len(p.ingest.asked))
	}

	empty := newPanelGateway(drama(1))
	empty.upNext(t, "")
	empty.upNext(t, "")
	if len(empty.ingest.asked) != 2 {
		t.Errorf("an empty page was asked %d times, want it asked again", len(empty.ingest.asked))
	}
}

// A speaker plays what the catalogue holds, so the suggestions in its queue
// are written first, from what the panel said; a row the catalogue holds and
// an id the panel never served are left alone.
func TestACastOfSuggestionsWritesThemFirst(t *testing.T) {
	p := newPanelGateway(drama(1), suggestion("ep2", "Tập 2", "youku"), suggestion("held", "held", "ch"))
	p.catalog.progress["held"] = 0
	p.upNext(t, "")
	cast := &fakeCast{}
	p.g.cast = cast

	req := httptest.NewRequest(http.MethodPost, "/api/cast/sessions", strings.NewReader(
		`{"device_id":"r1-living","items":[{"video_id":"ep1"},{"video_id":"ep2"},{"video_id":"held"},{"video_id":"never"}]}`))
	req.Header.Set("X-User-Id", "u_luc")
	rec := httptest.NewRecorder()
	p.g.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if len(p.ingest.stored) != 1 || strings.Join(p.ingest.stored[0], ",") != "ep2" {
		t.Errorf("written = %v, want only ep2", p.ingest.stored)
	}
	if got := strings.Join(cast.start.GetVideoIds(), ","); got != "ep1,ep2,held,never" {
		t.Errorf("speaker handed %s, want the queue as asked", got)
	}
}

// A song this gateway never served (an agent's answer read before a restart, a
// list a browser kept) is written from what the client says of it: without it
// a playlist of ten reached the speaker as seven (2026-12-26). What the
// catalogue holds is not touched, and an address is never taken from a client.
func TestACastWritesTheSongsNewToTheLibrary(t *testing.T) {
	const fresh = `{"video_id":"zGcx7tW8q1A","title":"Bật Tình Yêu Lên","channel_id":"UChoaminzy","channel":"Hòa Minzy",` +
		`"thumbnail_url":"https://i.ytimg.com/vi/zGcx7tW8q1A/hq720.jpg","duration_s":221,"view_count":90000000,"published_at":"2026-03-02T00:00:00Z"}`
	for _, ask := range []struct{ method, path, body string }{
		{http.MethodPost, "/api/cast/sessions", `{"device_id":"r1-living","items":[{"video_id":"held"},` + fresh + `]}`},
		{http.MethodPut, "/api/cast/sessions/s1/queue", `{"version":7,"items":[{"video_id":"held"},` + fresh + `],"current_index":0}`},
	} {
		p := newPanelGateway(drama(1))
		p.catalog.progress["held"] = 0
		p.g.cast = &fakeCast{}
		req := httptest.NewRequest(ask.method, ask.path, strings.NewReader(ask.body))
		rec := httptest.NewRecorder()
		p.g.Routes().ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d: %s", ask.path, rec.Code, rec.Body)
		}
		if len(p.ingest.stored) != 1 || strings.Join(p.ingest.stored[0], ",") != "zGcx7tW8q1A" {
			t.Fatalf("%s: written = %v, want the new song", ask.path, p.ingest.stored)
		}
	}
}

// A video several channels made together comes from YouTube with no one
// channel ("CD Media and 2 more", IdoRD7VmZko in the household's own answers),
// so it is written as opening it would write it, not left off the speaker.
func TestACastWritesAVideoOfSeveralChannels(t *testing.T) {
	p := newPanelGateway(drama(1))
	p.g.cast = &fakeCast{}
	body := `{"device_id":"r1-living","items":[{"video_id":"IdoRD7VmZko","title":"Hố Đen","channel":"CD Media and 2 more","duration_s":900}]}`
	rec := httptest.NewRecorder()
	p.g.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/cast/sessions", strings.NewReader(body)))

	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if got := strings.Join(p.ingest.ensured, ","); got != "https://www.youtube.com/watch?v=IdoRD7VmZko" {
		t.Fatalf("opened = %q, want the video's own address", got)
	}
	if len(p.ingest.stored) != 0 {
		t.Fatalf("written with no channel: %v", p.ingest.stored)
	}
}

// Titles as YouTube's panel carried them on 2026-12-10.
func TestEpisodeOf(t *testing.T) {
	cases := []struct {
		title, series string
		episode       int
	}{
		{"[THUYẾT MINH] Cốc Vũ - Tập 02 | Tỉnh Bách Nhiên & Tôn Nghệ Châu", "cốc vũ", 2},
		{"[Phim Hay] ĐIỆP CHIẾN VÔ DANH - TẬP 01💥Phim Hành Động Kháng Chiến", "điệp chiến vô danh", 1},
		{"ĐỊA NGỤC NGẦM - TẬP 02 [Thuyết Minh] | Phim Bộ Hình Sự", "địa ngục ngầm", 2},
		{"Phạt Tội 2 Tập 01 |🚨 Đệ tử rơi lầu bí ẩn", "phạt tội 2", 1},
		{"【Lồng Tiếng】Kinh Hoa Phong Vân | Tập 01 | Phim Cổ Trang", "kinh hoa phong vân", 1},
		{"BLOODY PATH OF LIFE AND DEATH [ DUBBED ] - Episode 1 | Intense", "bloody path of life and death", 1},
		{"Tập 1 - 37 | Người Vợ Toàn Năng Khiến Chồng Say Đắm", "37", 1},
		{"Phim TVB lồng tiếng Điệp Ảnh Truy Kích Phần 3", "phim tvb lồng tiếng điệp ảnh truy kích", 3},
	}
	for _, c := range cases {
		series, n, ok := episodeOf(c.title)
		if !ok || series != c.series || n != c.episode {
			t.Errorf("episodeOf(%q) = %q %d %v, want %q %d", c.title, series, n, ok, c.series, c.episode)
		}
	}
	for _, title := range []string{
		"Dangrangto - 'để dành cho em' Mini-EP (Full Experience)",
		"Hngle - Tìm em ft. Bảo Anh | Official Music Video",
		"Step 3 of the deep dive",
		"STEP 3 OF THE DEEP DIVE",
		"Part 20261210 livestream",
	} {
		if s, n, ok := episodeOf(title); ok {
			t.Errorf("episodeOf(%q) = %q %d, want no episode", title, s, n)
		}
	}
}
