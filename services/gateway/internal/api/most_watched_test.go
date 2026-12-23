package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
	"github.com/lucnguyen/local-youtube/gen/go/catalog/v1/catalogv1connect"
)

type watchedChannels struct {
	catalogv1connect.CatalogServiceClient
	asked *catalogv1.ListMostWatchedChannelsRequest
}

func (w *watchedChannels) ListMostWatchedChannels(
	_ context.Context, req *connect.Request[catalogv1.ListMostWatchedChannelsRequest],
) (*connect.Response[catalogv1.ListMostWatchedChannelsResponse], error) {
	w.asked = req.Msg
	return connect.NewResponse(&catalogv1.ListMostWatchedChannelsResponse{Channels: []*catalogv1.WatchedChannel{
		{Channel: &catalogv1.Channel{Id: "UC1", Name: "Thuy Nga", AvatarPath: "avatars/UC1.jpg", SubscriberCount: 7110000}, VideosWatched: 10, HasNew: true},
		{Channel: &catalogv1.Channel{Id: "UC2", Name: "THVL Phim"}, VideosWatched: 4},
	}}), nil
}

type mostWatchedBody struct {
	Channels []struct {
		ID              string `json:"id"`
		Name            string `json:"name"`
		AvatarPath      string `json:"avatarPath"`
		SubscriberCount int64  `json:"subscriberCount"`
		VideosWatched   int32  `json:"videosWatched"`
		HasNew          bool   `json:"hasNew"`
	} `json:"channels"`
}

func askMostWatched(t *testing.T, g *Gateway, query string) mostWatchedBody {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/channels/most-watched?"+query, nil)
	req.Header.Set("X-User-Id", "u_lm")
	rec := httptest.NewRecorder()
	g.handleMostWatchedChannels(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var body mostWatchedBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body
}

func TestMostWatchedChannelsAreTheCallersWithWhetherEachHasNew(t *testing.T) {
	cat := &watchedChannels{}
	g := &Gateway{logger: discardLogger(), catalog: cat}

	body := askMostWatched(t, g, "days=30&limit=12")

	if cat.asked.GetUserId() != "u_lm" || cat.asked.GetDays() != 30 || cat.asked.GetLimit() != 12 {
		t.Fatalf("asked the catalogue %+v", cat.asked)
	}
	if len(body.Channels) != 2 {
		t.Fatalf("got %d channels", len(body.Channels))
	}
	first, second := body.Channels[0], body.Channels[1]
	if first.ID != "UC1" || first.Name != "Thuy Nga" || first.AvatarPath != "avatars/UC1.jpg" ||
		first.SubscriberCount != 7110000 || first.VideosWatched != 10 || !first.HasNew {
		t.Errorf("first %+v", first)
	}
	if second.ID != "UC2" || second.HasNew || second.VideosWatched != 4 {
		t.Errorf("second %+v", second)
	}
}

// The catalogue fills an unset window; a query that says nothing sends zeros
// rather than the gateway's own guess at the shelf's numbers.
func TestMostWatchedChannelsLeavesAnUnsetWindowToTheCatalogue(t *testing.T) {
	cat := &watchedChannels{}
	g := &Gateway{logger: discardLogger(), catalog: cat}

	askMostWatched(t, g, "days=soon")

	if cat.asked.GetDays() != 0 || cat.asked.GetLimit() != 0 {
		t.Fatalf("asked the catalogue %+v", cat.asked)
	}
}

// The television counts "the last 15 days" from it; without it a history row
// is a video with no when.
func TestAHistoryRowSaysWhenItWasLastWatched(t *testing.T) {
	at := time.Date(2026, 12, 22, 8, 50, 8, 0, time.UTC)
	dto := toVideoDTO(&catalogv1.Video{
		Id:        "v",
		UserState: &catalogv1.VideoUserState{WatchProgress: 0.4, LastWatchedAt: timestamppb.New(at)},
	})

	raw, err := json.Marshal(dto)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		UserState struct {
			LastWatchedAt string `json:"lastWatchedAt"`
		} `json:"userState"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.UserState.LastWatchedAt != "2026-12-22T08:50:08Z" {
		t.Fatalf("lastWatchedAt %q in %s", got.UserState.LastWatchedAt, raw)
	}
}

// A row saved for later but never watched has no watch time, and says so by
// leaving the field out rather than sending 1970.
func TestAVideoNeverWatchedSendsNoWatchTime(t *testing.T) {
	dto := toVideoDTO(&catalogv1.Video{Id: "v", UserState: &catalogv1.VideoUserState{InWatchLater: true}})
	raw, _ := json.Marshal(dto)
	var got struct {
		UserState map[string]any `json:"userState"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if _, present := got.UserState["lastWatchedAt"]; present {
		t.Fatalf("an unwatched row sent a watch time: %s", raw)
	}
}
