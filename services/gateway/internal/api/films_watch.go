package api

import (
	"net/http"
	"sort"

	"connectrpc.com/connect"

	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
	"github.com/lucnguyen/local-youtube/services/gateway/internal/plex"
)

// What the player asks about a film that it asks about every video: what
// comes next, and what language it speaks.

var filmKindName = map[catalogv1.VideoKind]string{
	catalogv1.VideoKind_VIDEO_KIND_MOVIE:   string(plex.KindMovie),
	catalogv1.VideoKind_VIDEO_KIND_EPISODE: string(plex.KindEpisode),
}

// filmUpNextMovies is how many films the rail offers after a movie.
const filmUpNextMovies = 20

// filmUpNext is the rail after a film. After an episode, the rest of its
// show in order: the season, then the seasons after it. After a movie, the
// movies that share its genres, the most shared first, the newest among
// equals, then the rest of the movies, newest first: a movie sharing no genre
// with the library still has a rail. (The app puts the rest of the shelf a
// movie was opened from ahead of these, as it does for every list.)
func filmUpNext(ix *filmIndex, key string) []plex.Item {
	it, ok := ix.item(key)
	if !ok {
		return nil
	}
	if it.Kind == plex.KindEpisode {
		eps := ix.episodes[it.ShowKey]
		for i, e := range eps {
			if e.Key == key {
				return eps[i+1:]
			}
		}
		return nil
	}
	type scored struct {
		item   plex.Item
		shared int
	}
	var candidates []scored
	for _, m := range ix.movies {
		if m.Key == key {
			continue
		}
		shared := 0
		for _, genre := range m.Genres {
			if containsFold(it.Genres, genre) {
				shared++
			}
		}
		candidates = append(candidates, scored{m, shared})
	}
	// ix.movies is newest first, so a stable sort keeps the newest first
	// among equals.
	sort.SliceStable(candidates, func(i, j int) bool { return candidates[i].shared > candidates[j].shared })
	var out []plex.Item
	for _, c := range candidates {
		if len(out) == filmUpNextMovies {
			break
		}
		out = append(out, c.item)
	}
	return out
}

func (g *Gateway) upNextFilm(w http.ResponseWriter, r *http.Request, key string) {
	ix, err := g.filmIndexNow(r.Context())
	if err != nil {
		g.writeFilmErr(w, r, err)
		return
	}
	next := filmUpNext(ix, key)
	videos := []videoDTO{}
	if len(next) > 0 {
		ids := make([]string, 0, len(next))
		for _, it := range next {
			ids = append(ids, filmID(it.Key))
		}
		resp, err := g.catalog.BatchGetVideos(r.Context(), connect.NewRequest(&catalogv1.BatchGetVideosRequest{VideoIds: ids, UserId: g.userID(r)}))
		if err != nil {
			g.writeErr(w, r, err)
			return
		}
		byID := map[string]*catalogv1.Video{}
		for _, v := range resp.Msg.GetVideos() {
			byID[v.GetId()] = v
		}
		for _, id := range ids {
			if v, ok := byID[id]; ok {
				dto := toVideoDTO(v)
				g.filmRow(r, &dto)
				videos = append(videos, dto)
			}
		}
	}
	writeJSON(w, http.StatusOK, feedResponse{Videos: videos})
}

// filmRow finishes a film's catalog row for the request: an episode's season
// and number, from the index (the catalog keeps neither), and its words in
// the member's language. The catalog keeps the library's own, so an app in
// English read Vietnamese titles in up next, History and on the lock screen.
func (g *Gateway) filmRow(r *http.Request, dto *videoDTO) {
	key, ok := plexKeyOf(dto.ID)
	fs := g.films()
	if !ok || fs == nil {
		return
	}
	ix := fs.index()
	it, ok := ix.item(key)
	if !ok {
		return
	}
	if it.Kind == plex.KindEpisode {
		dto.Season, dto.Episode = it.Season, it.Index
	}
	if !wantsEnglish(r) {
		return
	}
	texts := g.filmTexts()
	if t, ok := texts[it.GUID]; ok && it.GUID != "" {
		if t.Title != "" {
			dto.Title = t.Title
		}
		if t.Summary != "" {
			dto.Description = t.Summary
		}
	}
	if it.Kind == plex.KindEpisode {
		if show, ok := ix.item(it.ShowKey); ok {
			dto.Channel.Name = localize(show, texts).Title
		}
	}
}

// filmRows is filmRow for every row of a list.
func (g *Gateway) filmRows(r *http.Request, rows []videoDTO) {
	for i := range rows {
		g.filmRow(r, &rows[i])
	}
}

// filmSpokenLanguage is the language of the track a film opens with, so a
// film opened in its Vietnamese track opens with narration off, the way a
// Vietnamese video does.
func (g *Gateway) filmSpokenLanguage(w http.ResponseWriter, r *http.Request, key string) {
	part, err := g.filmPart(r.Context(), key)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]string{"language": ""})
		return
	}
	lang := ""
	if s, ok := filmDefaultAudio(filmAudioTracks(part.Streams)); ok {
		lang = s.Language
	}
	writeJSON(w, http.StatusOK, map[string]string{"language": lang})
}
