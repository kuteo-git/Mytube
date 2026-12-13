package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakePlexServer answers /library/sections for one token and 401 for any other.
func fakePlexServer(t *testing.T, token string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Plex-Token") != token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Write([]byte(`{"MediaContainer":{"Directory":[]}}`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func plexSettingsGateway(t *testing.T) *Gateway {
	return &Gateway{logger: discardLogger(), configDir: t.TempDir(), catalog: newFilmCatalog()}
}

func plexRequest(t *testing.T, g *Gateway, method, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, "/api/films/plex", strings.NewReader(body))
	rec := httptest.NewRecorder()
	g.Routes().ServeHTTP(rec, req)
	return rec
}

func plexStatus(t *testing.T, g *Gateway) (plexStatusDTO, string) {
	t.Helper()
	rec := plexRequest(t, g, "GET", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status: %d %s", rec.Code, rec.Body)
	}
	var got plexStatusDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	return got, rec.Body.String()
}

func TestNoPlexSetMeansNoFilmsTab(t *testing.T) {
	g := plexSettingsGateway(t)
	got, _ := plexStatus(t, g)
	if got.Connected || got.HasToken || got.URL != "" {
		t.Fatalf("a fresh gateway has no Plex: %+v", got)
	}
	rec := httptest.NewRecorder()
	g.Routes().ServeHTTP(rec, httptest.NewRequest("GET", "/api/films", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("films without Plex: %d", rec.Code)
	}
}

func TestPlexSetInSettingsIsSavedAndUsed(t *testing.T) {
	srv := fakePlexServer(t, "right")
	g := plexSettingsGateway(t)

	rec := plexRequest(t, g, "PUT", `{"url":"`+srv.URL+`/","token":"right"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	if g.films() == nil {
		t.Fatal("the library is not in use after saving")
	}
	info, err := os.Stat(filepath.Join(g.configDir, "plex.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("plex.json: %v %v", info, err)
	}
	got, raw := plexStatus(t, g)
	if !got.Connected || !got.HasToken || got.URL != srv.URL {
		t.Fatalf("status after saving: %+v", got)
	}
	if strings.Contains(raw, "right") {
		t.Fatalf("the token was sent back to the app: %s", raw)
	}

	// A gateway started later reads the same server.
	again := &Gateway{logger: discardLogger(), configDir: g.configDir}
	again.UsePlexFromSettings()
	if again.films() == nil {
		t.Fatal("a restart forgot the Plex server")
	}
}

func TestARefusedTokenIsNotSaved(t *testing.T) {
	srv := fakePlexServer(t, "right")
	g := plexSettingsGateway(t)

	rec := plexRequest(t, g, "PUT", `{"url":"`+srv.URL+`","token":"wrong"}`)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `"error":"token"`) {
		t.Fatalf("wrong token: %d %s", rec.Code, rec.Body)
	}
	if g.films() != nil {
		t.Fatal("a refused token was put in use")
	}
	if _, err := os.Stat(filepath.Join(g.configDir, "plex.json")); !os.IsNotExist(err) {
		t.Fatalf("a refused token was saved: %v", err)
	}
}

func TestAnUnreachablePlexIsNotSaved(t *testing.T) {
	srv := fakePlexServer(t, "right")
	addr := srv.URL
	srv.Close()
	g := plexSettingsGateway(t)

	rec := plexRequest(t, g, "PUT", `{"url":"`+addr+`","token":"right"}`)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `"error":"unreachable"`) {
		t.Fatalf("unreachable: %d %s", rec.Code, rec.Body)
	}
	if g.films() != nil {
		t.Fatal("an unreachable server was put in use")
	}
}

func TestAnAddressAndATokenAreRequired(t *testing.T) {
	g := plexSettingsGateway(t)
	if rec := plexRequest(t, g, "PUT", `{"url":"192.168.1.10:32400","token":"x"}`); !strings.Contains(rec.Body.String(), `"error":"address"`) {
		t.Fatalf("no scheme: %d %s", rec.Code, rec.Body)
	}
	if rec := plexRequest(t, g, "PUT", `{"url":"http://192.168.1.10:32400","token":""}`); !strings.Contains(rec.Body.String(), `"error":"token"`) {
		t.Fatalf("no token: %d %s", rec.Code, rec.Body)
	}
}

// The app never holds the token, so saving the address again sends none.
func TestAnEmptyTokenKeepsTheSavedOne(t *testing.T) {
	srv := fakePlexServer(t, "right")
	g := plexSettingsGateway(t)
	plexRequest(t, g, "PUT", `{"url":"`+srv.URL+`","token":"right"}`)

	rec := plexRequest(t, g, "PUT", `{"url":"`+srv.URL+`","token":""}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("resave without a token: %d %s", rec.Code, rec.Body)
	}
}

func TestForgettingPlexTakesTheTabAway(t *testing.T) {
	srv := fakePlexServer(t, "right")
	g := plexSettingsGateway(t)
	plexRequest(t, g, "PUT", `{"url":"`+srv.URL+`","token":"right"}`)

	if rec := plexRequest(t, g, "DELETE", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("forget: %d", rec.Code)
	}
	if g.films() != nil {
		t.Fatal("the library is still in use")
	}
	got, _ := plexStatus(t, g)
	if got.Connected || got.HasToken {
		t.Fatalf("status after forgetting: %+v", got)
	}
}
