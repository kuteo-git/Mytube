package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
	"github.com/lucnguyen/local-youtube/gen/go/catalog/v1/catalogv1connect"
)

// noBroadcasts knows no video, so nothing is on air.
type noBroadcasts struct {
	catalogv1connect.CatalogServiceClient
}

func (noBroadcasts) GetVideo(context.Context, *connect.Request[catalogv1.GetVideoRequest]) (*connect.Response[catalogv1.GetVideoResponse], error) {
	return nil, errors.New("not found")
}

// hotTranslator answers the sidecar with "HOT:" before every line it is asked
// for, and records what it was asked and in which voice.
type hotTranslator struct {
	asked  []string
	styles []string
}

func (h *hotTranslator) RoundTrip(r *http.Request) (*http.Response, error) {
	var body struct {
		Cues  []string `json:"cues"`
		Style string   `json:"style"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	h.asked = append(h.asked, body.Cues...)
	h.styles = append(h.styles, body.Style)
	out := make([]string, len(body.Cues))
	for i, c := range body.Cues {
		out[i] = "HOT:" + c
	}
	blob, _ := json.Marshal(map[string]any{"translations": out})
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(blob)),
		Header: http.Header{"Content-Type": {"application/json"}}}, nil
}

// A video the background sweep translated with the local model, both lines:
// its draft.
func locallyTranslated(t *testing.T) (*Gateway, *hotTranslator) {
	t.Helper()
	root, configDir := t.TempDir(), t.TempDir()
	dir := filepath.Join(root, "envideo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	vtt := "WEBVTT\n\n00:00:01.000 --> 00:00:03.500\nHello everyone.\n\n" +
		"00:00:04.000 --> 00:00:06.000\nWelcome back.\n"
	if err := os.WriteFile(filepath.Join(dir, "1080p.mp4.en.vtt"), []byte(vtt), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(configDir, "translate-config.json"),
		[]byte(`{"model":"test-model"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeNarrationCache(root, "envideo", "omniroute:test-model", map[string]string{
		"Hello everyone.": "local: xin chào",
		"Welcome back.":   "local: chào lại",
	}); err != nil {
		t.Fatal(err)
	}
	hot := &hotTranslator{}
	return &Gateway{
		mediaRoot:    root,
		configDir:    configDir,
		narration:    newNarrationRegistry(),
		logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		streamClient: &http.Client{Transport: hot},
	}, hot
}

func runPass(g *Gateway, style translationStyle) {
	g.narration.passes[passKey{video: "envideo"}] = &narrationPass{Status: narrationRunning, style: style}
	g.runNarration(context.Background(), passRun{passKey{video: "envideo"}, 0}, 0, style)
}

const draftPartition = "omniroute:test-model"

// Reported 2026-12-08: a video the local model had translated kept its
// translation for good, because the pass asks only for lines the cache lacks.
// Choosing a voice translates every line into it, in its own words, and the
// draft stays as it was for switching back.
func TestAVoiceTranslatesEveryLineAndKeepsTheDraft(t *testing.T) {
	g, hot := locallyTranslated(t)

	runPass(g, stylePlayful)

	if len(hot.asked) != 2 {
		t.Fatalf("the translator was asked for %q, want both lines", hot.asked)
	}
	for _, style := range hot.styles {
		if style != playfulPrompt {
			t.Fatalf("asked in voice %q, want the playful prompt", style)
		}
	}
	lay, _ := readNarrationCache(g.mediaRoot, "envideo", "style:lay")
	if lay["Hello everyone."] != "HOT:Hello everyone." || lay["Welcome back."] != "HOT:Welcome back." {
		t.Fatalf("playful partition = %v, want both lines", lay)
	}
	draft, _ := readNarrationCache(g.mediaRoot, "envideo", draftPartition)
	if draft["Hello everyone."] != "local: xin chào" {
		t.Fatalf("draft = %v, want it untouched", draft)
	}
}

func TestTheDraftKeepsItsCachedLines(t *testing.T) {
	g, hot := locallyTranslated(t)

	runPass(g, styleDraft)

	if len(hot.asked) != 0 {
		t.Fatalf("the translator was asked for %q, want nothing", hot.asked)
	}
}

// A voice left half done is carried on: only the lines it lacks are asked for.
func TestAHalfDoneVoiceAsksOnlyForWhatItLacks(t *testing.T) {
	g, hot := locallyTranslated(t)
	if err := writeNarrationCache(g.mediaRoot, "envideo", "style:bua", map[string]string{
		"Hello everyone.": "bựa: chào",
	}); err != nil {
		t.Fatal(err)
	}

	runPass(g, styleCrude)

	if len(hot.asked) != 1 || hot.asked[0] != "Welcome back." {
		t.Fatalf("the translator was asked for %q, want only the line the voice lacks", hot.asked)
	}
}

// Under the lines a voice has not reached, the draft is shown and said.
func TestAHalfDoneVoiceShowsTheDraftBeneath(t *testing.T) {
	g, _ := locallyTranslated(t)
	if err := writeNarrationCache(g.mediaRoot, "envideo", "style:chuan", map[string]string{
		cueHash("Hello everyone."): "chuẩn: xin chào",
	}); err != nil {
		t.Fatal(err)
	}
	cues, _, err := g.narrationCues("envideo")
	if err != nil {
		t.Fatal(err)
	}

	shown, owned := styleTranslations(g.mediaRoot, "envideo", "test-model", styleStandard, cues)

	if shown["Hello everyone."] != "chuẩn: xin chào" || shown["Welcome back."] != "local: chào lại" {
		t.Fatalf("shown = %v, want the voice's line over the draft's", shown)
	}
	if !owned["Hello everyone."] || owned["Welcome back."] {
		t.Fatalf("owned = %v, want only the line the voice wrote (under the browser's key)", owned)
	}
}

// Asking for another voice restarts a pass running from about here, where
// asking again for the same one leaves it alone.
func TestAnotherVoiceRestartsAPassRunningFromHere(t *testing.T) {
	g, _ := locallyTranslated(t)
	g.catalog = noBroadcasts{}
	cancelled := false
	g.narration.passes[passKey{video: "envideo"}] = &narrationPass{
		Status: narrationRunning, startedAt: 10, gen: 1, style: styleDraft,
		cancel: func() { cancelled = true },
	}

	same := g.startNarrationPass(context.Background(), passKey{video: "envideo"}, 12, styleDraft)
	g.narration.mu.Lock()
	sameGen := same.gen
	g.narration.mu.Unlock()
	if cancelled || sameGen != 1 {
		t.Fatalf("cancelled=%v gen=%d, want the running pass left alone", cancelled, sameGen)
	}

	pass := g.startNarrationPass(context.Background(), passKey{video: "envideo"}, 12, styleStandard)

	g.narration.mu.Lock()
	gen, style := pass.gen, pass.style
	g.narration.mu.Unlock()
	if !cancelled || gen != 2 || style != styleStandard {
		t.Fatalf("cancelled=%v gen=%d style=%q, want a new run in the standard voice", cancelled, gen, style)
	}
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		g.narration.mu.Lock()
		running := pass.Status == narrationRunning
		g.narration.mu.Unlock()
		if !running {
			return
		}
	}
	t.Fatal("the new run never finished")
}

func TestStartingWithAStyleRecordsItForTheVideo(t *testing.T) {
	g, _ := locallyTranslated(t)
	g.catalog = noBroadcasts{}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/videos/envideo/narration?from=0&style=lay", nil)
	req.SetPathValue("id", "envideo")
	g.handleStartNarration(rec, req)

	if rec.Code != http.StatusAccepted {
		t.Fatalf("status %d, want 202", rec.Code)
	}
	if got := readVideoStyle(g.mediaRoot, "envideo"); got != stylePlayful {
		t.Fatalf("video style = %q, want lay", got)
	}
	waitIdle(t, g, "envideo")
}

func TestStartingWithAnUnknownStyleIsRefused(t *testing.T) {
	g, _ := locallyTranslated(t)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/videos/envideo/narration?style=loud", nil)
	req.SetPathValue("id", "envideo")
	g.handleStartNarration(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status %d, want 400", rec.Code)
	}
}

// A phone built before styles sends improve=1 for its one improve control.
func TestImproveFromAnOlderPhoneIsTheStandardVoice(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/videos/envideo/narration?from=3&improve=1", nil)
	if style, ok := requestedStyle(req); !ok || style != styleStandard {
		t.Fatalf("style = %q ok=%v, want chuan", style, ok)
	}
	plain := httptest.NewRequest(http.MethodPost, "/api/videos/envideo/narration?from=3", nil)
	if style, ok := requestedStyle(plain); !ok || style != "" {
		t.Fatalf("style = %q ok=%v, want the video's own", style, ok)
	}
}

func TestAVideoNobodyChoseForIsReadInTheDraft(t *testing.T) {
	g, _ := locallyTranslated(t)
	if got := readVideoStyle(g.mediaRoot, "envideo"); got != styleDraft {
		t.Fatalf("style = %q, want draft", got)
	}
}

func TestTheTranslationMenuReportsEachVoicesProgress(t *testing.T) {
	g, _ := locallyTranslated(t)
	if err := writeNarrationCache(g.mediaRoot, "envideo", "style:lay", map[string]string{
		"Hello everyone.": "lầy: chào",
	}); err != nil {
		t.Fatal(err)
	}

	put := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/videos/envideo/translation", strings.NewReader(`{"style":"lay"}`))
	req.SetPathValue("id", "envideo")
	g.handlePutTranslation(put, req)
	if put.Code != http.StatusOK {
		t.Fatalf("PUT status %d", put.Code)
	}

	rec := httptest.NewRecorder()
	get := httptest.NewRequest(http.MethodGet, "/api/videos/envideo/translation", nil)
	get.SetPathValue("id", "envideo")
	g.handleGetTranslation(rec, get)

	var body videoTranslation
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Style != stylePlayful || !body.Translates || !body.Configured || len(body.Styles) != 4 {
		t.Fatalf("answer = %+v", body)
	}
	want := map[translationStyle]styleProgress{
		styleDraft:    {ID: styleDraft, Partition: draftPartition, Translated: 2, Total: 2},
		styleStandard: {ID: styleStandard, Partition: "style:chuan", Translated: 0, Total: 2},
		stylePlayful:  {ID: stylePlayful, Partition: "style:lay", Translated: 1, Total: 2},
		styleCrude:    {ID: styleCrude, Partition: "style:bua", Translated: 0, Total: 2},
	}
	for _, row := range body.Styles {
		if row != want[row.ID] {
			t.Fatalf("row %+v, want %+v", row, want[row.ID])
		}
	}
}

func TestChoosingAnUnknownStyleIsRefused(t *testing.T) {
	g, _ := locallyTranslated(t)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/videos/envideo/translation", strings.NewReader(`{"style":"loud"}`))
	req.SetPathValue("id", "envideo")
	g.handlePutTranslation(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status %d, want 400", rec.Code)
	}
}

// The browser names a voice by its id; the sidecar is sent the voice's words.
func TestTheBrowsersBatchIsSentTheVoicesPrompt(t *testing.T) {
	cases := map[string]string{"bua": crudePrompt, "draft": "", "": "", "nonsense": ""}
	for id, want := range cases {
		g, hot := locallyTranslated(t)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/translate/batch",
			strings.NewReader(`{"cues":["Hi"],"style":"`+id+`"}`))
		g.handleTranslateBatch(rec, req)
		if len(hot.styles) != 1 || hot.styles[0] != want {
			t.Fatalf("style %q sent %q, want %q", id, hot.styles, want)
		}
	}
}

func waitIdle(t *testing.T, g *Gateway, videoID string) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		g.narration.mu.Lock()
		pass := g.narration.passes[passKey{video: videoID}]
		running := pass != nil && pass.Status == narrationRunning
		g.narration.mu.Unlock()
		if !running {
			return
		}
	}
	t.Fatal("the pass never finished")
}

// The reported fault: a crude line said "tao" and "mày", and a few lines
// later the same speaker said "tôi". Each batch is translated on its own and
// the prompt fixed only how the viewer is addressed, so a batch of plain
// lines fell back to the polite pronoun. Measured on iWbaS2fa_Fs: 2–3 of 213
// lines in every run; 0 once the pair was written into the prompt. Lầy mixed
// "mình" and "tôi" the same way.
func TestEveryVoiceFixesWhatTheSpeakerAndTheViewerAreCalled(t *testing.T) {
	pairs := map[translationStyle][2]string{
		styleStandard: {`"tôi"`, `"bạn"`},
		stylePlayful:  {`"mình"`, `"bạn"`},
		styleCrude:    {`"tao"`, `"mày"`},
	}
	for style, pair := range pairs {
		p := style.prompt()
		if !strings.Contains(p, "EVERY line") {
			t.Errorf("%s: the pronouns are not said to hold for every line", style)
		}
		for _, w := range pair {
			if !strings.Contains(p, w) {
				t.Errorf("%s: the prompt does not fix %s", style, w)
			}
		}
	}
}
