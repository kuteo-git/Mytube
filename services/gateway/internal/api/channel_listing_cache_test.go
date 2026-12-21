package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"

	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
	ingestv1 "github.com/lucnguyen/local-youtube/gen/go/ingest/v1"
	"github.com/lucnguyen/local-youtube/gen/go/ingest/v1/ingestv1connect"
)

// listingIngest counts what YouTube is asked for a channel's two tabs.
type listingIngest struct {
	ingestv1connect.IngestServiceClient
	mu        sync.Mutex
	uploads   int
	playlists int
	fail      error
}

func (i *listingIngest) ListChannelUploads(
	_ context.Context, req *connect.Request[ingestv1.ListChannelUploadsRequest],
) (*connect.Response[ingestv1.ListChannelUploadsResponse], error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.uploads++
	if i.fail != nil {
		return nil, i.fail
	}
	return connect.NewResponse(&ingestv1.ListChannelUploadsResponse{
		Videos:        []*ingestv1.ExternalVideo{{Id: "v-" + req.Msg.GetPageToken(), Title: "Upload"}},
		NextPageToken: "after-" + req.Msg.GetPageToken(),
	}), nil
}

func (i *listingIngest) ListChannelPlaylists(
	_ context.Context, _ *connect.Request[ingestv1.ListChannelPlaylistsRequest],
) (*connect.Response[ingestv1.ListChannelPlaylistsResponse], error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.playlists++
	return connect.NewResponse(&ingestv1.ListChannelPlaylistsResponse{
		Playlists: []*ingestv1.ChannelPlaylist{{Id: "PL1", Title: "Mixes"}},
	}), nil
}

func listingGateway(ingest *listingIngest) (*Gateway, *chartClock) {
	clock := &chartClock{t: time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)}
	catalog := &learningCatalog{channels: map[string]*catalogv1.Channel{
		"UC1": {Id: "UC1", Name: "One", AvatarPath: "avatars/UC1.jpg"},
	}}
	g := &Gateway{logger: discardLogger(), catalog: catalog, ingest: ingest}
	g.channelUploads.now = clock.now
	g.channelPlaylists.now = clock.now
	return g, clock
}

func askTab(t *testing.T, g *Gateway, tab, page string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/channels/UC1/"+tab+"?pageToken="+page, nil)
	req.SetPathValue("id", "UC1")
	rec := httptest.NewRecorder()
	if tab == "videos" {
		g.handleChannelVideos(rec, req)
	} else {
		g.handleChannelPlaylists(rec, req)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("%s page %q: status %d, body %q", tab, page, rec.Code, rec.Body.String())
	}
}

// A channel's page asked YouTube on every open, 185 ms for its videos and
// 124 ms for its playlists, even when it was opened again a moment later.
func TestAChannelOpenedAgainSoonIsNotAskedOfYouTubeAgain(t *testing.T) {
	ingest := &listingIngest{}
	g, clock := listingGateway(ingest)

	askTab(t, g, "videos", "")
	askTab(t, g, "videos", "")
	askTab(t, g, "playlists", "")
	askTab(t, g, "playlists", "")
	if ingest.uploads != 1 || ingest.playlists != 1 {
		t.Fatalf("asked %d uploads and %d playlists, want 1 each", ingest.uploads, ingest.playlists)
	}

	askTab(t, g, "videos", "p2")
	if ingest.uploads != 2 {
		t.Errorf("another page asked %d times in all, want 2", ingest.uploads)
	}

	clock.advance(channelListingTTL + time.Second)
	askTab(t, g, "videos", "")
	askTab(t, g, "playlists", "")
	if ingest.uploads != 3 || ingest.playlists != 2 {
		t.Errorf("after %v asked %d uploads and %d playlists, want 3 and 2", channelListingTTL, ingest.uploads, ingest.playlists)
	}
}

func TestAListingYouTubeRefusedIsAskedForAgain(t *testing.T) {
	ingest := &listingIngest{fail: connect.NewError(connect.CodeUnavailable, errors.New("youtube said no"))}
	g, _ := listingGateway(ingest)

	req := httptest.NewRequest(http.MethodGet, "/api/channels/UC1/videos", nil)
	req.SetPathValue("id", "UC1")
	g.handleChannelVideos(httptest.NewRecorder(), req)

	ingest.fail = nil
	askTab(t, g, "videos", "")
	if ingest.uploads != 2 {
		t.Errorf("asked %d times, want the refusal not kept", ingest.uploads)
	}
}
