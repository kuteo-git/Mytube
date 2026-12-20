package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// The agent's conversations, one per profile, kept by the gateway so a
// question is read with what came before it on any device and after the app
// is closed. Gateway state like plex.json, under data/: the gateway holds no
// database connection of its own.

// agentRecord is one finished turn: what was asked, what the agent looked up,
// what it showed and what it said.
type agentRecord struct {
	At       time.Time       `json:"at"`
	Question string          `json:"question"`
	Status   string          `json:"status,omitempty"`
	Calls    []agentCallNote `json:"calls,omitempty"`
	// The cards shown, in display order: ① is Shown[0].
	Shown  []agentCard `json:"shown,omitempty"`
	Answer string      `json:"answer,omitempty"`
	Kind   string      `json:"kind"`
	// A playlist's name.
	Title string `json:"title,omitempty"`
	// Actions are the plugin actions this turn asked the person about, kept
	// until a yes takes them (takePending). Named apart from the old
	// "pending", a single object, which is read as nothing.
	Actions []agentPending `json:"actions,omitempty"`
	// toolTimes is how long each tool took, for the log only.
	toolTimes string
}

// agentCallNote is one tool call as the next turn reads it.
type agentCallNote struct {
	Name string `json:"name"`
	Args string `json:"args"`
}

const (
	// agentRecordsKept is how many turns a profile's file holds.
	agentRecordsKept = 300
	// agentRecordsRead is how many turns the model is given.
	agentRecordsRead = 10
	// agentRecordsShown is how many turns the overlay is sent when it opens.
	agentRecordsShown = 30
)

type agentStore struct {
	dir      string
	mu       sync.Mutex
	profiles map[string]*agentConversation
}

// agentConversation is one profile's turns, read from its file once: the
// gateway is the file's only writer, so a question reads it at most once and
// keeping a turn writes it without reading it again. Its lock is held while
// the turns are read or written: two phones of one member asking at once
// append in turn rather than one overwriting the other.
type agentConversation struct {
	mu      sync.Mutex
	loaded  bool
	records []agentRecord
	// modified is the file's time when it was last read or written: a file
	// changed by hand since (test turns cleaned away) is read again.
	modified time.Time
	// forgotten: the profile was deleted; a turn still in flight is not
	// written back.
	forgotten bool
}

func newAgentStore(configDir string) *agentStore {
	return &agentStore{dir: filepath.Join(configDir, "agent", "conversations"), profiles: map[string]*agentConversation{}}
}

// locked is a profile's entry, locked, its turns perhaps not read yet; the
// caller unlocks it.
func (s *agentStore) locked(profile string) *agentConversation {
	s.mu.Lock()
	c, ok := s.profiles[profile]
	if !ok {
		c = &agentConversation{}
		s.profiles[profile] = c
	}
	s.mu.Unlock()
	c.mu.Lock()
	return c
}

// conversation is a profile's turns, locked; the caller unlocks it.
func (s *agentStore) conversation(profile string) *agentConversation {
	c := s.locked(profile)
	if !c.loaded || !s.modified(profile).Equal(c.modified) {
		c.records, c.loaded, c.modified = s.load(profile), true, s.modified(profile)
	}
	return c
}

// modified is the time the profile's file was last changed, zero when
// there is none.
func (s *agentStore) modified(profile string) time.Time {
	info, err := os.Stat(s.path(profile))
	if err != nil {
		return time.Time{}
	}
	return info.ModTime()
}

// path names a profile's file by a hash of its id: the id comes from a
// header anyone can set, and "../x" must never reach the filesystem.
func (s *agentStore) path(profile string) string {
	sum := sha256.Sum256([]byte(profile))
	return filepath.Join(s.dir, hex.EncodeToString(sum[:8])+".json")
}

func (s *agentStore) load(profile string) []agentRecord {
	raw, err := os.ReadFile(s.path(profile))
	if err != nil {
		return nil
	}
	var records []agentRecord
	if json.Unmarshal(raw, &records) != nil {
		return nil
	}
	return records
}

// read is a profile's turns, oldest first; none when it has never asked.
func (s *agentStore) read(profile string) []agentRecord {
	return s.recent(profile, agentRecordsKept)
}

// recent is the last n turns.
func (s *agentStore) recent(profile string, n int) []agentRecord {
	c := s.conversation(profile)
	defer c.mu.Unlock()
	return slices.Clone(c.records[max(0, len(c.records)-n):])
}

// add appends a turn, keeping the newest agentRecordsKept.
func (s *agentStore) add(profile string, r agentRecord) error {
	c := s.conversation(profile)
	defer c.mu.Unlock()
	if c.forgotten {
		return nil
	}
	records := append(slices.Clone(c.records), r)
	return s.write(profile, c, records[max(0, len(records)-agentRecordsKept):])
}

// takePending takes the actions the last turn asked about, once: they are
// cleared from the file before the caller runs them, so a yes whose own
// turn is never kept (cancelled by the next question) cannot run them
// again. None once agentPendingLife has passed.
func (s *agentStore) takePending(profile string, now time.Time) ([]agentPending, bool) {
	c := s.conversation(profile)
	defer c.mu.Unlock()
	actions, ok := pendingOf(c.records, now)
	if !ok {
		return nil, false
	}
	records := slices.Clone(c.records)
	records[len(records)-1].Actions = nil
	if s.write(profile, c, records) != nil {
		return nil, false
	}
	return actions, true
}

// write replaces a profile's file with records, through a temporary file
// renamed over it so a crash mid-write leaves the old one; c is locked.
func (s *agentStore) write(profile string, c *agentConversation, records []agentRecord) error {
	raw, err := json.Marshal(records)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.dir, "conversation-*.tmp")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), s.path(profile)); err != nil {
		return err
	}
	c.records, c.modified = records, s.modified(profile)
	return nil
}

// forget deletes a profile's conversation, with the profile.
func (s *agentStore) forget(profile string) error {
	c := s.locked(profile)
	defer c.mu.Unlock()
	err := os.Remove(s.path(profile))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	c.records, c.loaded, c.modified, c.forgotten = nil, true, time.Time{}, true
	return nil
}

// agentProfile is the profile a conversation belongs to: the asker's, only
// when the household knows it. Any other header value would make a file of
// its own.
func (g *Gateway) agentProfile(id string) (string, bool) {
	profilesMu.Lock()
	list := g.loadProfiles()
	profilesMu.Unlock()
	for _, p := range list {
		if p.ID == id {
			return id, true
		}
	}
	return "", false
}

func (g *Gateway) pluginHub() *pluginHub {
	g.pluginHubOnce.Do(func() { g.plugins = newPluginHub(g.configDir, g.logger) })
	return g.plugins
}

// conversations is the gateway's store of conversations.
func (g *Gateway) conversations() *agentStore {
	g.agentStoreOnce.Do(func() { g.agentStore = newAgentStore(g.configDir) })
	return g.agentStore
}
