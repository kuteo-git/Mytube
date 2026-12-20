package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The television's remote speaks through the gateway: the app records the
// question and the household's speech-to-text service (the R1's, OpenAI's
// transcription shape) turns it into words. The phone dictates on itself.
const (
	agentHearDefaultURL = "http://127.0.0.1:8001"
	// agentHearMaxBytes is a minute of 16 kHz mono PCM; a question is seconds.
	agentHearMaxBytes = 2 << 20
	agentHearTimeout  = 15 * time.Second
)

// agentHearURL is data/agent-hear.json's url, or the R1's service on this Mac.
func (g *Gateway) agentHearURL() string {
	var cfg struct {
		URL string `json:"url"`
	}
	if raw, err := os.ReadFile(filepath.Join(g.configDir, "agent-hear.json")); err == nil {
		if json.Unmarshal(raw, &cfg) == nil && cfg.URL != "" {
			return strings.TrimRight(cfg.URL, "/")
		}
	}
	return agentHearDefaultURL
}

type heardDTO struct {
	Text string `json:"text"`
}

// handleAgentHear is POST /api/agent/hear: a wav in, its words out.
func (g *Gateway) handleAgentHear(w http.ResponseWriter, r *http.Request) {
	wav, err := io.ReadAll(io.LimitReader(r.Body, agentHearMaxBytes+1))
	if err != nil || len(wav) == 0 || len(wav) > agentHearMaxBytes {
		http.Error(w, "a wav of at most 2 MiB is required", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), agentHearTimeout)
	defer cancel()
	text, err := transcribe(ctx, g.agentHearURL(), wav)
	if err != nil {
		g.logger.Warn("agent hear failed", "error", err, "bytes", len(wav))
		http.Error(w, "speech to text is not available", http.StatusServiceUnavailable)
		return
	}
	g.logger.Info("agent hear", "bytes", len(wav), "text", text)
	writeJSON(w, http.StatusOK, heardDTO{Text: text})
}

func transcribe(ctx context.Context, base string, wav []byte) (string, error) {
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("file", "question.wav")
	if err != nil {
		return "", err
	}
	if _, err := part.Write(wav); err != nil {
		return "", err
	}
	if err := form.Close(); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/audio/transcriptions", &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", form.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("speech to text answered %s", resp.Status)
	}
	var heard heardDTO
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&heard); err != nil {
		return "", err
	}
	return strings.TrimSpace(heard.Text), nil
}
