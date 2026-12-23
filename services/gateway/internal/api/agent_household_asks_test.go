package api

import (
	"strings"
	"testing"
	"time"
)

// Questions a grandmother asked the television's remote (2026-12-22/23), and
// what the agent did wrong with them.

func TestWhoAskedIsThePersonAskingUnlessSomeoneElseIsNamed(t *testing.T) {
	for _, c := range []struct{ who, question, want string }{
		{`"`, "hôm nay tao muốn xem gì", ""},
		{`""`, "phim gì tao đang xem dở", ""},
		{"tao", "phim gì tao đang xem dở", ""},
		{"  Me ", "what am I watching", ""},
		{"everyone", "hôm nay nên xem gì", ""},
		{"everyone", "cả nhà đang xem gì", "everyone"},
		{"everyone", "mọi người xem dở gì", "everyone"},
		{"Lượm", "Lượm đang xem dở gì", "Lượm"},
	} {
		if got := whoAsked(c.who, c.question); got != c.want {
			t.Errorf("whoAsked(%q, %q) = %q, want %q", c.who, c.question, got, c.want)
		}
	}
}

func TestContinueWatchingAskedWithAStrayQuoteIsThePersonAsking(t *testing.T) {
	tools := &fakeTools{continuingOut: []agentCard{viewed("ep47", "THAM VỌNG GIÀU SANG Tập 47", 9)}}
	brain := &fakeBrain{
		reply:  toolReply{Calls: []toolCall{call("continue_watching", map[string]any{"who": `""`})}},
		pieces: []string{`{"kind":"films","picks":["c1"]}` + "\nBạn đang dở tập 47 [c1]."},
	}
	events, _ := ask2(t, tools, brain, "phim gì tao đang xem dở")
	if len(tools.continuingWho) != 1 || tools.continuingWho[0] != "" {
		t.Fatalf("asked for the person asking, got %q", tools.continuingWho)
	}
	if cards := eventsOf(events, "cards"); len(cards) != 1 || agentIDs(cards[0].Cards) != "ep47" {
		t.Fatalf("their own episode is shown: %+v", cards)
	}
}

func TestPlaysOnReadsAPlayOnRequestNotATellOn(t *testing.T) {
	for q, want := range map[string]bool{
		"tiếp tục":            true,
		"tiếp tục đi":         true,
		"ừ xem tiếp":          true,
		"tiếp tục tạm dọc xã": true,
		"continue":            true,
		"kể tiếp đi":          false,
		"tiếp tục kể đi":      false,
		"nói tiếp":            false,
		"tiếp":                false,
		"video này nói gì":    false,
	} {
		if got := playsOn(q); got != want {
			t.Errorf("playsOn(%q) = %v, want %v", q, got, want)
		}
	}
}

func TestPlayOnOverAVideoGoesOnFromWhereItIsWithNoModel(t *testing.T) {
	brain := &fakeBrain{}
	var events []agentEvent
	rec := runAgentV2(t.Context(), agentQuestion{Question: "tiếp tục tạm dọc xã", Now: time.Now(), Video: &watchedVideo{ID: "v", Position: 300}},
		&fakeTools{}, brain, func(e agentEvent) { events = append(events, e) })
	done := events[len(events)-1]
	if done.Type != "done" || done.Seek == nil || *done.Seek != 300 {
		t.Fatalf("the video goes on from 5:00: %+v", events)
	}
	if brain.chooses != 0 || brain.answered != nil {
		t.Fatal("no model is asked")
	}
	if answerOf(events) == "" || rec.Kind != "chat" {
		t.Fatalf("a short answer, kept as chat: %+v", rec)
	}
}

func TestATurnThatLooksNothingUpCanCiteWhatWasShownLast(t *testing.T) {
	// "mở những bài hát nổi tiếng" asked again was taken for small talk, and
	// its answer named "first [c1], then [c2]" with no candidates: read out
	// as "Đầu tiên là , kế đó là  và".
	before := agentRecord{Question: "mở những bài hát nổi tiếng", Kind: "playlist", Shown: []agentCard{viewed("a", "Sông Quê", 9), viewed("b", "Lời Ru", 8)}}
	brain := &fakeBrain{
		reply:  toolReply{Model: "claude-haiku-5-5"},
		pieces: []string{`{"kind":"playlist","picks":["c1","c2"]}` + "\nĐầu tiên là Sông Quê [c1], kế đó là Lời Ru [c2]."},
	}
	events, _ := ask2(t, &fakeTools{}, brain, "mở những bài hát nổi tiếng", before)
	if cards := eventsOf(events, "cards"); len(cards) != 1 || agentIDs(cards[0].Cards) != "a,b" {
		t.Fatalf("what was shown last is shown again: %+v", cards)
	}
	if got := answerOf(events); got != "Đầu tiên là Sông Quê ⟦1⟧, kế đó là Lời Ru ⟦2⟧." {
		t.Fatalf("the citations name real cards: %q", got)
	}
}

func TestEarlierAsksAreWhatWasFoundBeforeTheTurnsReadInFull(t *testing.T) {
	shown := []agentCard{viewed("x", "X", 1)}
	records := []agentRecord{
		{Question: "nhạc bolero playlist hay buổi sáng", Kind: "playlist", Shown: shown},
		{Question: "thời tiết hôm nay thế nào", Kind: "chat"},
		{Question: "cải lương  Thanh Ngân", Kind: "videos", Shown: shown},
		{Question: "Cải lương Thanh Ngân", Kind: "videos", Shown: shown},
		{Question: "bật đèn phòng khách", Kind: "chat"},
		{Question: "read in full", Kind: "videos", Shown: shown},
	}
	if got := earlierAsks(records, 1); got != `"Cải lương Thanh Ngân", "nhạc bolero playlist hay buổi sáng"` {
		t.Fatalf("newest first, once each, small talk and the turns read in full left out: %s", got)
	}
}

func TestTheWeatherIsAskedForInTwoShortSentences(t *testing.T) {
	q := agentQuestion{Question: "thời tiết hôm nay thế nào", Now: time.Now()}
	weather := answerMessages(q, []agentCallNote{{Name: "household_weather", Args: `{"forecast":false}`}}, nil, nil)
	if !strings.Contains(weather[len(weather)-1].Content, "This is the weather") {
		t.Fatal("a weather turn says how short its answer is, beside the question")
	}
	music := answerMessages(q, []agentCallNote{{Name: "search_youtube", Args: `{}`}}, nil, nil)
	if strings.Contains(music[len(music)-1].Content, "This is the weather") {
		t.Fatal("only a weather turn")
	}
}
