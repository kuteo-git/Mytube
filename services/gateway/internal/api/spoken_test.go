package api

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The reported fault: a playful or crude line said "vl", and the synthesiser
// read the two letters as "veo". The voice says the words the letters stand
// for.
func TestTheSynthesiserIsSentTheWordsNotTheAbbreviation(t *testing.T) {
	var said string
	tts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Input string `json:"input"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		said = body.Input
		_, _ = w.Write([]byte("RIFF"))
	}))
	defer tts.Close()
	g := &Gateway{logger: discardLogger(), streamClient: &http.Client{}}

	cfg := ttsConfig{BaseURL: tts.URL + "/v1", Model: "m", Voice: "v"}
	if _, err := g.synthesiseWith(context.Background(), cfg, "Hay vl!", ""); err != nil {
		t.Fatal(err)
	}
	if said != "Hay vãi lìn!" {
		t.Fatalf("the synthesiser was sent %q", said)
	}
}

func TestSpokenFormSaysTheWordsAnAbbreviationStandsFor(t *testing.T) {
	cases := map[string]string{
		"vl":             "vãi lìn",
		"VL thật":        "vãi lìn thật",
		"Đẹp vcl.":       "Đẹp vãi cả lìn.",
		"đm, ko đc đâu":  "đù má, không được đâu",
		"Làm j vậy, mn?": "Làm gì vậy, mọi người?",
		"cmn chứ":        "con mẹ nó chứ",
		"Thế ntn?":       "Thế như thế nào?",
		"vlog mới, đmx":  "vlog mới, đmx", // only whole words
		"Một câu bình thường không đổi": "Một câu bình thường không đổi",
	}
	for in, want := range cases {
		if got := spokenForm(in); got != want {
			t.Errorf("spokenForm(%q) = %q, want %q", in, got, want)
		}
	}
}

// A clip made before this existed said "veo"; it is kept under the written
// line's key. The key is the spoken form's, so that line is said again, and
// every line with nothing to expand keeps the clip it already has.
func TestAClipIsKeptUnderWhatIsSaid(t *testing.T) {
	if ttsKey("Hay vl", 1, "v") != ttsKey("Hay vãi lìn", 1, "v") {
		t.Fatal("an abbreviated line and its spoken form are kept apart")
	}
	plain := "Một câu bình thường"
	if ttsKey(plain, 1, "v") != rawTTSKey(plain, 1, "v") {
		t.Fatal("a line with nothing to expand lost its clip")
	}
}

// rawTTSKey is the key as it was before spoken forms: the written line's.
func rawTTSKey(text string, speed float64, voice string) string {
	sum := sha1.Sum([]byte(fmt.Sprintf("%s@@%.2f@@%s", text, speed, voice)))
	return hex.EncodeToString(sum[:])
}
