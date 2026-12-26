package api

import (
	"bufio"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// The Android app hangs up on an answer that has been silent for ten seconds
// (OkHttp's read timeout), however long the model and the tools take.
func TestAnAnswerBeingMadeIsNeverSilent(t *testing.T) {
	const every, silent = 20 * time.Millisecond, 200 * time.Millisecond
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		stream := newAgentStream(w, every)
		defer stream.close()
		time.Sleep(silent)
		stream.emit(agentEvent{Type: "answer", Delta: "xong"})
	}))
	defer server.Close()

	resp, err := http.Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var events []string
	blank, last, gap := 0, time.Now(), time.Duration(0)
	for lines := bufio.NewScanner(resp.Body); lines.Scan(); {
		gap, last = max(gap, time.Since(last)), time.Now()
		if lines.Text() == "" {
			blank++
			continue
		}
		events = append(events, lines.Text())
	}
	if blank == 0 || gap > silent/2 {
		t.Fatalf("%d blank lines, silent for %v", blank, gap)
	}
	if len(events) != 1 || !strings.Contains(events[0], `"xong"`) {
		t.Fatalf("events = %q", events)
	}
}

func TestAClosedAnswerIsNotWrittenTo(t *testing.T) {
	rec := httptest.NewRecorder()
	stream := newAgentStream(rec, time.Millisecond)
	for range 50 {
		stream.emit(agentEvent{Type: "answer", Delta: "a"})
		time.Sleep(200 * time.Microsecond)
	}
	stream.close()
	written := rec.Body.Len()
	time.Sleep(10 * time.Millisecond)
	if rec.Body.Len() != written {
		t.Fatal("a line was written after the handler was done")
	}
	for line := range strings.SplitSeq(strings.TrimSpace(rec.Body.String()), "\n") {
		if line != "" && !(strings.HasPrefix(line, "{") && strings.HasSuffix(line, "}")) {
			t.Fatalf("a blank line cut an event: %q", line)
		}
	}
}
