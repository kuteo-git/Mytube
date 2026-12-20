package api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// ghostStory is a 1:06:01 video watched up to 24:55.
func ghostStory() *watchedVideo {
	return &watchedVideo{
		ID: "ghost", Title: "Truyện ma: Ba Lé", Channel: "Radio đêm khuya", Duration: 3961, Position: 1495,
		Cues: []vttCue{
			{Start: 0, End: 4, Text: "Chào mừng các bạn"},
			{Start: 10, End: 14, Text: "đêm nay kể chuyện Ba Lé"},
			{Start: 1480, End: 1490, Text: "họ đi vào rừng"},
			{Start: 2292, End: 2300, Text: "con ma hiện ra"},
			{Start: 3900, End: 3950, Text: "kết thúc"},
		},
	}
}

func askOver(t *testing.T, v *watchedVideo, brain *fakeBrain, question string) []agentEvent {
	t.Helper()
	var events []agentEvent
	runAgentV2(context.Background(), agentQuestion{Question: question, Now: time.Now(), Video: v}, &fakeTools{}, brain, func(e agentEvent) {
		events = append(events, e)
	})
	if len(events) == 0 || events[len(events)-1].Type != "done" {
		t.Fatalf("the stream must end with done: %+v", events)
	}
	return events
}

func TestAMomentOfTheVideoIsATimeTheAppSeeksTo(t *testing.T) {
	brain := &fakeBrain{
		reply: toolReply{Content: "Để mình xem", Calls: []toolCall{call("read_video", map[string]any{"to": "end"})}},
		pieces: []string{
			`{"kind":"chat","title":"","picks":[],"open":"","seek":"38:12"}` + "\n",
			"Đoạn căng nhất ở [38", ":12] nha, còn [2:00:00] thì không có, [12:", "34-13:10] cũng hay.",
		},
	}
	events := askOver(t, ghostStory(), brain, "đoạn nào gay cấn nhất")

	answer := answerOf(events)
	if !strings.Contains(answer, "⟦@2292⟧") || !strings.Contains(answer, "⟦@754⟧") {
		t.Fatalf("a time within the video must be a moment the app seeks to: %q", answer)
	}
	if strings.Contains(answer, "[") || !strings.Contains(answer, "2:00:00") {
		t.Fatalf("a time past the end must stay plain text, no bracket left: %q", answer)
	}
	done := events[len(events)-1]
	if done.Seek == nil || *done.Seek != 2292 {
		t.Fatalf("the moment asked for must be sought: %+v", done.Seek)
	}
	prompt := brain.answered[1].Content
	if !strings.Contains(prompt, "[38:12] con ma hiện ra") || !strings.Contains(prompt, "[1:05:00] kết thúc") {
		t.Fatalf("the model must read the captions with their times, to the end as asked:\n%s", prompt)
	}
	here := strings.Index(prompt, "[24:55] ▶ THEY ARE HERE")
	if here < 0 || here > strings.Index(prompt, "[38:12]") || here < strings.Index(prompt, "[24:40] họ đi vào rừng") {
		t.Fatalf("where they are must be marked between what they watched and what they have not:\n%s", prompt)
	}
	if !strings.Contains(brain.answered[0].Content, "They are at 24:55") {
		t.Fatal("the model must know where they are")
	}
}

func TestAQuestionWithNoVideoKeepsItsBrackets(t *testing.T) {
	c := &citer{display: map[int]int{1: 1}}
	got := c.feed("ở [12:34] [c1]") + c.flush()
	if got != "ở [12:34] ⟦1⟧" {
		t.Fatalf("times are only read over a video: %q", got)
	}
}

func TestReadVideoStopsWhereTheyAreUnlessAskedForMore(t *testing.T) {
	v := ghostStory()
	for _, tc := range []struct {
		from, to     string
		wantFrom, wantTo int
	}{
		{"", "", 0, 1495},
		{"22:55", "", 1375, 1495},
		{"", "end", 0, 3961},
		{"", "38:12", 0, 2292},
		{"50:00", "40:00", 3000, 3000},
		{"", "9:99:99", 0, 1495},
	} {
		from, to := readRange(tc.from, tc.to, v)
		if from != tc.wantFrom || to != tc.wantTo {
			t.Errorf("read_video(%q, %q) = %d..%d, want %d..%d", tc.from, tc.to, from, to, tc.wantFrom, tc.wantTo)
		}
	}
}

func TestReadVideoSaysPlainlyWhenThereAreNoCaptions(t *testing.T) {
	v := ghostStory()
	v.Cues = nil
	tool, _ := agentToolNamed(videoTools, "read_video")
	got := tool.run(context.Background(), agentEnv{q: agentQuestion{Video: v}}, json.RawMessage(`{}`))
	if !strings.Contains(got.Text, "no captions") {
		t.Fatalf("got %q", got.Text)
	}
}

func TestOnlyAQuestionOverAVideoIsGivenItsTools(t *testing.T) {
	plain := toolsFor(context.Background(), agentQuestion{}, &fakeTools{})
	if _, ok := agentToolNamed(plain, "read_video"); ok {
		t.Fatal("read_video without a video")
	}
	over := toolsFor(context.Background(), agentQuestion{Video: ghostStory()}, &fakeTools{})
	if _, ok := agentToolNamed(over, "read_video"); !ok {
		t.Fatal("read_video missing over a video")
	}
}

func TestALongTranscriptIsCutEvenlyAndStillCoversTheWholeStretch(t *testing.T) {
	var cues []vttCue
	for i := range 200 {
		cues = append(cues, vttCue{Start: float64(i * 30), End: float64(i*30 + 25), Text: strings.Repeat("lời ", 100)})
	}
	text := transcriptText(cues, 0, 6000, -1, 4000)
	if n := len([]rune(text)); n > 4000*2 {
		t.Fatalf("too long: %d runes", n)
	}
	if !strings.HasPrefix(text, "[0:00]") || !strings.Contains(text, "[1:39:30]") {
		t.Fatalf("the whole stretch must still be there: %q…", text[:80])
	}
}

func TestChaptersWrittenInTheDescriptionAreRead(t *testing.T) {
	desc := "Xin chào\n0:00 Mở đầu\n02:15 - Vào rừng\nCon ma 38:12\n1:00:00 Hết\n2:00:00 Ngoài video"
	got := descriptionChapters(desc, 3961)
	want := []videoChapter{{0, "Mở đầu"}, {135, "Vào rừng"}, {2292, "Con ma"}, {3600, "Hết"}}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("chapter %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	if descriptionChapters("0:00 a\n1:00 b", 600) != nil {
		t.Fatal("two times are not chapters")
	}
	if descriptionChapters("1:00 a\n2:00 b\n3:00 c", 600) != nil {
		t.Fatal("chapters start at 0:00")
	}
}

func TestTheModelsChaptersAreOrderedAndStartAtTheBeginning(t *testing.T) {
	answer := "```json\n" + `{"chapters":[{"at":"5:00","title":"Vào rừng"},{"at":"0:12","title":"Mở đầu"},{"at":"38:12","title":"Con ma"},{"at":"5:00","title":"Lặp"},{"at":"2:00:00","title":"Ngoài"}],"questions":["Ba Lé là ai?","Con ma muốn gì?","Thừa"]}` + "\n```"
	k, err := chaptersFrom(answer, ghostStory())
	if err != nil {
		t.Fatal(err)
	}
	want := []videoChapter{{0, "Mở đầu"}, {300, "Vào rừng"}, {2292, "Con ma"}}
	if len(k.Chapters) != 3 || k.Chapters[0] != want[0] || k.Chapters[1] != want[1] || k.Chapters[2] != want[2] {
		t.Fatalf("got %+v", k.Chapters)
	}
	if len(k.Questions) != 2 {
		t.Fatalf("two questions at most: %v", k.Questions)
	}
}

func TestAKeptAnswerGivesTheModelItsTimesBackAsWritten(t *testing.T) {
	if got := spokenCitations("con ma ở ⟦@2292⟧ ⟦1⟧"); got != "con ma ở [38:12]" {
		t.Fatalf("got %q", got)
	}
}

func TestEachVideoHasItsOwnConversation(t *testing.T) {
	s := newAgentStore(t.TempDir())
	if err := s.add(agentThread("p", "ghost"), agentRecord{Question: "tóm tắt"}); err != nil {
		t.Fatal(err)
	}
	if n := len(s.recent(agentThread("p", ""), 10)); n != 0 {
		t.Fatalf("the profile's own conversation has %d turns of the video's", n)
	}
	if n := len(s.recent(agentThread("p", "other"), 10)); n != 0 {
		t.Fatalf("another video's has %d", n)
	}
	if n := len(s.recent(agentThread("p", "ghost"), 10)); n != 1 {
		t.Fatalf("the video's own has %d", n)
	}
}

func TestParseClock(t *testing.T) {
	for in, want := range map[string]int{"12:34": 754, "1:02:03": 3723, "90": 90, " 0:05 ": 5} {
		if got, ok := parseClock(in); !ok || got != want {
			t.Errorf("parseClock(%q) = %d, %v", in, got, ok)
		}
	}
	for _, in := range []string{"", "12:60", "abc", "1:60:00"} {
		if _, ok := parseClock(in); ok {
			t.Errorf("parseClock(%q) must fail", in)
		}
	}
}

func TestAWholeReadLiftsWhatTheAnswerHoldsBack(t *testing.T) {
	v := &watchedVideo{Position: 60, Duration: 600}
	asked := []agentCallNote{{Name: "read_video", Args: `{"to":"end","whole":true}`}}
	if !toldWhole(asked) {
		t.Fatal("read_video with whole is a question for all of it")
	}
	if toldWhole([]agentCallNote{{Name: "read_video", Args: `{"to":"end"}`}}) {
		t.Fatal("reading to the end for a moment is not a question for all of it")
	}
	if rules := answerVideoRules(v, true); strings.Contains(rules, "Never tell what is said") || !strings.Contains(rules, "the ending included") {
		t.Fatalf("asked for all of it, the answer still holds back:\n%s", rules)
	}
	if rules := answerVideoRules(v, false); !strings.Contains(rules, "Never tell what is said") {
		t.Fatalf("not asked, the answer must hold back:\n%s", rules)
	}
}

func TestAJudgementReadsTheWholeVideoAndItsComments(t *testing.T) {
	v := ghostStory()
	if rules := chooseVideoRules(v); !strings.Contains(rules, `worth watching on ("hay không", "có đáng xem", "xem tiếp không"): read_video to "end" and video_comments, both`) {
		t.Fatalf("a judgement is not sent to read all of it:\n%s", rules)
	}
	if rules := answerVideoRules(v, false); !strings.Contains(rules, "not you") {
		t.Fatalf("the answer may take where they are for its own:\n%s", rules)
	}
}

func TestATimeIsWrittenOnlyInItsBracket(t *testing.T) {
	if rules := answerVideoRules(ghostStory(), false); !strings.Contains(rules, `not "0:00 Mở đầu [0:00]"`) {
		t.Fatalf("the answer may write a time twice:\n%s", rules)
	}
}
