package api

import (
	"slices"
	"strings"
	"testing"
	"time"

	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
)

// "tập chính" is how "tập chín" is heard: with no episode told, the series
// opened at the one they were in, 27, three times in three (2026-12-31).
func TestAnEpisodeHeardWrongIsNotTheOneTheyAreIn(t *testing.T) {
	for _, c := range []struct {
		question string
		first    int // 0 is the list, with nothing opened
	}{
		{"tham vọng giàu sang tập chính", 9},
		{"tham vọng giàu sang tập ngoài phố", 0},
		{"mở tham vọng giàu sang tập 12", 12},
		{"mở tham vọng giàu sang", 37},
		{"mở tham vọng giàu sang tập tiếp theo đi", 37},
		{"mở tập đang coi của tham vọng giàu sang", 37},
	} {
		tools := &fakeTools{episodesOut: thamVong(47, &seriesPlace{1, 37, false})}
		events, rec := ask2(t, tools, &fakeBrain{reply: openReply(nil)}, c.question)
		opened := events[len(events)-1].OpenID
		if c.first == 0 {
			if opened != "" || len(rec.Shown) != 47 {
				t.Errorf("%q opened %q, showed %d", c.question, opened, len(rec.Shown))
			}
			continue
		}
		if got := episodesShown(rec.Shown); opened == "" || got[0] != c.first {
			t.Errorf("%q opened %q, episodes %v", c.question, opened, got)
		}
	}
}

// The model asks for the list as often as for the opening of "tập chính".
func TestTheEpisodeHeardWrongOpensThoughTheListWasAskedFor(t *testing.T) {
	tools := &fakeTools{episodesOut: thamVong(47, &seriesPlace{1, 37, false})}
	list := openReply(map[string]any{"open": false})
	if events, rec := ask2(t, tools, &fakeBrain{reply: list}, "tham vọng giàu sang tập chính"); events[len(events)-1].OpenID == "" || rec.Shown[0].Number != 9 {
		t.Errorf("opened %q", events[len(events)-1].OpenID)
	}
	if events, _ := ask2(t, tools, &fakeBrain{reply: list}, "tham vọng giàu sang có mấy tập"); events[len(events)-1].OpenID != "" {
		t.Error("a list asked for was opened")
	}
}

// "ngày mốt" was told as "thứ Hai 03/01" of a Sunday.
func TestTheAnswerKnowsTheDaysAhead(t *testing.T) {
	system, _ := answerPrompt(agentQuestion{Question: "còn ngày mốt thì sao", Now: time.Date(2026, 12, 31, 23, 0, 0, 0, time.UTC)})
	for _, want := range []string{"2027-01-02 (ngày mai, Thứ bảy)", "2027-01-03 (ngày mốt, Chủ nhật)"} {
		if !strings.Contains(system, want) {
			t.Errorf("not told %q", want)
		}
	}
}

// Told of tomorrow and the day after, the answer about the week said it was dry
// and left out the rain that came later in it.
func TestAnAnswerAboutTheWeekIsNotToldOfTwoDays(t *testing.T) {
	system, _ := answerPrompt(agentQuestion{Question: "thời tiết tuần này như thế nào", Now: time.Date(2026, 12, 31, 23, 0, 0, 0, time.UTC)})
	if strings.Contains(system, "The days ahead") {
		t.Error("the answer about the week is told of tomorrow and the day after")
	}
}

func TestHeardEpisode(t *testing.T) {
	for question, want := range map[string]int{
		"tham vọng giàu sang tập hai mươi lăm": 25, "tập ba hai": 32, "tập mười đi": 10, "tập bốn mươi ba": 43,
		"tập một trăm lẻ hai": 102, "tập sáu": 6, "tập năm": 5, "tập 19": 19, "tập chính": 9, "luyện tập cùng ba tập mười bốn": 14,
		"tập sau": 0, "tập đầu tiên": 0, "tập chính thức": -1, "tập luyện": -1, "tập ngoài phố": -1, "mở tham vọng giàu sang": 0,
	} {
		number, unheard := heardEpisode(question)
		if unheard {
			number = -1
		}
		if number != want {
			t.Errorf("%q is %d, want %d", question, number, want)
		}
	}
}

// "tập luyện" was opened at episode 1, a number nobody said.
func TestANumberNobodySaidOpensNothing(t *testing.T) {
	tools := &fakeTools{episodesOut: thamVong(47, &seriesPlace{1, 37, false})}
	events, rec := ask2(t, tools, &fakeBrain{reply: openReply(map[string]any{"episode": 1})}, "mở tham vọng giàu sang tập luyện")
	if opened := events[len(events)-1].OpenID; opened != "" || len(rec.Shown) != 47 {
		t.Errorf("opened %q, showed %d", opened, len(rec.Shown))
	}
}

// Asked about the day after tomorrow, the forecast was asked for a period it
// does not have, and that was the answer: "mình chưa xem được".
func TestAServiceThatRefusesWhatItWasAskedIsAskedAgain(t *testing.T) {
	forecast := agentService{ID: "w", Name: "Forecast", When: "x", URL: "http://x/", Params: []servicePair{{"period", "{period}"}}}
	wrong := toolReply{Calls: []toolCall{call("service_w", map[string]any{"period": "day_after"})}}
	right := toolReply{Calls: []toolCall{call("service_w", map[string]any{"period": "week"})}}
	chat := []string{`{"kind":"chat","picks":[]}` + "\nKhông mưa."}

	src := &fakeTools{serviceList: []agentService{forecast}, serviceSays: "T7 02/01 24-32", serviceRefuses: map[string]error{
		`{"period":"day_after"}`: serviceFailure{Code: failStatus, Status: 400, Detail: "period is tomorrow or week"}}}
	brain := &fakeBrain{reply: wrong, then: []toolReply{right}, pieces: chat}
	ask2(t, src, brain, "còn ngày mốt thì sao")
	if len(src.pluginRuns) != 2 {
		t.Fatalf("runs = %q", src.pluginRuns)
	}
	if said := brain.chose[len(brain.chose)-1].Content; !strings.Contains(said, "period is tomorrow or week") {
		t.Fatalf("not told why it was refused: %s", said)
	}
	if !slices.Equal(brain.offered, []string{"service_w"}) {
		t.Fatalf("a page's words could reach %q", brain.offered)
	}
	if said := brain.answered[len(brain.answered)-1].Content; strings.Contains(said, "failed") || !strings.Contains(said, "24-32") {
		t.Fatalf("answered from %s", said)
	}

	down := &fakeTools{serviceList: []agentService{forecast}, serviceRefuses: map[string]error{
		`{"period":"day_after"}`: serviceFailure{Code: failStatus, Status: 503, Detail: "down"}}}
	brain = &fakeBrain{reply: wrong, then: []toolReply{right}, pieces: chat}
	ask2(t, down, brain, "còn ngày mốt thì sao")
	if len(down.pluginRuns) != 1 || !strings.Contains(brain.answered[len(brain.answered)-1].Content, "failed") {
		t.Fatalf("a service that is down was asked again: %q", down.pluginRuns)
	}
}

// "mưa chân phố củ" was looked for as heard: nothing the model was told
// named the series the asker watches every day.
func TestTheModelIsToldTheSeriesTheyFollow(t *testing.T) {
	now := time.Now()
	vids := []*catalogv1.Video{
		seriesPart("a", "MƯA TRÊN PHỐ CŨ TẬP 27- Phim hay 2025", 1, now),
		seriesPart("b", "MƯA TRÊN PHỐ CŨ TẬP 26- Phim hay 2025", 1, now),
		seriesPart("c", "Tham Vọng Giàu Sang - Tập 5", 1, now),
		seriesPart("d", "Một video lẻ", 1, now),
		seriesPart("e", "Tham Vọng Giàu Sang - Tập 4", 1, now),
		// One part is no series they follow: a ghost story with a number in its
		// title sent a question about a singer off its name (2027-01-01).
		seriesPart("f", "Chuyện Ma - Tập 348", 1, now),
		{Id: "plex-1", Title: "Người Viking Cuối Cùng", Channel: &catalogv1.Channel{Id: "plex-library-1", Name: "Phim ảnh"}},
		{Id: "plex-2", Title: "F1", Channel: &catalogv1.Channel{Id: "plex-library-1", Name: "Phim ảnh"}},
	}
	if got := followingOf(vids); !slices.Equal(got, []string{"MƯA TRÊN PHỐ CŨ", "Tham Vọng Giàu Sang"}) {
		t.Fatalf("following = %q", got)
	}
	system := chooseMessages(agentQuestion{Question: "x", Now: now, Following: followingOf(vids)})[0].Content
	if !strings.Contains(system, "MƯA TRÊN PHỐ CŨ; Tham Vọng Giàu Sang") {
		t.Fatal("the model is not told them")
	}
}
