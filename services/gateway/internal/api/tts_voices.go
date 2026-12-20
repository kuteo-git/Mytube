package api

import (
	"context"
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// voiceSampleText is what every voice says when somebody presses play beside it.
const voiceSampleText = "Xin chào, tôi sẽ đọc thuyết minh cho video của bạn."

// voiceList is what a device chooses its TTS voice from. Voices is empty when
// the speech service publishes no list (OpenAI's API has none), and the device
// then offers only a typed name.
type voiceList struct {
	Default string   `json:"default"`
	Voices  []string `json:"voices"`
}

// voiceListURL is where the speech service lists its voices. VieNeu answers
// `GET /voice` beside its OpenAI-shaped `/v1/audio/speech`; a service that
// does not is simply a service with no list.
func voiceListURL(base string) string {
	root := strings.TrimSuffix(strings.TrimSpace(base), "/")
	root = strings.TrimSuffix(root, "/audio/speech")
	root = strings.TrimSuffix(root, "/v1")
	if root == "" {
		return ""
	}
	return root + "/voice"
}

func (g *Gateway) handleListVoices(w http.ResponseWriter, r *http.Request) {
	cfg := loadTTSConfig(g.ttsConfigPath())
	list := voiceList{Default: cfg.Voice, Voices: g.speechVoices(r.Context(), cfg)}
	if len(list.Voices) > 0 && g.voiceSampling.CompareAndSwap(false, true) {
		go func() {
			defer g.voiceSampling.Store(false)
			g.prepareVoiceSamples(context.Background(), cfg, list.Voices)
		}()
	}
	writeJSON(w, http.StatusOK, list)
}

func (g *Gateway) speechVoices(ctx context.Context, cfg ttsConfig) []string {
	endpoint := voiceListURL(cfg.BaseURL)
	if endpoint == "" {
		return []string{}
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return []string{}
	}
	req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	resp, err := g.streamClient.Do(req)
	if err != nil {
		return []string{}
	}
	defer resp.Body.Close()
	var body struct {
		Voices []string `json:"voices"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&body) != nil {
		return []string{}
	}
	voices := make([]string, 0, len(body.Voices))
	for _, v := range body.Voices {
		if v = strings.TrimSpace(v); v != "" {
			voices = append(voices, v)
		}
	}
	return voices
}

// voiceSamplePath is where one voice's sample is kept. Keyed on the service
// and model too, so pointing the gateway at another synthesiser is never
// answered with the last one's recording.
func (g *Gateway) voiceSamplePath(cfg ttsConfig, voice string) string {
	sum := sha1.Sum([]byte(strings.Join([]string{speechURL(cfg.BaseURL), cfg.Model, voice, voiceSampleText}, "\x00")))
	return filepath.Join(g.configDir, "voice-samples", fmt.Sprintf("%x.wav", sum))
}

// voiceSample answers the voice's sample, synthesising it once. Urgent is a
// person waiting on the play button; the preparation below is not, and lets a
// watched narration go first.
func (g *Gateway) voiceSample(ctx context.Context, cfg ttsConfig, voice string, priority ttsPriority) ([]byte, error) {
	path := g.voiceSamplePath(cfg, voice)
	if wav, err := os.ReadFile(path); err == nil {
		return wav, nil
	}
	release, err := g.tts.acquire(ctx, priority)
	if err != nil {
		return nil, err
	}
	wav, err := g.synthesiseWith(ctx, cfg, voiceSampleText, voice)
	release()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err == nil {
		if err := writeFileAtomicMode(path, wav, 0o644); err != nil {
			g.logger.Warn("voice sample write", "voice", voice, "error", err)
		}
	}
	return wav, nil
}

// prepareVoiceSamples records every voice's sample ahead of time, so a remote
// moving down the list plays each voice as it lands rather than after a wait.
func (g *Gateway) prepareVoiceSamples(ctx context.Context, cfg ttsConfig, voices []string) {
	for _, voice := range voices {
		if ctx.Err() != nil {
			return
		}
		if _, err := g.voiceSample(ctx, cfg, voice, ttsBackground); err != nil {
			g.logger.Warn("voice sample", "voice", voice, "error", err)
		}
	}
}

func (g *Gateway) handleVoiceSample(w http.ResponseWriter, r *http.Request) {
	voice := strings.TrimSpace(r.URL.Query().Get("voice"))
	if voice == "" {
		http.Error(w, "voice required", http.StatusBadRequest)
		return
	}
	wav, err := g.voiceSample(r.Context(), loadTTSConfig(g.ttsConfigPath()), voice, ttsHeard)
	if err != nil {
		g.replySynthError(w, voice, err)
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(wav)
}
