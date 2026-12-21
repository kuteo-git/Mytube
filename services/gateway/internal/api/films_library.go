package api

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"golang.org/x/sync/singleflight"
	"google.golang.org/protobuf/types/known/timestamppb"

	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
	"github.com/lucnguyen/local-youtube/services/gateway/internal/plex"
)

// The film library is the household's Plex Media Server. Plex owns what is in
// it and everything said about it; this file keeps the gateway's copy of that
// list (filmIndex) and mirrors every playable film into the catalog, so that
// watch progress, History, Saved, playlists and narration work for a film
// exactly as for a YouTube video. See films_api.go for what the app reads and
// films_stream.go for how a film plays.

// filmLibrary is what the gateway needs from Plex. *plex.Client is the one
// implementation; tests give a fake.
type filmLibrary interface {
	Sections(ctx context.Context) ([]plex.Section, error)
	SectionItems(ctx context.Context, sectionID string) ([]plex.Item, error)
	Item(ctx context.Context, key string) (plex.Item, error)
	Seasons(ctx context.Context, showKey string) ([]plex.Item, error)
	Episodes(ctx context.Context, showKey string) ([]plex.Item, error)
	Image(ctx context.Context, path string, width, height int) (*http.Response, error)
	Localized(ctx context.Context, guid, lang string) (plex.Item, error)
	SelectAudio(ctx context.Context, partID, streamID int) error
	StartTranscode(ctx context.Context, t plex.Transcode) ([]byte, error)
	TranscodeFile(ctx context.Context, rest string) (*http.Response, error)
	StopTranscode(ctx context.Context, session string)
	Delete(ctx context.Context, key string) error
}

// filmSyncEvery is how often the library is read again on its own; a pull on
// the Films tab reads it at once. filmSyncRetry follows a sync that failed.
const (
	filmSyncEvery = 15 * time.Minute
	filmSyncRetry = 30 * time.Second
)

// filmIDPrefix marks a catalog id as a Plex item: "plex-868" is rating key 868.
const filmIDPrefix = "plex-"

func filmID(key string) string { return filmIDPrefix + key }

// plexKeyOf is the rating key inside a film id, and false for any other id.
func plexKeyOf(id string) (string, bool) {
	key, ok := strings.CutPrefix(id, filmIDPrefix)
	if !ok || key == "" {
		return "", false
	}
	for _, r := range key {
		if r < '0' || r > '9' {
			return "", false
		}
	}
	return key, true
}

// filmIndex is the library as of the last sync. It is replaced whole, never
// edited, so a reader holding one sees a consistent library.
type filmIndex struct {
	sections []plex.Section
	// Newest first.
	movies []plex.Item
	// The show whose latest episode arrived last, first.
	shows []plex.Item
	// Every episode of a show, in order: season by season.
	episodes map[string][]plex.Item
	// A show's seasons, in order.
	seasons map[string][]plex.Item
	// Movies, shows and episodes by rating key.
	items map[string]plex.Item
	// The library a movie or show was listed under.
	sectionOf map[string]plex.Section
	// Movies and shows whose genres were read whole, by key. Plex's listing
	// gives the first two only; the rest are asked for one by one, and asked
	// again only when the film changes (UpdatedAt).
	wholeGenres map[string]bool
	syncedAt    time.Time
}

func (ix *filmIndex) item(key string) (plex.Item, bool) {
	if ix == nil {
		return plex.Item{}, false
	}
	it, ok := ix.items[key]
	return it, ok
}

// playable is every movie and episode: what has a catalog row.
func (ix *filmIndex) playable() []plex.Item {
	out := append([]plex.Item(nil), ix.movies...)
	for _, show := range ix.shows {
		out = append(out, ix.episodes[show.Key]...)
	}
	return out
}

// roots are the folders a film's file may be served from.
func (ix *filmIndex) roots() []string {
	var out []string
	for _, s := range ix.sections {
		out = append(out, s.Roots...)
	}
	return out
}

// buildFilmIndex reads the whole library from Plex. Shows are put in the order
// their newest episode arrived, which is what "recently added" means for a
// show: a new season moves it to the front. prev is the index it replaces
// (nil at first), whose whole genres are kept for films that did not change.
// filmGenresBudget bounds the walk for every film's whole genres, which asks
// Plex once per film after a restart. Past it a film keeps its listing's two
// and is asked again at the next sync; the shows' episodes are still read, and
// the sync never fails over a genre.
var filmGenresBudget = 45 * time.Second

func buildFilmIndex(ctx context.Context, lib filmLibrary, now time.Time, prev *filmIndex) (*filmIndex, error) {
	sections, err := lib.Sections(ctx)
	if err != nil {
		return nil, err
	}
	ix := &filmIndex{
		sections:    sections,
		episodes:    map[string][]plex.Item{},
		seasons:     map[string][]plex.Item{},
		items:       map[string]plex.Item{},
		sectionOf:   map[string]plex.Section{},
		wholeGenres: map[string]bool{},
		syncedAt:    now,
	}
	latest := map[string]time.Time{}
	genresCtx, endGenres := context.WithTimeout(ctx, filmGenresBudget)
	defer endGenres()
	for _, s := range sections {
		listed, err := lib.SectionItems(ctx, s.ID)
		if err != nil {
			return nil, err
		}
		for _, it := range listed {
			if it.Kind == plex.KindMovie || it.Kind == plex.KindShow {
				it.Genres, ix.wholeGenres[it.Key] = wholeGenres(genresCtx, lib, it, prev)
			}
			ix.items[it.Key] = it
			ix.sectionOf[it.Key] = s
			switch it.Kind {
			case plex.KindMovie:
				ix.movies = append(ix.movies, it)
			case plex.KindShow:
				eps, err := lib.Episodes(ctx, it.Key)
				if err != nil {
					return nil, err
				}
				seasons, err := lib.Seasons(ctx, it.Key)
				if err != nil {
					return nil, err
				}
				ix.shows = append(ix.shows, it)
				ix.episodes[it.Key] = eps
				ix.seasons[it.Key] = seasons
				latest[it.Key] = it.AddedAt
				for _, e := range eps {
					ix.items[e.Key] = e
					if e.AddedAt.After(latest[it.Key]) {
						latest[it.Key] = e.AddedAt
					}
				}
			}
		}
	}
	sort.SliceStable(ix.movies, func(i, j int) bool { return ix.movies[i].AddedAt.After(ix.movies[j].AddedAt) })
	sort.SliceStable(ix.shows, func(i, j int) bool { return latest[ix.shows[i].Key].After(latest[ix.shows[j].Key]) })
	return ix, nil
}

// wholeGenres is a movie's or show's every genre, and whether they are whole.
// Kept from prev while the film is unchanged; a film Plex will not give is
// left with the listing's two, and asked for again at the next sync.
func wholeGenres(ctx context.Context, lib filmLibrary, it plex.Item, prev *filmIndex) ([]string, bool) {
	if prev != nil && prev.wholeGenres[it.Key] {
		if was, ok := prev.item(it.Key); ok && was.UpdatedAt.Equal(it.UpdatedAt) {
			return was.Genres, true
		}
	}
	full, err := lib.Item(ctx, it.Key)
	if err != nil || len(full.Genres) == 0 {
		return it.Genres, false
	}
	return full.Genres, true
}

// filmStore holds the index and runs the syncs.
type filmStore struct {
	lib filmLibrary
	mu  sync.RWMutex
	ix  *filmIndex
	// One sync at a time; a pull during the timer's sync waits for it.
	syncs singleflight.Group
	// One materialisation per film at a time, shared by the sweep and a film
	// opened before the sweep reached it. See films_media.go.
	making singleflight.Group
	// One sweep at a time: a sync while the last sweep still runs does not
	// start a second one reading the same disk.
	sweeping sync.Mutex
	// Sweeps started and not yet finished, so a test can wait for its disk.
	sweeps sync.WaitGroup

	// The transcode each member is watching. One each: a member who picks
	// another quality, or another film, is no longer watching the last one,
	// and Plex would otherwise convert it on at six cores until it ended.
	transcodeMu sync.Mutex
	transcodes  map[string]memberStream

	// The library's titles in English. See films_english.go.
	english filmEnglish
}

// memberStream is one member's running stream: Plex's session, and the film.
type memberStream struct {
	session string
	film    string
}

// swapTranscode records a member's new transcode and returns the session it
// replaces, if any.
func (s *filmStore) swapTranscode(userID string, next memberStream) string {
	s.transcodeMu.Lock()
	defer s.transcodeMu.Unlock()
	if s.transcodes == nil {
		s.transcodes = map[string]memberStream{}
	}
	old := s.transcodes[userID]
	s.transcodes[userID] = next
	return old.session
}

// endTranscode forgets a member's stream of film and returns its session; ""
// when the member's stream is of another film by now (the player moved on to
// the next episode before its stop for the last one arrived) or there is none.
func (s *filmStore) endTranscode(userID, film string) string {
	s.transcodeMu.Lock()
	defer s.transcodeMu.Unlock()
	cur, ok := s.transcodes[userID]
	if !ok || (film != "" && cur.film != film) {
		return ""
	}
	delete(s.transcodes, userID)
	return cur.session
}

func (s *filmStore) index() *filmIndex {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.ix
}

// filmIndexNow is the index, reading the library first when it has never been
// read: the first request after a restart should not see an empty library.
func (g *Gateway) filmIndexNow(ctx context.Context) (*filmIndex, error) {
	fs := g.films()
	if fs == nil {
		return nil, plex.ErrNotConfigured
	}
	if ix := fs.index(); ix != nil {
		return ix, nil
	}
	return g.syncFilms(ctx)
}

// syncFilms reads the library and writes every playable film into the catalog.
//
// Idempotent by construction: every write is an upsert of what Plex says now,
// so a sync after a crash, or two in a row, ends in the same rows. Artwork and
// subtitles are made afterwards, in the background (films_media.go), because
// reading subtitles out of a 30 GB file takes minutes.
func (g *Gateway) syncFilms(ctx context.Context) (*filmIndex, error) {
	fs := g.films()
	if fs == nil {
		return nil, plex.ErrNotConfigured
	}
	v, err, _ := fs.syncs.Do("sync", func() (any, error) {
		// Detached from the request: a pull that gives up waiting must not
		// leave the catalog half written.
		syncCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
		defer cancel()
		ix, err := buildFilmIndex(syncCtx, fs.lib, time.Now(), fs.index())
		if err != nil {
			return nil, err
		}
		if err := g.mirrorFilms(syncCtx, ix); err != nil {
			return nil, err
		}
		fs.mu.Lock()
		fs.ix = ix
		fs.mu.Unlock()
		fs.sweeps.Add(2)
		go func() {
			defer fs.sweeps.Done()
			g.sweepFilmMedia(fs, ix)
		}()
		go func() {
			defer fs.sweeps.Done()
			g.translateFilms(fs, ix)
		}()
		return ix, nil
	})
	if err != nil {
		return nil, err
	}
	return v.(*filmIndex), nil
}

// films is the Plex library now, or nil when none is set. A request or a
// pass reads it once and keeps what it read: Settings can swap it, or take it
// away, at any moment.
func (g *Gateway) films() *filmStore { return g.filmsNow.Load() }

// filmItem is one item as Plex has it now.
func (g *Gateway) filmItem(ctx context.Context, key string) (plex.Item, error) {
	fs := g.films()
	if fs == nil {
		return plex.Item{}, plex.ErrNotConfigured
	}
	return fs.lib.Item(ctx, key)
}

// useFilms makes lib the library every request reads, nil for none, and
// wakes the sync loop to read it.
func (g *Gateway) useFilms(lib filmLibrary) {
	if lib == nil {
		g.filmsNow.Store(nil)
		return
	}
	g.filmsNow.Store(&filmStore{lib: lib})
	select {
	case g.filmKick <- struct{}{}:
	default:
	}
}

// RunFilmSync reads the library now and every filmSyncEvery after, until ctx
// ends. With no library it waits for one to be set in Settings, which wakes it.
func (g *Gateway) RunFilmSync(ctx context.Context) {
	for {
		wait := filmSyncEvery
		if g.films() == nil {
			// Nothing to read; a library set in Settings wakes this at once.
		} else if _, err := g.syncFilms(ctx); err != nil {
			// At boot the catalog may not be listening yet: try again soon
			// rather than leaving the tab empty for a quarter of an hour.
			g.logger.Warn("film sync", "error", err)
			wait = filmSyncRetry
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		case <-g.filmKick:
		}
	}
}

// mirrorFilms upserts a channel for every library and show and a row for every
// movie and episode.
func (g *Gateway) mirrorFilms(ctx context.Context, ix *filmIndex) error {
	for _, ch := range filmChannels(ix) {
		if _, err := g.catalog.UpsertChannel(ctx, connect.NewRequest(&catalogv1.UpsertChannelRequest{Channel: ch})); err != nil {
			return err
		}
	}
	for _, it := range ix.playable() {
		if _, err := g.catalog.UpsertVideo(ctx, connect.NewRequest(&catalogv1.UpsertVideoRequest{Video: filmRow(ix, it)})); err != nil {
			return err
		}
	}
	return nil
}

// filmChannels are the catalog channels films hang from: one per movie library
// and one per show, so History says "Trò Chơi Vương Quyền" under an episode.
func filmChannels(ix *filmIndex) []*catalogv1.Channel {
	var out []*catalogv1.Channel
	for _, s := range ix.sections {
		if s.Kind == plex.KindMovie {
			id := filmLibraryChannelID(s.ID)
			out = append(out, &catalogv1.Channel{Id: id, Name: s.Title, Handle: id})
		}
	}
	for _, show := range ix.shows {
		id := filmID(show.Key)
		out = append(out, &catalogv1.Channel{Id: id, Name: show.Title, Handle: id, AvatarPath: filmArtPath(show.Key, artPoster)})
	}
	return out
}

func filmLibraryChannelID(sectionID string) string { return filmIDPrefix + "library-" + sectionID }

// filmRow is a movie or episode as a catalog row. Its picture is the movie's
// backdrop or the episode's still, both wide like every other card's.
func filmRow(ix *filmIndex, it plex.Item) *catalogv1.Video {
	row := &catalogv1.Video{
		Id:              filmID(it.Key),
		Title:           it.Title,
		DurationSeconds: int32(it.Duration / time.Second),
		Description:     it.Summary,
		Topics:          it.Genres,
		MediaState:      catalogv1.MediaState_MEDIA_STATE_READY,
		SourceUrl:       "plex://" + it.Key,
	}
	if released, err := time.Parse("2006-01-02", it.Released); err == nil {
		row.PublishedAt = timestamppb.New(released)
	}
	switch it.Kind {
	case plex.KindEpisode:
		row.Kind = catalogv1.VideoKind_VIDEO_KIND_EPISODE
		row.Channel = &catalogv1.Channel{Id: filmID(it.ShowKey)}
		row.ThumbnailPath = filmArtPath(it.Key, artStill)
		if show, ok := ix.item(it.ShowKey); ok {
			row.Topics = show.Genres
		}
	default:
		row.Kind = catalogv1.VideoKind_VIDEO_KIND_MOVIE
		row.Channel = &catalogv1.Channel{Id: filmLibraryChannelID(ix.sectionOf[it.Key].ID)}
		row.ThumbnailPath = filmArtPath(it.Key, artBackdrop)
	}
	return row
}
