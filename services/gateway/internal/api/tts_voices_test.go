package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func voiceService(t *testing.T, lists bool) (*httptest.Server, *atomic.Int32) {
	var spoken atomic.Int32
	mux := http.NewServeMux()
	if lists {
		mux.HandleFunc("GET /voice", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"voice":"Trúc Ly Nam","voices":["Mai Anh"," Thái Sơn ",""]}`))
		})
	}
	mux.HandleFunc("POST /v1/audio/speech", func(w http.ResponseWriter, _ *http.Request) {
		spoken.Add(1)
		_, _ = w.Write([]byte("RIFFwav"))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, &spoken
}

func voiceGateway(t *testing.T, base string) *Gateway {
	g := &Gateway{logger: discardLogger(), configDir: t.TempDir(), mediaRoot: t.TempDir(), streamClient: &http.Client{}}
	if err := saveTTSConfig(g.ttsConfigPath(), ttsConfig{BaseURL: base + "/v1", Voice: "Đức Trí"}); err != nil {
		t.Fatal(err)
	}
	// Listing starts sampling every voice in the background, into mediaRoot.
	// Registered after TempDir, so it runs before TempDir's removal: a sample
	// written after it was "directory not empty".
	t.Cleanup(func() {
		for deadline := time.Now().Add(5 * time.Second); g.voiceSampling.Load() && time.Now().Before(deadline); {
			time.Sleep(5 * time.Millisecond)
		}
	})
	return g
}

func listVoices(t *testing.T, g *Gateway) voiceList {
	w := httptest.NewRecorder()
	g.handleListVoices(w, httptest.NewRequest(http.MethodGet, "/api/tts/voices", nil))
	var list voiceList
	if err := json.NewDecoder(w.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	return list
}

func TestTheVoiceListIsTheServicesWithTheHouseholdDefault(t *testing.T) {
	srv, _ := voiceService(t, true)
	list := listVoices(t, voiceGateway(t, srv.URL))
	if list.Default != "Đức Trí" || len(list.Voices) != 2 || list.Voices[1] != "Thái Sơn" {
		t.Fatalf("got %+v, want the default and the service's two named voices", list)
	}
}

func TestAServiceWithNoListAnswersAnEmptyOne(t *testing.T) {
	srv, _ := voiceService(t, false)
	w := httptest.NewRecorder()
	voiceGateway(t, srv.URL).handleListVoices(w, httptest.NewRequest(http.MethodGet, "/api/tts/voices", nil))
	if got := w.Body.String(); got != "{\"default\":\"Đức Trí\",\"voices\":[]}\n" {
		t.Fatalf("got %s, want an empty list rather than null", got)
	}
}

func TestEveryListedVoiceIsSampledOnceAheadOfThePlayButton(t *testing.T) {
	srv, spoken := voiceService(t, true)
	g := voiceGateway(t, srv.URL)
	listVoices(t, g)
	for deadline := time.Now().Add(5 * time.Second); g.voiceSampling.Load() || spoken.Load() < 2; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d samples recorded, want 2", spoken.Load())
		}
	}

	r := httptest.NewRequest(http.MethodGet, "/api/tts/voices/sample?voice=Mai+Anh", nil)
	w := httptest.NewRecorder()
	g.handleVoiceSample(w, r)
	if w.Code != http.StatusOK || w.Body.String() != "RIFFwav" || w.Header().Get("Content-Type") != "audio/wav" {
		t.Fatalf("got %d %q %q, want the recorded wav", w.Code, w.Body.String(), w.Header().Get("Content-Type"))
	}
	if n := spoken.Load(); n != 2 {
		t.Fatalf("the service was asked %d times, want the play button answered from the recording", n)
	}
}
