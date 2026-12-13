package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/lucnguyen/local-youtube/services/gateway/internal/plex"
)

// plexConfig is the household's Plex server, set from the app's Settings and
// kept in configDir. The token never leaves this gateway: the app is told
// only whether one is saved.
type plexConfig struct {
	URL   string `json:"url"`
	Token string `json:"token"`
}

// plexStatusDTO answers GET /api/films/plex. Connected is asked of Plex at
// the moment of the request: the app hides its Films tab without it.
type plexStatusDTO struct {
	URL       string `json:"url"`
	HasToken  bool   `json:"hasToken"`
	Connected bool   `json:"connected"`
}

// plexProbeTimeout bounds asking Plex whether it answers: a server that is
// off must not hold Settings, or the app's launch, for long.
const plexProbeTimeout = 5 * time.Second

func (g *Gateway) plexConfigPath() string { return filepath.Join(g.configDir, "plex.json") }

func loadPlexConfig(path string) (plexConfig, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return plexConfig{}, false
	}
	var cfg plexConfig
	if json.Unmarshal(raw, &cfg) != nil || cfg.URL == "" || cfg.Token == "" {
		return plexConfig{}, false
	}
	return cfg, true
}

// UsePlexFromSettings reads the server saved in Settings, if any, as the
// gateway starts.
func (g *Gateway) UsePlexFromSettings() {
	if cfg, ok := loadPlexConfig(g.plexConfigPath()); ok {
		g.useFilms(plex.New(cfg.URL, cfg.Token))
	}
}

// probePlex asks Plex for its libraries: the cheapest request that needs both
// the address and the token to be right.
func probePlex(ctx context.Context, lib filmLibrary) error {
	ctx, cancel := context.WithTimeout(ctx, plexProbeTimeout)
	defer cancel()
	_, err := lib.Sections(ctx)
	return err
}

func (g *Gateway) handlePlexStatus(w http.ResponseWriter, r *http.Request) {
	cfg, ok := loadPlexConfig(g.plexConfigPath())
	status := plexStatusDTO{URL: cfg.URL, HasToken: ok}
	if fs := g.films(); ok && fs != nil {
		status.Connected = probePlex(r.Context(), fs.lib) == nil
	}
	writeJSON(w, http.StatusOK, status)
}

// handlePlexSave sets the server, after Plex has answered with it. An empty
// token keeps the one saved: the app is never sent it back to resend.
func (g *Gateway) handlePlexSave(w http.ResponseWriter, r *http.Request) {
	var body plexConfig
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "body must be {url, token}"})
		return
	}
	cfg := plexConfig{URL: strings.TrimRight(strings.TrimSpace(body.URL), "/"), Token: strings.TrimSpace(body.Token)}
	if saved, ok := loadPlexConfig(g.plexConfigPath()); ok && cfg.Token == "" {
		cfg.Token = saved.Token
	}
	if !strings.HasPrefix(cfg.URL, "http://") && !strings.HasPrefix(cfg.URL, "https://") {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "address", "detail": "the address must start with http:// or https://"})
		return
	}
	if cfg.Token == "" {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "token", "detail": "a token is required"})
		return
	}
	lib := plex.New(cfg.URL, cfg.Token)
	if err := probePlex(r.Context(), lib); err != nil {
		reason := "unreachable"
		if errors.Is(err, plex.ErrUnauthorized) {
			reason = "token"
		}
		g.logger.Warn("plex settings refused", "url", cfg.URL, "error", err)
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": reason, "detail": err.Error()})
		return
	}
	blob, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		g.writeErr(w, r, err)
		return
	}
	path := g.plexConfigPath()
	if err := withFileLock(path, func() error { return writeFileAtomicMode(path, blob, 0o600) }); err != nil {
		g.writeErr(w, r, err)
		return
	}
	g.useFilms(lib)
	writeJSON(w, http.StatusOK, plexStatusDTO{URL: cfg.URL, HasToken: true, Connected: true})
}

// handlePlexForget takes the server away: the Films tab goes with it. The
// films' catalog rows stay, as any video's do when its file is gone.
func (g *Gateway) handlePlexForget(w http.ResponseWriter, r *http.Request) {
	path := g.plexConfigPath()
	if err := withFileLock(path, func() error {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}); err != nil {
		g.writeErr(w, r, err)
		return
	}
	g.useFilms(nil)
	w.WriteHeader(http.StatusNoContent)
}
