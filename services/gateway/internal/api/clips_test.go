package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	clipsv1 "github.com/lucnguyen/local-youtube/gen/go/clips/v1"
	"github.com/lucnguyen/local-youtube/gen/go/clips/v1/clipsv1connect"
)

type clipsService struct {
	clipsv1connect.ClipsServiceClient
	next     *clipsv1.NextRequest
	covers   *clipsv1.CoversRequest
	view     *clipsv1.RecordViewRequest
	reaction *clipsv1.SetReactionRequest
	followed *clipsv1.SetFollowedRequest
	chosen   *clipsv1.ChooseGenresRequest
	regions  []clipsv1.Region
}

func (c *clipsService) Next(_ context.Context, r *connect.Request[clipsv1.NextRequest]) (*connect.Response[clipsv1.NextResponse], error) {
	c.next = r.Msg
	return connect.NewResponse(&clipsv1.NextResponse{Clips: []*clipsv1.Clip{{
		Id: "7", Handle: "kenh", ChannelName: "Kênh", Text: "chữ", Genre: "music", Region: clipsv1.Region_REGION_VN,
		Width: 576, Height: 1024, DurationS: 12.5, Likes: 9, Reaction: clipsv1.Reaction_REACTION_LIKE, Saved: true,
		CaptionLanguage: "en", Plays: 157000, PublishedAt: timestamppb.New(time.Date(2026, 12, 29, 1, 2, 3, 0, time.UTC)),
	}}}), nil
}

func (c *clipsService) Covers(_ context.Context, r *connect.Request[clipsv1.CoversRequest]) (*connect.Response[clipsv1.CoversResponse], error) {
	c.covers = r.Msg
	return connect.NewResponse(&clipsv1.CoversResponse{}), nil
}

func (c *clipsService) RecordView(_ context.Context, r *connect.Request[clipsv1.RecordViewRequest]) (*connect.Response[clipsv1.RecordViewResponse], error) {
	c.view = r.Msg
	if r.Msg.GetClipId() == "gone" {
		return nil, connect.NewError(connect.CodeNotFound, io.EOF)
	}
	return connect.NewResponse(&clipsv1.RecordViewResponse{}), nil
}

func (c *clipsService) SetReaction(_ context.Context, r *connect.Request[clipsv1.SetReactionRequest]) (*connect.Response[clipsv1.SetReactionResponse], error) {
	c.reaction = r.Msg
	return connect.NewResponse(&clipsv1.SetReactionResponse{}), nil
}

func (c *clipsService) SetFollowed(_ context.Context, r *connect.Request[clipsv1.SetFollowedRequest]) (*connect.Response[clipsv1.SetFollowedResponse], error) {
	c.followed = r.Msg
	return connect.NewResponse(&clipsv1.SetFollowedResponse{}), nil
}

func (c *clipsService) ListFollowed(context.Context, *connect.Request[clipsv1.ListFollowedRequest]) (*connect.Response[clipsv1.ListFollowedResponse], error) {
	return connect.NewResponse(&clipsv1.ListFollowedResponse{}), nil
}

func (c *clipsService) ChooseGenres(_ context.Context, r *connect.Request[clipsv1.ChooseGenresRequest]) (*connect.Response[clipsv1.ChooseGenresResponse], error) {
	c.chosen = r.Msg
	return connect.NewResponse(&clipsv1.ChooseGenresResponse{}), nil
}

func (c *clipsService) ListRegions(context.Context, *connect.Request[clipsv1.ListRegionsRequest]) (*connect.Response[clipsv1.ListRegionsResponse], error) {
	return connect.NewResponse(&clipsv1.ListRegionsResponse{Regions: []*clipsv1.RegionChoice{
		{Region: clipsv1.Region_REGION_VN, Chosen: true}, {Region: clipsv1.Region_REGION_KR},
	}}), nil
}

func (c *clipsService) ChooseRegions(_ context.Context, r *connect.Request[clipsv1.ChooseRegionsRequest]) (*connect.Response[clipsv1.ChooseRegionsResponse], error) {
	c.regions = r.Msg.GetRegions()
	if len(c.regions) == 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, io.EOF)
	}
	return connect.NewResponse(&clipsv1.ChooseRegionsResponse{}), nil
}

func askClips(g *Gateway, method, path, body string, headers ...string) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	g.clipRoutes(mux)
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("X-User-Id", "u_test")
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	return w
}

func TestTheNextClipsAsThePhoneReadsThem(t *testing.T) {
	service := &clipsService{}
	w := askClips(&Gateway{logger: discardLogger(), clips: service}, "GET", "/api/clips/next?count=8&have=1,2", "")
	want := `{"clips":[{"id":"7","handle":"kenh","channelName":"Kênh","text":"chữ","genre":"music","region":"vn",` +
		`"width":576,"height":1024,"durationSeconds":12.5,"likes":9,"viewCount":157000,"publishedAt":"2026-12-29T01:02:03Z","reaction":"like","saved":true,"followed":false,` +
		`"captions":{"language":"en","videoId":"clip-7","url":"/media/clip-7/clip.en.vtt","vietnameseUrl":"/media/clip-7/clip.vi-mt.vtt"}}]}`
	if got := strings.TrimSpace(w.Body.String()); w.Code != 200 || got != want {
		t.Fatalf("%d\n got %s\nwant %s", w.Code, got, want)
	}
	if service.next.GetUserId() != "u_test" || service.next.GetCount() != 8 || !slices.Equal(service.next.GetHave(), []string{"1", "2"}) {
		t.Fatalf("asked %v", service.next)
	}
	askClips(&Gateway{logger: discardLogger(), clips: service}, "GET", "/api/clips/next?count=8&have=", "")
	if len(service.next.GetHave()) != 0 {
		t.Fatalf("an empty list is %q", service.next.GetHave())
	}
}

func TestTheCoversOnATelevisionsHome(t *testing.T) {
	service := &clipsService{}
	w := askClips(&Gateway{logger: discardLogger(), clips: service}, "GET", "/api/clips/covers?count=10&keep=3,4", "")
	if got := strings.TrimSpace(w.Body.String()); w.Code != 200 || got != `{"clips":[]}` {
		t.Fatalf("no covers is %d %s", w.Code, got)
	}
	if r := service.covers; r.GetUserId() != "u_test" || r.GetCount() != 10 || !slices.Equal(r.GetKeep(), []string{"3", "4"}) {
		t.Fatalf("asked %v", r)
	}
}

func TestAViewSaysWhetherTheClipWasPicked(t *testing.T) {
	service := &clipsService{}
	g := &Gateway{logger: discardLogger(), clips: service}
	for body, want := range map[string]bool{`{"watchedSeconds": 1, "loops": 0}`: false, `{"watchedSeconds": 1, "loops": 0, "picked": true}`: true} {
		if askClips(g, "POST", "/api/clips/7/view", body); service.view.GetPicked() != want {
			t.Errorf("%s is picked: %v", body, !want)
		}
	}
}

func TestCaptionsAreOfferedInVietnameseOnlyWhenTheyAreNot(t *testing.T) {
	if got := clipCaptions(&clipsv1.Clip{Id: "7"}); got != nil {
		t.Errorf("a clip nobody speaks in has %+v", got)
	}
	if got := clipCaptions(&clipsv1.Clip{Id: "7", CaptionLanguage: "vi"}); got == nil || got.VietnameseURL != "" {
		t.Errorf("a Vietnamese clip has %+v", got)
	}
}

func TestWhatAProfileDoesWithAClip(t *testing.T) {
	service := &clipsService{}
	g := &Gateway{logger: discardLogger(), clips: service}
	for _, call := range []struct {
		method, path, body string
		want               int
	}{
		{"POST", "/api/clips/7/view", `{"watchedSeconds": 4.5, "loops": 2}`, 204},
		{"POST", "/api/clips/gone/view", `{"watchedSeconds": 1, "loops": 0}`, 404},
		{"PUT", "/api/clips/7/reaction", `{"reaction": "dislike"}`, 204},
		{"PUT", "/api/clips/7/reaction", `{"reaction": "meh"}`, 400},
		{"PUT", "/api/clip-channels/ai.day_1", ``, 204},
		{"PUT", "/api/clips/genres", `{"keys": ["tech", "music"]}`, 204},
		{"PUT", "/api/clips/genres", `nonsense`, 400},
		{"PUT", "/api/clips/regions", `{"keys": []}`, 400},
		{"PUT", "/api/clips/regions", `{"keys": ["kr", "cn"]}`, 400},
		{"PUT", "/api/clips/regions", `{"keys": ["kr"]}`, 204},
	} {
		if w := askClips(g, call.method, call.path, call.body); w.Code != call.want {
			t.Errorf("%s %s %s = %d, want %d", call.method, call.path, call.body, w.Code, call.want)
		}
	}
	if service.reaction.GetReaction() != clipsv1.Reaction_REACTION_DISLIKE || service.reaction.GetClipId() != "7" {
		t.Errorf("reaction %v", service.reaction)
	}
	if service.followed.GetHandle() != "ai.day_1" || !service.followed.GetFollowed() {
		t.Errorf("followed %v", service.followed)
	}
	if !slices.Equal(service.chosen.GetKeys(), []string{"tech", "music"}) {
		t.Errorf("chose %v", service.chosen)
	}
	if !slices.Equal(service.regions, []clipsv1.Region{clipsv1.Region_REGION_KR}) {
		t.Errorf("chose %v", service.regions)
	}
	if w := askClips(g, "GET", "/api/clips/regions", ""); strings.TrimSpace(w.Body.String()) !=
		`{"regions":[{"key":"vn","chosen":true},{"key":"kr","chosen":false}]}` {
		t.Errorf("the countries are %s", w.Body)
	}
	if w := askClips(g, "GET", "/api/clip-channels", ""); strings.TrimSpace(w.Body.String()) != `{"channels":[]}` {
		t.Errorf("no channels is %s", w.Body)
	}
}

func TestAClipsBytesPassThroughInRanges(t *testing.T) {
	var asked, rangeAsked string
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked, rangeAsked = r.URL.RequestURI(), r.Header.Get("Range")
		w.Header().Set("Content-Range", "bytes 0-1/9")
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write([]byte("ab"))
	}))
	g := &Gateway{logger: discardLogger(), clipsBaseURL: service.URL}
	w := askClips(g, "GET", "/api/clips/7/file?x=1", "", "Range", "bytes=0-1")
	if w.Code != http.StatusPartialContent || w.Body.String() != "ab" || w.Header().Get("Content-Range") != "bytes 0-1/9" {
		t.Fatalf("%d %q %v", w.Code, w.Body, w.Header())
	}
	if asked != "/media/7.mp4" || rangeAsked != "bytes=0-1" {
		t.Fatalf("asked %s, %s", asked, rangeAsked)
	}
	if askClips(g, "GET", "/api/clips/7/avatar", ""); asked != "/media/7-avatar.jpg" {
		t.Fatalf("asked %s", asked)
	}
	service.Close()
	if w := askClips(g, "GET", "/api/clips/7/cover", ""); w.Code != http.StatusBadGateway {
		t.Fatalf("with the service away: %d", w.Code)
	}
}

func TestEveryRegionHasAWord(t *testing.T) {
	for n, name := range clipsv1.Region_name {
		if clipRegions[clipsv1.Region(n)] == "" && n != 0 {
			t.Errorf("%s has none", name)
		}
	}
}
