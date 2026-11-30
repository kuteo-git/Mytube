package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"

	ingestv1 "github.com/lucnguyen/local-youtube/gen/go/ingest/v1"
	"github.com/lucnguyen/local-youtube/gen/go/ingest/v1/ingestv1connect"
)

// playlistIngest answers the two playlist listings from fixed data and records
// what it was asked, so the test can check the channel and page token reach the
// ingest service unchanged.
type playlistIngest struct {
	ingestv1connect.IngestServiceClient
	channelAsked  string
	pageToken     string
	playlistAsked string
}

func (i *playlistIngest) ListChannelPlaylists(
	_ context.Context, req *connect.Request[ingestv1.ListChannelPlaylistsRequest],
) (*connect.Response[ingestv1.ListChannelPlaylistsResponse], error) {
	i.channelAsked = req.Msg.GetChannel()
	i.pageToken = req.Msg.GetPageToken()
	return connect.NewResponse(&ingestv1.ListChannelPlaylistsResponse{
		Playlists: []*ingestv1.ChannelPlaylist{
			{Id: "PL_retro", Title: "Retro Tech", ThumbnailUrl: "https://img/retro.jpg", VideoCount: 6},
			// A playlist whose count YouTube omitted: it must come back zero, not
			// an invented number.
			{Id: "PL_live", Title: "Live Streams!", ThumbnailUrl: "https://img/live.jpg"},
		},
		NextPageToken: "next-playlists",
	}), nil
}

func (i *playlistIngest) ListPlaylistVideos(
	_ context.Context, req *connect.Request[ingestv1.ListPlaylistVideosRequest],
) (*connect.Response[ingestv1.ListPlaylistVideosResponse], error) {
	i.playlistAsked = req.Msg.GetPlaylistId()
	return connect.NewResponse(&ingestv1.ListPlaylistVideosResponse{
		Title: "Retro Tech",
		Videos: []*ingestv1.ExternalVideo{
			{Id: "v1", Title: "Game Boy", ThumbnailUrl: "https://img/v1.jpg", InLibrary: true},
		},
		NextPageToken: "next-videos",
	}), nil
}

func TestChannelPlaylistsAreListed(t *testing.T) {
	ingest := &playlistIngest{}
	g := &Gateway{logger: discardLogger(), ingest: ingest}

	req := httptest.NewRequest(http.MethodGet, "/api/channels/UC123/playlists?pageToken=p1", nil)
	req.SetPathValue("id", "UC123")
	rec := httptest.NewRecorder()
	g.handleChannelPlaylists(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %q", rec.Code, rec.Body.String())
	}
	if ingest.channelAsked != "UC123" {
		t.Errorf("channel asked = %q, want UC123", ingest.channelAsked)
	}
	if ingest.pageToken != "p1" {
		t.Errorf("page token = %q, want p1", ingest.pageToken)
	}

	var body struct {
		Playlists     []channelPlaylistDTO `json:"playlists"`
		NextPageToken string               `json:"nextPageToken"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal %q: %v", rec.Body.String(), err)
	}
	if len(body.Playlists) != 2 {
		t.Fatalf("got %d playlists, want 2", len(body.Playlists))
	}
	if body.Playlists[0] != (channelPlaylistDTO{ID: "PL_retro", Title: "Retro Tech", ThumbnailURL: "https://img/retro.jpg", VideoCount: 6}) {
		t.Errorf("playlist[0] = %+v", body.Playlists[0])
	}
	if body.Playlists[1].VideoCount != 0 {
		t.Errorf("missing count should be zero, got %d", body.Playlists[1].VideoCount)
	}
	if body.NextPageToken != "next-playlists" {
		t.Errorf("nextPageToken = %q", body.NextPageToken)
	}
}

func TestOpeningAChannelPlaylistListsItsVideos(t *testing.T) {
	ingest := &playlistIngest{}
	g := &Gateway{logger: discardLogger(), ingest: ingest}

	req := httptest.NewRequest(http.MethodGet, "/api/channels/UC123/playlists/PL_retro/videos", nil)
	req.SetPathValue("id", "UC123")
	req.SetPathValue("playlistId", "PL_retro")
	rec := httptest.NewRecorder()
	g.handleChannelPlaylistVideos(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %q", rec.Code, rec.Body.String())
	}
	// Only the playlist id is needed to read it; the channel id in the path is
	// context, not a second lookup.
	if ingest.playlistAsked != "PL_retro" {
		t.Errorf("playlist asked = %q, want PL_retro", ingest.playlistAsked)
	}

	var body struct {
		Title         string             `json:"title"`
		Videos        []externalVideoDTO `json:"videos"`
		NextPageToken string             `json:"nextPageToken"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal %q: %v", rec.Body.String(), err)
	}
	if body.Title != "Retro Tech" {
		t.Errorf("title = %q", body.Title)
	}
	if len(body.Videos) != 1 || body.Videos[0].ID != "v1" || !body.Videos[0].InLibrary {
		t.Errorf("videos = %+v", body.Videos)
	}
	if body.NextPageToken != "next-videos" {
		t.Errorf("nextPageToken = %q", body.NextPageToken)
	}
}
