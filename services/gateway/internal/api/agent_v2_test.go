package api

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
	ingestv1 "github.com/lucnguyen/local-youtube/gen/go/ingest/v1"
)

// fakeBrain answers call 1 with a scripted reply and streams call 2's
// scripted pieces, recording what it was shown.
type fakeBrain struct {
	reply toolReply
	// then is what each later choose call answers, in turn; past its end, nothing.
	then      []toolReply
	chooses   int
	chooseErr error
	pieces    []string
	// slow holds back every piece after the first this long.
	slow time.Duration
	// offered is the tools the last choose was given.
	offered []string
	// What call 1 and call 2 were given.
	chose    []chatMessage
	answered []chatMessage
}

func (b *fakeBrain) choose(_ context.Context, m []chatMessage, tools []toolSchema) (toolReply, error) {
	b.chose, b.offered = m, nil
	for _, t := range tools {
		b.offered = append(b.offered, t.Function.Name)
	}
	b.chooses++
	if b.chooses == 1 {
		return b.reply, b.chooseErr
	}
	if i := b.chooses - 2; i < len(b.then) {
		return b.then[i], nil
	}
	return toolReply{Model: b.reply.Model}, nil
}

func (b *fakeBrain) respond(_ context.Context, m []chatMessage, onDelta func(string)) error {
	b.answered = m
	for i, p := range b.pieces {
		if i == 1 && b.slow > 0 {
			time.Sleep(b.slow)
		}
		onDelta(p)
	}
	return nil
}

func call(name string, args map[string]any) toolCall {
	blob, _ := json.Marshal(args)
	return toolCall{Name: name, Args: string(blob)}
}

func ask2(t *testing.T, tools *fakeTools, brain *fakeBrain, question string, records ...agentRecord) ([]agentEvent, agentRecord) {
	t.Helper()
	var events []agentEvent
	rec := runAgentV2(context.Background(), agentQuestion{Question: question, Records: records, Now: time.Now()}, tools, brain, func(e agentEvent) {
		events = append(events, e)
	})
	if len(events) == 0 || events[len(events)-1].Type != "done" {
		t.Fatalf("the stream must end with done: %+v", events)
	}
	return events, rec
}

func eventsOf(events []agentEvent, kind string) []agentEvent {
	var out []agentEvent
	for _, e := range events {
		if e.Type == kind {
			out = append(out, e)
		}
	}
	return out
}

func answerOf(events []agentEvent) string {
	var b strings.Builder
	for _, e := range eventsOf(events, "answer") {
		b.WriteString(e.Delta)
	}
	return b.String()
}

func viewed(id, title string, views int64) agentCard {
	c := agentVideo(sourceYouTube, id, title)
	c.Video.ViewCount = views
	c.Video.DurationSeconds = 240
	return c
}

func TestTheAnswerShowsTheCardsTheModelChoseOnceInItsOrder(t *testing.T) {
	tools := &fakeTools{youtubeOut: map[string][]agentCard{"bolero": {viewed("a", "A", 10), viewed("b", "B", 20), viewed("c", "C", 30)}}}
	brain := &fakeBrain{
		reply:  toolReply{Content: "Để mình tìm bolero", Calls: []toolCall{call("search_youtube", map[string]any{"query": "bolero"})}},
		pieces: []string{`{"kind":"playlist","title":"Bolero","picks":["c2","c1"],"open":""}`, "\nBài này [c2] hay, còn [c", "1] nữa, [c3] thì không."},
	}
	events, rec := ask2(t, tools, brain, "bolero")

	cards := eventsOf(events, "cards")
	if len(cards) != 1 || agentIDs(cards[0].Cards) != "b,a" || cards[0].Intent != intentPlaylist {
		t.Fatalf("one cards event with the picks in order, got %+v", cards)
	}
	if got := answerOf(events); got != "Bài này ⟦1⟧ hay, còn ⟦2⟧ nữa, thì không." {
		t.Fatalf("citations become shown numbers and an unpicked one is dropped: %q", got)
	}
	reply := eventsOf(events, "reply")
	if len(reply) != 1 || reply[0].Text != "Để mình tìm bolero" || reply[0].Code != statusLooking {
		t.Fatalf("the quick line comes first: %+v", reply)
	}
	done := events[len(events)-1]
	if done.Intent != intentPlaylist || done.PlaylistTitle != "Bolero" || done.MoreQuery != "bolero" {
		t.Fatalf("done carries the kind and the playlist's name: %+v", done)
	}
	if agentIDs(rec.Shown) != "b,a" || rec.Kind != "playlist" || len(rec.Calls) != 1 || rec.Calls[0].Name != "search_youtube" {
		t.Fatalf("the kept turn records what was looked up and shown: %+v", rec)
	}
}

func TestTheModelIsShownTheRealResultsNumbered(t *testing.T) {
	tools := &fakeTools{youtubeOut: map[string][]agentCard{"us pop": {viewed("a", "Song A", 1_500_000)}}}
	brain := &fakeBrain{
		reply:  toolReply{Calls: []toolCall{call("search_youtube", map[string]any{"query": "us pop"})}},
		pieces: []string{`{"kind":"videos","picks":["c1"]}` + "\nĐây [c1]."},
	}
	ask2(t, tools, brain, "nhạc US")
	shown := brain.answered[len(brain.answered)-1].Content
	if !strings.Contains(shown, "c1 | Song A |  | 1.5M views | 4:00") || !strings.Contains(shown, `search_youtube {"query":"us pop"}`) {
		t.Fatalf("call 2 sees the numbered candidates and the calls:\n%s", shown)
	}
}

func TestAnAnswerWithNoChoiceLineShowsTheCandidatesAsTheyCame(t *testing.T) {
	cards := []agentCard{}
	for _, id := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l"} {
		cards = append(cards, viewed(id, "T"+id, 5))
	}
	tools := &fakeTools{youtubeOut: map[string][]agentCard{"x": cards}}
	brain := &fakeBrain{
		reply:  toolReply{Calls: []toolCall{call("search_youtube", map[string]any{"query": "x"})}},
		pieces: []string{strings.Repeat("Mình nghĩ là thế này nhé. ", 20)},
	}
	events, _ := ask2(t, tools, brain, "x")
	got := eventsOf(events, "cards")
	if len(got) != 1 || len(got[0].Cards) != agentCardLimit || got[0].Cards[0].id() != "a" {
		t.Fatalf("the first ten candidates: %+v", got)
	}
	if !events[len(events)-1].Fallback {
		t.Fatal("an unreadable choice is a fallback")
	}
	if !strings.Contains(answerOf(events), "Mình nghĩ") {
		t.Fatal("the words that came are kept")
	}
}

func TestSmallTalkIsAnsweredWithNoSearch(t *testing.T) {
	tools := &fakeTools{}
	brain := &fakeBrain{
		reply:  toolReply{Content: "Their message is thanks. Answer briefly.\n\nKhông có gì nha!", Model: "claude-haiku-5-5"},
		pieces: []string{`{"kind":"chat","picks":[]}`, "\nKhông có gì nha!"},
	}
	events, rec := ask2(t, tools, brain, "cảm ơn")
	if answerOf(events) != "Không có gì nha!" || len(eventsOf(events, "cards")) != 0 || len(eventsOf(events, "reply")) != 0 || events[len(events)-1].Intent != intentChat {
		t.Fatalf("the second call's answer and nothing else: %+v", events)
	}
	if rec.Kind != "chat" || rec.Answer != "Không có gì nha!" || len(rec.Calls) != 0 {
		t.Fatalf("kept as chat: %+v", rec)
	}
}

func TestAFallbackModelThatCannotCallToolsStillSearches(t *testing.T) {
	tools := &fakeTools{youtubeOut: map[string][]agentCard{"quang lê": {viewed("q", "Quang Lê", 9)}}}
	brain := &fakeBrain{
		reply:  toolReply{Content: "Quang Lê hát hay lắm", Model: "deepseek-chat"},
		pieces: []string{`{"kind":"videos","picks":["c1"]}` + "\nNè [c1]."},
	}
	events, _ := ask2(t, tools, brain, "quang lê")
	if c := eventsOf(events, "cards"); len(c) != 1 || agentIDs(c[0].Cards) != "q" {
		t.Fatalf("the question is searched as typed: %+v", events)
	}
	if !events[len(events)-1].Fallback {
		t.Fatal("marked a fallback")
	}
}

func TestAFailedFirstCallSearchesTheQuestionAsTyped(t *testing.T) {
	tools := &fakeTools{libraryOut: map[string][]agentCard{"sơn tùng": {agentVideo(sourceLibrary, "l", "Lib")}}}
	brain := &fakeBrain{chooseErr: errors.New("timeout"), pieces: []string{`{"kind":"videos","picks":["c1"]}` + "\nĐây."}}
	events, _ := ask2(t, tools, brain, "sơn tùng")
	if c := eventsOf(events, "cards"); len(c) != 1 || agentIDs(c[0].Cards) != "l" || !events[len(events)-1].Fallback {
		t.Fatalf("library and YouTube as typed: %+v", events)
	}
}

func TestShownVideosAreSortedByTheServerNotTheModel(t *testing.T) {
	earlier := agentRecord{Question: "nhạc Quang Lê", Shown: []agentCard{viewed("a", "A", 6_100_000), viewed("b", "B", 29_600_000), viewed("c", "C", 900)}}
	brain := &fakeBrain{
		reply:  toolReply{Calls: []toolCall{call("shown_videos", map[string]any{"order": "popular"})}},
		pieces: []string{`{"kind":"videos","picks":["c1","c2","c3"],"open":"c1"}` + "\nBài [c1] nhiều view nhất."},
	}
	events, _ := ask2(t, &fakeTools{}, brain, "bài nào view cao nhất", earlier)
	if c := eventsOf(events, "cards"); len(c) != 1 || agentIDs(c[0].Cards) != "b,a,c" {
		t.Fatalf("the most viewed first: %+v", c)
	}
	if events[len(events)-1].OpenID != "b" {
		t.Fatal("open names a chosen card")
	}
}

func TestTheConversationTellsTheModelWhatWasLookedUp(t *testing.T) {
	earlier := agentRecord{
		Question: "ca sĩ US hot 2026",
		Calls:    []agentCallNote{{Name: "music_chart", Args: `{"market":"us"}`}},
		Shown:    []agentCard{viewed("a", "Espresso", 2_000_000)},
		Answer:   "Đây là chart Mỹ ⟦1⟧",
	}
	brain := &fakeBrain{reply: toolReply{Content: "Mình đã xem chart Mỹ", Model: "claude-haiku-5-5"}}
	ask2(t, &fakeTools{}, brain, "keyword mày search là gì", earlier)
	text := brain.chose[len(brain.chose)-1].Content
	for _, want := range []string{"Person: ca sĩ US hot 2026", `You looked up: music_chart {"market":"us"}`, "1. Espresso", "You said: Đây là chart Mỹ\n"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in:\n%s", want, text)
		}
	}
}

func TestTheChartToolReadsTheMarketAsked(t *testing.T) {
	tools := &fakeTools{}
	brain := &fakeBrain{
		reply:  toolReply{Calls: []toolCall{call("music_chart", map[string]any{"market": "us"})}},
		pieces: []string{`{"kind":"videos","picks":["c1"]}` + "\nĐây là chart Mỹ."},
	}
	ask2(t, tools, brain, "ca sĩ US hot")
	if tools.chartRegion != regionUS {
		t.Fatalf("the US chart, got %q", tools.chartRegion)
	}
	if !strings.Contains(brain.answered[len(brain.answered)-1].Content, "music_chart is the United States chart") {
		t.Fatal("call 2 is told whose chart it is")
	}
}

func TestKaraokeIsLeftOutUnlessAskedFor(t *testing.T) {
	cards := []agentCard{viewed("k", "Mưa Chiều Karaoke", 9), viewed("s", "Mưa Chiều", 8)}
	if got := agentIDs(candidatesOf("mưa chiều", []toolResult{{Cards: cards}})); got != "s" {
		t.Fatalf("no karaoke: %s", got)
	}
	if got := agentIDs(candidatesOf("mưa chiều karaoke", []toolResult{{Cards: cards}})); got != "k,s" {
		t.Fatalf("karaoke asked for: %s", got)
	}
}

func TestAnExactFilmNeedsNoModel(t *testing.T) {
	tools := &fakeTools{exact: []agentCard{agentFilm("plex-1", "Dune")}}
	brain := &fakeBrain{chooseErr: errors.New("must not be called")}
	events, rec := ask2(t, tools, brain, "dune")
	if brain.chose != nil || agentIDs(eventsOf(events, "cards")[0].Cards) != "plex-1" || rec.Calls[0].Name != "exact_film" {
		t.Fatalf("answered without the model and kept: %+v %+v", events, rec)
	}
}

func TestSplitHeaderWaitsForTheWholeLine(t *testing.T) {
	if _, _, s := splitHeader(`{"kind":"videos","picks":["c1"`, false); s != headerWaiting {
		t.Fatal("half a line waits")
	}
	h, rest, s := splitHeader("```json\n{\"kind\":\"films\",\"title\":\"a {b}\",\"picks\":[\"c2\"]}\n```\nXem nè", false)
	if s != headerFound || h.Kind != "films" || h.Title != "a {b}" || rest != "Xem nè" {
		t.Fatalf("a fenced line is read: %v %+v %q", s, h, rest)
	}
	if _, _, s := splitHeader("Mình tìm được mấy bài", false); s != headerWaiting {
		t.Fatal("a few words may still be reasoning before the line")
	}
	if _, _, s := splitHeader(strings.Repeat("Mình tìm được mấy bài. ", 120), false); s != headerMissing {
		t.Fatal("a long text with no line has none")
	}
}

// Seen on the phone: asked "video nau pho", the model reasoned in English
// before its choice line, and the reasoning, the line and the answer were
// all shown as the answer, the picks unread.
func TestReasoningBeforeTheChoiceLineIsNeverShown(t *testing.T) {
	tools := &fakeTools{youtubeOut: map[string][]agentCard{"q": {viewed("a", "A", 1), viewed("b", "B", 9)}}}
	brain := &fakeBrain{
		reply: toolReply{Calls: []toolCall{call("search_youtube", map[string]any{"query": "q"})}},
		pieces: []string{
			"Person asked for \"video nau pho\" (cooking pho videos). Pick c2 (3.2M).",
			"\n\nAnswer in Vietnamese, friendly.\n\n",
			`{"kind": "videos", "title": "", "picks": ["c2"], "open": ""}` + "\nMình tìm được [c2] nè.",
		},
	}
	events, _ := ask2(t, tools, brain, "q")
	if got := answerOf(events); got != "Mình tìm được ⟦1⟧ nè." {
		t.Fatalf("answer = %q", got)
	}
	if cards := eventsOf(events, "cards"); len(cards) != 1 || agentIDs(cards[0].Cards) != "b" {
		t.Fatalf("the picks were not read: %+v", cards)
	}
}

// An answer the model wrote with no choice line at all is still said.
func TestAnAnswerWithNoChoiceLineIsStillSaid(t *testing.T) {
	tools := &fakeTools{youtubeOut: map[string][]agentCard{"q": {viewed("a", "A", 1)}}}
	brain := &fakeBrain{
		reply:  toolReply{Calls: []toolCall{call("search_youtube", map[string]any{"query": "q"})}},
		pieces: []string{"Mình tìm được ", "mấy bài nè."},
	}
	events, _ := ask2(t, tools, brain, "q")
	if got := answerOf(events); got != "Mình tìm được mấy bài nè." {
		t.Fatalf("answer = %q", got)
	}
}

func TestACitationSplitAcrossPiecesIsHeldUntilWhole(t *testing.T) {
	c := &citer{display: map[int]int{7: 1, 3: 2}}
	got := c.feed("Nghe [c") + c.feed("7, c") + c.feed("3] đi [") + c.flush()
	if got != "Nghe ⟦1⟧⟦2⟧ đi [" {
		t.Fatalf("%q", got)
	}
	if got := (&citer{}).feed("[âm nhạc] vui"); got != "[âm nhạc] vui" {
		t.Fatalf("brackets that are not citations stay: %q", got)
	}
}

func TestReadEventsJoinsTheStreamedPieces(t *testing.T) {
	stream := "data: {\"model\":\"claude-haiku-5-5\",\"choices\":[{\"delta\":{\"content\":\"Xin \"}}]}\n\n" +
		": keep-alive\n\ndata: {\"choices\":[{\"delta\":{\"content\":\"chào\"}}]}\n\ndata: [DONE]\n\n"
	var b strings.Builder
	model, err := readEvents(strings.NewReader(stream), func(d string) { b.WriteString(d) })
	if err != nil || b.String() != "Xin chào" || model != "claude-haiku-5-5" {
		t.Fatalf("%q %q %v", b.String(), model, err)
	}
}

func TestTheStoreKeepsTheNewestTurnsUnderAHashedName(t *testing.T) {
	s := newAgentStore(t.TempDir())
	for i := 0; i < agentRecordsKept+5; i++ {
		if err := s.add("../../etc/x", agentRecord{Question: string(rune('a' + i%26))}); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(s.read("../../etc/x")); n != agentRecordsKept {
		t.Fatalf("kept %d", n)
	}
	if got := s.recent("../../etc/x", 2); len(got) != 2 {
		t.Fatalf("recent: %d", len(got))
	}
	if filepath.Dir(s.path("../../etc/x")) != s.dir || strings.Contains(filepath.Base(s.path("../../etc/x")), "etc") {
		t.Fatal("the file stays in the store's folder")
	}
	if err := s.forget("../../etc/x"); err != nil || len(s.read("../../etc/x")) != 0 {
		t.Fatal("forgotten with the profile")
	}
}

func TestOnlyAKnownProfileHasAConversation(t *testing.T) {
	dir := t.TempDir()
	g := &Gateway{configDir: dir, devUserID: "u_luc"}
	if _, ok := g.agentProfile("u_luc"); !ok {
		t.Fatal("the default profile is known")
	}
	if _, ok := g.agentProfile("../x"); ok {
		t.Fatal("an unknown id is not")
	}
	if err := os.WriteFile(filepath.Join(dir, "profiles.json"), []byte(`[{"id":"u_vo","name":"Vo"}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := g.agentProfile("u_vo"); !ok {
		t.Fatal("a listed profile is known")
	}
}

func TestAQuickLineThatThinksAloudIsLeftForTheAppToWord(t *testing.T) {
	if statusLine("The most recent results shown were the bolero list, so I'll check them.", false) != "" {
		t.Fatal("plain English for a Vietnamese reader is the model thinking")
	}
	if statusLine("Let me look that up", true) != "Let me look that up" {
		t.Fatal("English for an English reader is kept")
	}
	if statusLine("Mình tìm nhé", false) != "Mình tìm nhé" {
		t.Fatal("a short line is kept")
	}
	if statusLine("The person asks \"list đó ở VN mà nhỉ\". Likely they want the chart, in the Vietnamese market. I'll check the Vietnamese chart and search for it.", false) != "" {
		t.Fatal("a long line is the model thinking")
	}
}

func TestAPassageFoundInTheCaptionsOpensWhereItIsSaid(t *testing.T) {
	said := agentCard{Source: sourceTranscript, Video: &externalVideoDTO{ID: "talk", Title: "Lex Fridman #400"}, StartSeconds: 754, passage: "the transformer was the turning point"}
	tools := &fakeTools{transcriptOut: map[string][]agentCard{"transformer turning point": {said}}}
	brain := &fakeBrain{
		reply:  toolReply{Calls: []toolCall{call("search_transcripts", map[string]any{"query": "transformer là bước ngoặt", "english": "transformer turning point"})}},
		pieces: []string{`{"kind":"videos","title":"","picks":["c1"],"open":""}` + "\n", "Ở phút 12 [c1]."},
	}
	events, _ := ask2(t, tools, brain, "video nào nói transformer là bước ngoặt")
	cards := eventsOf(events, "cards")
	if len(cards) != 1 || len(cards[0].Cards) != 1 || cards[0].Cards[0].StartSeconds != 754 {
		t.Fatalf("cards = %+v, want the talk at 754s", cards)
	}
	var shown strings.Builder
	for _, m := range brain.answered {
		shown.WriteString(m.Content)
	}
	if !strings.Contains(shown.String(), `says at 12:34: "the transformer was the turning point"`) {
		t.Fatalf("the model was not shown what is said:\n%s", shown.String())
	}
}

func TestMostWatchedReadsTheDatesInTheHouseholdsZone(t *testing.T) {
	top := agentCard{Source: sourceHistory, Video: &externalVideoDTO{ID: "a", Title: "Bolero"}}
	tools := &fakeTools{mostWatchedOut: []agentCard{top}}
	brain := &fakeBrain{
		reply:  toolReply{Calls: []toolCall{call("most_watched", map[string]any{"since": "2026-12-14", "until": ""})}},
		pieces: []string{`{"kind":"videos","title":"","picks":["c1"],"open":""}` + "\n", "Tuần này [c1]."},
	}
	events, _ := ask2(t, tools, brain, "tuần này xem gì nhiều nhất")
	if got := tools.watchedSince.Format("2006-01-02 15:04"); got != "2026-12-14 00:00" || !tools.watchedUntil.IsZero() {
		t.Fatalf("asked %s to %v, want from midnight on the 14th, open-ended", got, tools.watchedUntil)
	}
	if cards := eventsOf(events, "cards"); len(cards) != 1 || len(cards[0].Cards) != 1 {
		t.Fatalf("cards = %+v", cards)
	}
}

func TestChannelsAreRankedByTheirVideosOnTheTopic(t *testing.T) {
	video := func(id, channel string, subs int64) *catalogv1.Video {
		return &catalogv1.Video{Id: id, Channel: &catalogv1.Channel{Id: channel, Name: channel, SubscriberCount: subs}}
	}
	cards := channelsOf([]*catalogv1.Video{
		video("1", "big", 9_000_000), video("2", "tinhte", 1_000_000), video("3", "tinhte", 1_000_000), video("4", "small", 10),
	}, 2)
	if len(cards) != 2 || cards[0].Channel.ID != "tinhte" || cards[0].Channel.Videos != 2 || cards[1].Channel.ID != "big" {
		t.Fatalf("channels = %+v %+v", cards[0].Channel, cards[1].Channel)
	}
	if cards[0].id() != "channel:tinhte" || cards[0].title() != "tinhte" {
		t.Fatalf("id %q title %q", cards[0].id(), cards[0].title())
	}
}

func TestAPluginThatChangesSomethingWaitsForYes(t *testing.T) {
	light := pluginTool{plugin: "ha", tool: "HassTurnOn", wire: "ha_HassTurnOn", description: "Turns a device on",
		schema: map[string]any{"type": "object", "properties": map[string]any{"name": map[string]any{"type": "string"}}}}
	weather := pluginTool{plugin: "household", tool: "weather", wire: "household_weather", description: "The weather", readOnly: true}
	tools := &fakeTools{pluginTools: []pluginTool{light, weather}}

	brain := &fakeBrain{
		reply:  toolReply{Calls: []toolCall{call("ha_HassTurnOn", map[string]any{"name": "đèn phòng khách"}), call("household_weather", map[string]any{})}},
		pieces: []string{`{"kind":"chat","title":"","picks":[],"open":""}` + "\n", "Bật đèn phòng khách nhé?"},
	}
	_, rec := ask2(t, tools, brain, "bật đèn phòng khách và cho xem thời tiết")
	if len(tools.pluginRuns) != 1 || !strings.HasPrefix(tools.pluginRuns[0], "household_weather") {
		t.Fatalf("runs = %q: the weather is read at once, the light waits", tools.pluginRuns)
	}
	if len(rec.Actions) != 1 || rec.Actions[0].Tool != "ha_HassTurnOn" {
		t.Fatalf("actions = %+v, want the light kept for a yes", rec.Actions)
	}

	yes := &fakeBrain{
		reply:  toolReply{Calls: []toolCall{call("confirm_action", map[string]any{})}},
		pieces: []string{`{"kind":"chat","title":"","picks":[],"open":""}` + "\n", "Đã bật."},
	}
	tools.waiting = rec.Actions
	ask2(t, tools, yes, "ừ", rec)
	if len(tools.pluginRuns) != 2 || tools.pluginRuns[1] != `ha_HassTurnOn {"name":"đèn phòng khách"}` {
		t.Fatalf("runs = %q, want the light after the yes", tools.pluginRuns)
	}

	// The yes's turn was never kept (a new question cancelled it), so the
	// last kept turn still names the light: a second yes must not run it.
	ask2(t, tools, yes, "có", rec)
	if len(tools.pluginRuns) != 2 {
		t.Fatalf("runs = %q: a yes ran the light twice", tools.pluginRuns)
	}
}

// Measured 2026-12-20: "tắt đèn phòng khách bên trong" ran only ha_find,
// and the answer promised a light nobody was asked about. A turn that only
// looked at home gets a second round, and a plugin that acts at once (the
// household's word for Home Assistant: no "nhé?") sets it there and then.
func TestWhatWasFoundAtHomeIsSetInTheSameTurn(t *testing.T) {
	find := pluginTool{plugin: "ha", tool: "find", wire: "ha_find", description: "Find a device", readOnly: true}
	control := pluginTool{plugin: "ha", tool: "control", wire: "ha_control", description: "Change a device", actsAtOnce: true}
	tools := &fakeTools{pluginTools: []pluginTool{find, control}}

	brain := &fakeBrain{
		reply: toolReply{Calls: []toolCall{call("ha_find", map[string]any{"query": "đèn phòng khách trong"})}},
		then: []toolReply{{Calls: []toolCall{call("ha_control",
			map[string]any{"entity_id": "switch.liv_light_1", "service": "turn_off"})}}},
		pieces: []string{`{"kind":"chat","title":"","picks":[],"open":""}` + "\n", "Tắt đèn phòng khách trong nhé?"},
	}
	_, rec := ask2(t, tools, brain, "tắt đèn phòng khách bên trong")
	if len(rec.Actions) != 0 {
		t.Fatalf("actions = %+v: the light waited for a yes", rec.Actions)
	}
	if len(tools.pluginRuns) != 2 || !strings.HasPrefix(tools.pluginRuns[1], "ha_control") {
		t.Fatalf("runs = %q, want the search, then the light at once", tools.pluginRuns)
	}
	if got := callsLine(rec.Calls); !strings.Contains(got, "ha_find") || !strings.Contains(got, "ha_control") {
		t.Fatalf("calls = %q, want both rounds noted", got)
	}
	if last := brain.chose[len(brain.chose)-1].Content; !strings.Contains(last, "ha_find says") {
		t.Fatalf("round 2 was not shown what round 1 found: %q", last)
	}
}

// A search for videos is one round, as it always was.
func TestAVideoSearchIsOneRound(t *testing.T) {
	brain := &fakeBrain{
		reply:  toolReply{Calls: []toolCall{call("search_youtube", map[string]any{"query": "hài"})}},
		pieces: []string{`{"kind":"chat","title":"","picks":[],"open":""}` + "\n", "Đây."},
	}
	ask2(t, &fakeTools{}, brain, "video hài")
	if brain.chooses != 1 {
		t.Fatalf("chooses = %d, want 1", brain.chooses)
	}
}

func TestConfirmIsOfferedOnlyRightAfterTheQuestionAndBriefly(t *testing.T) {
	now := time.Date(2026, 12, 20, 15, 0, 0, 0, time.UTC)
	asked := agentRecord{Question: "bật đèn", Actions: []agentPending{{Tool: "ha_HassTurnOn", Args: "{}", Asked: now}}}
	if _, ok := pendingOf([]agentRecord{asked}, now.Add(time.Minute)); !ok {
		t.Fatal("the action asked about last turn is pending")
	}
	if _, ok := pendingOf([]agentRecord{asked, {Question: "nhạc bolero"}}, now.Add(time.Minute)); ok {
		t.Fatal("a turn later the action is forgotten")
	}
	if _, ok := pendingOf([]agentRecord{asked}, now.Add(agentPendingLife+time.Second)); ok {
		t.Fatal("a yes long after the question runs nothing")
	}
}

func TestBothActionsAskedInOneTurnWaitForTheYes(t *testing.T) {
	on := pluginTool{plugin: "ha", tool: "HassTurnOn", wire: "ha_HassTurnOn", description: "On"}
	off := pluginTool{plugin: "ha", tool: "HassTurnOff", wire: "ha_HassTurnOff", description: "Off"}
	tools := &fakeTools{pluginTools: []pluginTool{on, off}}
	brain := &fakeBrain{
		reply:  toolReply{Calls: []toolCall{call("ha_HassTurnOn", map[string]any{"name": "đèn"}), call("ha_HassTurnOff", map[string]any{"name": "quạt"})}},
		pieces: []string{`{"kind":"chat","title":"","picks":[],"open":""}` + "\n", "Bật đèn và tắt quạt nhé?"},
	}
	_, rec := ask2(t, tools, brain, "bật đèn tắt quạt")
	if len(rec.Actions) != 2 {
		t.Fatalf("actions = %+v, want both", rec.Actions)
	}
}

func TestATakenActionIsGoneFromTheFileBeforeItRuns(t *testing.T) {
	dir := t.TempDir()
	store := newAgentStore(dir)
	now := time.Now()
	if err := store.add("u1", agentRecord{Question: "bật đèn", Actions: []agentPending{{Tool: "ha_HassTurnOn", Args: "{}", Asked: now}}}); err != nil {
		t.Fatal(err)
	}
	if got, ok := store.takePending("u1", now); !ok || len(got) != 1 {
		t.Fatalf("first take = %v %v", got, ok)
	}
	if _, ok := store.takePending("u1", now); ok {
		t.Fatal("a second take found the action again")
	}
	if recs := newAgentStore(dir).read("u1"); len(recs) != 1 || len(recs[0].Actions) != 0 {
		t.Fatalf("on disk: %+v, want the turn kept without its action", recs)
	}
}

func TestPluginNamesAreSafeForToolCalling(t *testing.T) {
	if got := pluginWireName("home assistant", "Hass.TurnOn"); got != "home_assistant_Hass_TurnOn" {
		t.Fatalf("got %q", got)
	}
}

func TestAGenreFindsFilmsAccentsOrNot(t *testing.T) {
	film := func(id string, genres ...string) agentCard {
		return agentCard{Source: sourceFilms, Film: &filmCardDTO{ID: id, Title: id, Genres: genres}}
	}
	got := filmsWithGenre([]agentCard{film("a", "Phim Hài"), film("b", "Phim Hành Động", "Phim Gia Đình"), film("c", "Phim Hành Động")}, "hanh dong", 10)
	if len(got) != 2 || got[0].Film.ID != "b" || got[1].Film.ID != "c" {
		t.Fatalf("got %+v", got)
	}
}

func TestAVideoFoundByTitleAndCaptionsOpensAtThePassage(t *testing.T) {
	byTitle := agentCard{Source: sourceLibrary, Video: &externalVideoDTO{ID: "talk", Title: "Government hacked by AI"}}
	bySaying := agentCard{Source: sourceTranscript, Video: &externalVideoDTO{ID: "talk"}, StartSeconds: 95, passage: "the agent broke in"}
	got := candidatesOf("q", []toolResult{{Cards: []agentCard{byTitle}}, {Cards: []agentCard{bySaying}}})
	if len(got) != 1 || got[0].StartSeconds != 95 || got[0].Source != sourceTranscript || got[0].passage == "" {
		t.Fatalf("got %+v", got)
	}
}

// "tin tech nóng hôm nay" was searched with order=recent only, which sorts a
// relevance search by date: eight cards from 14 to 730 days old.
func TestATodayQuestionSearchesOnlyTodaysUploads(t *testing.T) {
	tools := &fakeTools{youtubeByWindow: map[ingestv1.UploadedWithin][]agentCard{
		ingestv1.UploadedWithin_UPLOADED_WITHIN_TODAY: {viewed("a", "A", 1), viewed("b", "B", 2), viewed("c", "C", 3)},
	}}
	brain := &fakeBrain{
		reply:  toolReply{Calls: []toolCall{call("search_youtube", map[string]any{"query": "tin công nghệ", "order": "recent", "within": "today"})}},
		pieces: []string{`{"kind":"news","title":"","picks":["c1"],"open":""}` + "\n", "[c1]"},
	}
	events, _ := ask2(t, tools, brain, "tin tech nóng hôm nay")
	if !slices.Contains(tools.youtubeWindows, ingestv1.UploadedWithin_UPLOADED_WITHIN_TODAY) || slices.Contains(tools.youtubeWindows, ingestv1.UploadedWithin_UPLOADED_WITHIN_UNSPECIFIED) {
		t.Fatalf("asked YouTube for %v, want today's uploads and never any time", tools.youtubeWindows)
	}
	if cards := eventsOf(events, "cards"); len(cards) != 1 || len(cards[0].Cards) != 1 || cards[0].Cards[0].Video.ID != "a" {
		t.Fatalf("cards = %+v, want today's", cards)
	}
}

func TestTooFewFromTodayWidensToTheWeekAndSaysSo(t *testing.T) {
	tools := &fakeTools{youtubeByWindow: map[ingestv1.UploadedWithin][]agentCard{
		ingestv1.UploadedWithin_UPLOADED_WITHIN_TODAY: {viewed("a", "A", 1)},
		ingestv1.UploadedWithin_UPLOADED_WITHIN_WEEK:  {viewed("a", "A", 1), viewed("b", "B", 2), viewed("c", "C", 3)},
	}}
	tool, _ := agentToolNamed(agentRegistry, "search_youtube")
	got := tool.run(context.Background(), agentEnv{src: tools}, json.RawMessage(`{"query":"tin","within":"today"}`))
	slices.Sort(tools.youtubeWindows)
	if !slices.Equal(tools.youtubeWindows, []ingestv1.UploadedWithin{ingestv1.UploadedWithin_UPLOADED_WITHIN_TODAY, ingestv1.UploadedWithin_UPLOADED_WITHIN_WEEK}) {
		t.Fatalf("asked %v, want today then the week", tools.youtubeWindows)
	}
	if len(got.Cards) != 3 || !strings.Contains(got.Text, "this week") {
		t.Fatalf("got %d cards, text %q", len(got.Cards), got.Text)
	}
}

// The pick timer gave up while the choice line was half sent: the rest of
// the line then went out as answer text.
func TestTheChoiceLineNeverShowsAsAnswerWhenThePickTimesOut(t *testing.T) {
	was := agentPickWait
	agentPickWait = 20 * time.Millisecond
	defer func() { agentPickWait = was }()
	tools := &fakeTools{youtubeOut: map[string][]agentCard{"q": {viewed("a", "A", 1)}}}
	brain := &fakeBrain{
		reply:  toolReply{Calls: []toolCall{call("search_youtube", map[string]any{"query": "q"})}},
		pieces: []string{`{"kind":"videos","ti`, `tle":"","picks":["c1"],"open":""}` + "\nĐây [c1].", " Hết."},
		slow:   80 * time.Millisecond,
	}
	events, _ := ask2(t, tools, brain, "q")
	if got := answerOf(events); strings.Contains(got, "picks") || strings.Contains(got, "tle") {
		t.Fatalf("answer = %q: the choice line leaked", got)
	}
}
