package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode"

	"connectrpc.com/connect"
	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"

	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
	"github.com/lucnguyen/local-youtube/services/gateway/internal/plex"
)

// What the app's Films tab reads. Lists come from the index (films_library.go),
// a film's page from Plex at the moment it is opened (cast, ratings and the
// tracks of its file are not kept), and every per-member fact (progress,
// watched) from the catalog, where the player writes it.

func (g *Gateway) filmRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/films", g.handleFilmHome)
	mux.HandleFunc("GET /api/films/plex", g.handlePlexStatus)
	mux.HandleFunc("PUT /api/films/plex", g.handlePlexSave)
	mux.HandleFunc("DELETE /api/films/plex", g.handlePlexForget)
	mux.HandleFunc("POST /api/films/sync", g.handleFilmSync)
	mux.HandleFunc("GET /api/films/search", g.handleFilmSearch)
	mux.HandleFunc("GET /api/films/shelf", g.handleFilmShelf)
	mux.HandleFunc("GET /api/films/{id}", g.handleFilmDetail)
	mux.HandleFunc("POST /api/films/{id}/watched", g.handleFilmWatched)
	mux.HandleFunc("DELETE /api/films/{id}", g.handleFilmDelete)
	mux.HandleFunc("GET /api/films/{id}/file", g.handleFilmFile)
	mux.HandleFunc("GET /api/films/{id}/hls/start.m3u8", g.handleFilmTranscodeStart)
	mux.HandleFunc("POST /api/films/hls/stop", g.handleFilmTranscodeStop)
	mux.HandleFunc("GET /api/films/{id}/hls/session/{rest...}", g.handleFilmTranscodeFile)
}

// The same two thresholds the app's Video.isInProgress uses: a film opened for
// two percent is not being watched, and one past ninety-five is finished
// (the credits).
const (
	filmStartedFraction  = 0.02
	filmFinishedFraction = 0.95
)

// --- wire --------------------------------------------------------------------

type filmCardDTO struct {
	ID string `json:"id"`
	// movie, show, or episode (an episode is a card only in Continue watching).
	Kind       string  `json:"kind"`
	Title      string  `json:"title"`
	Year       int     `json:"year"`
	PosterPath string  `json:"posterPath"`
	Progress   float32 `json:"progress"`
	AddedAt    string  `json:"addedAt"`
	// A movie's or episode's own row in the catalog: its wide picture and
	// length, so the app can queue the rest of a shelf as videos.
	ThumbnailPath   string `json:"thumbnailPath"`
	DurationSeconds int    `json:"durationSeconds"`
	// A movie's or a show's, in the library's language (English when asked):
	// what a library's page groups its rows by.
	Genres []string `json:"genres"`
	// A show's.
	SeasonCount    int `json:"seasonCount"`
	EpisodeCount   int `json:"episodeCount"`
	UnwatchedCount int `json:"unwatchedCount"`
	// An episode's: the show it opens, and which episode.
	ShowID       string `json:"showId"`
	Season       int    `json:"season"`
	Episode      int    `json:"episode"`
	EpisodeTitle string `json:"episodeTitle"`
}

type filmShelfDTO struct {
	Key string `json:"key"`
	// continue, movies, shows or genre. The app titles the first three in its
	// own language; a genre is titled by Plex.
	Kind  string        `json:"kind"`
	Title string        `json:"title"`
	Items []filmCardDTO `json:"items"`
	Total int           `json:"total"`
}

type filmHomeDTO struct {
	Shelves []filmShelfDTO `json:"shelves"`
}

type filmPersonDTO struct {
	Name     string `json:"name"`
	Role     string `json:"role"`
	PhotoURL string `json:"photoUrl"`
}

type filmRatingDTO struct {
	// imdb, rt-critics, rt-audience or tmdb; each value is out of ten.
	Source string  `json:"source"`
	Value  float64 `json:"value"`
}

type filmEpisodeDTO struct {
	ID              string  `json:"id"`
	Season          int     `json:"season"`
	Number          int     `json:"number"`
	Title           string  `json:"title"`
	Summary         string  `json:"summary"`
	StillPath       string  `json:"stillPath"`
	DurationSeconds int     `json:"durationSeconds"`
	Progress        float32 `json:"progress"`
	Watched         bool    `json:"watched"`
}

type filmSeasonDTO struct {
	ID         string           `json:"id"`
	Number     int              `json:"number"`
	Title      string           `json:"title"`
	PosterPath string           `json:"posterPath"`
	Episodes   []filmEpisodeDTO `json:"episodes"`
}

// filmPlayDTO is what the page's main button opens: the movie, or the show's
// next episode.
type filmPlayDTO struct {
	VideoID         string `json:"videoId"`
	Season          int    `json:"season"`
	Episode         int    `json:"episode"`
	PositionSeconds int    `json:"positionSeconds"`
	DurationSeconds int    `json:"durationSeconds"`
	// Whether the position is somewhere to go back to: "Resume" rather than
	// "Play".
	Resume bool `json:"resume"`
}

type filmMediaDTO struct {
	Video     string   `json:"video"`
	Audio     []string `json:"audio"`
	Subtitles []string `json:"subtitles"`
}

type filmDetailDTO struct {
	ID              string          `json:"id"`
	Kind            string          `json:"kind"`
	Title           string          `json:"title"`
	OriginalTitle   string          `json:"originalTitle"`
	Tagline         string          `json:"tagline"`
	Summary         string          `json:"summary"`
	Year            int             `json:"year"`
	DurationSeconds int             `json:"durationSeconds"`
	ContentRating   string          `json:"contentRating"`
	Genres          []string        `json:"genres"`
	Directors       []string        `json:"directors"`
	Cast            []filmPersonDTO `json:"cast"`
	Ratings         []filmRatingDTO `json:"ratings"`
	PosterPath      string          `json:"posterPath"`
	BackdropPath    string          `json:"backdropPath"`
	Watched         bool            `json:"watched"`
	Play            filmPlayDTO     `json:"play"`
	Seasons         []filmSeasonDTO `json:"seasons"`
	Media           filmMediaDTO    `json:"media"`
	// An episode's show; empty for a movie or a show.
	ShowID    string `json:"showId"`
	ShowTitle string `json:"showTitle"`
}

// --- per-member state ---------------------------------------------------------

// filmState is one member's progress through one movie or episode.
type filmState struct {
	fraction    float32
	position    int
	lastWatched time.Time
}

func (s filmState) inProgress() bool {
	return s.fraction > filmStartedFraction && s.fraction <= filmFinishedFraction
}

func (s filmState) finished() bool { return s.fraction > filmFinishedFraction }

// filmStates reads a member's progress through every playable film.
func (g *Gateway) filmStates(ctx context.Context, userID string, items []plex.Item) (map[string]filmState, error) {
	ids := make([]string, 0, len(items))
	for _, it := range items {
		ids = append(ids, filmID(it.Key))
	}
	return g.watchStates(ctx, userID, ids)
}

// watchStates is a member's progress through each of these videos, by id; one
// the library does not hold, or never opened, is absent.
func (g *Gateway) watchStates(ctx context.Context, userID string, ids []string) (map[string]filmState, error) {
	out := map[string]filmState{}
	for start := 0; start < len(ids); start += catalogBatchLimit {
		end := min(start+catalogBatchLimit, len(ids))
		resp, err := g.catalog.BatchGetVideos(ctx, connect.NewRequest(&catalogv1.BatchGetVideosRequest{VideoIds: ids[start:end], UserId: userID}))
		if err != nil {
			return nil, err
		}
		for _, v := range resp.Msg.GetVideos() {
			us := v.GetUserState()
			if us == nil {
				continue
			}
			st := filmState{fraction: us.GetWatchProgress(), position: int(us.GetWatchPositionSeconds())}
			if ts := us.GetLastWatchedAt(); ts != nil {
				st.lastWatched = ts.AsTime()
			}
			out[v.GetId()] = st
		}
	}
	return out, nil
}

// nextUp is the episode a show continues with: the last one watched, if it is
// not finished, or the one after it. False when nothing has been watched, or
// the last one watched was the show's last.
func nextUp(episodes []plex.Item, states map[string]filmState) (plex.Item, filmState, bool) {
	latest := -1
	for i, e := range episodes {
		st, ok := states[filmID(e.Key)]
		if !ok || st.fraction <= filmStartedFraction {
			continue
		}
		if latest < 0 || st.lastWatched.After(states[filmID(episodes[latest].Key)].lastWatched) {
			latest = i
		}
	}
	if latest < 0 {
		return plex.Item{}, filmState{}, false
	}
	st := states[filmID(episodes[latest].Key)]
	if !st.finished() {
		return episodes[latest], st, true
	}
	if latest+1 < len(episodes) {
		// Dated by the episode just finished, so the show sits in Continue
		// watching where it was last watched.
		return episodes[latest+1], filmState{lastWatched: st.lastWatched}, true
	}
	return plex.Item{}, filmState{}, false
}

// --- shelves ------------------------------------------------------------------

// filmShelfPreview is how many cards a shelf shows on the tab before its
// title's arrow opens the rest.
const filmShelfPreview = 20

// filmGenreShelves is how many genre shelves the tab shows, the genres with
// most titles first; a genre needs filmGenreMinimum titles to be a shelf.
const (
	filmGenreShelves = 4
	filmGenreMinimum = 3
)

func (g *Gateway) movieCard(ix *filmIndex, it plex.Item, states map[string]filmState) filmCardDTO {
	return filmCardDTO{
		ID: filmID(it.Key), Kind: string(plex.KindMovie), Title: it.Title, Year: it.Year,
		PosterPath: filmArtPath(it.Key, artPoster), Progress: progressOf(states[filmID(it.Key)]),
		AddedAt: isoTime(it.AddedAt), Genres: genresOf(it),
		ThumbnailPath: filmArtPath(it.Key, artBackdrop), DurationSeconds: int(it.Duration / time.Second),
	}
}

func (g *Gateway) showCard(ix *filmIndex, show plex.Item, states map[string]filmState) filmCardDTO {
	eps := ix.episodes[show.Key]
	unwatched := 0
	for _, e := range eps {
		if !states[filmID(e.Key)].finished() {
			unwatched++
		}
	}
	return filmCardDTO{
		ID: filmID(show.Key), Kind: string(plex.KindShow), Title: show.Title, Year: show.Year,
		PosterPath: filmArtPath(show.Key, artPoster), AddedAt: isoTime(show.AddedAt), Genres: genresOf(show),
		SeasonCount: len(ix.seasons[show.Key]), EpisodeCount: len(eps), UnwatchedCount: unwatched,
	}
}

func episodeCard(show, ep plex.Item, st filmState) filmCardDTO {
	return filmCardDTO{
		ID: filmID(ep.Key), Kind: string(plex.KindEpisode), Title: show.Title, Year: show.Year,
		PosterPath: filmArtPath(show.Key, artPoster), Progress: progressOf(st), AddedAt: isoTime(ep.AddedAt),
		Genres: genresOf(show), ShowID: filmID(show.Key), Season: ep.Season, Episode: ep.Index, EpisodeTitle: ep.Title,
		ThumbnailPath: filmArtPath(ep.Key, artStill), DurationSeconds: int(ep.Duration / time.Second),
	}
}

// genresOf is never null on the wire: an empty list, not an absent one.
func genresOf(it plex.Item) []string {
	if it.Genres == nil {
		return []string{}
	}
	return it.Genres
}

// progressOf is a card's bar: shown only while a film is being watched.
func progressOf(st filmState) float32 {
	if !st.inProgress() {
		return 0
	}
	return st.fraction
}

// filmShelves builds every shelf in full. The tab shows the first
// filmShelfPreview of each; a shelf's own page shows all of it.
func (g *Gateway) filmShelves(ix *filmIndex, states map[string]filmState) []filmShelfDTO {
	var shelves []filmShelfDTO

	type watching struct {
		card filmCardDTO
		at   time.Time
	}
	var going []watching
	for _, m := range ix.movies {
		if st := states[filmID(m.Key)]; st.inProgress() {
			going = append(going, watching{g.movieCard(ix, m, states), st.lastWatched})
		}
	}
	for _, show := range ix.shows {
		if ep, st, ok := nextUp(ix.episodes[show.Key], states); ok {
			going = append(going, watching{episodeCard(show, ep, st), st.lastWatched})
		}
	}
	sort.SliceStable(going, func(i, j int) bool { return going[i].at.After(going[j].at) })
	if len(going) > 0 {
		cont := filmShelfDTO{Key: "continue", Kind: "continue"}
		for _, w := range going {
			cont.Items = append(cont.Items, w.card)
		}
		shelves = append(shelves, cont)
	}

	for _, s := range ix.sections {
		shelf := filmShelfDTO{Key: "section-" + s.ID, Title: s.Title}
		switch s.Kind {
		case plex.KindMovie:
			shelf.Kind = "movies"
			for _, m := range ix.movies {
				if ix.sectionOf[m.Key].ID == s.ID {
					shelf.Items = append(shelf.Items, g.movieCard(ix, m, states))
				}
			}
		case plex.KindShow:
			shelf.Kind = "shows"
			for _, show := range ix.shows {
				if ix.sectionOf[show.Key].ID == s.ID {
					shelf.Items = append(shelf.Items, g.showCard(ix, show, states))
				}
			}
		}
		if len(shelf.Items) > 0 {
			shelves = append(shelves, shelf)
		}
	}

	for _, genre := range topGenres(ix) {
		shelf := filmShelfDTO{Key: "genre-" + genre, Kind: "genre", Title: genre}
		for _, m := range ix.movies {
			if containsFold(m.Genres, genre) {
				shelf.Items = append(shelf.Items, g.movieCard(ix, m, states))
			}
		}
		for _, show := range ix.shows {
			if containsFold(show.Genres, genre) {
				shelf.Items = append(shelf.Items, g.showCard(ix, show, states))
			}
		}
		shelves = append(shelves, shelf)
	}

	for i := range shelves {
		shelves[i].Total = len(shelves[i].Items)
	}
	return shelves
}

// topGenres are the genres with the most movies and shows, most first.
func topGenres(ix *filmIndex) []string {
	count := map[string]int{}
	for _, it := range append(append([]plex.Item(nil), ix.movies...), ix.shows...) {
		for _, genre := range it.Genres {
			count[genre]++
		}
	}
	var genres []string
	for genre, n := range count {
		if n >= filmGenreMinimum {
			genres = append(genres, genre)
		}
	}
	sort.Slice(genres, func(i, j int) bool {
		if count[genres[i]] != count[genres[j]] {
			return count[genres[i]] > count[genres[j]]
		}
		return genres[i] < genres[j]
	})
	if len(genres) > filmGenreShelves {
		genres = genres[:filmGenreShelves]
	}
	return genres
}

func containsFold(list []string, want string) bool {
	for _, s := range list {
		if strings.EqualFold(s, want) {
			return true
		}
	}
	return false
}

func isoTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format("2006-01-02T15:04:05Z")
}

func (g *Gateway) filmShelvesFor(w http.ResponseWriter, r *http.Request, ix *filmIndex) ([]filmShelfDTO, bool) {
	states, err := g.filmStates(r.Context(), g.userID(r), ix.playable())
	if err != nil {
		g.writeErr(w, r, err)
		return nil, false
	}
	return g.filmShelves(ix, states), true
}

func preview(shelves []filmShelfDTO) []filmShelfDTO {
	out := make([]filmShelfDTO, len(shelves))
	for i, s := range shelves {
		out[i] = s
		if len(s.Items) > filmShelfPreview {
			out[i].Items = s.Items[:filmShelfPreview]
		}
	}
	return out
}

// writeFilmErr answers "no film library" with 404 rather than 500: a
// household without Plex is an ordinary household.
func (g *Gateway) writeFilmErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, plex.ErrNotConfigured):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no film library"})
	case errors.Is(err, plex.ErrNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
	default:
		g.logger.Warn("films", "path", r.URL.Path, "error", err)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "the film library did not answer"})
	}
}

func (g *Gateway) handleFilmHome(w http.ResponseWriter, r *http.Request) {
	ix, err := g.filmIndexFor(r)
	if err != nil {
		g.writeFilmErr(w, r, err)
		return
	}
	shelves, ok := g.filmShelvesFor(w, r, ix)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, filmHomeDTO{Shelves: orEmptyShelves(preview(shelves))})
}

// handleFilmSync is the tab's pull: the library read again now, and the tab
// answered from it.
func (g *Gateway) handleFilmSync(w http.ResponseWriter, r *http.Request) {
	if g.films() == nil {
		g.writeFilmErr(w, r, plex.ErrNotConfigured)
		return
	}
	ix, err := g.syncFilms(r.Context())
	if err != nil {
		g.writeFilmErr(w, r, err)
		return
	}
	ix = g.inLanguageOf(r, ix)
	shelves, ok := g.filmShelvesFor(w, r, ix)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, filmHomeDTO{Shelves: orEmptyShelves(preview(shelves))})
}

func (g *Gateway) handleFilmShelf(w http.ResponseWriter, r *http.Request) {
	ix, err := g.filmIndexFor(r)
	if err != nil {
		g.writeFilmErr(w, r, err)
		return
	}
	shelves, ok := g.filmShelvesFor(w, r, ix)
	if !ok {
		return
	}
	for _, s := range shelves {
		if s.Key == r.URL.Query().Get("key") {
			writeJSON(w, http.StatusOK, s)
			return
		}
	}
	g.writeFilmErr(w, r, plex.ErrNotFound)
}

func orEmptyShelves(s []filmShelfDTO) []filmShelfDTO {
	if s == nil {
		return []filmShelfDTO{}
	}
	return s
}

// --- search -------------------------------------------------------------------

// foldVietnamese lowers text and takes its accents off, so "tro choi" finds
// "Trò Chơi" and the reverse. Đ is a letter of its own, not a D with a mark,
// so it is mapped by hand.
func foldVietnamese(s string) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	out, _, err := transform.String(t, strings.ToLower(s))
	if err != nil {
		out = strings.ToLower(s)
	}
	return strings.ReplaceAll(out, "đ", "d")
}

// filmMatches reports whether every word of the query is in the film's title,
// its original title, or a name in its cast.
func filmMatches(it plex.Item, query string) bool {
	hay := []string{it.Title, it.OriginalTitle}
	for _, p := range it.Cast {
		hay = append(hay, p.Name)
	}
	text := foldVietnamese(strings.Join(hay, " \n "))
	for _, word := range strings.Fields(foldVietnamese(query)) {
		if !strings.Contains(text, word) {
			return false
		}
	}
	return true
}

func (g *Gateway) handleFilmSearch(w http.ResponseWriter, r *http.Request) {
	ix, err := g.filmIndexFor(r)
	if err != nil {
		g.writeFilmErr(w, r, err)
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	items := []filmCardDTO{}
	if query != "" {
		states, err := g.filmStates(r.Context(), g.userID(r), ix.playable())
		if err != nil {
			g.writeErr(w, r, err)
			return
		}
		// In the library's own words too: a member in English may still
		// type the title the household knows a film by.
		own := ix
		if fs := g.films(); fs != nil && fs.index() != nil {
			own = fs.index()
		}
		matches := func(it plex.Item) bool {
			mine, ok := own.item(it.Key)
			return filmMatches(it, query) || (ok && filmMatches(mine, query))
		}
		for _, m := range ix.movies {
			if matches(m) {
				items = append(items, g.movieCard(ix, m, states))
			}
		}
		for _, show := range ix.shows {
			if matches(show) {
				items = append(items, g.showCard(ix, show, states))
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string][]filmCardDTO{"items": items})
}

// --- a film's page ---------------------------------------------------------------

func (g *Gateway) handleFilmDetail(w http.ResponseWriter, r *http.Request) {
	ix, err := g.filmIndexFor(r)
	if err != nil {
		g.writeFilmErr(w, r, err)
		return
	}
	key, ok := plexKeyOf(r.PathValue("id"))
	if !ok {
		g.writeFilmErr(w, r, plex.ErrNotFound)
		return
	}
	listed, ok := ix.item(key)
	if !ok || (listed.Kind != plex.KindMovie && listed.Kind != plex.KindShow && listed.Kind != plex.KindEpisode) {
		g.writeFilmErr(w, r, plex.ErrNotFound)
		return
	}
	full, err := g.filmItem(r.Context(), key)
	if err != nil {
		g.writeFilmErr(w, r, err)
		return
	}
	full = g.localizedFor(r, full)
	if full.Kind == plex.KindEpisode {
		full = g.withShowFacts(r, ix, full)
	}
	states, err := g.filmStates(r.Context(), g.userID(r), ix.playable())
	if err != nil {
		g.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, filmDetail(ix, full, states))
}

// withShowFacts fills what an episode's own entry lacks from its show's: Plex
// gives an episode its guests and its own score, often neither, and never
// genres. The show's name is in the member's language.
func (g *Gateway) withShowFacts(r *http.Request, ix *filmIndex, ep plex.Item) plex.Item {
	if show, ok := ix.item(ep.ShowKey); ok {
		ep.ShowTitle = g.localizedFor(r, show).Title
	}
	if len(ep.Cast) > 0 && len(ep.Ratings) > 0 && len(ep.Genres) > 0 {
		return ep
	}
	show, err := g.filmItem(r.Context(), ep.ShowKey)
	if err != nil {
		return ep
	}
	show = g.localizedFor(r, show)
	if len(ep.Cast) == 0 {
		ep.Cast = show.Cast
	}
	if len(ep.Ratings) == 0 {
		ep.Ratings = show.Ratings
	}
	if len(ep.Genres) == 0 {
		ep.Genres = show.Genres
	}
	if ep.ContentRating == "" {
		ep.ContentRating = show.ContentRating
	}
	return ep
}

// filmDetail is a movie's, a show's or an episode's page: the full item from Plex, the member's
// progress, and for a show its seasons from the index.
func filmDetail(ix *filmIndex, it plex.Item, states map[string]filmState) filmDetailDTO {
	d := filmDetailDTO{
		ID: filmID(it.Key), Kind: string(it.Kind), Title: it.Title, OriginalTitle: it.OriginalTitle,
		Tagline: it.Tagline, Summary: it.Summary, Year: it.Year, DurationSeconds: int(it.Duration / time.Second),
		ContentRating: it.ContentRating, Genres: orEmpty(it.Genres), Directors: orEmpty(it.Directors),
		Cast: []filmPersonDTO{}, Ratings: []filmRatingDTO{}, Seasons: []filmSeasonDTO{},
		PosterPath: filmArtPath(it.Key, artPoster), BackdropPath: filmArtPath(it.Key, artBackdrop),
		Media: filmMediaDTO{Audio: []string{}, Subtitles: []string{}},
	}
	if it.Title != "" && strings.EqualFold(it.OriginalTitle, it.Title) {
		d.OriginalTitle = ""
	}
	for _, p := range it.Cast {
		d.Cast = append(d.Cast, filmPersonDTO{Name: p.Name, Role: p.Role, PhotoURL: p.Photo})
	}
	for _, rt := range it.Ratings {
		d.Ratings = append(d.Ratings, filmRatingDTO{Source: string(rt.Source), Value: rt.Value})
	}

	switch it.Kind {
	case plex.KindMovie, plex.KindEpisode:
		st := states[filmID(it.Key)]
		d.Watched = st.finished()
		d.Play = filmPlayDTO{VideoID: filmID(it.Key), DurationSeconds: d.DurationSeconds}
		if st.inProgress() {
			d.Play.PositionSeconds, d.Play.Resume = st.position, true
		}
		if part, ok := it.FirstPart(); ok {
			for _, s := range part.Streams {
				switch s.Type {
				case plex.StreamVideo:
					if d.Media.Video == "" {
						d.Media.Video = s.Display
					}
				case plex.StreamAudio:
					d.Media.Audio = append(d.Media.Audio, s.Display)
				case plex.StreamSubtitle:
					d.Media.Subtitles = append(d.Media.Subtitles, s.Display)
				}
			}
		}
		if it.Kind == plex.KindEpisode {
			d.Play.Season, d.Play.Episode = it.Season, it.Index
			d.ShowID, d.ShowTitle = filmID(it.ShowKey), it.ShowTitle
			d.Seasons, _ = showSeasons(ix, it.ShowKey, states)
		}

	case plex.KindShow:
		eps := ix.episodes[it.Key]
		d.Seasons, d.Watched = showSeasons(ix, it.Key, states)
		next, st, ok := nextUp(eps, states)
		if !ok && len(eps) > 0 {
			next, st, ok = eps[0], filmState{}, true
		}
		if ok {
			d.Play = filmPlayDTO{
				VideoID: filmID(next.Key), Season: next.Season, Episode: next.Index,
				DurationSeconds: int(next.Duration / time.Second),
			}
			if st.inProgress() {
				d.Play.PositionSeconds, d.Play.Resume = st.position, true
			}
		}
	}
	return d
}

// showSeasons is a show's seasons with their episodes and the member's progress
// through each, and whether every episode is watched.
func showSeasons(ix *filmIndex, showKey string, states map[string]filmState) ([]filmSeasonDTO, bool) {
	eps := ix.episodes[showKey]
	watched := len(eps) > 0
	bySeason := map[string][]filmEpisodeDTO{}
	for _, e := range eps {
		st := states[filmID(e.Key)]
		watched = watched && st.finished()
		bySeason[e.SeasonKey] = append(bySeason[e.SeasonKey], filmEpisodeDTO{
			ID: filmID(e.Key), Season: e.Season, Number: e.Index, Title: e.Title, Summary: e.Summary,
			StillPath: filmArtPath(e.Key, artStill), DurationSeconds: int(e.Duration / time.Second),
			Progress: progressOf(st), Watched: st.finished(),
		})
	}
	seasons := []filmSeasonDTO{}
	for _, s := range ix.seasons[showKey] {
		seasons = append(seasons, filmSeasonDTO{
			ID: filmID(s.Key), Number: s.Index, Title: s.Title,
			PosterPath: filmArtPath(s.Key, artPoster), Episodes: orEmptyEpisodes(bySeason[s.Key]),
		})
	}
	return seasons, watched
}

func orEmptyEpisodes(e []filmEpisodeDTO) []filmEpisodeDTO {
	if e == nil {
		return []filmEpisodeDTO{}
	}
	return e
}

// --- watched -------------------------------------------------------------------

// filmEpisodesOf is what marking an item watched marks: a movie or an episode
// itself, every episode of a show, or of a season.
func filmEpisodesOf(ix *filmIndex, key string) []plex.Item {
	it, ok := ix.item(key)
	if ok {
		switch it.Kind {
		case plex.KindMovie, plex.KindEpisode:
			return []plex.Item{it}
		case plex.KindShow:
			return ix.episodes[key]
		}
	}
	for _, eps := range ix.episodes {
		var season []plex.Item
		for _, e := range eps {
			if e.SeasonKey == key {
				season = append(season, e)
			}
		}
		if len(season) > 0 {
			return season
		}
	}
	return nil
}

func (g *Gateway) handleFilmWatched(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Watched bool `json:"watched"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid body"})
		return
	}
	ix, err := g.filmIndexFor(r)
	if err != nil {
		g.writeFilmErr(w, r, err)
		return
	}
	key, ok := plexKeyOf(r.PathValue("id"))
	if !ok {
		g.writeFilmErr(w, r, plex.ErrNotFound)
		return
	}
	targets := filmEpisodesOf(ix, key)
	if len(targets) == 0 {
		g.writeFilmErr(w, r, plex.ErrNotFound)
		return
	}
	userID := g.userID(r)
	if !body.Watched {
		var ids []string
		for _, it := range targets {
			ids = append(ids, filmID(it.Key))
		}
		if _, err := g.catalog.ForgetWatchProgress(r.Context(), connect.NewRequest(&catalogv1.ForgetWatchProgressRequest{UserId: userID, VideoIds: ids})); err != nil {
			g.writeErr(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err := g.markFilmWatched(r.Context(), userID, targets); err != nil {
		g.writeErr(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// markFilmWatched writes every movie or episode given as watched to its end,
// for one member.
func (g *Gateway) markFilmWatched(ctx context.Context, userID string, targets []plex.Item) error {
	for _, it := range targets {
		if _, err := g.catalog.RecordWatchProgress(ctx, connect.NewRequest(&catalogv1.RecordWatchProgressRequest{
			UserId: userID, VideoId: filmID(it.Key),
			PositionSeconds: int32(it.Duration / time.Second), WatchedFraction: 1,
		})); err != nil {
			return err
		}
	}
	return nil
}

// --- delete --------------------------------------------------------------------

// handleFilmDelete removes a movie or an episode from the library and its file
// from the disk, through Plex, then reads the library again so the answer to
// the next question no longer holds it. A show or a season is not deleted
// whole from here: one press should not take a whole series off the disk.
func (g *Gateway) handleFilmDelete(w http.ResponseWriter, r *http.Request) {
	ix, err := g.filmIndexNow(r.Context())
	if err != nil {
		g.writeFilmErr(w, r, err)
		return
	}
	key, ok := plexKeyOf(r.PathValue("id"))
	if !ok {
		g.writeFilmErr(w, r, plex.ErrNotFound)
		return
	}
	it, ok := ix.item(key)
	if !ok || (it.Kind != plex.KindMovie && it.Kind != plex.KindEpisode) {
		g.writeFilmErr(w, r, plex.ErrNotFound)
		return
	}
	fs := g.films()
	if fs == nil {
		g.writeFilmErr(w, r, plex.ErrNotConfigured)
		return
	}
	if err := fs.lib.Delete(r.Context(), key); err != nil {
		g.writeFilmErr(w, r, err)
		return
	}
	g.logger.Info("film deleted", "key", key, "title", it.Title, "user", g.userID(r))
	if _, err := g.syncFilms(r.Context()); err != nil {
		g.logger.Warn("film sync after delete", "error", err)
	}
	w.WriteHeader(http.StatusNoContent)
}
