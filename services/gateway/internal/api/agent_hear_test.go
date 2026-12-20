package api

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func hearingGateway(t *testing.T, stt http.HandlerFunc) *Gateway {
	t.Helper()
	server := httptest.NewServer(stt)
	t.Cleanup(server.Close)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "agent-hear.json"), []byte(`{"url":"`+server.URL+`/"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	return &Gateway{configDir: dir, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

func TestTheRemotesRecordingComesBackAsItsWords(t *testing.T) {
	var got []byte
	g := hearingGateway(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/transcriptions" {
			t.Errorf("asked %s", r.URL.Path)
		}
		file, _, err := r.FormFile("file")
		if err != nil {
			t.Fatalf("no file: %v", err)
		}
		got, _ = io.ReadAll(file)
		_, _ = io.WriteString(w, `{"text":" mở nhạc bolero \n"}`)
	})
	rec := httptest.NewRecorder()
	g.handleAgentHear(rec, httptest.NewRequest(http.MethodPost, "/api/agent/hear", strings.NewReader("RIFF-wav")))
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"text":"mở nhạc bolero"}` {
		t.Fatalf("got %d %s", rec.Code, rec.Body.String())
	}
	if string(got) != "RIFF-wav" {
		t.Fatalf("the service was sent %q", got)
	}
}

func TestNoRecordingIsRefusedAndAServiceDownIsSaid(t *testing.T) {
	g := hearingGateway(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusInternalServerError) })
	empty := httptest.NewRecorder()
	g.handleAgentHear(empty, httptest.NewRequest(http.MethodPost, "/api/agent/hear", strings.NewReader("")))
	if empty.Code != http.StatusBadRequest {
		t.Fatalf("empty body: %d", empty.Code)
	}
	down := httptest.NewRecorder()
	g.handleAgentHear(down, httptest.NewRequest(http.MethodPost, "/api/agent/hear", strings.NewReader("RIFF")))
	if down.Code != http.StatusServiceUnavailable {
		t.Fatalf("service failing: %d", down.Code)
	}
}
