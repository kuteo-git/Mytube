package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// A long video's chapters and the questions worth asking about it, made by
// the model from its captions the first time somebody opens it, and kept
// for the household: the watch page draws the chapters, and the agent's
// panel offers the questions.

// chaptersMinSeconds is the shortest video given chapters of its own.
const chaptersMinSeconds = 15 * 60

// chaptersRetry is how long a video whose chapters could not be made waits
// before it is tried again.
const chaptersRetry = 30 * time.Minute

// keptChapters is one video's chapters and questions, in one language.
type keptChapters struct {
	Chapters  []videoChapter `json:"chapters"`
	Questions []string       `json:"questions"`
	At        time.Time      `json:"at"`
}

type chapterStore struct {
	dir    string
	mu     sync.Mutex
	making map[string]bool
	failed map[string]time.Time
}

func newChapterStore(configDir string) *chapterStore {
	return &chapterStore{dir: filepath.Join(configDir, "agent", "chapters"), making: map[string]bool{}, failed: map[string]time.Time{}}
}

func (g *Gateway) chapterStore() *chapterStore {
	g.chapterStoreOnce.Do(func() { g.chapters = newChapterStore(g.configDir) })
	return g.chapters
}

func chaptersKey(videoID string, english bool) string {
	lang := "vi"
	if english {
		lang = "en"
	}
	return videoID + "|" + lang
}

func (s *chapterStore) path(key string) string {
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(s.dir, hex.EncodeToString(sum[:8])+".json")
}

func (s *chapterStore) read(videoID string, english bool) (keptChapters, bool) {
	raw, err := os.ReadFile(s.path(chaptersKey(videoID, english)))
	if err != nil {
		return keptChapters{}, false
	}
	var k keptChapters
	if json.Unmarshal(raw, &k) != nil {
		return keptChapters{}, false
	}
	return k, true
}

func (s *chapterStore) write(videoID string, english bool, k keptChapters) error {
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	raw, err := json.Marshal(k)
	if err != nil {
		return err
	}
	return writeFileAtomic(s.path(chaptersKey(videoID, english)), raw)
}

// claim marks a video's chapters as being made, once, and not again while a
// failure is recent.
func (s *chapterStore) claim(key string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.making[key] || now.Sub(s.failed[key]) < chaptersRetry {
		return false
	}
	s.making[key] = true
	return true
}

func (s *chapterStore) release(key string, failedAt time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.making, key)
	if !failedAt.IsZero() {
		s.failed[key] = failedAt
	}
}

func (s *chapterStore) isMaking(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.making[key]
}

// chaptersDTO is GET /api/videos/{id}/chapters.
type chaptersDTO struct {
	// ready | making | none
	Status    string         `json:"status"`
	Chapters  []videoChapter `json:"chapters"`
	Questions []string       `json:"questions"`
}

// handleVideoChapters is a video's chapters and the questions worth asking
// about it: kept ones, its description's, or "making" while the model
// writes them, asked again by the app.
func (g *Gateway) handleVideoChapters(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	english := wantsEnglish(r)
	store := g.chapterStore()
	if k, ok := store.read(id, english); ok {
		writeJSON(w, http.StatusOK, chaptersDTO{Status: "ready", Chapters: chaptersOrEmpty(k.Chapters), Questions: orEmpty(k.Questions)})
		return
	}
	v, err := g.watchedVideo(r.Context(), id, 0, english)
	if err != nil {
		g.writeErr(w, r, err)
		return
	}
	out := chaptersDTO{Status: "none", Chapters: chaptersOrEmpty(v.Chapters), Questions: []string{}}
	if len(v.Chapters) > 0 {
		out.Status = "ready"
	}
	if v.Duration >= chaptersMinSeconds && len(v.Cues) > 0 {
		key := chaptersKey(id, english)
		if store.claim(key, time.Now()) {
			go g.makeChapters(v, english, key)
		}
		if store.isMaking(key) {
			out.Status = "making"
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func chaptersOrEmpty(c []videoChapter) []videoChapter {
	if c == nil {
		return []videoChapter{}
	}
	return c
}

// chaptersBudget is the model's time to read a long video's captions.
const chaptersBudget = 2 * time.Minute

func (g *Gateway) makeChapters(v *watchedVideo, english bool, key string) {
	store := g.chapterStore()
	ctx, cancel := context.WithTimeout(context.Background(), chaptersBudget)
	defer cancel()
	start := time.Now()
	text, err := g.chatClient().complete(ctx, g.agentConfig(), chaptersMessages(v, english), 1500)
	var k keptChapters
	if err == nil {
		k, err = chaptersFrom(text, v)
	}
	if err != nil {
		g.logger.Warn("video chapters", "video", v.ID, "ms", time.Since(start).Milliseconds(), "error", err)
		store.release(key, time.Now())
		return
	}
	if len(v.Chapters) > 0 {
		// The description's own chapters are the uploader's: kept over ours.
		k.Chapters = v.Chapters
	}
	k.At = time.Now()
	if err := store.write(v.ID, english, k); err != nil {
		g.logger.Warn("video chapters: keep", "video", v.ID, "error", err)
	}
	g.logger.Info("video chapters", "video", v.ID, "ms", time.Since(start).Milliseconds(), "chapters", len(k.Chapters), "questions", strings.Join(k.Questions, " | "))
	store.release(key, time.Time{})
}

const chaptersPrompt = `You split a video into chapters from its captions, and write questions a viewer could ask about it.

Write exactly one JSON object and nothing else:
{"chapters": [{"at": "0:00", "title": "..."}, ...], "questions": ["...", "..."]}

- 5 to 10 chapters, in order, the first at 0:00, each where a new part really begins, at a time read from the captions. Titles of 2 to 6 words, in %s, saying what happens there, never giving away an ending or a twist.
- 2 questions in %s, at most 8 words each, that a viewer of this video would really want answered and that its captions answer: about a person, a thing or an idea in it, never "summarise it" or "what is the best part". Never give away an ending.`

func chaptersMessages(v *watchedVideo, english bool) []chatMessage {
	lang := agentLanguage(english)
	var b strings.Builder
	fmt.Fprintf(&b, "Video: %q", v.Title)
	if v.Channel != "" {
		fmt.Fprintf(&b, " by %s", v.Channel)
	}
	fmt.Fprintf(&b, ", %s long.\n\nCaptions:\n", clock(v.Duration))
	b.WriteString(transcriptText(v.Cues, 0, v.Duration+1, -1, agentTranscriptRunes))
	return []chatMessage{
		{Role: "system", Content: fmt.Sprintf(chaptersPrompt, lang, lang)},
		{Role: "user", Content: b.String()},
	}
}

// chaptersFrom reads the model's chapters: in order, within the video, the
// first moved to 0:00, at least three.
func chaptersFrom(text string, v *watchedVideo) (keptChapters, error) {
	start, end := strings.Index(text, "{"), strings.LastIndex(text, "}")
	if start < 0 || end < start {
		return keptChapters{}, fmt.Errorf("no JSON in the answer")
	}
	var raw struct {
		Chapters []struct {
			At    string `json:"at"`
			Title string `json:"title"`
		} `json:"chapters"`
		Questions []string `json:"questions"`
	}
	if err := json.Unmarshal([]byte(text[start:end+1]), &raw); err != nil {
		return keptChapters{}, err
	}
	var k keptChapters
	for _, c := range raw.Chapters {
		s, ok := parseClock(c.At)
		title := strings.TrimSpace(c.Title)
		if !ok || title == "" || (v.Duration > 0 && s >= v.Duration) {
			continue
		}
		k.Chapters = append(k.Chapters, videoChapter{Start: s, Title: clip(title, 60)})
	}
	sort.SliceStable(k.Chapters, func(i, j int) bool { return k.Chapters[i].Start < k.Chapters[j].Start })
	var ordered []videoChapter
	for _, c := range k.Chapters {
		if len(ordered) > 0 && c.Start <= ordered[len(ordered)-1].Start {
			continue
		}
		ordered = append(ordered, c)
	}
	if len(ordered) > 0 {
		ordered[0].Start = 0
	}
	if len(ordered) < 3 {
		ordered = nil
	}
	k.Chapters = ordered
	for _, q := range raw.Questions {
		if q = strings.TrimSpace(q); q != "" && len(k.Questions) < 2 {
			k.Questions = append(k.Questions, clip(q, 80))
		}
	}
	if len(k.Chapters) == 0 && len(k.Questions) == 0 {
		return keptChapters{}, fmt.Errorf("no chapters and no questions")
	}
	return k, nil
}
