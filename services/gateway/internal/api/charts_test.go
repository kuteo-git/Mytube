package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"

	ingestv1 "github.com/lucnguyen/local-youtube/gen/go/ingest/v1"
	"github.com/lucnguyen/local-youtube/gen/go/ingest/v1/ingestv1connect"
)

// chartIngest answers ListPlaylistVideos with whatever order the test has set,
// split into pages of pageSize, and counts the requests.
type chartIngest struct {
	ingestv1connect.IngestServiceClient
	mu       sync.Mutex
	order    []string
	pageSize int
	fail     error
	asked    atomic.Int32
	playlist string
	gate     chan struct{}
}

func (i *chartIngest) set(ids ...string) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.order = ids
}

func (i *chartIngest) ListPlaylistVideos(
	_ context.Context, req *connect.Request[ingestv1.ListPlaylistVideosRequest],
) (*connect.Response[ingestv1.ListPlaylistVideosResponse], error) {
	i.asked.Add(1)
	if i.gate != nil {
		<-i.gate
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	i.playlist = req.Msg.GetPlaylistId()
	if i.fail != nil {
		return nil, i.fail
	}
	size := i.pageSize
	if size == 0 {
		size = len(i.order) + 1
	}
	start := 0
	if tok := req.Msg.GetPageToken(); tok != "" {
		start = int(tok[0] - '0')
	}
	end := min(start+size, len(i.order))
	videos := []*ingestv1.ExternalVideo{}
	for _, id := range i.order[start:end] {
		videos = append(videos, &ingestv1.ExternalVideo{
			Id: id, Title: "Song " + id, ChannelName: "Artist " + id,
			SourceUrl: "https://www.youtube.com/watch?v=" + id,
		})
	}
	next := ""
	if end < len(i.order) {
		next = string(rune('0' + end))
	}
	title := ""
	if start == 0 {
		title = "Top 100 Music Videos Vietnam"
	}
	return connect.NewResponse(&ingestv1.ListPlaylistVideosResponse{Title: title, Videos: videos, NextPageToken: next}), nil
}

type chartClock struct{ t time.Time }

func (c *chartClock) now() time.Time          { return c.t }
func (c *chartClock) advance(d time.Duration) { c.t = c.t.Add(d) }

func newChartGateway(t *testing.T, ingest *chartIngest, dir string) (*Gateway, *chartClock) {
	t.Helper()
	clock := &chartClock{t: time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)}
	store := newChartStore(dir, discardLogger())
	store.now = clock.now
	return &Gateway{logger: discardLogger(), ingest: ingest, charts: store}, clock
}

func getChart(t *testing.T, g *Gateway, path, chartName string) (int, chartDTO) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.SetPathValue("chart", chartName)
	rec := httptest.NewRecorder()
	g.handleChart(rec, req)
	var body chartDTO
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("unmarshal %q: %v", rec.Body.String(), err)
		}
	}
	return rec.Code, body
}

// refreshedChart reads a chart gone stale, lets the refresh it started behind
// the answer land, and reads it again.
func refreshedChart(t *testing.T, g *Gateway, path, chartName string) (int, chartDTO) {
	t.Helper()
	getChart(t, g, path, chartName)
	g.charts.behind.Wait()
	return getChart(t, g, path, chartName)
}

type rankRow struct {
	id       string
	rank     int
	previous int
}

func ranksOf(body chartDTO) []rankRow {
	out := []rankRow{}
	for _, e := range body.Entries {
		out = append(out, rankRow{e.Video.ID, e.Rank, e.PreviousRank})
	}
	return out
}

func assertRanks(t *testing.T, body chartDTO, want ...rankRow) {
	t.Helper()
	got := ranksOf(body)
	if len(got) != len(want) {
		t.Fatalf("entries = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("entries = %+v, want %+v", got, want)
		}
	}
}

func TestChartFirstReadHasRanksAndNoMovement(t *testing.T) {
	ingest := &chartIngest{}
	ingest.set("a", "b", "c")
	g, _ := newChartGateway(t, ingest, t.TempDir())

	code, body := getChart(t, g, "/api/charts/top-videos?region=vn", "top-videos")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	if ingest.playlist != "PL4fGSI1pDJn4FPCRZtojwqQro5GPY6cuV" {
		t.Errorf("playlist asked = %q, want the Vietnam top videos playlist", ingest.playlist)
	}
	if body.HasPrevious {
		t.Error("a chart seen for the first time has nothing to have moved from")
	}
	assertRanks(t, body, rankRow{"a", 1, 0}, rankRow{"b", 2, 0}, rankRow{"c", 3, 0})
	if body.Title != "Top 100 Music Videos Vietnam" || body.Chart != "top-videos" || body.Region != "vn" {
		t.Errorf("header = %q %q %q", body.Title, body.Chart, body.Region)
	}
	if body.CheckedAt != "2026-12-10T08:00:00Z" {
		t.Errorf("checkedAt = %q", body.CheckedAt)
	}
	if v := body.Entries[0].Video; v.Title != "Song a" || v.SourceURL != "https://www.youtube.com/watch?v=a" {
		t.Errorf("first video = %+v", v)
	}
}

func TestChartRegionDefaultsToVietnamAndGlobalIsItsOwnPlaylist(t *testing.T) {
	ingest := &chartIngest{}
	ingest.set("a")
	g, _ := newChartGateway(t, ingest, t.TempDir())

	getChart(t, g, "/api/charts/top-songs", "top-songs")
	if ingest.playlist != "PL4fGSI1pDJn4bRKr6tjRWaGlqRg_zY_is" {
		t.Errorf("no region asked %q, want the Vietnam top songs playlist", ingest.playlist)
	}
	getChart(t, g, "/api/charts/daily-videos?region=global", "daily-videos")
	if ingest.playlist != "PL4fGSI1pDJn6t3TXLGiiJdD-sZbrG3tG0" {
		t.Errorf("global daily asked %q", ingest.playlist)
	}
}

func TestChartUnitedStatesIsItsOwnPlaylist(t *testing.T) {
	ingest := &chartIngest{}
	ingest.set("a")
	g, _ := newChartGateway(t, ingest, t.TempDir())

	for _, c := range []struct{ path, name, playlist string }{
		{"/api/charts/top-videos?region=us", "top-videos", "PL4fGSI1pDJn69On1f-8NAvX_CYlx7QyZc"},
		{"/api/charts/daily-videos?region=us", "daily-videos", "PL4fGSI1pDJn61unMfmrUSz68RT8IFFnks"},
		{"/api/charts/top-songs?region=us", "top-songs", "PL4fGSI1pDJn6O1LS0XSdF3RyO0Rq_LDeI"},
	} {
		if code, _ := getChart(t, g, c.path, c.name); code != http.StatusOK {
			t.Errorf("%s status = %d, want 200", c.path, code)
		}
		if ingest.playlist != c.playlist {
			t.Errorf("%s asked %q, want %q", c.path, ingest.playlist, c.playlist)
		}
	}
}

func TestChartUnknownChartOrRegionIsNotFoundWithoutAskingUpstream(t *testing.T) {
	ingest := &chartIngest{}
	ingest.set("a")
	g, _ := newChartGateway(t, ingest, t.TempDir())

	for _, c := range []struct{ path, name string }{
		{"/api/charts/top-artists", "top-artists"},
		{"/api/charts/top-videos?region=kr", "top-videos"},
	} {
		if code, _ := getChart(t, g, c.path, c.name); code != http.StatusNotFound {
			t.Errorf("%s status = %d, want 404", c.path, code)
		}
	}
	if n := ingest.asked.Load(); n != 0 {
		t.Errorf("upstream asked %d times for charts that do not exist", n)
	}
}

func TestChartIsServedFromTheKeptCopyWhileFresh(t *testing.T) {
	ingest := &chartIngest{}
	ingest.set("a", "b")
	g, clock := newChartGateway(t, ingest, t.TempDir())

	getChart(t, g, "/api/charts/top-videos", "top-videos")
	clock.advance(chartTTL - time.Minute)
	ingest.set("b", "a")
	_, body := getChart(t, g, "/api/charts/top-videos", "top-videos")

	if n := ingest.asked.Load(); n != 1 {
		t.Errorf("upstream asked %d times inside the TTL, want 1", n)
	}
	assertRanks(t, body, rankRow{"a", 1, 0}, rankRow{"b", 2, 0})
}

// A chart gone stale was a 1.9 s wait for whoever opened it first: the kept
// one is shown at once and the new one is fetched behind it.
func TestChartGoneStaleIsShownAtOnceAndRefreshedBehind(t *testing.T) {
	ingest := &chartIngest{}
	ingest.set("a", "b")
	g, clock := newChartGateway(t, ingest, t.TempDir())
	getChart(t, g, "/api/charts/top-videos", "top-videos")

	clock.advance(chartTTL)
	ingest.set("b", "a")
	ingest.gate = make(chan struct{})
	answered := make(chan chartDTO, 1)
	go func() {
		_, body := getChart(t, g, "/api/charts/top-videos", "top-videos")
		answered <- body
	}()
	select {
	case body := <-answered:
		assertRanks(t, body, rankRow{"a", 1, 0}, rankRow{"b", 2, 0})
	case <-time.After(2 * time.Second):
		t.Fatal("the stale chart waited for upstream")
	}

	close(ingest.gate)
	g.charts.behind.Wait()
	_, body := getChart(t, g, "/api/charts/top-videos", "top-videos")
	assertRanks(t, body, rankRow{"b", 1, 2}, rankRow{"a", 2, 1})
	if n := ingest.asked.Load(); n != 2 {
		t.Errorf("upstream asked %d times, want 2", n)
	}
}

func TestChartMovementIsAgainstThePreviousDifferentOrder(t *testing.T) {
	ingest := &chartIngest{}
	ingest.set("a", "b", "c")
	g, clock := newChartGateway(t, ingest, t.TempDir())
	getChart(t, g, "/api/charts/top-videos", "top-videos")

	// The chart changes: c climbs to the top, b drops off, d is new.
	clock.advance(chartTTL)
	ingest.set("c", "a", "d")
	_, body := refreshedChart(t, g, "/api/charts/top-videos", "top-videos")
	if !body.HasPrevious {
		t.Fatal("a changed chart has a previous order")
	}
	assertRanks(t, body, rankRow{"c", 1, 3}, rankRow{"a", 2, 1}, rankRow{"d", 3, 0})

	// Refreshed again with no change upstream: the movement must survive, not
	// collapse into "no change" against a copy of itself.
	clock.advance(chartTTL)
	_, body = refreshedChart(t, g, "/api/charts/top-videos", "top-videos")
	if n := ingest.asked.Load(); n != 3 {
		t.Fatalf("upstream asked %d times, want 3", n)
	}
	assertRanks(t, body, rankRow{"c", 1, 3}, rankRow{"a", 2, 1}, rankRow{"d", 3, 0})
	if body.CheckedAt != "2026-12-10T20:00:00Z" {
		t.Errorf("checkedAt = %q, want the latest confirmation", body.CheckedAt)
	}
}

func TestChartReadsEveryPageAndDropsRepeats(t *testing.T) {
	ingest := &chartIngest{pageSize: 2}
	ingest.set("a", "b", "a", "c", "d")
	g, _ := newChartGateway(t, ingest, t.TempDir())

	_, body := getChart(t, g, "/api/charts/top-videos", "top-videos")
	assertRanks(t, body, rankRow{"a", 1, 0}, rankRow{"b", 2, 0}, rankRow{"c", 3, 0}, rankRow{"d", 4, 0})
	if body.Title != "Top 100 Music Videos Vietnam" {
		t.Errorf("title = %q, want the first page's", body.Title)
	}
}

func TestChartStopsAtAHundredRows(t *testing.T) {
	ids := []string{}
	for i := range 150 {
		ids = append(ids, string(rune(0x4e00+i)))
	}
	ingest := &chartIngest{}
	ingest.set(ids...)
	g, _ := newChartGateway(t, ingest, t.TempDir())

	_, body := getChart(t, g, "/api/charts/top-videos", "top-videos")
	if len(body.Entries) != 100 || body.Entries[99].Rank != 100 {
		t.Fatalf("entries = %d, want 100", len(body.Entries))
	}
}

func TestChartRefreshFailureServesTheKeptChart(t *testing.T) {
	ingest := &chartIngest{}
	ingest.set("a", "b")
	g, clock := newChartGateway(t, ingest, t.TempDir())
	getChart(t, g, "/api/charts/top-videos", "top-videos")

	clock.advance(chartTTL)
	ingest.fail = connect.NewError(connect.CodeUnavailable, errors.New("youtube said no"))
	code, body := getChart(t, g, "/api/charts/top-videos", "top-videos")
	if code != http.StatusOK {
		t.Fatalf("status = %d, want the kept chart", code)
	}
	assertRanks(t, body, rankRow{"a", 1, 0}, rankRow{"b", 2, 0})
	if body.CheckedAt != "2026-12-10T08:00:00Z" {
		t.Errorf("checkedAt = %q, want when it was really last checked", body.CheckedAt)
	}

	// Upstream back: the next read refreshes rather than trusting the stale copy.
	g.charts.behind.Wait()
	ingest.fail = nil
	ingest.set("b", "a")
	_, body = refreshedChart(t, g, "/api/charts/top-videos", "top-videos")
	assertRanks(t, body, rankRow{"b", 1, 2}, rankRow{"a", 2, 1})
}

func TestChartNeverFetchedFailsLoudly(t *testing.T) {
	ingest := &chartIngest{fail: connect.NewError(connect.CodeUnavailable, errors.New("ingest down"))}
	g, _ := newChartGateway(t, ingest, t.TempDir())

	if code, _ := getChart(t, g, "/api/charts/top-videos", "top-videos"); code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", code)
	}
}

func TestChartEmptyPlaylistIsAFailureNotAnEmptyChart(t *testing.T) {
	ingest := &chartIngest{}
	ingest.set()
	g, clock := newChartGateway(t, ingest, t.TempDir())

	if code, _ := getChart(t, g, "/api/charts/top-videos", "top-videos"); code != http.StatusBadGateway {
		t.Errorf("status = %d, want 502", code)
	}

	// Nor may an empty answer replace a chart that was kept.
	ingest.set("a")
	getChart(t, g, "/api/charts/top-videos", "top-videos")
	clock.advance(chartTTL)
	ingest.set()
	code, body := getChart(t, g, "/api/charts/top-videos", "top-videos")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	assertRanks(t, body, rankRow{"a", 1, 0})
}

func TestChartSurvivesAGatewayRestart(t *testing.T) {
	dir := t.TempDir()
	ingest := &chartIngest{}
	ingest.set("a", "b")
	g, clock := newChartGateway(t, ingest, dir)
	getChart(t, g, "/api/charts/top-videos", "top-videos")
	clock.advance(chartTTL)
	ingest.set("b", "a")
	refreshedChart(t, g, "/api/charts/top-videos", "top-videos")

	restarted, later := newChartGateway(t, ingest, dir)
	later.t = clock.t.Add(time.Hour)
	_, body := getChart(t, restarted, "/api/charts/top-videos", "top-videos")
	if n := ingest.asked.Load(); n != 2 {
		t.Errorf("upstream asked %d times, want the restarted gateway to use the kept copy", n)
	}
	assertRanks(t, body, rankRow{"b", 1, 2}, rankRow{"a", 2, 1})
}

func TestChartConcurrentReadsAskUpstreamOnce(t *testing.T) {
	ingest := &chartIngest{gate: make(chan struct{})}
	ingest.set("a")
	g, _ := newChartGateway(t, ingest, t.TempDir())

	var wg sync.WaitGroup
	codes := make([]int, 8)
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i], _ = getChart(t, g, "/api/charts/top-videos", "top-videos")
		}()
	}
	for ingest.asked.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond)
	close(ingest.gate)
	wg.Wait()

	for i, c := range codes {
		if c != http.StatusOK {
			t.Errorf("reader %d status = %d", i, c)
		}
	}
	if n := ingest.asked.Load(); n != 1 {
		t.Errorf("upstream asked %d times by eight readers at once, want 1", n)
	}
}
