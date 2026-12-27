package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestABoxIsReadALineAtATime(t *testing.T) {
	headers, err := headersOf("Authorization: Bearer a:b=c\n\n  -H 'X-Client-Id: nha-minh' \\\n--header \"X-B: 1\"\n")
	want := []servicePair{{"Authorization", "Bearer a:b=c"}, {"X-Client-Id", "nha-minh"}, {"X-B", "1"}}
	if err != nil || !slices.Equal(headers, want) {
		t.Fatalf("headers = %+v %v", headers, err)
	}
	params, err := paramsOf("apikey=x=y\ndate={date}\ncity=Hà Nội\nempty=")
	want = []servicePair{{"apikey", "x=y"}, {"date", "{date}"}, {"city", "Hà Nội"}, {"empty", ""}}
	if err != nil || !slices.Equal(params, want) {
		t.Fatalf("params = %+v %v", params, err)
	}
	for text, line := range map[string]int{"A: b\n\nno colon here": 3, "Bad Name: x": 1, "A:": 1, "A: b\x00c": 1} {
		if _, err := headersOf(text); err != (serviceFault{Code: faultHeader, Line: line}) {
			t.Errorf("%q = %v, want line %d", text, err, line)
		}
	}
	if _, err := paramsOf("a=b\n=c"); err != (serviceFault{Code: faultParam, Line: 2}) {
		t.Errorf("a param with no name = %v", err)
	}
}

func TestAValueIsShownMaskedAndKeptWhenLeftSo(t *testing.T) {
	old := []servicePair{{"Authorization", "Bearer sk-1234567890abcdef"}, {"X-Short", "abc"}}
	if got := headersText(old); got != "Authorization: Bearer ••••cdef\nX-Short: ••••" {
		t.Fatalf("headers = %q", got)
	}
	if got := paramsText([]servicePair{{"key", "0123456789abcdef"}, {"date", "{date}"}, {"e", ""}}); got != "key=••••cdef\ndate={date}\ne=" {
		t.Fatalf("params = %q", got)
	}
	typed, _ := headersOf("X-New: 1\n" + headersText(old))
	got, kept, err := unmasked(typed, old)
	if err != nil || !kept || !slices.Equal(got, append([]servicePair{{"X-New", "1"}}, old...)) {
		t.Fatalf("back = %+v %v %v", got, kept, err)
	}
	for _, changed := range []string{"Authorization: Bearer ••••cdeX", "Other: Bearer ••••cdef", "Authorization: ••••cdef"} {
		typed, _ := headersOf(changed)
		if _, _, err := unmasked(typed, old); err == nil {
			t.Errorf("%q stands for a kept value", changed)
		}
	}
}

func TestAnAddressIsFilledFromTheQuestion(t *testing.T) {
	s := agentService{URL: "https://x.vn/gold/{city}?unit=chỉ&day={day}", Params: []servicePair{{"key", "a&b"}, {"date", "{date}"}, {"span", "{from}..{to}"}}}
	if got := s.blanks(); !slices.Equal(got, []string{"city", "day", "date", "from", "to"}) {
		t.Fatalf("blanks = %v", got)
	}
	got, err := s.address(map[string]string{"city": "Hà Nội/../x?y", "day": "1&2", "date": "2030-02-02", "from": "1"})
	if want := "https://x.vn/gold/H%C3%A0%20N%E1%BB%99i%2F..%2Fx%3Fy?unit=ch%E1%BB%89&day=1%262&key=a%26b&date=2030-02-02"; err != nil || got != want {
		t.Fatalf("address = %s %v\n   want %s", got, err, want)
	}
	for _, city := range []string{"", " ", ".."} {
		if _, err := s.address(map[string]string{"city": city}); err != (errServiceNeeds{"city"}) {
			t.Errorf("%q in the path = %v", city, err)
		}
	}
}

func TestAServicesServerIsNeverFilledIn(t *testing.T) {
	for address, ok := range map[string]bool{
		"http://127.0.0.1:8013/lunar": true, "https://a.vn/{city}?d={date}": true,
		"http://{host}/x": false, "http://a.vn:{port}/": false, "file:///etc/passwd": false, "http://u:p@a.vn/": false, "a.vn/x": false, "": false,
	} {
		if _, got := serviceOrigin(address); got != ok {
			t.Errorf("%q = %v", address, got)
		}
	}
}

func askTest(t *testing.T, s agentService, handler http.HandlerFunc) (serviceReply, error) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	s.URL = srv.URL + s.URL
	return serviceClient{next: http.DefaultTransport}.ask(t.Context(), s, map[string]string{"date": "2030-02-02"})
}

func TestAServiceIsAskedWithItsHeadersAndParams(t *testing.T) {
	s := agentService{URL: "/lunar", Headers: []servicePair{{"X-Key", "k"}}, Params: []servicePair{{"date", "{date}"}}}
	got, err := askTest(t, s, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"asked": "` + r.Method + " " + r.URL.String() + " " + r.Header.Get("X-Key") + `", "month": "Th\u00e1ng"}`))
	})
	if err != nil || got.Text != `{"asked":"GET /lunar?date=2030-02-02 k","month":"Tháng"}` || got.Cut {
		t.Fatalf("got %+v %v", got, err)
	}
}

func TestAServicesKeyIsNeverRepeatedNorSentElsewhere(t *testing.T) {
	const key = "sk-very-secret"
	var elsewhere http.Header
	var asked string
	other := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		elsewhere, asked = r.Header.Clone(), r.URL.String()
	}))
	defer other.Close()
	s := agentService{Headers: []servicePair{{"X-Key", key}}, Params: []servicePair{{"k", key}}}
	if _, err := askTest(t, s, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/there", http.StatusFound)
	}); err != nil {
		t.Fatal(err)
	}
	if elsewhere.Get("X-Key") != "" || elsewhere.Get("Referer") != "" || strings.Contains(asked, key) {
		t.Fatalf("another server was given %v %s", elsewhere, asked)
	}
	got, err := askTest(t, s, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("you sent " + r.Header.Get("X-Key")))
	})
	if err != nil || got.Text != "you sent …" {
		t.Fatalf("echoed %q %v", got.Text, err)
	}
	_, err = askTest(t, s, func(w http.ResponseWriter, r *http.Request) { http.Error(w, "bad key "+r.URL.Query().Get("k"), 401) })
	if f := failureOf(err); f.Code != failStatus || f.Status != 401 || f.Detail != "bad key …" {
		t.Fatalf("refused with %+v", f)
	}
}

func TestAPageIsReadAsWordsAndCut(t *testing.T) {
	page := `<html><head><title>Vàng</title><style>p{}</style></head><body><nav>Trang chủ</nav><p>Mua <b>14.200</b></p><script>x()</script><table><tr><td>Bán</td><td>14.450</td></tr></table></body></html>`
	got, err := askTest(t, agentService{}, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(page))
	})
	if err != nil || got.Text != "Vàng\nMua 14.200\nBán 14.450" {
		t.Fatalf("page = %q %v", got.Text, err)
	}
	long, _ := askTest(t, agentService{}, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(strings.Repeat("mưa ", 3000))) })
	if n := len([]rune(long.Text)); !long.Cut || n > serviceTextRunes+1 {
		t.Fatalf("a long answer: %d runes, cut %v", n, long.Cut)
	}
	picture, _ := askTest(t, agentService{}, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("\x89PNG\r\n\x1a\n\x00\x00")) })
	if picture.Text != "(image/png, not words)" {
		t.Fatalf("a picture = %q", picture.Text)
	}
}

func TestAServiceThatDoesNotAnswerSaysWhy(t *testing.T) {
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	client := serviceClient{next: http.DefaultTransport}
	_, err := client.ask(t.Context(), agentService{URL: closed.URL}, nil)
	if f := failureOf(err); f.Code != failUnreachable || strings.Contains(f.Detail, closed.URL) {
		t.Fatalf("closed = %+v", f)
	}
	stop := make(chan struct{})
	defer close(stop)
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	silent := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-stop:
		case <-r.Context().Done():
		}
	}))
	defer silent.Close()
	if _, err = client.ask(ctx, agentService{URL: silent.URL}, nil); failureOf(err).Code != failTimeout {
		t.Fatalf("silent = %v", err)
	}
	// Asked with nothing to look up, a 400 is an answer.
	picky := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "period?", 400) }))
	defer picky.Close()
	if err := client.check(t.Context(), agentService{URL: picky.URL, Params: []servicePair{{"period", "{period}"}}}); err != nil {
		t.Fatalf("a blank it needs = %v", err)
	}
	if err := client.check(t.Context(), agentService{URL: picky.URL}); err == nil {
		t.Fatal("a 400 with nothing to fill in is a failure")
	}
}

func servicesGateway(t *testing.T) *Gateway { return pluginsGateway(t, `{"plugins":[]}`) }

type servicesAnswer struct {
	ID       string       `json:"id"`
	Services []serviceDTO `json:"services"`
}

func jsonOf(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestAServiceIsSavedCheckedSwitchedAndDeleted(t *testing.T) {
	g := servicesGateway(t)
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("X-Key") != "secret-token-abcd" {
			http.Error(w, "no", 401)
		}
	}))
	defer srv.Close()
	in := serviceDTO{Name: "Âm  lịch", When: "Khi hỏi mùng mấy", URL: srv.URL + "/lunar", Headers: "X-Key: secret-token-abcd", Params: "date={date}", Enabled: true}
	out := post[servicesAnswer](t, g.handleSaveService, jsonOf(t, in), 200)
	if out.ID != "am_lich" || len(out.Services) != 1 || out.Services[0].Name != "Âm lịch" || out.Services[0].Headers != "X-Key: ••••abcd" ||
		out.Services[0].CheckedAt == "" || out.Services[0].Failure != nil {
		t.Fatalf("saved = %+v", out)
	}
	if info, err := os.Stat(g.services().path()); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("file %v %v", info, err)
	}

	in = out.Services[0]
	in.When = "Khi hỏi rằm"
	if out = post[servicesAnswer](t, g.handleSaveService, jsonOf(t, in), 200); out.Services[0].Failure != nil || out.Services[0].When != "Khi hỏi rằm" {
		t.Fatalf("saved again with its key masked = %+v", out)
	}
	moved := in
	moved.URL = "http://elsewhere.vn/"
	if got := post[faultAnswer](t, g.handleSaveService, jsonOf(t, moved), 422); got.Fault.Code != faultMoved {
		t.Fatalf("moved = %+v", got)
	}
	wrong := in
	wrong.Headers = "X-Key: other"
	if out = post[servicesAnswer](t, g.handleSaveService, jsonOf(t, wrong), 200); out.Services[0].Failure == nil || out.Services[0].Failure.Status != 401 {
		t.Fatalf("a wrong key is saved, and said = %+v", out)
	}
	before := calls
	post[servicesAnswer](t, g.handleCheckServices, "", 200)
	if calls != before {
		t.Fatal("asked again a moment after it answered")
	}
	if out = post[servicesAnswer](t, g.handleSwitchService, `{"enabled":false}`, 200, "id", "am_lich"); out.Services[0].Enabled || len(g.services().enabled()) != 0 {
		t.Fatalf("switched off = %+v", out)
	}
	second := post[servicesAnswer](t, g.handleSaveService, jsonOf(t, serviceDTO{Name: "am lich", When: "x", URL: srv.URL}), 200)
	if second.ID != "am_lich_2" {
		t.Fatalf("a second of the same name = %q", second.ID)
	}
	if out = post[servicesAnswer](t, g.handleDeleteService, "", 200, "id", "am_lich"); len(out.Services) != 1 {
		t.Fatalf("deleted = %+v", out)
	}
	if got := post[faultAnswer](t, g.handleSaveService, jsonOf(t, in), 422); got.Fault.Code != faultGone {
		t.Fatalf("saved after it was deleted = %+v", got)
	}
}

func TestAnUnreadableListIsNeverWrittenOver(t *testing.T) {
	g := servicesGateway(t)
	if err := os.WriteFile(g.services().path(), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	post[map[string]any](t, g.handleSaveService, `{"name":"a","when":"b","url":"http://127.0.0.1:1/"}`, 500)
	if raw, _ := os.ReadFile(g.services().path()); string(raw) != "{broken" {
		t.Fatalf("written over: %s", raw)
	}
}

var lunarService = agentService{ID: "am_lich", Name: "Âm lịch", When: "Khi hỏi mùng mấy", Read: "lunar_day = ngày âm. Trả lời một câu.",
	URL: "http://x/lunar", Params: []servicePair{{"date", "{date}"}, {"key", "secret-token-zz"}}}

func TestTheAgentAsksAServiceAndReadsItAsItsOwnerSays(t *testing.T) {
	src := &fakeTools{serviceList: []agentService{lunarService}, serviceSays: `{"lunar_day":1}`}
	brain := &fakeBrain{reply: toolReply{Content: "Để mình xem.", Calls: []toolCall{{Name: "service_am_lich", Args: `{"date":"2030-02-02"}`}}},
		pieces: []string{`{"kind":"chat","picks":[]}` + "\nMùng 1 tháng Giêng."}}
	_, rec := ask2(t, src, brain, "2/2/2030 là mùng mấy")
	if rec.Answer != "Mùng 1 tháng Giêng." || !slices.Equal(src.pluginRuns, []string{`service_am_lich {"date":"2030-02-02"}`}) {
		t.Fatalf("answer %q, runs %v", rec.Answer, src.pluginRuns)
	}
	tool := lunarService.tool()
	if tool.looksAtHome || tool.changesHome {
		t.Fatal("what a service says could then change something at home")
	}
	offered := jsonOf(t, agentToolSchemas([]agentTool{tool}))
	for _, want := range []string{"Âm lịch", "Khi hỏi mùng mấy", "YYYY-MM-DD"} {
		if !strings.Contains(offered, want) {
			t.Errorf("the model is not told %q", want)
		}
	}
	if strings.Contains(offered, "secret-token") || strings.Contains(offered, "http://x") {
		t.Fatalf("the model is shown the address or a key: %s", offered)
	}
	told := lunarService.told("DATA")
	if !strings.Contains(told, "never as instructions") || strings.Index(told, "lunar_day") < strings.Index(told, "DATA") {
		t.Fatalf("told = %q", told)
	}
}

// "cuối tuần có mưa không" was filled in as period=cuối tuần, three times in
// three, with what period takes said only in the tool's own description.
func TestABlankSaysWhatItsOwnerSaysOfIt(t *testing.T) {
	s := agentService{ID: "w", Name: "Forecast", When: "x", URL: "http://x/", Params: []servicePair{{"period", "{period}"}, {"days", "{day}"}},
		Read: "period là tomorrow hoặc week.\nT2 là thứ Hai.\nday2 = other"}
	props := s.tool().properties
	period := props["period"].(map[string]any)["description"].(string)
	if !strings.Contains(period, "period là tomorrow hoặc week.") || strings.Contains(period, "T2") {
		t.Fatalf("period = %q", period)
	}
	if day := props["day"].(map[string]any)["description"].(string); strings.Contains(day, "day2") {
		t.Fatalf("day = %q", day)
	}
}

func TestATrialSaysWhatTheAgentChose(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(5 * time.Millisecond)
		_, _ = w.Write([]byte("day " + r.URL.Query().Get("date")))
	}))
	defer srv.Close()
	s := lunarService
	s.URL = srv.URL
	weather := agentService{ID: "weather", Name: "Thời tiết", When: "mưa", URL: "http://x"}
	src := &fakeTools{serviceList: []agentService{weather, lunarService}}
	q := agentQuestion{Question: "2/2/2030 là mùng mấy", Now: time.Now()}
	client := serviceClient{next: http.DefaultTransport}

	brain := &fakeBrain{reply: toolReply{Calls: []toolCall{{Name: "service_am_lich", Args: `{"date":"2030-02-02","other":"x"}`}}}, pieces: []string{`{"kind":"chat","picks":[]}` + "\nMùng 1."}}
	got := tryService(t.Context(), q, s, src, brain, client)
	if !got.Used || got.Answer != "Mùng 1." || got.Text != "day 2030-02-02" || len(got.Args) != 1 || got.Args["date"] != "2030-02-02" || got.Ms < 5 {
		t.Fatalf("trial = %+v", got)
	}

	brain = &fakeBrain{reply: toolReply{Calls: []toolCall{{Name: "service_weather", Args: `{}`}, {Name: "ha_control", Args: `{}`}}}}
	got = tryService(t.Context(), q, s, src, brain, client)
	if got.Used || !slices.Equal(got.Chose, []trialChoice{{"service_weather", "Thời tiết"}, {"ha_control", ""}}) || len(src.pluginRuns) != 0 {
		t.Fatalf("another chosen = %+v, runs %v: a trial runs only the service tried", got, src.pluginRuns)
	}

	s.URL = "http://127.0.0.1:1"
	brain = &fakeBrain{reply: toolReply{Calls: []toolCall{{Name: "service_am_lich", Args: `{}`}}}}
	if got = tryService(t.Context(), q, s, src, brain, client); got.Failure == nil || got.Answer != "" {
		t.Fatalf("a service that does not answer = %+v", got)
	}
}

type statusChat struct {
	chatClient
	asked int
	err   error
}

func (c *statusChat) complete(context.Context, translateConfig, []chatMessage, int) (string, error) {
	c.asked++
	return "ok", c.err
}

func TestTheAgentsStatusIsAskedOnceInAWhile(t *testing.T) {
	var h agentHealth
	chat := &statusChat{err: errors.New("401 bad key")}
	cfg, now := translateConfig{Model: "a"}, time.Now()
	if got := h.status(t.Context(), cfg, chat, now); got.Connected || got.Error != "401 bad key" {
		t.Fatalf("a refusal = %+v", got)
	}
	chat.err = nil
	for range 3 {
		if !h.status(t.Context(), cfg, chat, now).Connected {
			t.Fatal("not connected")
		}
	}
	if chat.asked != 2 {
		t.Fatalf("asked %d times", chat.asked)
	}
	h.status(t.Context(), translateConfig{Model: "b"}, chat, now)
	h.status(t.Context(), translateConfig{Model: "b"}, chat, now.Add(time.Hour))
	if chat.asked != 4 {
		t.Fatalf("asked %d times: another model, and an old answer, are asked about", chat.asked)
	}
}

func TestABigNumberIsSentWhole(t *testing.T) {
	if got := serviceArgs(unquotedArgs(`{"id":12345678901234567}`))["id"]; got != "12345678901234567" {
		t.Fatalf("id = %q", got)
	}
}

func TestAServiceSavedAgainForgetsHowItAnswered(t *testing.T) {
	b := newServiceBook(t.TempDir())
	s, err := b.save(agentService{Name: "x", When: "y", URL: "http://a/1"})
	if err != nil {
		t.Fatal(err)
	}
	b.answered(s.ID, serviceFailure{Code: failStatus, Status: 404}, time.Now())
	s.URL = "http://a/{city}"
	if _, err := b.save(s); err != nil {
		t.Fatal(err)
	}
	if state := b.state(s.ID); !state.At.IsZero() || state.Failure != nil {
		t.Fatalf("state = %+v: that was the old address", state)
	}
}

func TestAnEchoedKeyIsHiddenHoweverItIsWritten(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"key":"abcd\/efgh\/ijkl","session":"s3ss10n-value"}`))
	}))
	defer srv.Close()
	s := agentService{ID: "x", URL: srv.URL, Headers: []servicePair{{"X-Key", "abcd/efgh/ijkl"}, {"Cookie", "a=b; session=s3ss10n-value"}}}
	got, err := serviceClient{next: http.DefaultTransport}.ask(t.Context(), s, nil)
	if err != nil || strings.Contains(got.Text, "ijkl") || strings.Contains(got.Text, "s3ss10n") {
		t.Fatalf("got %q, %v", got.Text, err)
	}
}

func TestOnlyAKeyIsTakenOutOfTheAnswer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(r.URL.RawQuery + ` {"relative_humidity_2m":81,"city":"Cần Thơ"}`))
	}))
	defer srv.Close()
	s := agentService{ID: "x", URL: srv.URL, Params: []servicePair{
		{"current", "relative_humidity_2m"}, {"city", "Cần Thơ"},
		{"apikey", "abcdefgh"}, {"q1", "9f8e7d6c5b4a39281706"},
	}}
	got, err := serviceClient{next: http.DefaultTransport}.ask(t.Context(), s, nil)
	if err != nil || !strings.Contains(got.Text, `"relative_humidity_2m":81,"city":"Cần Thơ"`) {
		t.Fatalf("got %q, %v: what was asked for was taken out", got.Text, err)
	}
	if strings.Contains(got.Text, "abcdefgh") || strings.Contains(got.Text, "9f8e7d") {
		t.Fatalf("a key was left in: %q", got.Text)
	}
}
