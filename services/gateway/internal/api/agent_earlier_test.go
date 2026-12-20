package api

import (
	"context"
	"strings"
	"testing"
)

// earlierShown is a conversation whose last answer showed three songs.
func earlierShown() []agentTurn {
	return []agentTurn{
		{Role: "user", Text: "nhạc bolero hải ngoại"},
		{Role: "agent", Text: "Bolero nè.", Cards: []agentCard{
			videoCard(sourceYouTube, "Căn Nhà Ngoại Ô", "Kim Thoa", 300, 827_000),
			videoCard(sourceYouTube, "Mưa Đêm Tỉnh Nhỏ", "Nhạc Vàng", 3600, 29_606_724),
			videoCard(sourceLibrary, "Chiều Mưa Biên Giới", "Thanh Tuyền", 280, 7_579_235),
		}},
	}
}

func askAboutShown(t *testing.T, plan agentPlan) (cards []agentCard, done agentEvent, youtubeAsked bool) {
	t.Helper()
	tools := &fakeTools{planFn: func(context.Context, agentAsk) (agentPlan, error) { return plan, nil }}
	tools.youtubeOut = map[string][]agentCard{plan.YouTube: {videoCard(sourceYouTube, "a new search", "x", 200, 1)}}
	runAgent(context.Background(), agentAsk{Question: "bài nào nhiều view nhất", History: earlierShown()}, tools, func(e agentEvent) {
		switch e.Type {
		case "cards":
			cards = e.Cards
		case "done":
			done = e
		}
	})
	for _, c := range cards {
		youtubeAsked = youtubeAsked || c.id() == "a new search"
	}
	return cards, done, youtubeAsked
}

func TestTheMostViewedOfTheListShownIsAnsweredFromIt(t *testing.T) {
	// "bài nào có lượng view cao nhất" after a playlist searched YouTube
	// again and answered with a song of 827K views, not the list's 29M.
	cards, _, searched := askAboutShown(t, agentPlan{Intent: intentFind, Reply: "ok", Earlier: true, Order: "popular", YouTube: "bolero hay nhất"})
	if searched {
		t.Fatalf("searched again: %q", agentCardIDs(cards))
	}
	if got := agentCardIDs(cards); len(got) != 3 || got[0] != "Mưa Đêm Tỉnh Nhỏ" || got[1] != "Chiều Mưa Biên Giới" {
		t.Fatalf("answered %q", got)
	}
	if cards[2].Source != sourceYouTube || cards[1].Source != sourceLibrary {
		t.Fatalf("a shown card lost where it came from: %+v", cards)
	}
}

func TestAShownVideoPointedAtIsTheAnswerAndOpens(t *testing.T) {
	// "mở cái thứ 3": the model points at it by its number.
	cards, done, _ := askAboutShown(t, agentPlan{Intent: intentFind, Reply: "ok", Earlier: true, Pick: []int{3}, Open: true})
	if got := agentCardIDs(cards); len(got) != 1 || got[0] != "Chiều Mưa Biên Giới" {
		t.Fatalf("answered %q", got)
	}
	if done.OpenID != "Chiều Mưa Biên Giới" {
		t.Fatalf("opened %q", done.OpenID)
	}
}

func TestTheModelIsToldTheViewsOfWhatWasShown(t *testing.T) {
	got := planQuestion(earlierShown(), "bài nào nhiều view nhất")
	if !strings.Contains(got, "2. Mưa Đêm Tỉnh Nhỏ") || !strings.Contains(got, "29606724 views") {
		t.Fatalf("transcript:\n%s", got)
	}
}

func TestOpeningTheMostViewedShownOpensIt(t *testing.T) {
	// "mở bài nhiều view nhất đi": sorted by views, the first one opens.
	_, done, _ := askAboutShown(t, agentPlan{Intent: intentFind, Reply: "ok", Earlier: true, Order: "popular", Open: true})
	if done.OpenID != "Mưa Đêm Tỉnh Nhỏ" {
		t.Fatalf("opened %q", done.OpenID)
	}
}

func TestAShownVideoAskedAboutInPassingIsStillShown(t *testing.T) {
	// "cái thứ 2 là bài gì" was taken for small talk, and nothing was shown.
	cards, _, _ := askAboutShown(t, agentPlan{Intent: intentChat, Reply: "Bài thứ 2 là Mưa Đêm Tỉnh Nhỏ nè", Earlier: true, Pick: []int{2}})
	if got := agentCardIDs(cards); len(got) != 1 || got[0] != "Mưa Đêm Tỉnh Nhỏ" {
		t.Fatalf("answered %q", got)
	}
}
