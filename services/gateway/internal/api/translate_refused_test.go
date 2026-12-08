package api

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"testing"
)

// sidecarAnswering answers every batch with the same body.
type sidecarAnswering string

func (s sidecarAnswering) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader([]byte(s))),
		Header: http.Header{"Content-Type": {"application/json"}}}, nil
}

func translateOneLineAgainst(t *testing.T, answer string) error {
	t.Helper()
	g := &Gateway{
		mediaRoot:    t.TempDir(),
		logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		streamClient: &http.Client{Transport: sidecarAnswering(answer)},
	}
	return g.translateLines(context.Background(), translateConfig{},
		[]string{"WHEN YOU TALK TO VOTERS, YES,"}, []float64{2.5}, nil,
		map[string]string{}, "v", "omniroute:m")
}

// Reported 2026-12-08: the model refused one line of a long video every time
// it was asked, and the cold sweep read the blank answer as the translator
// being down. It stopped, backed off, came back to the same line, and stopped
// again, translating nothing else in the meantime.
func TestALineTheModelRefusedIsNotAnOutage(t *testing.T) {
	if err := translateOneLineAgainst(t, `{"translations":[""],"fell_back":true,"answered":true}`); err != nil {
		t.Fatalf("a line the model refused stopped the sweep: %v", err)
	}
}

func TestBlankLinesFromARouterThatNeverAnsweredAreAnOutage(t *testing.T) {
	if err := translateOneLineAgainst(t, `{"translations":[""],"fell_back":true,"answered":false}`); err == nil {
		t.Fatal("a router that never answered was taken for a refusal")
	}
}
