package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// downTranslator is a sidecar that does not answer.
type downTranslator struct{}

func (downTranslator) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("sidecar down")
}

func readTrack(t *testing.T, root, id string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, id, "1080p.mp4"+machineVTTSuffix))
	if err != nil {
		t.Fatalf("the sweep wrote no track: %v", err)
	}
	return string(raw)
}

// A video whose chosen voice is half done: the sweep (which only ever writes the
// draft) must keep the voice's lines in the track and fill the rest from the
// draft, and must not copy the draft into the voice's own partition, or the
// voice would look finished and never be continued.
func TestColdSweepKeepsAHalfDoneVoiceInTheTrackAndOutOfItsPartition(t *testing.T) {
	sidecar := &fakeSidecar{}
	g := sweepGateway(t, sidecar)
	addSweepVideo(t, g.mediaRoot, "v", 4, 100, time.Now().Add(-time.Hour))
	voice := map[string]string{"v line 0.": "CHUAN zero", "v line 1.": "CHUAN one"}
	if err := writeNarrationCache(g.mediaRoot, "v", "style:chuan", voice); err != nil {
		t.Fatal(err)
	}
	if err := writeVideoStyle(g.mediaRoot, "v", styleStandard); err != nil {
		t.Fatal(err)
	}

	g.coldTranslateSweepOnce(context.Background())

	track := readTrack(t, g.mediaRoot, "v")
	for _, want := range []string{"CHUAN zero", "CHUAN one", "vi v line 2.", "vi v line 3."} {
		if !strings.Contains(track, want) {
			t.Errorf("track lacks %q, want the voice's lines over the draft's:\n%s", want, track)
		}
	}
	if strings.Contains(track, "vi v line 0.") || strings.Contains(track, "vi v line 1.") {
		t.Errorf("the draft was put back over the chosen voice:\n%s", track)
	}
	got, _ := readNarrationCache(g.mediaRoot, "v", "style:chuan")
	if len(got) != 2 || got["v line 0."] != "CHUAN zero" {
		t.Errorf("the sweep wrote into the voice's partition: %v", got)
	}
	draft, _ := readNarrationCache(g.mediaRoot, "v", narrationPartition(sweepHotModel))
	if seedTranslations(draft, mustCues(t, g, "v"))["v line 3."] != "vi v line 3." {
		t.Errorf("the sweep's own lines are not in the draft partition: %v", draft)
	}
}

// A video nobody chose a voice for keeps getting the draft as its track.
func TestColdSweepWritesTheDraftTrackForAVideoNobodyChoseFor(t *testing.T) {
	sidecar := &fakeSidecar{}
	g := sweepGateway(t, sidecar)
	addSweepVideo(t, g.mediaRoot, "v", 2, 100, time.Now().Add(-time.Hour))

	g.coldTranslateSweepOnce(context.Background())

	if track := readTrack(t, g.mediaRoot, "v"); !strings.Contains(track, "vi v line 0.") {
		t.Fatalf("track = %s, want the draft", track)
	}
}

// Lines the browser stored under their SHA1 key are the voice's too: a pass in
// that voice does not ask for them again.
func TestAPassInAVoiceDoesNotRetranslateLinesStoredUnderTheBrowsersKeys(t *testing.T) {
	g, hot := locallyTranslated(t)
	if err := writeNarrationCache(g.mediaRoot, "envideo", "style:lay", map[string]string{
		cueHash("Hello everyone."): "lầy 1",
		cueHash("Welcome back."):   "lầy 2",
	}); err != nil {
		t.Fatal(err)
	}

	runPass(g, stylePlayful)

	if len(hot.asked) != 0 {
		t.Fatalf("asked for %q, want nothing: the voice already has both lines", hot.asked)
	}
}

// While the voice is only partly translated the draft is spoken beneath it. A
// pass that cannot reach the translator must not write those borrowed lines into
// the voice's partition, or they would be taken for the voice's own.
func TestAPassThatCannotTranslateLeavesTheVoicesPartitionAlone(t *testing.T) {
	g, _ := locallyTranslated(t)
	g.streamClient = &http.Client{Transport: downTranslator{}}

	runPass(g, styleCrude)

	got, _ := readNarrationCache(g.mediaRoot, "envideo", "style:bua")
	if len(got) != 0 {
		t.Fatalf("style:bua = %v, want the draft's lines kept out of it", got)
	}
}

// Choosing one voice and then another while the first is running (cancel,
// restart): each partition holds only its own voice's lines and the draft is
// untouched.
func TestSwitchingVoiceMidRunLeavesEveryPartitionItsOwn(t *testing.T) {
	g, hot := locallyTranslated(t)

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	g.narration.passes[passKey{video: "envideo"}] = &narrationPass{Status: narrationRunning, style: stylePlayful}
	g.runNarration(cancelled, passRun{passKey{video: "envideo"}, 0}, 0, stylePlayful)

	runPass(g, styleStandard)

	if len(hot.asked) != 2 {
		t.Fatalf("asked %q, want the two lines once, for the standard voice only", hot.asked)
	}
	chuan, _ := readNarrationCache(g.mediaRoot, "envideo", "style:chuan")
	if len(chuan) < 2 || chuan["Hello everyone."] != "HOT:Hello everyone." {
		t.Fatalf("style:chuan = %v", chuan)
	}
	lay, _ := readNarrationCache(g.mediaRoot, "envideo", "style:lay")
	if len(lay) != 0 {
		t.Fatalf("a cancelled playful pass left %v in its partition", lay)
	}
	draft, _ := readNarrationCache(g.mediaRoot, "envideo", draftPartition)
	if draft["Hello everyone."] != "local: xin chào" || draft["Welcome back."] != "local: chào lại" {
		t.Fatalf("draft = %v, want it untouched", draft)
	}
}

func TestAVideoStyleRecordThatCannotBeReadIsTheDraft(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "v")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"corrupt":  `{"style": `,
		"unknown":  `{"style":"loud"}`,
		"empty":    ``,
		"wrongkey": `{"voice":"lay"}`,
		"number":   `{"style":3}`,
		"padded":   `{"style":" lay "}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, videoStyleFile), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		want := styleDraft
		if name == "padded" {
			want = stylePlayful // parseTranslationStyle trims
		}
		if got := readVideoStyle(root, "v"); got != want {
			t.Errorf("%s: style = %q, want %q", name, got, want)
		}
	}
	if got := readVideoStyle(root, "../v"); got != styleDraft {
		t.Errorf("a bad id reads %q, want the draft", got)
	}
}

func getTranslation(g *Gateway, id string) (int, videoTranslation) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/videos/"+id+"/translation", nil)
	req.SetPathValue("id", id)
	g.handleGetTranslation(rec, req)
	var body videoTranslation
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	return rec.Code, body
}

// Nothing to translate: no menu. The captions are Vietnamese already.
func TestAVietnameseCaptionedVideoTranslatesNothing(t *testing.T) {
	g, _ := locallyTranslated(t)
	dir := filepath.Join(g.mediaRoot, "viideo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	vtt := "WEBVTT\n\n00:00:01.000 --> 00:00:03.500\nXin chào mọi người.\n"
	if err := os.WriteFile(filepath.Join(dir, "1080p.mp4.vi.vtt"), []byte(vtt), 0o644); err != nil {
		t.Fatal(err)
	}

	code, body := getTranslation(g, "viideo")

	if code != http.StatusOK || body.Translates {
		t.Fatalf("status %d translates=%v, want 200 and false", code, body.Translates)
	}
	for _, row := range body.Styles {
		if row.Translated != 0 {
			t.Fatalf("row %+v counts lines for a video that translates nothing", row)
		}
	}
}

func TestAVideoWithNoCaptionsOrFolderIsAnsweredNotRefused(t *testing.T) {
	g, _ := locallyTranslated(t)
	code, body := getTranslation(g, "nothere")
	if code != http.StatusOK || body.Translates || body.Style != styleDraft {
		t.Fatalf("status %d answer %+v", code, body)
	}
}

func TestTheMenuSaysWhenNoModelIsConfigured(t *testing.T) {
	t.Setenv("OMNIROUTE_MODEL", "")
	g, _ := locallyTranslated(t)
	if err := os.WriteFile(filepath.Join(g.configDir, "translate-config.json"), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}

	code, body := getTranslation(g, "envideo")

	if code != http.StatusOK || body.Configured {
		t.Fatalf("status %d configured=%v, want 200 and false", code, body.Configured)
	}
	if !body.Translates {
		t.Fatalf("translates = false: the captions need translating whether or not a model is set")
	}
}

func TestChoosingAVoiceForABadVideoIdIsRefused(t *testing.T) {
	g, _ := locallyTranslated(t)
	for _, id := range []string{"..", "a..b", `a\b`} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPut, "/api/videos/x/translation", strings.NewReader(`{"style":"lay"}`))
		req.SetPathValue("id", id)
		g.handlePutTranslation(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("PUT %q: status %d, want 400", id, rec.Code)
		}
		get := httptest.NewRecorder()
		greq := httptest.NewRequest(http.MethodGet, "/api/videos/x/translation", nil)
		greq.SetPathValue("id", id)
		g.handleGetTranslation(get, greq)
		if get.Code != http.StatusBadRequest {
			t.Errorf("GET %q: status %d, want 400", id, get.Code)
		}
	}
}

func TestChoosingWithABrokenBodyIsRefusedAndRecordsNothing(t *testing.T) {
	g, _ := locallyTranslated(t)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/videos/envideo/translation", strings.NewReader(`not json`))
	req.SetPathValue("id", "envideo")
	g.handlePutTranslation(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status %d, want 400", rec.Code)
	}
	if _, err := os.Stat(filepath.Join(g.mediaRoot, "envideo", videoStyleFile)); err == nil {
		t.Fatal("a refused choice was recorded")
	}
}

// A broadcast has no choice of voice: its lines are new and its cache is the
// draft's. A guard on the source, as the web app's guards are: the live pass
// needs a real feed to run.
func TestLiveNarrationStaysInTheDraftPartition(t *testing.T) {
	raw, err := os.ReadFile("narration_live.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(raw)
	if !strings.Contains(src, "narrationPartition(cfg.Model)") {
		t.Error("live narration no longer reads the draft partition")
	}
	for _, banned := range []string{"stylePartition(", "readVideoStyle(", "styleTranslations("} {
		if strings.Contains(src, banned) {
			t.Errorf("live narration uses %s: a broadcast has no per-video voice", banned)
		}
	}
}

// The voice is not a setting any more: it is never written to the config, never
// sent to the browser, and an old file that has one is ignored.
func TestTheTranslateConfigNoLongerKeepsAStyle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cfg.json")
	if err := saveTranslateConfig(path, translateConfig{BaseURL: "u", Model: "m", APIKey: "k", Style: "swear a lot"}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if strings.Contains(strings.ToLower(string(raw)), "style") {
		t.Fatalf("config file stores a style: %s", raw)
	}

	old := `{"baseUrl":"u","model":"m","apiKey":"k","style":"swear a lot"}`
	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := loadTranslateConfig(path); got.Style != "" || got.Model != "m" {
		t.Fatalf("old config = %+v, want the style ignored and the rest kept", got)
	}

	g := &Gateway{configDir: filepath.Dir(path), logger: discardLogger()}
	if err := os.Rename(path, g.translateConfigPath()); err != nil {
		t.Fatal(err)
	}
	for name, h := range map[string]func(http.ResponseWriter, *http.Request){
		"GET":  func(w http.ResponseWriter, r *http.Request) { g.handleGetTranslateConfig(w, r) },
		"POST": g.handleSaveTranslateConfig,
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/translate/config",
			strings.NewReader(`{"baseUrl":"u","model":"m","style":"loud"}`))
		h(rec, req)
		var body map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		if _, has := body["style"]; has {
			t.Errorf("%s returns a style: %s", name, rec.Body.String())
		}
	}
	after, _ := os.ReadFile(g.translateConfigPath())
	if strings.Contains(string(after), "style") {
		t.Errorf("a submitted style reached the config file: %s", after)
	}
}

func mustCues(t *testing.T, g *Gateway, id string) []vttCue {
	t.Helper()
	cues, _, err := g.narrationCues(id)
	if err != nil {
		t.Fatal(err)
	}
	return cues
}
