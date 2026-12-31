package api

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
	recsysv1 "github.com/lucnguyen/local-youtube/gen/go/recsys/v1"
)

// viewedCatalog gives each video "v<n>" n views.
type viewedCatalog struct{ fakeCatalog }

func (viewedCatalog) BatchGetVideos(_ context.Context, req *connect.Request[catalogv1.BatchGetVideosRequest]) (*connect.Response[catalogv1.BatchGetVideosResponse], error) {
	var out []*catalogv1.Video
	for _, id := range req.Msg.GetVideoIds() {
		var views int64
		_, _ = fmt.Sscanf(id, "v%d", &views)
		out = append([]*catalogv1.Video{{Id: id, Title: id, ViewCount: views}}, out...)
	}
	return connect.NewResponse(&catalogv1.BatchGetVideosResponse{Videos: out}), nil
}

type askedRecsys struct {
	fakeRecsys
	hours int32
}

func (f *askedRecsys) GetMissed(ctx context.Context, req *connect.Request[recsysv1.GetMissedRequest]) (*connect.Response[recsysv1.GetMissedResponse], error) {
	f.hours = req.Msg.GetWithinHours()
	return f.fakeRecsys.GetMissed(ctx, req)
}

func runMissed(t *testing.T, src agentTools, args string) toolResult {
	t.Helper()
	tool, ok := agentToolNamed(agentRegistry, "missed_videos")
	if !ok {
		t.Fatal("there is no missed_videos")
	}
	return tool.run(context.Background(), agentEnv{src: src}, json.RawMessage(args))
}

func titlesOf(cards []agentCard) string {
	var out []string
	for _, c := range cards {
		out = append(out, c.title())
	}
	return strings.Join(out, " ")
}

// The ten most viewed of 195 missed were all past the first twenty
// (2026-12-31), so the whole list is read before it is sorted.
func TestMissedIsSortedWholeBeforeItIsCut(t *testing.T) {
	var ids []string
	for n := 1; n <= 150; n++ {
		ids = append(ids, fmt.Sprintf("v%d", n))
	}
	recsys := &askedRecsys{fakeRecsys: fakeRecsys{missed: map[string][]string{"u_luc": ids}}}
	g := unionGateway(t, "", recsys, &viewedCatalog{})
	if err := os.WriteFile(filepath.Join(g.configDir, filepath.Base(g.rankingPath())), []byte(`{"missedWindowHours":48}`), 0o644); err != nil {
		t.Fatal(err)
	}
	src := &gatewayAgentTools{g: g, userID: "u_luc"}

	got := runMissed(t, src, `{"order":"popular"}`)
	if want := "v150 v149 v148 v147 v146 v145 v144 v143 v142 v141"; titlesOf(got.Cards) != want {
		t.Errorf("popular = %s", titlesOf(got.Cards))
	}
	if recsys.hours != 48 {
		t.Errorf("looked back %d hours, want the Missed page's 48", recsys.hours)
	}
	if got = runMissed(t, src, `{}`); !strings.HasPrefix(titlesOf(got.Cards), "v1 v2 v3 ") {
		t.Errorf("with no order, not the Missed page's own: %s", titlesOf(got.Cards))
	}
	if !strings.Contains(got.Text, "150") {
		t.Errorf("does not say how many there are: %q", got.Text)
	}
}

func TestNothingMissedIsSaid(t *testing.T) {
	src := &gatewayAgentTools{g: unionGateway(t, "", &fakeRecsys{}, &viewedCatalog{}), userID: "u_luc"}
	if got := runMissed(t, src, `{}`); len(got.Cards) != 0 || !strings.Contains(got.Text, "nothing") {
		t.Errorf("%d cards, %q", len(got.Cards), got.Text)
	}
}

// The page read is the longest there is, so a full one is not a count.
func TestAFullPageOfMissedIsNotCalledATotal(t *testing.T) {
	var ids []string
	for n := 1; n <= maxMissedPageSize+30; n++ {
		ids = append(ids, fmt.Sprintf("v%d", n))
	}
	g := unionGateway(t, "", &fakeRecsys{missed: map[string][]string{"u_luc": ids}}, &viewedCatalog{})
	if got := runMissed(t, &gatewayAgentTools{g: g, userID: "u_luc"}, `{}`); !strings.Contains(got.Text, "at least 200 missed") {
		t.Errorf("%q", got.Text)
	}
}

type rankedRecsys struct {
	fakeRecsys
	limit int32
}

func (f *rankedRecsys) GetMostWatched(_ context.Context, req *connect.Request[recsysv1.GetMostWatchedRequest]) (*connect.Response[recsysv1.GetMostWatchedResponse], error) {
	f.limit = req.Msg.GetLimit()
	return connect.NewResponse(&recsysv1.GetMostWatchedResponse{Videos: []*recsysv1.RankedVideo{{VideoId: "v1", Score: 60}}}), nil
}

// "những bài hát tao hay nghe" was told as today's, over talks and phone
// reviews: 6 of the first 20 most watched were music (2026-12-31).
func TestMostWatchedReadsPastTheTalksToTheSongs(t *testing.T) {
	recsys := &rankedRecsys{}
	src := &gatewayAgentTools{g: unionGateway(t, "", recsys, &viewedCatalog{}), userID: "u_luc"}
	tool, _ := agentToolNamed(agentRegistry, "most_watched")
	ever := tool.run(context.Background(), agentEnv{src: src}, json.RawMessage(`{}`)).Text
	if recsys.limit != 40 || !strings.Contains(ever, "not just today") || !strings.Contains(ever, "only the songs") {
		t.Errorf("asked for %d, said %q", recsys.limit, ever)
	}
	day := tool.run(context.Background(), agentEnv{src: src}, json.RawMessage(`{"since":"2026-12-31"}`)).Text
	if strings.Contains(day, "not just today") {
		t.Errorf("one day's ranking is told as not of that day: %q", day)
	}
}

// With only YouTube's views beside each, the model led with a video of 12M
// views they had watched for a third of the time of another (2026-12-31).
func TestMostWatchedSaysHowLongEachWasWatched(t *testing.T) {
	src := &gatewayAgentTools{g: unionGateway(t, "", &rankedRecsys{}, &viewedCatalog{}), userID: "u_luc"}
	cards, err := src.mostWatched(context.Background(), time.Time{}, time.Time{})
	if err != nil || len(cards) != 1 || cards[0].note != "watched for about 10 min" {
		t.Errorf("%v, %+v", err, cards)
	}
}
