package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func narrationRequest(method, videoID, voice string) *http.Request {
	target := "/api/videos/" + videoID + "/narration"
	if voice != "" {
		target += "?voice=" + url.QueryEscape(voice)
	}
	r := httptest.NewRequest(method, target, nil)
	r.SetPathValue("id", videoID)
	return r
}

func TestADeviceAskingForNoVoiceSharesThePassOfTheHouseholdDefault(t *testing.T) {
	g := &Gateway{logger: discardLogger(), configDir: t.TempDir()}
	if err := saveTTSConfig(g.ttsConfigPath(), ttsConfig{BaseURL: "http://tts", Voice: "Đức Trí"}); err != nil {
		t.Fatal(err)
	}

	unnamed := g.narrationKey(narrationRequest(http.MethodGet, "v", ""))
	named := g.narrationKey(narrationRequest(http.MethodGet, "v", "Đức Trí"))
	other := g.narrationKey(narrationRequest(http.MethodGet, "v", "Ngọc Linh"))

	if unnamed != named {
		t.Fatalf("no voice = %+v, the default by name = %+v, want one pass", unnamed, named)
	}
	if other == named {
		t.Fatalf("another voice shares the default's pass: %+v", other)
	}
}

func TestEachVoiceSeesAndStopsOnlyItsOwnPass(t *testing.T) {
	g := &Gateway{logger: discardLogger(), configDir: t.TempDir(), narration: newNarrationRegistry()}
	stopped := map[string]bool{}
	for voice, clip := range map[string]string{"Mai Anh": "/media/v/a.wav", "Thái Sơn": "/media/v/b.wav"} {
		g.narration.passes[passKey{"v", voice}] = &narrationPass{
			Status: narrationRunning,
			Clips:  []narrationClip{{StartSeconds: 1, ClipURL: clip}},
			cancel: func() { stopped[voice] = true },
		}
	}

	w := httptest.NewRecorder()
	g.handleGetNarration(w, narrationRequest(http.MethodGet, "v", "Mai Anh"))
	var got narrationPass
	if err := json.NewDecoder(w.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if len(got.Clips) != 1 || got.Clips[0].ClipURL != "/media/v/a.wav" {
		t.Fatalf("Mai Anh's poll answered %+v, want only Mai Anh's line", got.Clips)
	}

	g.handleStopNarration(httptest.NewRecorder(), narrationRequest(http.MethodDelete, "v", "Mai Anh"))
	if !stopped["Mai Anh"] || stopped["Thái Sơn"] {
		t.Fatalf("stopped %v, want only Mai Anh's pass", stopped)
	}
	if !g.narration.active("v") {
		t.Fatal("the video reads as idle while Thái Sơn's pass still runs")
	}
}
