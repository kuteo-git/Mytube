package api

import (
	"encoding/json"
	"net/http"
	"sync"
	"time"
)

// agentHeartbeat is how often an answer being made says it is still coming.
// The Android app hangs up after ten seconds without a byte (OkHttp's default
// read timeout); every client skips a blank line.
const agentHeartbeat = 3 * time.Second

// agentStream is one answer on the wire: a line of JSON for each event, and
// blank lines while nothing else is written.
type agentStream struct {
	mu      sync.Mutex
	w       http.ResponseWriter
	stop    chan struct{}
	stopped chan struct{}
}

// newAgentStream answers 200 and starts the heartbeat. The handler closes it
// before it returns: nothing may write to w after that.
func newAgentStream(w http.ResponseWriter, every time.Duration) *agentStream {
	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	s := &agentStream{w: w, stop: make(chan struct{}), stopped: make(chan struct{})}
	go s.beat(every)
	return s
}

func (s *agentStream) beat(every time.Duration) {
	defer close(s.stopped)
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-s.stop:
			return
		case <-tick.C:
			s.write([]byte("\n"))
		}
	}
}

func (s *agentStream) emit(e agentEvent) {
	line, err := json.Marshal(e)
	if err != nil {
		return
	}
	s.write(append(line, '\n'))
}

func (s *agentStream) write(line []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.w.Write(line); err != nil {
		return
	}
	if flusher, ok := s.w.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (s *agentStream) close() {
	close(s.stop)
	<-s.stopped
}
