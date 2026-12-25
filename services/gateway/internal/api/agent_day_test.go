package api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
)

// What a grandmother asked on 2026-12-24: to carry on with her series, and
// what she had watched the day before.

func seriesPart(id, title string, fraction float32, at time.Time) *catalogv1.Video {
	v := historyVideo(id, 2700, fraction, at)
	v.Title = title
	return v
}

func TestASeriesIsOneThingBeingWatchedAtItsLatest(t *testing.T) {
	history := []*catalogv1.Video{
		seriesPart("e20", "THAM VỌNG GIÀU SANG Tập 20 | Phim truyền hình", 0.45, watchNow.Add(-days(1))),
		seriesPart("e47", "THAM VỌNG GIÀU SANG Tập 47 Cuối | Phim truyền hình", 0.43, watchNow.Add(-days(1)-time.Hour)),
		seriesPart("e43", "THAM VỌNG GIÀU SANG Tập 43 | Phim truyền hình", 0.40, watchNow.Add(-days(1)-2*time.Hour)),
		seriesPart("h2", "HỒNG NHAN LOẠN THẾ Tập 2 | PHIM TRUYỆN VIỆT NAM", 0.2, watchNow.Add(-days(2))),
		seriesPart("doc", "Sài Gòn xưa", 0.2, watchNow.Add(-days(3))),
	}
	if got := agentIDs(latestOfEach(continuingVideos(history, watchNow, ""))); got != "e20,h2,doc" {
		t.Fatalf("one episode of each series, the latest: %s", got)
	}
}

func TestTheNextEpisodeComesBeforeWhatWasLeftEarlier(t *testing.T) {
	left := seriesPart("e47", "THAM VỌNG GIÀU SANG Tập 47 Cuối | Phim", 0.43, watchNow.Add(-days(1)))
	done := seriesPart("e25", "THAM VỌNG GIÀU SANG Tập 25 | Phim", 1, watchNow.Add(-time.Hour))
	other := seriesPart("doc", "Sài Gòn xưa", 0.2, watchNow.Add(-2*time.Hour))
	next := noted(agentVideo(sourceLibrary, "e26", "THAM VỌNG GIÀU SANG Tập 26 | Phim"),
		watchNote{kind: watchNextPart, of: done.GetTitle(), at: done.GetUserState().GetLastWatchedAt().AsTime()}, watchNow)
	cards := append(continuingVideos([]*catalogv1.Video{other, left}, watchNow, ""), next)
	if got := agentIDs(latestOfEach(cards)); got != "e26,doc" {
		t.Fatalf("the episode after the one just finished leads its series: %s", got)
	}
}

func TestTheLastEpisodeFollowsTheOneBeforeIt(t *testing.T) {
	if !isNextPart("THAM VỌNG GIÀU SANG Tập 46 | Phim truyền hình", "THAM VỌNG GIÀU SANG Tập 47 Cuối | Phim truyền hình") {
		t.Fatal("a last episode marked Cuối is still the next one")
	}
}

func TestOnlyTheLatestFinishedEpisodeOfASeriesHasItsNextLookedFor(t *testing.T) {
	got := finishedParts([]*catalogv1.Video{
		seriesPart("e25", "THAM VỌNG GIÀU SANG Tập 25 | Phim", 1, watchNow.Add(-time.Hour)),
		seriesPart("e24", "THAM VỌNG GIÀU SANG Tập 24 | Phim", 1, watchNow.Add(-2*time.Hour)),
		seriesPart("h1", "HỒNG NHAN LOẠN THẾ Tập 1 | PHIM", 1, watchNow.Add(-days(1))),
	}, watchNow)
	if len(got) != 2 || got[0].GetId() != "e25" || got[1].GetId() != "h1" {
		t.Fatalf("finished parts = %v", got)
	}
}

func TestAnEpisodeOpenedForAMomentIsStillTheNextOne(t *testing.T) {
	done := seriesPart("e25", "THAM VỌNG GIÀU SANG Tập 25 | Phim", 1, watchNow.Add(-time.Hour))
	glimpsed := seriesPart("e26", "THAM VỌNG GIÀU SANG Tập 26 | Phim", 0.005, watchNow)
	finished := seriesPart("e26", "THAM VỌNG GIÀU SANG Tập 26 | Phim", 1, watchNow)
	if v, seen := nextInHistory(done, []*catalogv1.Video{glimpsed, done}); v == nil || v.GetId() != "e26" || !seen {
		t.Fatal("twenty seconds of it is not having watched it")
	}
	if v, seen := nextInHistory(done, []*catalogv1.Video{finished, done}); v != nil || !seen {
		t.Fatal("one already watched is not offered")
	}
	if v, seen := nextInHistory(done, []*catalogv1.Video{done}); v != nil || seen {
		t.Fatal("one never opened is looked for elsewhere")
	}
}

func TestCarriesOnIsAskingForWhatTheyAreWatchingAndNothingNamed(t *testing.T) {
	for q, want := range map[string]bool{
		"tiếp bộ vin":                    true, // "tiếp bộ phim", as the remote heard it
		"tiếp bộ phim":                   true,
		"mở tiếp bộ phim hôm qua đi":     true,
		"xem tiếp phim đang dở":          true,
		"coi tiếp đi":                    true,
		"xem tiếp":                       true,
		"cho tao xem phim tiếp":          true,
		"tiếp tục":                       false, // of what was said, perhaps
		"tiếp":                           false,
		"xem tiếp Squid Game":            false,
		"mở tập tiếp theo":               false,
		"kể tiếp đi":                     false,
		"phim tiếp theo là gì":           false,
		"phim gì tao đang xem dở":        false,
		"hôm qua xem gì":                 false,
		"các tuần tiếp theo thì sao":     false,
		"đừng nhắc xem tiếp phim đó nữa": false,
	} {
		if got := carriesOn(q); got != want {
			t.Errorf("carriesOn(%q) = %v, want %v", q, got, want)
		}
	}
}

func TestCarryOnPlaysTheSeriesAtOnceWithNoModel(t *testing.T) {
	news := noted(agentVideo(sourceHistory, "news", "News Panorama 12/21"), watchNote{kind: watchResume, position: 151, duration: 900}, watchNow)
	ep := noted(agentVideo(sourceHistory, "e20", "THAM VỌNG GIÀU SANG Tập 20 | Phim truyền hình THVL"), watchNote{kind: watchResume, position: 1211, duration: 2670}, watchNow)
	ep.StartSeconds = 1211
	tools := &fakeTools{continuingOut: []agentCard{news, ep}}
	brain := &fakeBrain{}
	events, rec := ask2(t, tools, brain, "tiếp bộ vin")
	done := events[len(events)-1]
	if done.OpenID != "e20" {
		t.Fatalf("the series is opened, not the news before it: %+v", done)
	}
	if cards := lastCards(events); agentIDs(cards) != "e20" || cards[0].StartSeconds != 1211 {
		t.Fatalf("its card opens where it was left: %+v", cards)
	}
	if got := answerOf(events); got != "Mở tiếp THAM VỌNG GIÀU SANG Tập 20 ⟦1⟧ nha." {
		t.Fatalf("said short, without the title's tail: %q", got)
	}
	if rec.Kind == "" || len(rec.Shown) != 1 {
		t.Fatalf("the turn is kept: %+v", rec)
	}
}

func TestCarryOnWithNothingBeingWatchedIsTheModels(t *testing.T) {
	brain := &fakeBrain{pieces: []string{`{"kind":"chat","picks":[]}` + "\nBạn chưa xem dở phim nào."}}
	events, _ := ask2(t, &fakeTools{}, brain, "tiếp bộ phim")
	if events[len(events)-1].OpenID != "" || answerOf(events) == "" {
		t.Fatalf("answered in words: %+v", events)
	}
}

func TestHistoryIsAskedForTheDayNamed(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 40, 0, 0, vietnamTime)
	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, vietnamTime) }
	for _, c := range []struct {
		args         map[string]any
		since, until time.Time
	}{
		{map[string]any{"day": "2026-12-23"}, day(23), day(24)},
		{map[string]any{"day": "2026-12-21", "last_day": "2026-12-22"}, day(21), day(23)},
		{map[string]any{"day": "2026-12-23", "last_day": "2026-12-20"}, day(23), day(24)},
		{map[string]any{}, time.Time{}, time.Time{}},
	} {
		tools := &fakeTools{historyOut: []agentCard{viewed("e18", "Tập 18", 1)}}
		tool, _ := agentToolNamed(agentRegistry, "watch_history")
		call := call("watch_history", c.args)
		r := tool.run(context.Background(), agentEnv{src: tools, q: agentQuestion{Now: now.UTC()}}, []byte(call.Args))
		if !tools.historySince.Equal(c.since) || !tools.historyUntil.Equal(c.until) {
			t.Errorf("%v asked %v to %v", c.args, tools.historySince, tools.historyUntil)
		}
		if !c.since.IsZero() && !strings.Contains(r.Text, c.since.Format("2006-01-02")) {
			t.Errorf("the answer is told the day: %q", r.Text)
		}
	}
}

func TestADayNotReadIsNotAnsweredWithLately(t *testing.T) {
	tools := &fakeTools{historyOut: []agentCard{viewed("e19", "Tập 19", 1)}}
	tool, _ := agentToolNamed(agentRegistry, "watch_history")
	r := tool.run(context.Background(), agentEnv{src: tools, q: agentQuestion{Now: time.Now()}}, []byte(`{"day":"hôm kia"}`))
	if len(r.Cards) != 0 || r.Text == "" {
		t.Fatalf("a day that cannot be read says so: %+v", r)
	}
}

func TestADayWithNothingWatchedSaysSo(t *testing.T) {
	tool, _ := agentToolNamed(agentRegistry, "watch_history")
	r := tool.run(context.Background(), agentEnv{src: &fakeTools{}, q: agentQuestion{Now: time.Now()}}, []byte(`{"day":"2026-08-01"}`))
	if len(r.Cards) != 0 || !strings.Contains(r.Text, "2026-08-01") {
		t.Fatalf("nothing that day: %+v", r)
	}
}

func TestTheVideoPlayingIsMarkedInTheHistory(t *testing.T) {
	tools := &fakeTools{historyOut: []agentCard{viewed("e19", "Tập 19", 1), viewed("e18", "Tập 18", 1)}}
	tool, _ := agentToolNamed(agentRegistry, "watch_history")
	r := tool.run(context.Background(), agentEnv{src: tools, q: agentQuestion{Now: time.Now(), Video: &watchedVideo{ID: "e19"}}}, []byte(`{}`))
	if !strings.Contains(r.Cards[0].note, "playing now") || strings.Contains(r.Cards[1].note, "playing now") {
		t.Fatalf("only the one playing: %q, %q", r.Cards[0].note, r.Cards[1].note)
	}
}

func TestTimeWatchedLeavesOutWhatWasOnlyOpened(t *testing.T) {
	cards := []agentCard{viewed("e16", "Tập 16", 1), viewed("e20", "Tập 20", 1), viewed("peek", "Khác", 1)}
	got := withTimeWatched(cards, map[string]float64{"e16": 242, "e20": 106, "peek": 1})
	if agentIDs(got) != "e16,e20" || got[0].note != "watched for about 40 min" || got[1].note != "watched for about 17 min" {
		t.Fatalf("%s: %q", agentIDs(got), got[0].note)
	}
	if got := withTimeWatched(cards[2:], map[string]float64{"peek": 1}); agentIDs(got) != "peek" {
		t.Fatal("a day of only glimpses still shows them")
	}
}

func TestACitationNotShownLeavesNoGap(t *testing.T) {
	c := &citer{display: map[int]int{1: 1}}
	var got string
	for _, piece := range []string{"tập 19 ", "[c2], còn tập 20 [c", "3] và 18 [c1]", " nha [ok] ", "bạn."} {
		got += c.feed(piece)
	}
	got += c.flush()
	if want := "tập 19, còn tập 20 và 18 ⟦1⟧ nha [ok] bạn."; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestADayAgoIsCountedByTheCalendarAtHome(t *testing.T) {
	morning := time.Date(2026, 12, 25, 6, 30, 0, 0, vietnamTime).UTC()
	for at, want := range map[time.Time]string{
		time.Date(2026, 12, 24, 16, 34, 0, 0, vietnamTime): "yesterday",
		time.Date(2026, 12, 25, 0, 5, 0, 0, vietnamTime):   "today",
		time.Date(2026, 12, 23, 23, 0, 0, 0, vietnamTime):  "2 days ago",
	} {
		if got := agoText(morning, at.UTC()); got != want {
			t.Errorf("agoText(%s) = %q, want %q", at, got, want)
		}
	}
}

func TestADaysEpisodesAreToldAsOneRunAndShownInOrder(t *testing.T) {
	watched := func(id, title string, minutes int) agentCard {
		c := agentVideo(sourceHistory, id, title)
		c.spent = time.Duration(minutes) * time.Minute
		return c
	}
	cards := []agentCard{
		watched("e12", "THAM VỌNG GIÀU SANG Tập 12 | Phim", 42),
		watched("mv", "Bâng Khuâng", 41),
		watched("e10", "THAM VỌNG GIÀU SANG Tập 10 | Phim", 40),
		watched("e11", "THAM VỌNG GIÀU SANG Tập 11 | Phim", 30),
		watched("e47", "THAM VỌNG GIÀU SANG Tập 47 Cuối | Phim", 4),
	}
	got, runs := bySeries(cards)
	if agentIDs(got) != "e10,e11,e12,e47,mv" {
		t.Fatalf("a series together, its episodes in order: %s", agentIDs(got))
	}
	if want := "THAM VỌNG GIÀU SANG: episodes 10-12, 47, about 116 min in all"; runs != want {
		t.Fatalf("got %q, want %q", runs, want)
	}
}

func TestAYesOpensTheNextEpisodeOffered(t *testing.T) {
	next := noted(agentVideo(sourceLibrary, "e26", "THAM VỌNG GIÀU SANG Tập 26 | Phim"), watchNote{kind: watchNextPart, of: "Tập 25", at: watchNow}, watchNow)
	half := agentVideo(sourceHistory, "h2", "HỒNG NHAN LOẠN THẾ Tập 2")
	half.StartSeconds = 428
	blob, err := json.Marshal([]agentCard{next, half})
	if err != nil {
		t.Fatal(err)
	}
	var kept []agentCard
	if err := json.Unmarshal(blob, &kept); err != nil {
		t.Fatal(err)
	}
	last := agentRecord{Shown: kept, Answer: "Tới tập 26 ⟦1⟧, còn Hồng Nhan ⟦2⟧ dở. Xem tiếp tập 26 không?"}
	if c, ok := yesTo("ừ", []agentRecord{last}); !ok || c.id() != "e26" {
		t.Fatalf("a yes opened %q, not the episode offered", c.id())
	}
}

func TestTwoChannelsSeriesOfOneNameStayTwo(t *testing.T) {
	a, b := seriesPart("a", "Vlog #4", 1, watchNow.Add(-time.Hour)), seriesPart("b", "Vlog #7", 1, watchNow.Add(-2*time.Hour))
	a.Channel, b.Channel = &catalogv1.Channel{Name: "A"}, &catalogv1.Channel{Name: "B"}
	if got := finishedParts([]*catalogv1.Video{a, b}, watchNow); len(got) != 2 {
		t.Fatalf("each channel's own series: %v", got)
	}
	if _, runs := bySeries(libraryCards(sourceHistory, []*catalogv1.Video{a, b})); runs != "" {
		t.Fatalf("two channels told as one run: %q", runs)
	}
}

func TestCarryOnDoesNotWaitForEver(t *testing.T) {
	var limited bool
	tools := &fakeTools{continuingCtx: func(ctx context.Context) { _, limited = ctx.Deadline() }}
	brain := &fakeBrain{pieces: []string{`{"kind":"chat","picks":[]}` + "\nChưa có phim nào."}}
	ask2(t, tools, brain, "tiếp bộ phim")
	if !limited {
		t.Fatal("looking up what they were watching has a deadline, as every tool does")
	}
}
