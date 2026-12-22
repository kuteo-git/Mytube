package api

import (
	"bufio"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// slowSpeech answers a header, then the audio a block every 300 ms, as VieNeu
// streams, and keeps the stream_format each request asked for.
func slowSpeech(t *testing.T, asked chan<- string) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		format, _ := body["stream_format"].(string)
		asked <- format
		w.Header().Set("Content-Type", "audio/wav")
		_, _ = w.Write([]byte("RIFF....WAVEfmt "))
		w.(http.Flusher).Flush()
		for range 3 {
			time.Sleep(300 * time.Millisecond)
			_, _ = w.Write([]byte("pcm-block;"))
			w.(http.Flusher).Flush()
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestAnAnswerAskedAsAStreamIsHeardBeforeItIsAllMade(t *testing.T) {
	asked := make(chan string, 1)
	g := voiceGateway(t, slowSpeech(t, asked).URL)
	front := httptest.NewServer(http.HandlerFunc(g.handleTTS))
	t.Cleanup(front.Close)

	start := time.Now()
	resp, err := http.Post(front.URL, "application/json", strings.NewReader(`{"text":"Dạ, có ba video mới.","stream":true}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if got := <-asked; got != "audio" {
		t.Fatalf("the synthesiser was asked stream_format %q, want \"audio\"", got)
	}
	read := bufio.NewReader(resp.Body)
	if _, err := read.Peek(len("RIFF....WAVEfmt pcm-block;")); err != nil {
		t.Fatal(err)
	}
	if first := time.Since(start); first > 600*time.Millisecond {
		t.Fatalf("the first audio came after %v, with the whole answer", first)
	}
	rest := new(strings.Builder)
	if _, err := read.WriteTo(rest); err != nil {
		t.Fatal(err)
	}
	if want := "RIFF....WAVEfmt pcm-block;pcm-block;pcm-block;"; rest.String() != want {
		t.Fatalf("passed on %q, want %q", rest.String(), want)
	}
}

func TestALineOfAVideoIsStillMadeWhole(t *testing.T) {
	asked := make(chan string, 1)
	g := voiceGateway(t, slowSpeech(t, asked).URL)
	g.mediaRoot = t.TempDir()
	w := httptest.NewRecorder()
	g.handleTTS(w, httptest.NewRequest(http.MethodPost, "/api/tts",
		strings.NewReader(`{"text":"Một câu thuyết minh.","videoId":"abc","stream":true}`)))
	if got := <-asked; got != "" {
		t.Fatalf("a narration line asked stream_format %q: it is cached and fitted, so made whole", got)
	}
	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
}
