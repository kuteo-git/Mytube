package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
)

func TestOnlyTheStartOfAClipIsSpokenAheadAndOnlyWhatIsTranslated(t *testing.T) {
	var mu sync.Mutex
	var spoken []string
	speaker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Input string `json:"input"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		defer mu.Unlock()
		spoken = append(spoken, body.Input)
		_, _ = w.Write([]byte("RIFF"))
	}))
	defer speaker.Close()

	g := voiceGateway(t, speaker.URL)
	g.mediaRoot = t.TempDir()
	if err := os.WriteFile(filepath.Join(g.configDir, "translate-config.json"), []byte(`{"model":"test-model"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	folder := func(id, language string) {
		dir := filepath.Join(g.mediaRoot, id)
		vtt := "WEBVTT\n\n00:00:01.000 --> 00:00:03.000\nFirst.\n\n00:00:05.000 --> 00:00:07.000\nNot yet.\n\n" +
			"00:00:16.000 --> 00:00:18.000\nToo far.\n"
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "clip."+language+".vtt"), []byte(vtt), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const clip, vietnamese = "clip-7720719284049022221", "clip-7720719284049022222"
	folder(clip, "en")
	folder(vietnamese, "vi")
	if err := writeNarrationCache(g.mediaRoot, clip, draftPartition, map[string]string{"First.": "Đầu tiên.", "Too far.": "Quá xa."}); err != nil {
		t.Fatal(err)
	}

	g.prepareClipSpeech(context.Background(), clip, styleDraft, "Mai Anh")
	g.prepareClipSpeech(context.Background(), clip, styleDraft, "Mai Anh")
	// Nobody chose for the playful voice to be read from the draft's lines.
	g.prepareClipSpeech(context.Background(), clip, stylePlayful, "Mai Anh")
	g.prepareClipSpeech(context.Background(), vietnamese, styleDraft, "Mai Anh")
	if !slices.Equal(spoken, []string{"Đầu tiên."}) {
		t.Fatalf("spoken ahead: %q", spoken)
	}
}

func TestSpeechIsPreparedForAClipAndNothingElse(t *testing.T) {
	g := voiceGateway(t, "http://127.0.0.1:1")
	g.mediaRoot = t.TempDir()
	for path, want := range map[string]int{
		"/api/clips/7720719284049022221/speech?style=draft": http.StatusAccepted,
		"/api/clips/7720719284049022221/speech?style=loud":  http.StatusBadRequest,
		"/api/clips/dQw4w9WgXcQ/speech":                     http.StatusBadRequest,
	} {
		if w := askClips(g, "POST", path, ""); w.Code != want {
			t.Errorf("%s = %d, want %d", path, w.Code, want)
		}
	}
}
