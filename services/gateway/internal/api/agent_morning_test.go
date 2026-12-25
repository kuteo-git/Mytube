package api

import (
	"strings"
	"testing"
	"time"
)

// What went wrong the morning of 2026-12-25, one test each.

// "Thư viện chỉ có các tập lẻ như và, còn trên YouTube thì có…": the answer
// cited results its choice line had not picked, and the names went with them.
func TestAResultCitedWithNothingPickedIsShown(t *testing.T) {
	tools := &fakeTools{youtubeOut: map[string][]agentCard{"tập lẻ": {viewed("a", "A", 10), viewed("b", "B", 20), viewed("c", "C", 30)}}}
	brain := &fakeBrain{
		reply:  toolReply{Calls: []toolCall{call("search_youtube", map[string]any{"query": "tập lẻ"})}},
		pieces: []string{`{"kind":"chat","title":"","picks":[],"open":""}` + "\nCác tập lẻ như [c3", "] và [c1], xem [c3] trước nha."},
	}
	events, rec := ask2(t, tools, brain, "playlist của phim này nằm ở đâu")
	if got := answerOf(events); got != "Các tập lẻ như ⟦1⟧ và ⟦2⟧, xem ⟦1⟧ trước nha." {
		t.Fatalf("answer = %q", got)
	}
	cards := eventsOf(events, "cards")
	if len(cards) == 0 || agentIDs(cards[len(cards)-1].Cards) != "c,a" || agentIDs(rec.Shown) != "c,a" || rec.Kind != "videos" {
		t.Fatalf("cards = %+v, kept %+v", cards, rec)
	}
}

func answerPrompt(q agentQuestion, calls ...agentCallNote) (system, user string) {
	m := answerMessages(q, calls, nil, nil)
	return m[0].Content, m[len(m)-1].Content
}

// "bây giờ là mấy giờ" was answered "mình không xem được giờ".
func TestTheAnswerKnowsTheHour(t *testing.T) {
	now := time.Date(2026, 12, 25, 3, 34, 0, 0, time.UTC)
	if system, _ := answerPrompt(agentQuestion{Question: "bây giờ là mấy giờ", Now: now}); !strings.Contains(system, "Friday 2026-12-25 10:34") {
		t.Fatalf("no hour in Vietnam in: %s", system[len(system)-200:])
	}
}

// "Phim còn các tập 6 đến 10 nữa" came from the search's own words.
func TestTheSearchWordsAreToldAsGuesses(t *testing.T) {
	_, user := answerPrompt(agentQuestion{Question: "x", Now: time.Now()}, agentCallNote{Name: "search_youtube", Args: `{"query":"tập 6 đến 10"}`})
	if !strings.Contains(user, "your own guesses, not results") {
		t.Fatalf("user = %s", user)
	}
}

func TestAWeeksWeatherIsNotCutToToday(t *testing.T) {
	now := agentQuestion{Question: "thời tiết tuần này", Now: time.Now()}
	_, week := answerPrompt(now, agentCallNote{Name: "household_weather", Args: `{"period":"week"}`})
	_, today := answerPrompt(now, agentCallNote{Name: "household_weather", Args: `{"period":"today"}`})
	if !strings.Contains(week, "days it will rain") || strings.Contains(week, "temperature now") || !strings.Contains(today, "temperature now") {
		t.Fatalf("week = %s\ntoday = %s", week, today)
	}
}

// "phim liêu trai hai" is how "Liêu Trai II" is said to a microphone.
func TestASeriesNumberSaidIsTheOneWritten(t *testing.T) {
	said := plainWords("Liêu Trai Hai Thần Kiếm Trảm Yêu Quái")
	if !holdsWords("TVB Liêu Trai II - Thần Kiếm Trảm Yêu Quái ", said) || !holdsWords("Liêu Trai 2 Thần Kiếm Trảm Yêu Quái", said) {
		t.Fatal("hai, II and 2 are one number")
	}
	if holdsWords("TVB Liêu Trai III - Thần Kiếm Trảm Yêu Quái", said) {
		t.Fatal("III is another series")
	}
}

// "mở những bài hay của Tăng Duy Tân" was answered, one time in two, with the
// list and "bạn muốn mình mở luôn không?".
func TestMusicAskedToPlayIsPlayed(t *testing.T) {
	for question, want := range map[string]bool{
		"mở những bài hay của Tăng Duy Tân":      true,
		"mo nhung bai hay cua Tang Duy Tan":      true,
		"mở giùm tao những bài hát của Tân":      true,
		"Mở toàn bộ những bài hát này đi":        true,
		"phát nhạc bolero đi":                    true,
		"play some music by Adele":               true,
		"bài nào hay của Tăng Duy Tân":           false,
		"nhạc phim giấc mơ trưa":                 false,
		"có cái kênh hài nào hay không":          false,
		"mở phim cổ trang":                       false,
		"thôi đừng mở nhạc nữa":                  false,
		"tìm bài bật tình yêu lên của Hòa Minzy": false,
	} {
		if got := asksToPlayMusic(question); got != want {
			t.Errorf("%q: %v", question, got)
		}
	}

	tools := &fakeTools{youtubeOut: map[string][]agentCard{"tân": {viewed("a", "A", 10), viewed("b", "B", 20)}}}
	brain := &fakeBrain{
		reply:  toolReply{Calls: []toolCall{call("search_youtube", map[string]any{"query": "tân"})}},
		pieces: []string{`{"kind":"playlist","title":"","picks":["c2","c1"],"open":""}` + "\nĐây [c2]."},
	}
	events, _ := ask2(t, tools, brain, "mở nhạc Tăng Duy Tân")
	if done := events[len(events)-1]; done.OpenID != "b" {
		t.Fatalf("done = %+v", done)
	}
	if said := brain.answered[len(brain.answered)-1].Content; !strings.Contains(said, "They asked you to play it") {
		t.Fatalf("the model is told it is opening: %s", said)
	}
}
