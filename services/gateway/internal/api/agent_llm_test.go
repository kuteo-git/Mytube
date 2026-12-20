package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTheAgentAsksTheModelNotToThink(t *testing.T) {
	// Haiku 5.5 thinks by default and spent the whole answer budget on it:
	// an empty reply, finish "length", on every question.
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer server.Close()
	chat := httpChat{client: server.Client()}
	got, err := chat.complete(context.Background(), translateConfig{BaseURL: server.URL, Model: "video_search"}, []chatMessage{{Role: "user", Content: "hi"}}, 50)
	if err != nil || got != "ok" {
		t.Fatalf("answer %q, %v", got, err)
	}
	thinking, _ := body["thinking"].(map[string]any)
	if thinking["type"] != "disabled" {
		t.Fatalf("thinking = %v", body["thinking"])
	}
}
