package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"

	"connectrpc.com/connect"

	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
	"github.com/lucnguyen/local-youtube/gen/go/catalog/v1/catalogv1connect"
	ingestv1 "github.com/lucnguyen/local-youtube/gen/go/ingest/v1"
	"github.com/lucnguyen/local-youtube/gen/go/ingest/v1/ingestv1connect"
)

// youtubeComments has a video with `has` top-level comments and records the
// most it was asked for each time.
type youtubeComments struct {
	ingestv1connect.IngestServiceClient
	has     int
	refuses bool
	mu      sync.Mutex
	asked   []int32
}

func (y *youtubeComments) askedFor() string {
	y.mu.Lock()
	defer y.mu.Unlock()
	return fmt.Sprint(y.asked)
}

func (y *youtubeComments) FetchComments(
	_ context.Context, req *connect.Request[ingestv1.FetchCommentsRequest],
) (*connect.Response[ingestv1.FetchCommentsResponse], error) {
	y.mu.Lock()
	y.asked = append(y.asked, req.Msg.GetMaxComments())
	refuses := y.refuses
	y.mu.Unlock()
	if refuses {
		return nil, connect.NewError(connect.CodeInternal, errors.New("youtube bot check: this address is refused for now"))
	}
	n := y.has
	if m := int(req.Msg.GetMaxComments()); m > 0 && m < n {
		n = m
	}
	out := make([]*ingestv1.YouTubeComment, n)
	for i := range out {
		out[i] = &ingestv1.YouTubeComment{Id: fmt.Sprintf("c%d", i), Text: "hi"}
	}
	return connect.NewResponse(&ingestv1.FetchCommentsResponse{Comments: out}), nil
}

// heldComments is the catalogue's comments for one video, in the order held.
type heldComments struct {
	catalogv1connect.CatalogServiceClient
	mu    sync.Mutex
	ids   []string
	whole bool
}

func (h *heldComments) ImportComments(
	_ context.Context, req *connect.Request[catalogv1.ImportCommentsRequest],
) (*connect.Response[catalogv1.ImportCommentsResponse], error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	seen := map[string]bool{}
	for _, id := range h.ids {
		seen[id] = true
	}
	var n int32
	for _, c := range req.Msg.GetComments() {
		if !seen[c.GetId()] {
			h.ids = append(h.ids, c.GetId())
			n++
		}
	}
	return connect.NewResponse(&catalogv1.ImportCommentsResponse{Imported: n}), nil
}

func (h *heldComments) ListComments(
	_ context.Context, req *connect.Request[catalogv1.ListCommentsRequest],
) (*connect.Response[catalogv1.ListCommentsResponse], error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	offset, _ := strconv.Atoi(req.Msg.GetPageToken())
	size := int(req.Msg.GetPageSize())
	end := min(offset+size, len(h.ids))
	start := min(offset, end)
	page := make([]*catalogv1.Comment, 0, end-start)
	for _, id := range h.ids[start:end] {
		page = append(page, &catalogv1.Comment{Id: id})
	}
	next := ""
	if len(page) == size {
		next = strconv.Itoa(offset + size)
	}
	return connect.NewResponse(&catalogv1.ListCommentsResponse{
		Comments: page, TotalCount: int32(len(h.ids)), NextPageToken: next, Whole: h.whole,
	}), nil
}

func listComments(t *testing.T, g *Gateway, query string) commentsResponse {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/videos/v/comments?"+query, nil)
	req.SetPathValue("id", "v")
	rec := httptest.NewRecorder()
	g.handleListComments(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var body commentsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body
}

func commentSpan(cs []commentDTO) string {
	if len(cs) == 0 {
		return ""
	}
	return cs[0].ID + ".." + cs[len(cs)-1].ID
}

// A video with 60,000 comments was read whole on opening, for minutes, and
// every client gave up first: the comments never showed.
func TestOpeningCommentsReadsOnlyTheFirstTwentyFromYouTube(t *testing.T) {
	yt := &youtubeComments{has: 60000}
	g := &Gateway{logger: discardLogger(), ingest: yt, catalog: &heldComments{}}

	req := httptest.NewRequest(http.MethodPost, "/api/videos/v/comments/fetch", nil)
	req.SetPathValue("id", "v")
	g.handleFetchComments(httptest.NewRecorder(), req)

	if yt.askedFor() != "[20]" {
		t.Fatalf("asked YouTube for %v, want [20]", yt.askedFor())
	}
	if got := listComments(t, g, "pageSize=20"); commentSpan(got.Comments) != "c0..c19" || got.NextPageToken != "20" || got.Complete {
		t.Fatalf("first page %s, next %q, complete %v", commentSpan(got.Comments), got.NextPageToken, got.Complete)
	}
}

// Through the proxy a page took 18-38 s to read from YouTube: read only once
// it was scrolled to, every page stood empty that long.
func TestThePageAfterTheOneShownIsReadBeforeItIsScrolledTo(t *testing.T) {
	yt := &youtubeComments{has: 60000}
	g := &Gateway{logger: discardLogger(), ingest: yt, catalog: &heldComments{ids: firstIDs(20)}}

	listComments(t, g, "pageSize=20")
	g.comments.ahead.Wait()
	if yt.askedFor() != "[80]" {
		t.Fatalf("asked YouTube for %v, want [80]", yt.askedFor())
	}
	for _, page := range []string{"20", "40"} {
		listComments(t, g, "pageSize=20&pageToken="+page)
	}
	g.comments.ahead.Wait()
	if yt.askedFor() != "[80]" {
		t.Fatalf("pages already read ahead asked YouTube again: %v", yt.askedFor())
	}
	if got := listComments(t, g, "pageSize=20&pageToken=60"); commentSpan(got.Comments) != "c60..c79" {
		t.Fatalf("fourth page %s", commentSpan(got.Comments))
	}
	g.comments.ahead.Wait()
	if yt.askedFor() != "[80 140]" {
		t.Fatalf("asked YouTube for %v, want [80 140]", yt.askedFor())
	}
}

func TestScrollingPastWhatIsHeldReadsTheNextPageFromYouTube(t *testing.T) {
	yt := &youtubeComments{has: 60000}
	g := &Gateway{logger: discardLogger(), ingest: yt, catalog: &heldComments{ids: firstIDs(20)}}

	got := listComments(t, g, "pageSize=20&pageToken=20")
	if commentSpan(got.Comments) != "c20..c39" || got.NextPageToken != "40" {
		t.Fatalf("second page %s, next %q", commentSpan(got.Comments), got.NextPageToken)
	}
	g.comments.ahead.Wait()
	if yt.askedFor() != "[40 100]" {
		t.Fatalf("asked YouTube for %v, want [40 100]: the page, then ahead of it", yt.askedFor())
	}
	listComments(t, g, "pageSize=20&pageToken=20")
	g.comments.ahead.Wait()
	if yt.askedFor() != "[40 100]" {
		t.Fatalf("a page already held asked YouTube again: %v", yt.askedFor())
	}
}

func TestTheLastPageEndsTheListAndYouTubeIsNotAskedAgain(t *testing.T) {
	yt := &youtubeComments{has: 30}
	g := &Gateway{logger: discardLogger(), ingest: yt, catalog: &heldComments{ids: firstIDs(20)}}

	got := listComments(t, g, "pageSize=20&pageToken=20")
	if commentSpan(got.Comments) != "c20..c29" || got.NextPageToken != "" || !got.Complete {
		t.Fatalf("last page %s, next %q, complete %v", commentSpan(got.Comments), got.NextPageToken, got.Complete)
	}
	listComments(t, g, "pageSize=20&pageToken=40")
	g.comments.ahead.Wait()
	if yt.askedFor() != "[40]" {
		t.Fatalf("asked YouTube again after it ran out: %v", yt.askedFor())
	}
}

func TestCommentsImportedWholeBeforePagingNeverAskYouTube(t *testing.T) {
	yt := &youtubeComments{has: 60000}
	g := &Gateway{logger: discardLogger(), ingest: yt, catalog: &heldComments{ids: firstIDs(25), whole: true}}

	if got := listComments(t, g, "pageSize=20&pageToken=20"); commentSpan(got.Comments) != "c20..c24" || got.NextPageToken != "" || !got.Complete {
		t.Fatalf("got %s, next %q", commentSpan(got.Comments), got.NextPageToken)
	}
	g.comments.ahead.Wait()
	if yt.askedFor() != "[]" {
		t.Fatalf("asked YouTube for %v", yt.askedFor())
	}
}

func TestNewestFirstPagesOnlyWhatIsHeld(t *testing.T) {
	yt := &youtubeComments{has: 60000}
	g := &Gateway{logger: discardLogger(), ingest: yt, catalog: &heldComments{ids: firstIDs(20)}}

	listComments(t, g, "sort=newest&pageSize=20&pageToken=20")
	g.comments.ahead.Wait()
	if yt.askedFor() != "[]" {
		t.Fatalf("asked YouTube for %v", yt.askedFor())
	}
}

func firstIDs(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("c%d", i)
	}
	return out
}

// A refusal halfway down is not the end of the comments: said as the end, the
// list stopped for good over something that lifts in two minutes.
func TestARefusalWhileScrollingSaysSoRatherThanEndingTheList(t *testing.T) {
	yt := &youtubeComments{has: 60000, refuses: true}
	g := &Gateway{logger: discardLogger(), ingest: yt, catalog: &heldComments{ids: firstIDs(20)}}

	got := listComments(t, g, "pageSize=20&pageToken=20")
	g.comments.ahead.Wait()
	if !got.Unavailable || got.Complete {
		t.Fatalf("unavailable %v, complete %v: want unavailable and not complete", got.Unavailable, got.Complete)
	}
	yt.mu.Lock()
	yt.refuses = false
	yt.mu.Unlock()
	if got := listComments(t, g, "pageSize=20&pageToken=20"); commentSpan(got.Comments) != "c20..c39" || got.Unavailable {
		t.Fatalf("asked again: %s, unavailable %v", commentSpan(got.Comments), got.Unavailable)
	}
}
