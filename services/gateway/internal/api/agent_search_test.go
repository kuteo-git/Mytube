package api

import (
	"context"
	"encoding/json"
	"fmt"
	ingestv1 "github.com/lucnguyen/local-youtube/gen/go/ingest/v1"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeTools answers every source from maps; a nil plan function is a model
// that never answers.
type fakeTools struct {
	planFn     func(ctx context.Context, ask agentAsk) (agentPlan, error)
	planCalls  int
	libraryOut map[string][]agentCard
	// transcriptOut is what the captions say, by query.
	transcriptOut      map[string][]agentCard
	channelsOut        map[string][]agentCard
	watchedChannelsOut []agentCard
	// pluginTools are offered; pluginRuns is every plugin call made.
	pluginTools []pluginTool
	pluginRuns  []string
	// serviceList is the household's services, serviceSays what each answers.
	serviceList []agentService
	serviceSays string
	// serviceRefuses is the arguments a service answers with an error.
	serviceRefuses map[string]error
	// waiting is the actions the store holds for a yes, taken once.
	waiting   []agentPending
	missedOut []agentCard
	// mostWatchedOut, and the range it was last asked for.
	mostWatchedOut             []agentCard
	watchedSince, watchedUntil time.Time
	youtubeOut                 map[string][]agentCard
	youtubeByWindow            map[ingestv1.UploadedWithin][]agentCard
	youtubeWindows             []ingestv1.UploadedWithin
	youtubeMu                  sync.Mutex
	songsOut                   []string
	songsCalls                 int
	filmsOut                   map[string][]agentCard
	exact                      []agentCard
	exactName                  string
	channels                   map[string][]agentCard
	webOut                     []webResult
	answerOut                  string
	// youtubeGate holds YouTube back until it is closed.
	youtubeGate chan struct{}
	// chartRegion is the region the chart was last asked for.
	chartRegion chartRegion
	// continuingOut is what anyone is in the middle of, and who was asked about.
	continuingOut []agentCard
	continuingWho []string
	// continuingCtx, when set, is given the context it was asked under.
	continuingCtx func(context.Context)
	// historyOut, and the days it was last asked for.
	historyOut                 []agentCard
	historySince, historyUntil time.Time
	// stopped is every title stop_reminding was given.
	stopped []string
	// filmAsks is every search_films ask past a title or a genre.
	filmAsks      []filmAsk
	filmsAskedOut []agentCard
	// episodesOut is the series all_episodes finds, and the titles asked.
	episodesOut   episodeList
	episodesAsked []string
}

func (f *fakeTools) episodes(_ context.Context, title string, season int) (episodeList, error) {
	f.episodesAsked = append(f.episodesAsked, title)
	return f.episodesOut, nil
}

func (f *fakeTools) filmsAsked(_ context.Context, ask filmAsk) ([]agentCard, string, error) {
	f.filmAsks = append(f.filmAsks, ask)
	return f.filmsAskedOut, "", nil
}

func (f *fakeTools) continuing(ctx context.Context, who string, _ int) ([]agentCard, string, error) {
	if f.continuingCtx != nil {
		f.continuingCtx(ctx)
	}
	f.continuingWho = append(f.continuingWho, who)
	return f.continuingOut, "", nil
}

func (f *fakeTools) stopReminding(_ context.Context, title string) (string, error) {
	f.stopped = append(f.stopped, title)
	return "Marked " + title + " as watched.", nil
}

func (f *fakeTools) plan(ctx context.Context, ask agentAsk) (agentPlan, error) {
	f.planCalls++
	if f.planFn == nil {
		<-ctx.Done()
		return agentPlan{}, ctx.Err()
	}
	return f.planFn(ctx, ask)
}
func (f *fakeTools) answer(context.Context, agentAsk, []webResult) (string, error) {
	return f.answerOut, nil
}
func (f *fakeTools) web(context.Context, string) ([]webResult, error) { return f.webOut, nil }
func (f *fakeTools) transcripts(_ context.Context, q string) ([]agentCard, error) {
	return f.transcriptOut[q], nil
}

func (f *fakeTools) mostWatched(_ context.Context, since, until time.Time) ([]agentCard, error) {
	f.watchedSince, f.watchedUntil = since, until
	return f.mostWatchedOut, nil
}

func (f *fakeTools) missed(context.Context) ([]agentCard, int32, error) {
	return f.missedOut, 24, nil
}

func (f *fakeTools) topicChannels(_ context.Context, topic string) ([]agentCard, error) {
	return f.channelsOut[topic], nil
}

func (f *fakeTools) watchedChannels(context.Context) ([]agentCard, error) {
	return f.watchedChannelsOut, nil
}

func (f *fakeTools) plugins(context.Context) []pluginTool { return f.pluginTools }

func (f *fakeTools) takePending() ([]agentPending, bool) {
	got := f.waiting
	f.waiting = nil
	return got, len(got) > 0
}

func (f *fakeTools) runPlugin(_ context.Context, wire string, args json.RawMessage) (string, error) {
	f.pluginRuns = append(f.pluginRuns, wire+" "+string(args))
	return "done", nil
}

func (f *fakeTools) services() []agentService { return f.serviceList }

func (f *fakeTools) runService(_ context.Context, id string, args json.RawMessage) (string, error) {
	f.pluginRuns = append(f.pluginRuns, "service_"+id+" "+string(args))
	return f.serviceSays, f.serviceRefuses[string(args)]
}

func (f *fakeTools) filmsOfGenre(context.Context, string) ([]agentCard, error) { return nil, nil }

func (f *fakeTools) library(_ context.Context, q string) ([]agentCard, error) {
	return f.libraryOut[q], nil
}
func (f *fakeTools) songs(context.Context, agentAsk, agentPlan) ([]string, error) {
	f.songsCalls++
	return f.songsOut, nil
}
func (f *fakeTools) youtube(ctx context.Context, q string, within ingestv1.UploadedWithin, _ int) ([]agentCard, error) {
	f.youtubeMu.Lock()
	f.youtubeWindows = append(f.youtubeWindows, within)
	f.youtubeMu.Unlock()
	if f.youtubeByWindow != nil {
		return f.youtubeByWindow[within], nil
	}
	if f.youtubeGate != nil {
		select {
		case <-f.youtubeGate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return f.youtubeOut[q], nil
}
func (f *fakeTools) address(context.Context, string) ([]agentCard, error) {
	return []agentCard{agentVideo(sourceLibrary, "dQw4w9WgXcQ", "Linked")}, nil
}
func (f *fakeTools) films(_ context.Context, q string) ([]agentCard, error) {
	return f.filmsOut[q], nil
}
func (f *fakeTools) filmSuggestions(context.Context) ([]agentCard, error) {
	return []agentCard{agentFilm("plex-s", "Suggested")}, nil
}
func (f *fakeTools) exactFilm(context.Context, string) []agentCard { return f.exact }
func (f *fakeTools) exactChannel(context.Context, string) (string, bool) {
	return f.exactName, f.exactName != ""
}
func (f *fakeTools) channel(_ context.Context, name, _ string) ([]agentCard, bool, error) {
	cards, ok := f.channels[name]
	return cards, ok, nil
}
func (f *fakeTools) history(_ context.Context, since, until time.Time) ([]agentCard, error) {
	f.historySince, f.historyUntil = since, until
	return slices.Clone(f.historyOut), nil
}

func (f *fakeTools) chart(_ context.Context, region chartRegion) ([]agentCard, error) {
	f.chartRegion = region
	chart := agentVideo(sourceChart, "c1", "Chart song")
	chart.Video.DurationSeconds = 200
	return []agentCard{chart}, nil
}

func agentVideo(source, id, title string) agentCard {
	return agentCard{Source: source, Video: &externalVideoDTO{ID: id, Title: title}}
}

func agentFilm(id, title string) agentCard {
	return agentCard{Source: sourceFilms, Film: &filmCardDTO{ID: id, Kind: "movie", Title: title}}
}

func planned(p agentPlan) func(context.Context, agentAsk) (agentPlan, error) {
	return func(context.Context, agentAsk) (agentPlan, error) { return p, nil }
}

func runAsk(t *testing.T, tools *fakeTools, question string) []agentEvent {
	t.Helper()
	var events []agentEvent
	runAgent(context.Background(), agentAsk{Question: question, Now: time.Now()}, tools, func(e agentEvent) {
		events = append(events, e)
	})
	if len(events) == 0 || events[len(events)-1].Type != "done" {
		t.Fatalf("the stream must end with done: %+v", events)
	}
	return events
}

func agentIDs(cards []agentCard) string {
	var out []string
	for _, c := range cards {
		out = append(out, c.id())
	}
	return strings.Join(out, ",")
}

func lastCards(events []agentEvent) []agentCard {
	var cards []agentCard
	for _, e := range events {
		if e.Type == "cards" {
			cards = e.Cards
		}
	}
	return cards
}

func agentFacts(events []agentEvent) string {
	var out []string
	for _, e := range events {
		if e.Type == "fact" {
			out = append(out, e.Fact+":"+e.Name)
		}
	}
	return strings.Join(out, ",")
}

func TestParsePlanReadsFencedJSONAndNormalises(t *testing.T) {
	raw := "Here you go:\n```json\n{\"intent\":\"music\",\"reply\":\" Mưa nghe lofi nè \",\"youtube\":\"lofi mưa\",\"order\":\"best\"}\n```"
	plan, err := parsePlan(raw, "trời mưa")
	if err != nil {
		t.Fatal(err)
	}
	if plan.Intent != intentFind || plan.Order != "relevant" || plan.Reply != "Mưa nghe lofi nè" || plan.YouTube != "lofi mưa" {
		t.Fatalf("plan = %+v", plan)
	}
}

func TestParsePlanThatLooksNowhereSearchesTheQuestion(t *testing.T) {
	plan, err := parsePlan(`{"intent":"find","reply":"ok"}`, "hài hay")
	if err != nil || plan.YouTube != "hài hay" {
		t.Fatalf("plan = %+v, %v", plan, err)
	}
	chat, _ := parsePlan(`{"intent":"chat","reply":"Không có chi"}`, "cảm ơn")
	if chat.YouTube != "" {
		t.Fatalf("small talk searches nothing: %+v", chat)
	}
	if _, err := parsePlan("I cannot help with that", "x"); err == nil {
		t.Fatal("an answer without an object is not a plan")
	}
}

func TestMergeCardsHouseholdFirstOnceEachCut(t *testing.T) {
	groups := map[string][]agentCard{
		sourceYouTube: {agentVideo(sourceYouTube, "a", "A"), agentVideo(sourceYouTube, "y", "Y")},
		sourceLibrary: {agentVideo(sourceLibrary, "a", "A"), agentVideo(sourceLibrary, "b", "B")},
		sourceFilms:   {agentFilm("plex-1", "F")},
	}
	if got := agentIDs(mergeCards(groups, 10, sourceOrder)); got != "plex-1,a,b,y" {
		t.Fatalf("merged = %s", got)
	}
	if got := agentIDs(mergeCards(groups, 2, sourceOrder)); got != "plex-1,a" {
		t.Fatalf("cut = %s", got)
	}
}

func TestModelThatDoesNotAnswerFallsBackToPlainSearch(t *testing.T) {
	tools := &fakeTools{
		libraryOut: map[string][]agentCard{"hài": {agentVideo(sourceLibrary, "l1", "Hài")}},
		youtubeOut: map[string][]agentCard{"hài": {agentVideo(sourceYouTube, "y1", "Hài YT")}},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var events []agentEvent
	start := time.Now()
	runAgent(ctx, agentAsk{Question: "hài"}, tools, func(e agentEvent) { events = append(events, e) })
	if waited := time.Since(start); waited < agentPlanBudget || waited > agentPlanBudget+2*time.Second {
		t.Fatalf("waited %s, want the plan budget", waited)
	}
	for _, e := range events {
		if e.Type == "reply" {
			t.Fatalf("no reply without a model: %+v", e)
		}
	}
	done := events[len(events)-1]
	if !done.Fallback || agentIDs(lastCards(events)) != "l1,y1" {
		t.Fatalf("events = %+v", events)
	}
}

func TestExactFilmTitleNeedsNoModel(t *testing.T) {
	tools := &fakeTools{exact: []agentCard{agentFilm("plex-9", "Lật Mặt 7")}}
	events := runAsk(t, tools, "lat mat 7")
	if tools.planCalls != 0 {
		t.Fatal("an exact title must not wait for the model")
	}
	if agentIDs(lastCards(events)) != "plex-9" || agentFacts(events) != "film_found:Lật Mặt 7" {
		t.Fatalf("events = %+v", events)
	}
}

func TestExactChannelNeedsNoModel(t *testing.T) {
	tools := &fakeTools{exactName: "Tinh tế", channels: map[string][]agentCard{"Tinh tế": {agentVideo(sourceChannel, "t1", "Review")}}}
	events := runAsk(t, tools, "tinh te")
	if tools.planCalls != 0 || agentIDs(lastCards(events)) != "t1" || events[len(events)-1].Intent != intentChannel {
		t.Fatalf("events = %+v", events)
	}
}

func TestAddressNeedsNoModel(t *testing.T) {
	tools := &fakeTools{}
	events := runAsk(t, tools, "https://youtu.be/dQw4w9WgXcQ")
	if tools.planCalls != 0 || agentIDs(lastCards(events)) != "dQw4w9WgXcQ" {
		t.Fatalf("events = %+v", events)
	}
}

func TestLibraryCardsArriveBeforeYouTube(t *testing.T) {
	gate := make(chan struct{})
	tools := &fakeTools{
		planFn:      planned(agentPlan{Intent: intentFind, Reply: "Để mình tìm", Library: "q", YouTube: "q"}),
		libraryOut:  map[string][]agentCard{"q": {agentVideo(sourceLibrary, "l1", "Q")}},
		youtubeOut:  map[string][]agentCard{"q": {agentVideo(sourceYouTube, "y1", "Y")}},
		youtubeGate: gate,
	}
	var events []agentEvent
	sawLibraryAlone := false
	runAgent(context.Background(), agentAsk{Question: "q"}, tools, func(e agentEvent) {
		events = append(events, e)
		if e.Type == "cards" && agentIDs(e.Cards) == "l1" {
			sawLibraryAlone = true
			close(gate)
		}
	})
	if events[0].Type != "reply" || events[0].Text != "Để mình tìm" {
		t.Fatalf("the reply comes first: %+v", events)
	}
	if !sawLibraryAlone || agentIDs(lastCards(events)) != "l1,y1" {
		t.Fatalf("events = %+v", events)
	}
}

func TestFilmAskedForAndMissingIsSaid(t *testing.T) {
	tools := &fakeTools{
		planFn:     planned(agentPlan{Intent: intentFilm, Films: "Dune", YouTube: "Dune trailer"}),
		youtubeOut: map[string][]agentCard{"Dune trailer": {agentVideo(sourceYouTube, "y1", "Dune trailer")}},
	}
	if got := agentFacts(runAsk(t, tools, "có phim Dune không")); got != "film_missing:Dune" {
		t.Fatalf("facts = %s", got)
	}
	tools.filmsOut = map[string][]agentCard{"Dune": {agentFilm("plex-2", "Dune: Part Two")}}
	if got := agentFacts(runAsk(t, tools, "có phim Dune không")); got != "film_found:Dune: Part Two" {
		t.Fatalf("facts = %s", got)
	}
}

func TestNothingAnywhereIsSaid(t *testing.T) {
	tools := &fakeTools{planFn: planned(agentPlan{Intent: intentFind, YouTube: "zzz"})}
	if got := agentFacts(runAsk(t, tools, "zzz")); got != "nothing:" {
		t.Fatalf("facts = %s", got)
	}
}

func TestUnknownChannelIsSaidAndSearchedFor(t *testing.T) {
	tools := &fakeTools{
		planFn:     planned(agentPlan{Intent: intentChannel, Channel: "Kênh Ma", YouTube: "kênh ma"}),
		channels:   map[string][]agentCard{},
		youtubeOut: map[string][]agentCard{"kênh ma": {agentVideo(sourceYouTube, "y1", "Ma")}},
	}
	events := runAsk(t, tools, "video hay của Kênh Ma")
	if got := agentFacts(events); !strings.Contains(got, "channel_missing:Kênh Ma") {
		t.Fatalf("facts = %s", got)
	}
	if agentIDs(lastCards(events)) != "y1" {
		t.Fatalf("an unknown channel is searched for instead: %+v", events)
	}
}

func TestKnownChannelIsNotSearchedForByName(t *testing.T) {
	tools := &fakeTools{
		planFn:     planned(agentPlan{Intent: intentChannel, Channel: "Tinh tế", YouTube: "tinh tế"}),
		channels:   map[string][]agentCard{"Tinh tế": {agentVideo(sourceChannel, "t1", "Review")}},
		youtubeOut: map[string][]agentCard{"tinh tế": {agentVideo(sourceYouTube, "y1", "Xuyên không tinh tế")}},
	}
	for _, e := range runAsk(t, tools, "video hay của kênh Tinh tế") {
		if e.Type == "cards" && agentIDs(e.Cards) != "t1" {
			t.Fatalf("only the channel's videos are shown: %+v", e.Cards)
		}
	}
}

func TestNewsQuestionIsAnsweredInWords(t *testing.T) {
	tools := &fakeTools{
		planFn:     planned(agentPlan{Intent: intentNews, Reply: "Để mình xem", Web: "ps5 jailbreak", YouTube: "ps5 jailbreak"}),
		youtubeOut: map[string][]agentCard{"ps5 jailbreak": {agentVideo(sourceYouTube, "y1", "PS5")}},
		webOut:     []webResult{{Title: "PS5 firmware", Snippet: "Sony patched"}},
		answerOut:  "Chưa có bản jailbreak công khai cho firmware mới.",
	}
	var answer string
	for _, e := range runAsk(t, tools, "ps5 có jailbreak chưa") {
		if e.Type == "answer" {
			answer = e.Text
		}
	}
	if answer != tools.answerOut {
		t.Fatalf("answer = %q", answer)
	}
}

func TestPlaylistIsLongerAndNamed(t *testing.T) {
	var many []agentCard
	for i := 0; i < 25; i++ {
		many = append(many, agentVideo(sourceYouTube, string(rune('a'+i)), "song "+string(rune('a'+i))))
	}
	tools := &fakeTools{
		planFn:     planned(agentPlan{Intent: intentPlaylist, YouTube: "nhạc mưa", PlaylistTitle: "Mưa chill"}),
		youtubeOut: map[string][]agentCard{"nhạc mưa": many},
	}
	events := runAsk(t, tools, "trời mưa nghe nhạc gì")
	done := events[len(events)-1]
	if len(lastCards(events)) != agentPlaylistSize || done.PlaylistTitle != "Mưa chill" || done.MoreQuery != "nhạc mưa" {
		t.Fatalf("done = %+v, cards = %d", done, len(lastCards(events)))
	}
}

func TestSmallTalkEndsWithoutSearching(t *testing.T) {
	tools := &fakeTools{planFn: planned(agentPlan{Intent: intentChat, Reply: "Không có chi nha"})}
	events := runAsk(t, tools, "cảm ơn")
	if len(events) != 2 || events[0].Text != "Không có chi nha" {
		t.Fatalf("events = %+v", events)
	}
}

func TestAutoOpenOnlyWhenSure(t *testing.T) {
	one := map[string][]agentCard{sourceFilms: {agentFilm("plex-1", "Mai")}}
	if got := autoOpenID(agentPlan{Open: true, Films: "Mai"}, one); got != "plex-1" {
		t.Fatalf("one film asked to open = %q", got)
	}
	if got := autoOpenID(agentPlan{Open: false, Films: "Mai"}, one); got != "" {
		t.Fatalf("not asked to open = %q", got)
	}
	two := map[string][]agentCard{sourceFilms: {agentFilm("plex-1", "Mai"), agentFilm("plex-2", "Mai 2")}}
	if got := autoOpenID(agentPlan{Open: true, Films: "Mai"}, two); got != "" {
		t.Fatalf("two films = %q", got)
	}
	lib := map[string][]agentCard{sourceLibrary: {
		agentVideo(sourceLibrary, "v1", "Sơn Tùng - Lạc Trôi (Official)"),
		agentVideo(sourceLibrary, "v2", "Chúng ta của hiện tại"),
	}}
	if got := autoOpenID(agentPlan{Open: true, Library: "lac troi"}, lib); got != "v1" {
		t.Fatalf("one library match = %q", got)
	}
	lib[sourceLibrary] = append(lib[sourceLibrary], agentVideo(sourceLibrary, "v3", "Lạc trôi remix"))
	if got := autoOpenID(agentPlan{Open: true, Library: "lac troi"}, lib); got != "" {
		t.Fatalf("two library matches = %q", got)
	}
}

func TestIsExactTitle(t *testing.T) {
	for _, tc := range []struct {
		q, title string
		want     bool
	}{
		{"lat mat 7", "Lật Mặt 7: Một Điều Ước", false},
		{"Phim  Mai", "Mai", true},
		{"đất rừng phương nam", "Đất Rừng Phương Nam", true},
		{"dat rung", "Đất Rừng Phương Nam", false},
		{"", "", false},
		{"mật danh kế toán 2", "Mật Danh: Kế Toán 2", true},
	} {
		if got := isExactTitle(tc.q, tc.title); got != tc.want {
			t.Errorf("isExactTitle(%q, %q) = %v", tc.q, tc.title, got)
		}
	}
}

func TestPlanMessagesKeepRecentTurnsAndWhatWasShown(t *testing.T) {
	var history []agentTurn
	for i := 0; i < 10; i++ {
		history = append(history, agentTurn{Role: "user", Text: fmt.Sprintf("q%d", i)})
	}
	history = append(history, agentTurn{Role: "agent", Text: "Đây nè", Cards: []agentCard{{Film: &filmCardDTO{Title: "A"}}, {Film: &filmCardDTO{Title: "B"}}}})
	msgs := planMessages(agentAsk{Question: "cái thứ 2", History: history, Now: time.Now(), Taste: "Tinh tế"})
	// Earlier turns sent as the assistant's own prose were answered in
	// prose: with a conversation behind it, Haiku 5.5 wrote no plan five
	// times in eight, and every such question was searched word for word.
	if len(msgs) != 2 || msgs[1].Role != "user" {
		t.Fatalf("messages = %+v", msgs)
	}
	asked := msgs[1].Content
	if !strings.Contains(asked, "1. A; 2. B") || !strings.Contains(asked, "Đây nè") || !strings.HasSuffix(strings.TrimSpace(asked), "JSON plan only.") {
		t.Fatalf("the last message holds the conversation and asks for the plan: %q", asked)
	}
	if strings.Contains(asked, "q0") || !strings.Contains(asked, "q9") || !strings.Contains(asked, "cái thứ 2") {
		t.Fatalf("only the recent turns, then the question: %q", asked)
	}
	if !strings.Contains(msgs[0].Content, "Tinh tế") || !strings.Contains(msgs[0].Content, "Vietnamese") {
		t.Fatal("the system prompt carries the taste and the language")
	}
}

func TestAQuestionWithNoConversationIsAskedAsIs(t *testing.T) {
	msgs := planMessages(agentAsk{Question: "quang lê", Now: time.Now()})
	if len(msgs) != 2 || !strings.Contains(msgs[1].Content, "quang lê") || strings.Contains(msgs[1].Content, "Earlier") {
		t.Fatalf("messages = %+v", msgs)
	}
}

// The body is OmniRoute's own answer for the video_search combo, 2026-12-19.
func TestHTTPChatReadsTheRoutersAnswers(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer k" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/v1/chat/completions":
			_, _ = w.Write([]byte(`{"id":"msg_1","object":"chat.completion","model":"claude-haiku-4-5-20251001","choices":[{"index":0,"message":{"role":"assistant","content":"Xin chào bạn"},"finish_reason":"stop"}]}`))
		case "/v1/search":
			_, _ = w.Write([]byte(`{"id":"search-1","provider":"duckduckgo-free","query":"PS5 jailbreak","results":[{"title":"PS5 receives new firmware","url":"https://ixbt.games/x","snippet":"Sony has once again tightened PS5 security","position":1}]}`))
		}
	}))
	defer srv.Close()
	chat := httpChat{client: srv.Client()}
	cfg := translateConfig{BaseURL: srv.URL, APIKey: "k", Model: "video_search"}
	text, err := chat.complete(context.Background(), cfg, nil, 10)
	if err != nil || text != "Xin chào bạn" {
		t.Fatalf("complete = %q, %v", text, err)
	}
	found, err := chat.search(context.Background(), cfg, "PS5 jailbreak")
	if err != nil || len(found) != 1 || found[0].Snippet == "" {
		t.Fatalf("search = %+v, %v", found, err)
	}
	if _, err := chat.complete(context.Background(), translateConfig{BaseURL: srv.URL, Model: "m"}, nil, 10); err == nil {
		t.Fatal("a refused key is an error")
	}
}

func TestAgentConfigStartsFromTheTranslator(t *testing.T) {
	path := t.TempDir() + "/agent-config.json"
	translator := translateConfig{BaseURL: "http://omni:20128", APIKey: "sk-1", Model: "sub_translation"}
	cfg := loadAgentConfig(path, translator)
	if cfg.BaseURL != translator.BaseURL || cfg.APIKey != "sk-1" || cfg.Model != defaultAgentModel {
		t.Fatalf("cfg = %+v", cfg)
	}
	if err := saveTranslateConfig(path, translateConfig{Model: "other"}); err != nil {
		t.Fatal(err)
	}
	if cfg := loadAgentConfig(path, translator); cfg.Model != "other" || cfg.APIKey != "sk-1" {
		t.Fatalf("a saved model overrides, the key stays: %+v", cfg)
	}
}

func TestTheSourceAskedAboutLeads(t *testing.T) {
	groups := map[string][]agentCard{
		sourceLibrary: {agentVideo(sourceLibrary, "l1", "L")},
		sourceChart:   {agentVideo(sourceChart, "c1", "C")},
		sourceChannel: {agentVideo(sourceChannel, "h1", "H")},
	}
	if got := agentIDs(mergeCards(groups, 10, sourceOrderFor(agentPlan{Chart: true}))); got != "c1,l1,h1" {
		t.Fatalf("chart asked for = %s", got)
	}
	if got := agentIDs(mergeCards(groups, 10, sourceOrderFor(agentPlan{Channel: "x"}))); got != "h1,l1,c1" {
		t.Fatalf("channel asked for = %s", got)
	}
}

func TestAFilmLookupDropsTitlesSharingOneWord(t *testing.T) {
	cards := []agentCard{
		agentVideo(sourceLibrary, "a", "Mật Danh: Kế Toán 2 | Trailer"),
		agentVideo(sourceLibrary, "b", "Thách thức danh hài 5|Tập 2 full"),
	}
	if got := agentIDs(aboutQuery(cards, "Mật Danh Kế Toán 2")); got != "a" {
		t.Fatalf("kept = %s", got)
	}
}

func TestAChannelIsNotSearchedInTheLibrary(t *testing.T) {
	tools := &fakeTools{
		planFn:     planned(agentPlan{Intent: intentChannel, Channel: "Tinh tế", Library: "Tinh tế"}),
		channels:   map[string][]agentCard{"Tinh tế": {agentVideo(sourceChannel, "t1", "Review")}},
		libraryOut: map[string][]agentCard{"Tinh tế": {agentVideo(sourceLibrary, "l1", "Tinh tinh")}},
	}
	if got := agentIDs(lastCards(runAsk(t, tools, "kênh Tinh tế"))); got != "t1" {
		t.Fatalf("cards = %s", got)
	}
}

func TestAFilmSuggestionOffersTheHouseholdsFilms(t *testing.T) {
	tools := &fakeTools{
		planFn:     planned(agentPlan{Intent: intentFilm, YouTube: "phim hay"}),
		youtubeOut: map[string][]agentCard{"phim hay": {agentVideo(sourceYouTube, "y1", "Review")}},
	}
	if got := agentIDs(lastCards(runAsk(t, tools, "gợi ý phim tối nay"))); got != "plex-s,y1" {
		t.Fatalf("cards = %s", got)
	}
}

func TestSuggestedFilmsAreUnfinishedNewestFirst(t *testing.T) {
	cards := []agentCard{
		{Source: sourceFilms, Film: &filmCardDTO{ID: "old", AddedAt: "2026-01-01T00:00:00Z"}},
		{Source: sourceFilms, Film: &filmCardDTO{ID: "done", AddedAt: "2026-12-01T00:00:00Z", Progress: 0.99}},
		{Source: sourceFilms, Film: &filmCardDTO{ID: "new", AddedAt: "2026-12-10T00:00:00Z"}},
	}
	if got := agentIDs(suggestedFilms(cards, 6)); got != "new,old" {
		t.Fatalf("suggested = %s", got)
	}
}
