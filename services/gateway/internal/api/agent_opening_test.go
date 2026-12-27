package api

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
)

func openReply(args map[string]any) toolReply {
	all := map[string]any{"title": "Tham Vọng Giàu Sang", "open": true}
	for k, v := range args {
		all[k] = v
	}
	return toolReply{Calls: []toolCall{call("all_episodes", all), call("search_youtube", map[string]any{"query": "Tham Vọng Giàu Sang"})}}
}

func thamVong(n int, reached *seriesPlace) episodeList {
	list := listOf("Tham Vọng Giàu Sang", parts("THVL Phim", "Tham Vọng Giàu Sang", upTo(n)...))
	list.reached = reached
	return list
}

func episodesShown(cards []agentCard) []int {
	var out []int
	for _, c := range cards {
		out = append(out, c.Number)
	}
	return out
}

// "Mở phim tham vọng giàu sang" opened episode 1 for somebody at 37, and four
// other channels' first episodes were next (2026-12-26).
func TestASeriesOpensWhereTheyAreAndPlaysOn(t *testing.T) {
	for _, c := range []struct {
		name    string
		reached *seriesPlace
		args    map[string]any
		first   int
		says    string
	}{
		{"in the middle of 37", &seriesPlace{1, 37, false}, nil, 37, "Mở tiếp Tham Vọng Giàu Sang tập 37 nha."},
		{"37 finished", &seriesPlace{1, 37, true}, nil, 38, "xem xong tập trước"},
		{"never watched", nil, nil, 1, "Mở"},
		{"an episode named", &seriesPlace{1, 37, false}, map[string]any{"episode": 5}, 5, "Mở Tham Vọng Giàu Sang tập 5 cho"},
	} {
		t.Run(c.name, func(t *testing.T) {
			brain := &fakeBrain{reply: openReply(c.args)}
			tools := &fakeTools{episodesOut: thamVong(47, c.reached)}
			events, rec := ask2(t, tools, brain, "mở phim tham vọng giàu sang")
			if got, want := episodesShown(rec.Shown), upTo(47)[c.first-1:]; !slices.Equal(got, want) {
				t.Errorf("plays %v, want %v", got, want)
			}
			done := events[len(events)-1]
			if len(rec.Shown) == 0 || done.OpenID != rec.Shown[0].id() {
				t.Errorf("opened %q", done.OpenID)
			}
			if said := answerOf(events); !strings.Contains(said, c.says) || strings.Contains(said, "⟦") {
				t.Errorf("said %q", said)
			}
			if len(brain.answered) != 0 {
				t.Error("the model chose the episode")
			}
		})
	}
}

func TestAWatchedSeriesIsOfferedAgainAndAYesOpensTheFirst(t *testing.T) {
	list := thamVong(47, &seriesPlace{1, 47, true})
	events, rec := ask2(t, &fakeTools{episodesOut: list}, &fakeBrain{reply: openReply(nil)}, "mở phim tham vọng giàu sang")
	if done := events[len(events)-1]; done.OpenID != "" || !strings.Contains(answerOf(events), "Xem lại từ tập 1 không?") {
		t.Fatalf("opened %q, said %q", done.OpenID, answerOf(events))
	}
	brain := &fakeBrain{}
	events, rec = ask2(t, &fakeTools{}, brain, "ừ", rec)
	if done := events[len(events)-1]; done.OpenID != list.episodes[0].card.id() || len(rec.Shown) != 47 || brain.chooses != 0 {
		t.Errorf("opened %q with %d cards", done.OpenID, len(rec.Shown))
	}
}

func TestAnEpisodeThatIsNotThereIsLeftToTheModel(t *testing.T) {
	brain := &fakeBrain{reply: openReply(map[string]any{"episode": 60}), pieces: []string{`{"kind":"chat","picks":[]}` + "\nMình chỉ thấy tới tập 47."}}
	events, _ := ask2(t, &fakeTools{episodesOut: thamVong(47, nil)}, brain, "mở tập 60 phim tham vọng giàu sang")
	if done := events[len(events)-1]; done.OpenID != "" || len(brain.answered) == 0 || !strings.Contains(brain.answered[len(brain.answered)-1].Content, "only up to episode 47") {
		t.Errorf("done %+v, model told %v", done, brain.answered)
	}
}

func TestOneFilmIsOpenedAndNotLookedForAsASeries(t *testing.T) {
	movie := agentCard{Source: sourceFilms, Film: &filmCardDTO{ID: "plex-1", Kind: "movie", Title: "Avatar"}, note: "you have 40 min left"}
	tools := &fakeTools{exact: []agentCard{movie}, episodesOut: thamVong(3, nil)}
	brain := &fakeBrain{reply: openReply(map[string]any{"title": "Avatar"}), pieces: []string{`{"kind":"films","picks":["c1"],"open":"c1"}` + "\nMở Avatar nha."}}
	events, _ := ask2(t, tools, brain, "mở phim avatar")
	if done := events[len(events)-1]; len(tools.episodesAsked) != 0 || done.OpenID != "plex-1" {
		t.Errorf("looked for the series %v, opened %q", tools.episodesAsked, done.OpenID)
	}
}

func TestAMovieIsKnownByItsFirstWords(t *testing.T) {
	film := func(kind, title string) agentCard {
		return agentCard{Source: sourceFilms, Film: &filmCardDTO{ID: title, Kind: kind, Title: title}}
	}
	benghazi, show := film("movie", "13 Giờ: Lính Ngầm Benghazi"), film("show", "13 Giờ Đêm")
	for asked, want := range map[string]int{"13 giờ": 1, "13 gio linh ngam": 1, "lính ngầm": 0, "benghazi": 0} {
		tools := &fakeTools{filmsOut: map[string][]agentCard{asked: {benghazi, show}}}
		if got := moviesCalled(t.Context(), tools, asked); len(got) != want {
			t.Errorf("%q: %d movies", asked, len(got))
		}
	}
	if got := moviesCalled(t.Context(), &fakeTools{exact: []agentCard{show}, filmsOut: map[string][]agentCard{"13 giờ đêm": {benghazi}}}, "13 giờ đêm"); len(got) != 0 {
		t.Errorf("a show of that name is a series: %+v", got)
	}
}

func TestAnArgumentOfTwoQuoteMarksIsEmpty(t *testing.T) {
	got := string(unquotedArgs(`{"genre":"\"\"","like":"''","max_minutes":0,"query":"\"Avatar\""}`))
	if want := `{"genre":"","like":"","max_minutes":0,"query":"\"Avatar\""}`; got != want {
		t.Errorf("got %s", got)
	}
	if got := string(unquotedArgs("not json")); got != "not json" {
		t.Errorf("got %s", got)
	}
}

func TestCarryingOnPlaysTheEpisodesAfterItToo(t *testing.T) {
	list := thamVong(47, &seriesPlace{1, 37, false})
	// Episode 1 was the last opened, by a slip.
	tools := &fakeTools{episodesOut: list, continuingOut: []agentCard{list.episodes[0].card}}
	events, rec := ask2(t, tools, &fakeBrain{}, "tiếp bộ phim")
	if got := episodesShown(rec.Shown); len(got) != 11 || got[0] != 37 || events[len(events)-1].OpenID != rec.Shown[0].id() {
		t.Errorf("plays %v", got)
	}
	if status := eventsOf(events, "reply"); len(status) != 1 || status[0].Text == "" {
		t.Errorf("nothing on the screen while the list is looked for: %+v", status)
	}
	// "Tập 40" next is of the same series.
	_, next := ask2(t, &fakeTools{}, &fakeBrain{}, "tập 40", rec)
	if got := episodesShown(next.Shown); len(got) != 8 || got[0] != 40 {
		t.Errorf("then plays %v", got)
	}
}

func TestAYesToAnOfferedEpisodePlaysOnToo(t *testing.T) {
	list := thamVong(20, &seriesPlace{1, 12, true})
	offered := list.episodes[12].card
	offered.NextPart = true
	last := agentRecord{Shown: []agentCard{offered}, Answer: "Xem tiếp tập 13 ⟦1⟧ không?", Calls: []agentCallNote{{Name: "continue_watching"}}}
	_, rec := ask2(t, &fakeTools{episodesOut: list}, &fakeBrain{}, "ừ", last)
	if got := episodesShown(rec.Shown); !slices.Equal(got, upTo(20)[12:]) {
		t.Errorf("plays %v", got)
	}
}

// watching is each episode's minutes watched, the latest first.
func watching(minutes ...[2]int) map[episodeKey]filmState {
	out := map[episodeKey]filmState{}
	now := time.Now()
	for i, m := range minutes {
		keepLatest(out, episodeKey{1, m[0]}, filmState{fraction: float32(m[1]) / 45, position: m[1] * 60, lastWatched: now.Add(-time.Duration(i) * time.Hour)})
	}
	return out
}

func TestWhereSomebodyIsInASeries(t *testing.T) {
	const all = 45
	for _, c := range []struct {
		name    string
		watched map[episodeKey]filmState
		want    *seriesPlace
	}{
		{"none", watching(), nil},
		{"the one being watched", watching([2]int{37, 6}, [2]int{36, all}), &seriesPlace{1, 37, false}},
		{"the first opened again", watching([2]int{1, 5}, [2]int{37, 6}, [2]int{36, all}, [2]int{2, all}), &seriesPlace{1, 37, false}},
		{"the first opened, never the second", watching([2]int{1, 5}, [2]int{37, 6}, [2]int{36, all}), &seriesPlace{1, 37, false}},
		{"an old one watched again", watching([2]int{20, all}, [2]int{37, 6}, [2]int{36, all}, [2]int{21, all}, [2]int{19, all}), &seriesPlace{1, 37, false}},
		// The shared profile, 2026-12-26: 43 and 47 looked at on the 23rd.
		{"later ones looked at days before", watching([2]int{37, 6}, [2]int{36, all}, [2]int{35, all}, [2]int{47, 19}, [2]int{43, 18}), &seriesPlace{1, 37, false}},
		{"two skipped", watching([2]int{39, 10}, [2]int{36, all}, [2]int{35, all}), &seriesPlace{1, 39, false}},
		{"back in order after looking ahead", watching([2]int{20, 10}, [2]int{40, 10}, [2]int{19, all}), &seriesPlace{1, 20, false}},
		{"a moment of a later one", watching([2]int{40, 0}, [2]int{19, all}), &seriesPlace{1, 19, true}},
		{"all of it", watching([2]int{47, all}, [2]int{46, all}), &seriesPlace{1, 47, true}},
	} {
		got := placeIn(thamVong(47, nil).episodes, c.watched)
		if (got == nil) != (c.want == nil) || got != nil && *got != *c.want {
			t.Errorf("%s: at %+v, want %+v", c.name, got, c.want)
		}
	}
}

func watchedPart(channel string, n int, fraction float32, seconds int32, at time.Time) *catalogv1.Video {
	c := part(channel, fmt.Sprintf("Tham Vọng Giàu Sang Tập %d | Phim", n), 2700)
	return &catalogv1.Video{Id: c.Video.ID, Title: c.Video.Title, Channel: &catalogv1.Channel{Id: channel},
		UserState: &catalogv1.VideoUserState{WatchProgress: fraction, WatchPositionSeconds: seconds, LastWatchedAt: timestamppb.New(at)}}
}

func TestAHistorySaysWhatWasWatchedOfASeriesAndOnWhichChannel(t *testing.T) {
	now := time.Now()
	channel, states := watchedOf([]*catalogv1.Video{
		{Title: "Phim Trên THVL - Kỳ 465: Gặp gỡ diễn viên của Tham Vọng Giàu Sang", UserState: &catalogv1.VideoUserState{WatchProgress: 1}},
		{Title: "Trailer Tham Vọng Giàu Sang Tập 46", UserState: &catalogv1.VideoUserState{WatchProgress: 1}},
		watchedPart("reup", 1, 0.3, 800, now),
		watchedPart("thvl", 40, 0.01, 20, now.Add(-time.Hour)),
		watchedPart("thvl", 37, 0.13, 350, now.Add(-2*time.Hour)),
		watchedPart("thvl", 36, 1, 2700, now.Add(-3*time.Hour)),
		watchedPart("reup", 36, 0.5, 1300, now.Add(-4*time.Hour)),
	}, "tham vọng giàu sang", 0)
	if channel != "thvl" || len(states) != 3 || !states[episodeKey{1, 36}].finished() || states[episodeKey{1, 37}].position != 350 {
		t.Errorf("on %q: %+v", channel, states)
	}
}

func TestSpecialsAreNotWhereAShowStarts(t *testing.T) {
	list := episodeList{episodes: []seriesEpisode{{season: 0, number: 1}, {season: 1, number: 1}, {season: 2, number: 1}}}
	if o := list.opening(); o.at != 1 || o.why != openFirst {
		t.Errorf("opens %+v", o)
	}
	list.reached = &seriesPlace{season: 1, number: 1, finished: true}
	if o := list.opening(); o.at != 2 || o.why != openNext {
		t.Errorf("then %+v", o)
	}
	if o, ok := list.openingAt(0, 1); !ok || o.at != 1 {
		t.Errorf("episode 1 of the season they are in: %+v", o)
	}
}
