package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// defaultAgentModel is the OmniRoute combo made for the search agent: Haiku on
// one household account, then the other, then DeepSeek, so a day both Claude
// accounts are out of quota is a slower answer rather than none.
const defaultAgentModel = "video_search"

func (g *Gateway) agentConfigPath() string {
	return filepath.Join(g.configDir, "agent-config.json")
}

// loadAgentConfig is where the search agent points and which model it asks.
//
// Same shape as the translator's, and it starts from the translator's address
// and key: both are the household's OmniRoute, and a fresh install should not
// need the key typed twice. Only what was saved here overrides that.
func loadAgentConfig(path string, translator translateConfig) translateConfig {
	cfg := translateConfig{BaseURL: translator.BaseURL, APIKey: translator.APIKey, Model: defaultAgentModel}
	raw, err := os.ReadFile(path)
	if err != nil {
		return cfg
	}
	var saved translateConfig
	if err := json.Unmarshal(raw, &saved); err != nil {
		return cfg
	}
	return mergeSubmittedConfig(cfg, saved)
}

func (g *Gateway) agentConfig() translateConfig {
	return loadAgentConfig(g.agentConfigPath(), loadTranslateConfig(g.translateConfigPath()))
}

func agentConfigDTO(cfg translateConfig) map[string]any {
	// The key never leaves the server: only whether one is set, and its end.
	return map[string]any{
		"baseUrl": cfg.BaseURL,
		"model":   cfg.Model,
		"hasKey":  cfg.APIKey != "",
		"keyHint": keyHint(cfg.APIKey),
	}
}

func (g *Gateway) handleGetAgentConfig(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, agentConfigDTO(g.agentConfig()))
}

func (g *Gateway) handleSaveAgentConfig(w http.ResponseWriter, r *http.Request) {
	var submitted translateConfig
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&submitted); err != nil {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	merged := mergeSubmittedConfig(g.agentConfig(), submitted)
	if err := saveTranslateConfig(g.agentConfigPath(), merged); err != nil {
		g.logger.Warn("agent config save", "error", err)
		http.Error(w, "could not save", http.StatusServiceUnavailable)
		return
	}
	g.logger.Info("agent config saved", "model", merged.Model, "baseUrl", merged.BaseURL)
	writeJSON(w, http.StatusOK, agentConfigDTO(merged))
}

func (g *Gateway) handleAgentModels(w http.ResponseWriter, r *http.Request) {
	stored := g.agentConfig()
	base := r.URL.Query().Get("baseUrl")
	if base == "" {
		base = stored.BaseURL
	}
	key := r.URL.Query().Get("apiKey")
	if key == "" {
		key = stored.APIKey
	}
	g.writeProviderModels(w, r, base, key)
}

// agentTestQuestion is fixed, so Test on one model and then another compares
// like with like. It asks for a playlist from a mood, the request the agent
// exists for and the one a keyword search cannot answer.
const agentTestQuestion = "Trời mưa to quá, cho mình nghe nhạc gì êm êm nhẹ nhàng"

func (g *Gateway) handleAgentTest(w http.ResponseWriter, r *http.Request) {
	var submitted translateConfig
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&submitted)
	cfg := mergeSubmittedConfig(g.agentConfig(), submitted)

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	start := time.Now()
	ask := agentAsk{Question: agentTestQuestion, Now: time.Now()}
	plan, err := planWith(ctx, g.chatClient(), cfg, ask)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"question": agentTestQuestion,
		"reply":    plan.Reply,
		"intent":   plan.Intent,
		"query":    firstNonEmpty(plan.YouTube, plan.Library),
		"ms":       time.Since(start).Milliseconds(),
	})
}

// writeProviderModels answers with the model ids a provider lists.
//
// Proxied rather than called from the browser: the page would otherwise need
// the key in its own memory and would meet whatever CORS policy the provider
// happens to have.
func (g *Gateway) writeProviderModels(w http.ResponseWriter, r *http.Request, base, key string) {
	if base == "" {
		http.Error(w, "no base url", http.StatusBadRequest)
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, providerURL(base, "models"), nil)
	if err != nil {
		http.Error(w, "bad base url", http.StatusBadRequest)
		return
	}
	req.Header.Set("Authorization", "Bearer "+key)

	resp, err := g.streamClient.Do(req)
	if err != nil {
		g.logger.Warn("provider models", "error", err)
		http.Error(w, "provider unreachable", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		http.Error(w, fmt.Sprintf("provider returned %d", resp.StatusCode), http.StatusBadGateway)
		return
	}

	var body struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&body); err != nil {
		http.Error(w, "unreadable model list", http.StatusBadGateway)
		return
	}
	ids := make([]string, 0, len(body.Data))
	for _, m := range body.Data {
		ids = append(ids, m.ID)
	}
	writeJSON(w, http.StatusOK, map[string]any{"models": ids})
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// The agent's pipeline, in a file of its own: agent-config.json is written
// whole by the settings page through translateConfig, which would drop any
// field it does not know.
const (
	agentPipelineV1 = "v1"
	agentPipelineV2 = "v2"
)

// agentPipelineConfig is data/agent-pipeline.json. ThinkChoose and
// ThinkAnswer are the thinking budgets of the two calls, 0 for none.
type agentPipelineConfig struct {
	Pipeline    string `json:"pipeline"`
	ThinkChoose int    `json:"thinkChoose"`
	ThinkAnswer int    `json:"thinkAnswer"`
}

func (g *Gateway) agentPipelineConfig() agentPipelineConfig {
	cfg := agentPipelineConfig{Pipeline: agentPipelineV2}
	raw, err := os.ReadFile(filepath.Join(g.configDir, "agent-pipeline.json"))
	if err != nil {
		return cfg
	}
	if json.Unmarshal(raw, &cfg) != nil || cfg.Pipeline != agentPipelineV1 {
		cfg.Pipeline = agentPipelineV2
	}
	return cfg
}
