package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
	"github.com/lucnguyen/local-youtube/gen/go/catalog/v1/catalogv1connect"
)

// noBroadcasts knows no video, so nothing is on air.
type noBroadcasts struct{ catalogv1connect.CatalogServiceClient }

func (noBroadcasts) GetVideo(context.Context, *connect.Request[catalogv1.GetVideoRequest]) (*connect.Response[catalogv1.GetVideoResponse], error) {
	return nil, errors.New("not found")
}

// hotTranslator answers the sidecar with "HOT:" before every line it is asked
// for, and records what it was asked.
type hotTranslator struct{ asked []string }

func (h *hotTranslator) RoundTrip(r *http.Request) (*http.Response, error) {
	var body struct {
		Cues []string `json:"cues"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	h.asked = append(h.asked, body.Cues...)
	out := make([]string, len(body.Cues))
	for i, c := range body.Cues {
		out[i] = "HOT:" + c
	}
	blob, _ := json.Marshal(map[string]any{"translations": out})
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(blob)),
		Header: http.Header{"Content-Type": {"application/json"}}}, nil
}

// A video the background sweep translated with the local model, both lines.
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

func runPass(g *Gateway, improve bool) {
	pass := &narrationPass{Status: narrationRunning}
	if improve {
		pass.improved = map[string]bool{}
	}
	g.narration.passes["envideo"] = pass
	g.runNarration(context.Background(), "envideo", 0, 0)
}

// Reported 2026-12-08: a video the local model had translated kept its
// translation for good, because the pass asks only for lines the cache lacks.
// Asking for a better translation retranslates every line and replaces it.
func TestImprovingRetranslatesLinesTheCacheAlreadyHas(t *testing.T) {
	g, hot := locallyTranslated(t)

	runPass(g, true)

	if len(hot.asked) != 2 {
		t.Fatalf("the translator was asked for %q, want both cached lines", hot.asked)
	}
	cached, _ := readNarrationCache(g.mediaRoot, "envideo", "omniroute:test-model")
	if cached["Hello everyone."] != "HOT:Hello everyone." || cached["Welcome back."] != "HOT:Welcome back." {
		t.Fatalf("cache = %v, want the local lines replaced", cached)
	}
	if g.narration.passes["envideo"].improved != nil {
		t.Fatal("a finished improvement is still marked as improving")
	}
}

func TestAnOrdinaryPassKeepsTheCachedLines(t *testing.T) {
	g, hot := locallyTranslated(t)

	runPass(g, false)

	if len(hot.asked) != 0 {
		t.Fatalf("the translator was asked for %q, want nothing", hot.asked)
	}
}

// A seek restarts the pass. Lines already improved are not asked for twice,
// and the ones not reached yet still are.
func TestARestartedImprovementAsksOnlyForWhatItHasNotImproved(t *testing.T) {
	g, hot := locallyTranslated(t)
	pass := &narrationPass{Status: narrationRunning, improved: map[string]bool{"Hello everyone.": true}}
	g.narration.passes["envideo"] = pass

	g.runNarration(context.Background(), "envideo", 0, 0)

	if len(hot.asked) != 1 || hot.asked[0] != "Welcome back." {
		t.Fatalf("the translator was asked for %q, want only the line not improved yet", hot.asked)
	}
}

// Pressing improve while a pass already runs from about here must start over,
// where an ordinary start leaves the running pass alone.
func TestImprovingRestartsAPassRunningFromHere(t *testing.T) {
	g, _ := locallyTranslated(t)
	g.catalog = noBroadcasts{}
	cancelled := false
	g.narration.passes["envideo"] = &narrationPass{
		Status: narrationRunning, startedAt: 10, gen: 1,
		cancel: func() { cancelled = true },
	}

	pass := g.startNarrationPass(context.Background(), "envideo", 12, true)

	g.narration.mu.Lock()
	gen, improving := pass.gen, pass.improved != nil
	g.narration.mu.Unlock()
	if !cancelled || gen != 2 || !improving {
		t.Fatalf("cancelled=%v gen=%d improving=%v, want a new improving run", cancelled, gen, improving)
	}
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		g.narration.mu.Lock()
		running := pass.Status == narrationRunning
		g.narration.mu.Unlock()
		if !running {
			return
		}
	}
	t.Fatal("the improving run never finished")
}
