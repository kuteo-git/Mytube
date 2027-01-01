package api

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/http2"

	"github.com/lucnguyen/local-youtube/gen/go/cast/v1/castv1connect"
	"github.com/lucnguyen/local-youtube/gen/go/catalog/v1/catalogv1connect"
	"github.com/lucnguyen/local-youtube/gen/go/clips/v1/clipsv1connect"
	"github.com/lucnguyen/local-youtube/gen/go/ingest/v1/ingestv1connect"
	"github.com/lucnguyen/local-youtube/gen/go/recsys/v1/recsysv1connect"
)

// The agent's catalogue: questions the household really asked, as the speech
// recogniser wrote them, put to the real model again after a prompt or a tool
// changes. scripts/agent-catalog.py runs it; it is skipped by every other test
// run. The questions are the household's own words, so they live in data/ and
// never in this repository.

// catalogCase is one question and what a right answer to it does.
type catalogCase struct {
	ID    string `json:"id"`
	Group string `json:"group"`
	// Profile is who asked.
	Profile string `json:"profile"`
	// STT is the question as it was heard, mistakes and all.
	STT string `json:"stt"`
	// Before is the turns it follows, for a question that means nothing alone.
	Before []agentRecord `json:"before,omitempty"`
	// Video is the video it is asked over, Position the second it is at.
	Video    string        `json:"video,omitempty"`
	Position float64       `json:"position,omitempty"`
	Expect   catalogExpect `json:"expect"`
}

// catalogExpect is what a program can check. Patterns are matched against
// text without its accents, in lower case.
type catalogExpect struct {
	// Tools: one of these is called. NoTools: none of these is.
	Tools   []string `json:"tools,omitempty"`
	NoTools []string `json:"noTools,omitempty"`
	// Args is found in what the tools were asked, NotArgs is not.
	Args    string `json:"args,omitempty"`
	NotArgs string `json:"notArgs,omitempty"`
	// Opens is whether something plays by itself; absent when either is fine.
	Opens *bool `json:"opens,omitempty"`
	// Opened is found in the title of what plays by itself.
	Opened string `json:"opened,omitempty"`
	// Card is found in a title or channel among the first three cards.
	Card string `json:"card,omitempty"`
	// Cards is the fewest cards shown.
	Cards int `json:"cards,omitempty"`
	// Says is found in the answer, NotSays is not.
	Says    string `json:"says,omitempty"`
	NotSays string `json:"notSays,omitempty"`
}

// catalogResult is one run of a case.
type catalogResult struct {
	ID       string   `json:"id"`
	Run      int      `json:"run"`
	Calls    []string `json:"calls"`
	Kind     string   `json:"kind"`
	Status   string   `json:"status,omitempty"`
	Answer   string   `json:"answer"`
	Opened   string   `json:"opened,omitempty"`
	Cards    []string `json:"cards,omitempty"`
	Seconds  float64  `json:"seconds"`
	Fallback bool     `json:"fallback,omitempty"`
	Misses   []string `json:"misses,omitempty"`
}

// misses is every expectation a result does not meet.
func (e catalogExpect) misses(r catalogResult) []string {
	var out []string
	name := func(call string) string { n, _, _ := strings.Cut(call, " "); return n }
	calls := func(want string) bool {
		return slices.ContainsFunc(r.Calls, func(c string) bool { return name(c) == want })
	}
	found := func(pattern, text string) bool {
		return regexp.MustCompile(pattern).MatchString(foldVietnamese(text))
	}
	if len(e.Tools) > 0 && !slices.ContainsFunc(e.Tools, calls) {
		out = append(out, "called none of "+strings.Join(e.Tools, ", "))
	}
	for _, t := range e.NoTools {
		if calls(t) {
			out = append(out, "called "+t)
		}
	}
	if e.Args != "" && !found(e.Args, strings.Join(r.Calls, "\n")) {
		out = append(out, "did not ask for "+e.Args)
	}
	if e.NotArgs != "" && found(e.NotArgs, strings.Join(r.Calls, "\n")) {
		out = append(out, "asked for "+e.NotArgs)
	}
	if e.Opens != nil && *e.Opens != (r.Opened != "") {
		if *e.Opens {
			out = append(out, "opened nothing")
		} else {
			out = append(out, "opened "+r.Opened)
		}
	}
	if e.Opened != "" && r.Opened != "" && !found(e.Opened, r.Opened) {
		out = append(out, "opened "+r.Opened)
	}
	if e.Card != "" && !found(e.Card, strings.Join(r.Cards[:min(3, len(r.Cards))], "\n")) {
		out = append(out, "no card for "+e.Card)
	}
	if len(r.Cards) < e.Cards {
		out = append(out, fmt.Sprintf("%d cards, wanted %d", len(r.Cards), e.Cards))
	}
	if e.Says != "" && !found(e.Says, r.Answer) {
		out = append(out, "did not say "+e.Says)
	}
	if e.NotSays != "" && found(e.NotSays, r.Answer) {
		out = append(out, "said "+e.NotSays)
	}
	return out
}

// catalogTools is the household's own tools with nothing changed by them: a
// device is answered for as if it had obeyed, and nobody's list is touched.
type catalogTools struct{ *gatewayAgentTools }

func (t catalogTools) runPlugin(ctx context.Context, wire string, args json.RawMessage) (string, error) {
	var asked struct {
		Entity  string `json:"entity_id"`
		Service string `json:"service"`
	}
	_ = json.Unmarshal(args, &asked)
	called := asked.Entity
	for _, p := range t.plugins(ctx) {
		if p.wire != wire {
			continue
		}
		if p.readOnly {
			return t.gatewayAgentTools.runPlugin(ctx, wire, args)
		}
		// The devices are listed to the model as "entity_id | name (place)".
		if _, after, ok := strings.Cut(p.description, "\n"+asked.Entity+" | "); ok {
			called, _, _ = strings.Cut(after, "\n")
		}
	}
	state := "on"
	if strings.Contains(asked.Service, "off") {
		state = "off"
	}
	return fmt.Sprintf("Done: %s on %s [%s]. It is now %s.", asked.Service, called, asked.Entity, state), nil
}

func (t catalogTools) stopReminding(_ context.Context, title string) (string, error) {
	return fmt.Sprintf("Marked %s as watched: it is no longer offered to continue.", title), nil
}

func (t catalogTools) takePending() ([]agentPending, bool) { return nil, false }

var agentPluginsDir = regexp.MustCompile(`/[^"]*/services/agent_plugins/`)

// catalogGateway is a gateway over the running services, reading a copy of
// the household's settings so that nothing it keeps is the household's, and
// the captions kept with the catalogue: a download's are deleted with it.
func catalogGateway(t *testing.T, data string) *Gateway {
	t.Helper()
	config := t.TempDir()
	here, err := filepath.Abs("../../../agent_plugins")
	if err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(data, "*.json"))
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		// This checkout's plugins, where data/ is another's.
		raw = agentPluginsDir.ReplaceAll(raw, []byte(here+"/"))
		if err := os.WriteFile(filepath.Join(config, filepath.Base(f)), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	client := func(wait time.Duration) *http.Client {
		return &http.Client{Timeout: wait, Transport: &http2.Transport{AllowHTTP: true,
			DialTLSContext: func(ctx context.Context, network, addr string, _ *tls.Config) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, addr)
			}}}
	}
	fast, slow := client(15*time.Second), client(time.Minute)
	g := NewGateway(
		catalogv1connect.NewCatalogServiceClient(fast, "http://localhost:8181"),
		recsysv1connect.NewRecommendationServiceClient(fast, "http://localhost:8182"),
		ingestv1connect.NewIngestServiceClient(slow, "http://localhost:8183"),
		castv1connect.NewCastServiceClient(fast, "http://localhost:8186"),
		clipsv1connect.NewClipsServiceClient(fast, "http://localhost:8189"),
		discardLogger(), "u_luc", "http://localhost:8183", "http://localhost:8189", filepath.Join(data, "agent", "catalog", "media"), config)
	g.UsePlexFromSettings()
	return g
}

func (c catalogCase) ask(g *Gateway, run int) catalogResult {
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	r.Header.Set("X-User-Id", c.Profile)
	tools := g.agentTools(r)
	tools.thread = "catalog"
	now := time.Now()
	q := agentQuestion{Question: c.STT, Now: now, Records: slices.Clone(c.Before)}
	q.Taste, q.Following = tools.habits(r.Context())
	// The turns before it were a moment ago, whenever they were.
	for i := range q.Records {
		q.Records[i].At = now.Add(-time.Duration(len(q.Records)-i) * time.Minute)
	}
	if c.Video != "" {
		if v, err := g.watchedVideo(r.Context(), c.Video, c.Position, false); err == nil {
			q.Video, tools.longAnswer = v, true
		}
	}
	var done agentEvent
	rec := runAgentV2(r.Context(), q, catalogTools{tools}, tools, func(e agentEvent) {
		if e.Type == "done" {
			done = e
		}
	})
	out := catalogResult{ID: c.ID, Run: run, Calls: []string{}, Kind: rec.Kind, Status: rec.Status, Answer: rec.Answer,
		Seconds: float64(time.Since(now).Milliseconds()) / 1000, Fallback: done.Fallback}
	for _, call := range rec.Calls {
		out.Calls = append(out.Calls, call.Name+" "+call.Args)
	}
	for _, card := range rec.Shown {
		title := card.title()
		if card.Video != nil {
			title += " | " + card.Video.ChannelName
		}
		out.Cards = append(out.Cards, title)
		if done.OpenID != "" && card.id() == done.OpenID {
			out.Opened = title
		}
	}
	if done.OpenID != "" && out.Opened == "" {
		out.Opened = done.OpenID
	}
	if c.Video != "" && q.Video == nil {
		out.Misses = append(out.Misses, "the video could not be read")
	}
	out.Misses = append(out.Misses, c.Expect.misses(out)...)
	return out
}

func TestAgentCatalog(t *testing.T) {
	dir := os.Getenv("AGENT_CATALOG")
	if dir == "" {
		t.Skip("run by scripts/agent-catalog.py: it asks the real model")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []catalogCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	runs := 3
	if _, err := fmt.Sscan(os.Getenv("AGENT_CATALOG_RUNS"), &runs); err != nil {
		runs = 3
	}
	only := regexp.MustCompile(os.Getenv("AGENT_CATALOG_ONLY"))
	g := catalogGateway(t, filepath.Dir(filepath.Dir(dir)))
	// The home plugin starts with the gateway; a question that comes before
	// it is ready is answered without it.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for len(g.pluginHub().list(ctx)) == 0 && ctx.Err() == nil {
		time.Sleep(200 * time.Millisecond)
	}
	if ctx.Err() != nil {
		t.Fatal("the home plugin never came: every question about the house would be answered without it")
	}

	var (
		mu      sync.Mutex
		wg      sync.WaitGroup
		results []catalogResult
		slots   = make(chan struct{}, 3)
	)
	for _, c := range cases {
		if !only.MatchString(c.ID + " " + c.Group) {
			continue
		}
		for run := 1; run <= runs; run++ {
			wg.Add(1)
			slots <- struct{}{}
			go func() {
				defer func() { <-slots; wg.Done() }()
				r := c.ask(g, run)
				mu.Lock()
				defer mu.Unlock()
				results = append(results, r)
				fmt.Printf("%d %s #%d %.1fs %s\n", len(results), r.ID, r.Run, r.Seconds, strings.Join(r.Misses, "; "))
			}()
		}
	}
	wg.Wait()
	slices.SortFunc(results, func(a, b catalogResult) int { return strings.Compare(fmt.Sprint(a.ID, a.Run), fmt.Sprint(b.ID, b.Run)) })
	out, _ := json.MarshalIndent(results, "", " ")
	if err := os.WriteFile(os.Getenv("AGENT_CATALOG_OUT"), out, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestACatalogueCaseSaysWhatItMissed(t *testing.T) {
	yes, no := true, false
	r := catalogResult{Calls: []string{`search_youtube {"query":"thời sự quốc tế"}`}, Cards: []string{"Bản tin | VOV"}, Answer: "Đây là bản tin."}
	for _, c := range []struct {
		name string
		want catalogExpect
		miss int
	}{
		{"all met, accents aside", catalogExpect{Tools: []string{"search_library", "search_youtube"}, Args: "thoi su", Opens: &no, Card: "vov", Cards: 1, Says: "ban tin", NotSays: "gio"}, 0},
		{"another tool", catalogExpect{Tools: []string{"watch_history"}}, 1},
		{"a tool it must not call", catalogExpect{NoTools: []string{"search_youtube"}}, 1},
		{"words it must not ask for", catalogExpect{NotArgs: "quoc te"}, 1},
		{"nothing opened", catalogExpect{Opens: &yes}, 1},
		{"the wrong words, card and count", catalogExpect{Args: "bolero", Card: "bolero", Cards: 5, Says: "bolero"}, 4},
	} {
		if got := c.want.misses(r); len(got) != c.miss {
			t.Errorf("%s: missed %q", c.name, got)
		}
	}
	r.Opened = "Duyên Vận tập 1"
	if got := (catalogExpect{Opens: &no}).misses(r); len(got) != 1 {
		t.Errorf("opened when it must not: %q", got)
	}
	if got := (catalogExpect{Opened: "danh phan"}).misses(r); len(got) != 1 {
		t.Errorf("opened the wrong one: %q", got)
	}
}
