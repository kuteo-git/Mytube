package api

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/lucnguyen/local-youtube/services/gateway/internal/plex"
)

// A member reads the library in their app's language. The library holds one:
// the household's Plex is set to Vietnamese, so its titles, summaries and
// genres are Vietnamese, and an app in English showed them under English
// words. Plex's metadata service writes the same titles in English. Each is
// asked for once, after a sync, and kept on disk beside the media, so a
// restart asks for none of them again.

const filmEnglishFile = "films-en.json"

// filmText is what a language changes about a title. Empty when Plex's
// service has nothing for it, kept so it is not asked for on every sync.
type filmText struct {
	Title         string   `json:"title,omitempty"`
	OriginalTitle string   `json:"originalTitle,omitempty"`
	Summary       string   `json:"summary,omitempty"`
	Tagline       string   `json:"tagline,omitempty"`
	Genres        []string `json:"genres,omitempty"`
}

// filmEnglish is every title asked for so far, by GUID. The map is never
// changed once published: a pass publishes a new one, so a request reading
// the last one needs no lock while it reads.
type filmEnglish struct {
	mu     sync.RWMutex
	loaded bool
	texts  map[string]filmText
	// One pass at a time: a sync while the last pass still asks does not
	// start a second one asking for the same titles.
	asking sync.Mutex
}

// wantsEnglish is whether the request comes from an app in English, which
// names its language in Accept-Language. Anything else reads the library's own.
func wantsEnglish(r *http.Request) bool {
	first, _, _ := strings.Cut(r.Header.Get("Accept-Language"), ",")
	tag, _, _ := strings.Cut(first, ";")
	primary, _, _ := strings.Cut(strings.TrimSpace(tag), "-")
	return strings.EqualFold(primary, "en")
}

// filmIndexFor is the index in the request's language.
func (g *Gateway) filmIndexFor(r *http.Request) (*filmIndex, error) {
	ix, err := g.filmIndexNow(r.Context())
	if err != nil {
		return nil, err
	}
	return g.inLanguageOf(r, ix), nil
}

func (g *Gateway) inLanguageOf(r *http.Request, ix *filmIndex) *filmIndex {
	if !wantsEnglish(r) {
		return ix
	}
	return ix.in(g.filmTexts())
}

// localizedFor is one item in the request's language.
func (g *Gateway) localizedFor(r *http.Request, it plex.Item) plex.Item {
	if !wantsEnglish(r) {
		return it
	}
	return localize(it, g.filmTexts())
}

// in is the index with every title the texts name written in their language.
// A copy: the index itself is shared by every request.
func (ix *filmIndex) in(texts map[string]filmText) *filmIndex {
	if len(texts) == 0 {
		return ix
	}
	list := func(items []plex.Item) []plex.Item {
		out := make([]plex.Item, len(items))
		for i, it := range items {
			out[i] = localize(it, texts)
		}
		return out
	}
	byKey := func(m map[string][]plex.Item) map[string][]plex.Item {
		out := make(map[string][]plex.Item, len(m))
		for k, items := range m {
			out[k] = list(items)
		}
		return out
	}
	out := *ix
	out.movies, out.shows = list(ix.movies), list(ix.shows)
	out.episodes, out.seasons = byKey(ix.episodes), byKey(ix.seasons)
	out.items = make(map[string]plex.Item, len(ix.items))
	for k, it := range ix.items {
		out.items[k] = localize(it, texts)
	}
	return &out
}

// localize writes what the texts have for an item over its own words, and
// leaves what they lack: an episode with no English summary keeps its own.
func localize(it plex.Item, texts map[string]filmText) plex.Item {
	t, ok := texts[it.GUID]
	if !ok || it.GUID == "" {
		return it
	}
	if t.Title != "" {
		it.Title, it.OriginalTitle = t.Title, t.OriginalTitle
	}
	if t.Summary != "" {
		it.Summary = t.Summary
	}
	if t.Tagline != "" {
		it.Tagline = t.Tagline
	}
	if len(t.Genres) > 0 {
		it.Genres = t.Genres
	}
	return it
}

// filmTexts are the English titles, read from disk the first time.
func (g *Gateway) filmTexts() map[string]filmText {
	fs := g.films()
	if fs == nil {
		return nil
	}
	e := &fs.english
	e.mu.RLock()
	if e.loaded {
		defer e.mu.RUnlock()
		return e.texts
	}
	e.mu.RUnlock()
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.loaded {
		e.texts = map[string]filmText{}
		if raw, err := os.ReadFile(filepath.Join(g.mediaRoot, filmEnglishFile)); err == nil {
			if err := json.Unmarshal(raw, &e.texts); err != nil {
				g.logger.Warn("film english unreadable, asked for again", "error", err)
				e.texts = map[string]filmText{}
			}
		}
		e.loaded = true
	}
	return e.texts
}

// filmEnglishSaveEvery is how many new titles are kept before the file is
// written, so a pass cut short keeps most of what it asked for.
const filmEnglishSaveEvery = 25

// translateFilms asks Plex's service for every title in the index it has not
// asked for before. Idempotent: a title once answered, or once refused, is
// never asked for again, so a pass after a crash picks up where it stopped.
func (g *Gateway) translateFilms(fs *filmStore, ix *filmIndex) {
	e := &fs.english
	if !e.asking.TryLock() {
		return
	}
	defer e.asking.Unlock()

	next := maps.Clone(g.filmTexts())
	var wanted []plex.Item
	seen := map[string]bool{}
	add := func(it plex.Item) {
		if it.GUID == "" || seen[it.GUID] {
			return
		}
		seen[it.GUID] = true
		if _, ok := next[it.GUID]; !ok {
			wanted = append(wanted, it)
		}
	}
	for _, it := range ix.movies {
		add(it)
	}
	for _, show := range ix.shows {
		add(show)
		for _, s := range ix.seasons[show.Key] {
			add(s)
		}
		for _, ep := range ix.episodes[show.Key] {
			add(ep)
		}
	}

	added := 0
	for _, it := range wanted {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		if g.films() != fs {
			cancel()
			return
		}
		en, err := fs.lib.Localized(ctx, it.GUID, "en")
		cancel()
		if err != nil && !errors.Is(err, plex.ErrNotFound) {
			g.logger.Warn("film english", "key", it.Key, "error", err)
			continue
		}
		next[it.GUID] = filmText{Title: en.Title, OriginalTitle: en.OriginalTitle, Summary: en.Summary, Tagline: en.Tagline, Genres: en.Genres}
		added++
		if added%filmEnglishSaveEvery == 0 {
			g.publishFilmTexts(fs, maps.Clone(next))
		}
	}
	if added > 0 {
		g.publishFilmTexts(fs, next)
		g.logger.Info("films in english", "added", added)
	}
}

// publishFilmTexts makes texts the ones requests read, and keeps them on disk.
func (g *Gateway) publishFilmTexts(fs *filmStore, texts map[string]filmText) {
	e := &fs.english
	e.mu.Lock()
	e.texts = texts
	e.mu.Unlock()
	raw, err := json.Marshal(texts)
	if err == nil {
		err = writeFileAtomic(filepath.Join(g.mediaRoot, filmEnglishFile), raw)
	}
	if err != nil {
		g.logger.Warn("film english not kept", "error", err)
	}
}
