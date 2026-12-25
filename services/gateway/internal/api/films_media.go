package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"

	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
	"github.com/lucnguyen/local-youtube/services/gateway/internal/plex"
)

// A film's artwork and subtitles are copied out of Plex onto the media disk,
// into the film's own folder (MEDIA_ROOT/plex-868/), the same place a
// downloaded video keeps its thumbnail and captions. That is what lets every
// part of the system that already reads that folder work for a film without
// knowing it is one: cards and the lock screen load the picture through
// /media/, and narration reads film.vi.vtt and, being Vietnamese, speaks it
// without translating (narrationSource).
//
// Plex cannot hand over a subtitle that lives inside an MKV (501 Not
// Implemented on /library/streams/<id>, measured on 1.43.2), so ffmpeg reads
// them out: 13.6 s for a 3.4 GB file, every text track in one pass.

type artKind string

const (
	artPoster   artKind = "poster.jpg"
	artBackdrop artKind = "backdrop.jpg"
	artStill    artKind = "still.jpg"
)

// The size each picture is fetched at: a poster is a tall card, a backdrop
// the width of a phone held sideways, a still a row in a list.
var artSize = map[artKind][2]int{
	artPoster:   {400, 600},
	artBackdrop: {1280, 720},
	artStill:    {640, 360},
}

// filmArtPath is where a picture lives, relative to MEDIA_ROOT, which is how
// every thumbnail path in the catalog is written.
func filmArtPath(key string, a artKind) string { return filmID(key) + "/" + string(a) }

// filmArtwork is which Plex pictures may become which file for one item, in
// the order they are tried. Plex lists pictures it cannot serve (Hail Mary's
// backdrop and an episode's still answered 404, measured), so a backdrop falls
// back to the poster and a still to its show's backdrop.
func filmArtwork(it plex.Item) map[artKind][]string {
	out := map[artKind][]string{}
	switch it.Kind {
	case plex.KindMovie, plex.KindShow:
		out[artPoster] = []string{it.Thumb}
		out[artBackdrop] = []string{it.Art, it.Thumb}
	case plex.KindSeason:
		out[artPoster] = []string{it.Thumb}
	case plex.KindEpisode:
		out[artStill] = []string{it.Thumb, it.ShowArt}
	}
	for k, candidates := range out {
		candidates = slices.DeleteFunc(candidates, func(c string) bool { return c == "" })
		if len(candidates) == 0 {
			delete(out, k)
			continue
		}
		out[k] = candidates
	}
	return out
}

// filmMarker records what is already in a film's folder, so a sweep repeats
// nothing: a picture is fetched again only when Plex's path for it changes
// (the path carries a timestamp), and subtitles only when the file does.
type filmMarker struct {
	Art  map[artKind]string `json:"art,omitempty"`
	Part int                `json:"part,omitempty"`
	Size int64              `json:"size,omitempty"`
	// The Plex streams the subtitles were read from. A file added beside the
	// video changes these without changing the video.
	Tracks    []int          `json:"tracks,omitempty"`
	Subtitles []filmSubtitle `json:"subtitles,omitempty"`
}

type filmSubtitle struct {
	Language string `json:"language"`
	Label    string `json:"label"`
}

const filmMarkerName = "film.json"

func (g *Gateway) readFilmMarker(id string) filmMarker {
	var m filmMarker
	raw, err := os.ReadFile(filepath.Join(g.mediaRoot, id, filmMarkerName))
	if err == nil {
		_ = json.Unmarshal(raw, &m)
	}
	return m
}

// updateFilmMarker changes the marker under its lock: the sweep's artwork and
// a film opened mid-sweep both write it, and a read outside the lock is where
// one of the two writes would be lost.
func (g *Gateway) updateFilmMarker(id string, change func(*filmMarker)) error {
	path := filepath.Join(g.mediaRoot, id, filmMarkerName)
	return withFileLock(path, func() error {
		m := g.readFilmMarker(id)
		change(&m)
		raw, err := json.Marshal(m)
		if err != nil {
			return err
		}
		return writeFileAtomic(path, raw)
	})
}

// textSubtitleCodecs are the codecs ffmpeg can turn into WebVTT. Picture-based
// tracks (PGS, VobSub) cannot become text and are left out.
var textSubtitleCodecs = []string{"srt", "subrip", "ass", "ssa", "webvtt", "vtt", "mov_text", "text"}

// filmSubtitleLanguages are the languages read out of a file. A film can carry
// thirty-five (Hail Mary does); the household reads Vietnamese, and English is
// what narration translates from when there is no Vietnamese.
var filmSubtitleLanguages = []string{"vi", "en"}

// filmSubtitleTracks picks the tracks to read out: one per language, because
// the catalog keeps one track per language and narration reads one.
//
// Only Vietnamese and English, unless the file has neither: then its first
// text track, so narration still has something to translate.
//
// Within a language a file beside the video beats one inside it (somebody put
// it there on purpose), a full track beats a forced one (signs and foreign
// lines only), and then the file's default, then the first.
func filmSubtitleTracks(streams []plex.Stream) []plex.Stream {
	var text []plex.Stream
	for _, s := range streams {
		if s.Type != plex.StreamSubtitle || !slices.Contains(textSubtitleCodecs, s.Codec) {
			continue
		}
		if s.External && s.File == "" || !s.External && s.Index < 0 {
			continue
		}
		text = append(text, s)
	}
	var out []plex.Stream
	for _, lang := range filmSubtitleLanguages {
		var best plex.Stream
		found := false
		for _, s := range text {
			if filmLanguage(s.Language) != lang {
				continue
			}
			if !found || betterSubtitle(s, best) {
				best, found = s, true
			}
		}
		if found {
			out = append(out, best)
		}
	}
	if len(out) == 0 && len(text) > 0 {
		out = append(out, text[0])
	}
	return out
}

func betterSubtitle(s, than plex.Stream) bool {
	switch {
	case s.External != than.External:
		return s.External
	case s.Forced != than.Forced:
		return !s.Forced
	default:
		return s.Default && !than.Default
	}
}

func filmLanguage(tag string) string {
	if tag == "" {
		return "und"
	}
	return tag
}

func filmSubtitleName(lang string) string { return "film." + lang + ".vtt" }

// filmSubtitleLabel is what the app's subtitle menu shows: Plex's own title,
// without the codec it adds in brackets.
func filmSubtitleLabel(s plex.Stream) string {
	label := s.Display
	if i := strings.LastIndex(label, " ("); i > 0 {
		label = label[:i]
	}
	if label == "" {
		label = strings.ToUpper(filmLanguage(s.Language))
	}
	return label
}

// subtitleOut is one track to write into a file: ffmpeg's 0:<Index> of the
// video, or a subtitle file beside it when Source is set.
type subtitleOut struct {
	Index  int
	Source string
	Path   string
}

// ffmpegExtractSubtitles reads every listed track out of src in one pass.
// Niced, and one film at a time (sweepFilmMedia), because it reads the whole
// file and this machine also serves the household's voice assistant.
func ffmpegExtractSubtitles(ctx context.Context, src string, outs []subtitleOut) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()
	var inside []subtitleOut
	for _, o := range outs {
		if o.Source != "" {
			if err := runFFmpeg(ctx, "-i", o.Source, "-c:s", "webvtt", "-f", "webvtt", o.Path); err != nil {
				return err
			}
			continue
		}
		inside = append(inside, o)
	}
	if len(inside) == 0 {
		return nil
	}
	args := []string{"-i", src}
	for _, o := range inside {
		args = append(args, "-map", "0:"+strconv.Itoa(o.Index), "-c:s", "webvtt", "-f", "webvtt", o.Path)
	}
	return runFFmpeg(ctx, args...)
}

func runFFmpeg(ctx context.Context, args ...string) error {
	full := append([]string{"-n", "10", "ffmpeg", "-v", "error", "-nostdin", "-y"}, args...)
	out, err := exec.CommandContext(ctx, "nice", full...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("ffmpeg: %w: %s", err, tail(out, 512))
	}
	return nil
}

// insideRoots reports whether path is a file inside one of the library's
// folders. A film is served by the path Plex gives, and this is what stops a
// path from anywhere else being served.
func insideRoots(path string, roots []string) bool {
	clean := filepath.Clean(path)
	for _, root := range roots {
		root = filepath.Clean(root)
		if strings.HasPrefix(clean, root+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// sweepFilmMedia fetches every picture, then reads subtitles out of every film,
// newest first. Skipped when a sweep is already running: the next sync, at
// most filmSyncEvery away, starts another.
func (g *Gateway) sweepFilmMedia(fs *filmStore, ix *filmIndex) {
	if !fs.sweeping.TryLock() {
		return
	}
	defer fs.sweeping.Unlock()
	ctx := context.Background()

	for _, it := range ix.artworkItems() {
		// A library changed in Settings ends the pass over the old one.
		if g.films() != fs {
			return
		}
		if err := g.ensureFilmArt(ctx, it); err != nil {
			g.logger.Warn("film artwork", "film", it.Key, "error", err)
		}
	}
	for _, it := range ix.playable() {
		if g.films() != fs {
			return
		}
		if _, err := g.ensureFilmSubtitles(ctx, it.Key); err != nil {
			g.logger.Warn("film subtitles", "film", it.Key, "error", err)
		}
	}
}

// artworkItems is everything with a picture: movies, shows, their seasons and
// their episodes.
func (ix *filmIndex) artworkItems() []plex.Item {
	out := append([]plex.Item(nil), ix.movies...)
	for _, show := range ix.shows {
		out = append(out, show)
		out = append(out, ix.seasons[show.Key]...)
		out = append(out, ix.episodes[show.Key]...)
	}
	return out
}

func (g *Gateway) ensureFilmArt(ctx context.Context, it plex.Item) error {
	id := filmID(it.Key)
	want := filmArtwork(it)
	marker := g.readFilmMarker(id)
	for kind, candidates := range want {
		dst := filepath.Join(g.mediaRoot, filmArtPath(it.Key, kind))
		// The marker holds every candidate, so a picture Plex cannot serve is
		// not asked for again until Plex's paths change.
		seen := strings.Join(candidates, "|")
		if marker.Art[kind] == seen {
			if _, err := os.Stat(dst); err == nil {
				continue
			}
		}
		body, err := g.fetchFilmArt(ctx, candidates, artSize[kind])
		if err != nil {
			return err
		}
		if err := writeFileAtomic(dst, body); err != nil {
			return err
		}
		if err := g.updateFilmMarker(id, func(m *filmMarker) {
			if m.Art == nil {
				m.Art = map[artKind]string{}
			}
			m.Art[kind] = seen
		}); err != nil {
			return err
		}
	}
	return nil
}

// fetchFilmArt is the first of the candidates Plex serves.
func (g *Gateway) fetchFilmArt(ctx context.Context, candidates []string, size [2]int) ([]byte, error) {
	err := plex.ErrNotFound
	fs := g.films()
	if fs == nil {
		return nil, plex.ErrNotConfigured
	}
	for _, src := range candidates {
		var resp *http.Response
		resp, err = fs.lib.Image(ctx, src, size[0], size[1])
		if errors.Is(err, plex.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		body, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		return body, err
	}
	return nil, err
}

// ensureFilmSubtitles reads a film's subtitles onto the disk if they are not
// there yet, records them in the catalog, and returns them. One run per film at
// a time, shared between the sweep and somebody opening the film.
func (g *Gateway) ensureFilmSubtitles(ctx context.Context, key string) ([]filmSubtitle, error) {
	fs := g.films()
	if fs == nil {
		return nil, plex.ErrNotConfigured
	}
	v, err, _ := fs.making.Do(key, func() (any, error) {
		return g.makeFilmSubtitles(ctx, fs, key)
	})
	if err != nil {
		return nil, err
	}
	return v.([]filmSubtitle), nil
}

func (g *Gateway) filmSubtitlesOnDisk(id string, subs []filmSubtitle) bool {
	return !slices.ContainsFunc(subs, func(s filmSubtitle) bool {
		_, err := os.Stat(filepath.Join(g.mediaRoot, id, filmSubtitleName(s.Language)))
		return err != nil
	})
}

func (g *Gateway) makeFilmSubtitles(ctx context.Context, fs *filmStore, key string) ([]filmSubtitle, error) {
	id := filmID(key)
	it, err := fs.lib.Item(ctx, key)
	if err != nil {
		return nil, err
	}
	part, ok := it.FirstPart()
	if !ok {
		return nil, errors.New("no file")
	}
	tracks := filmSubtitleTracks(part.Streams)
	var ids []int
	for _, t := range tracks {
		ids = append(ids, t.ID)
	}
	marker := g.readFilmMarker(id)
	if marker.Part == part.ID && marker.Size == part.Size && slices.Equal(marker.Tracks, ids) &&
		g.filmSubtitlesOnDisk(id, marker.Subtitles) {
		return marker.Subtitles, nil
	}
	ix := fs.index()
	if ix == nil || !insideRoots(part.File, ix.roots()) {
		return nil, fmt.Errorf("file outside the library: %s", part.File)
	}

	dir := filepath.Join(g.mediaRoot, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	var outs []subtitleOut
	var subs []filmSubtitle
	for _, s := range tracks {
		lang := filmLanguage(s.Language)
		out := subtitleOut{Index: s.Index, Path: filepath.Join(dir, filmSubtitleName(lang)+".part")}
		if s.External {
			if !insideRoots(s.File, ix.roots()) {
				continue
			}
			out.Source = s.File
		}
		outs = append(outs, out)
		subs = append(subs, filmSubtitle{Language: lang, Label: filmSubtitleLabel(s)})
	}
	if len(outs) > 0 {
		start := time.Now()
		if err := g.extractSubtitles(ctx, part.File, outs); err != nil {
			for _, o := range outs {
				_ = os.Remove(o.Path)
			}
			return nil, err
		}
		// Renamed only once every track is out, so a crash mid-pass leaves
		// .part files the next pass overwrites, never a half-written track
		// narration would read.
		for _, o := range outs {
			raw, err := os.ReadFile(o.Path)
			if err != nil {
				return nil, err
			}
			if err := writeFileAtomic(strings.TrimSuffix(o.Path, ".part"), dropInstantCues(raw)); err != nil {
				return nil, err
			}
			_ = os.Remove(o.Path)
		}
		g.logger.Info("film subtitles", "film", id, "tracks", len(outs), "seconds", int(time.Since(start).Seconds()))
	}

	var rows []*catalogv1.SubtitleTrack
	for _, s := range subs {
		rows = append(rows, &catalogv1.SubtitleTrack{
			Language: s.Language,
			Label:    s.Label,
			Path:     id + "/" + filmSubtitleName(s.Language),
		})
	}
	if _, err := g.catalog.SetMediaState(ctx, connect.NewRequest(&catalogv1.SetMediaStateRequest{
		VideoId:    id,
		MediaState: catalogv1.MediaState_MEDIA_STATE_READY,
		Subtitles:  rows,
	})); err != nil {
		return nil, err
	}

	if err := g.updateFilmMarker(id, func(m *filmMarker) {
		m.Part, m.Size, m.Tracks, m.Subtitles = part.ID, part.Size, ids, subs
	}); err != nil {
		return nil, err
	}
	return subs, nil
}

// dropInstantCues removes cues that end where they start. ffmpeg writes them
// for an ASS file's header events (31 of 568 at 00:00.007 in a Game of
// Thrones episode, measured); nothing is shown for them, and narration would
// read them all at once at the start.
func dropInstantCues(vtt []byte) []byte {
	blocks := strings.Split(strings.ReplaceAll(string(vtt), "\r\n", "\n"), "\n\n")
	kept := blocks[:0]
	for _, b := range blocks {
		if start, end, ok := cueTimes(b); ok && start == end {
			continue
		}
		kept = append(kept, b)
	}
	return []byte(strings.Join(kept, "\n\n"))
}

func cueTimes(block string) (string, string, bool) {
	for _, line := range strings.Split(block, "\n") {
		if start, rest, ok := strings.Cut(line, " --> "); ok {
			end, _, _ := strings.Cut(rest, " ")
			return strings.TrimSpace(start), strings.TrimSpace(end), true
		}
	}
	return "", "", false
}
