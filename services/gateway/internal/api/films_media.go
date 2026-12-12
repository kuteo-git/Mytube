package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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

// filmArtwork is which Plex picture becomes which file for one item.
func filmArtwork(it plex.Item) map[artKind]string {
	out := map[artKind]string{}
	switch it.Kind {
	case plex.KindMovie, plex.KindShow:
		out[artPoster] = it.Thumb
		out[artBackdrop] = it.Art
	case plex.KindSeason:
		out[artPoster] = it.Thumb
	case plex.KindEpisode:
		out[artStill] = it.Thumb
	}
	for k, v := range out {
		if v == "" {
			delete(out, k)
		}
	}
	return out
}

// filmMarker records what is already in a film's folder, so a sweep repeats
// nothing: a picture is fetched again only when Plex's path for it changes
// (the path carries a timestamp), and subtitles only when the file does.
type filmMarker struct {
	Art       map[artKind]string `json:"art,omitempty"`
	Part      int                `json:"part,omitempty"`
	Size      int64              `json:"size,omitempty"`
	Subtitles []filmSubtitle     `json:"subtitles,omitempty"`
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

// filmSubtitleTracks picks the tracks to read out of a file: one per language,
// because the catalog keeps one track per language and narration reads one.
// A forced track (signs and foreign lines only) loses to a full one; between
// full ones the file's default wins, then the first.
func filmSubtitleTracks(streams []plex.Stream) []plex.Stream {
	best := map[string]plex.Stream{}
	var order []string
	for _, s := range streams {
		if s.Type != plex.StreamSubtitle || s.External || s.Index < 0 || !slices.Contains(textSubtitleCodecs, s.Codec) {
			continue
		}
		lang := filmLanguage(s.Language)
		cur, seen := best[lang]
		switch {
		case !seen:
			order = append(order, lang)
			best[lang] = s
		case cur.Forced && !s.Forced, cur.Forced == s.Forced && s.Default && !cur.Default:
			best[lang] = s
		}
	}
	out := make([]plex.Stream, 0, len(order))
	for _, lang := range order {
		out = append(out, best[lang])
	}
	return out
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

// subtitleOut is one track to write: ffmpeg's 0:<index> into a file.
type subtitleOut struct {
	Index int
	Path  string
}

// ffmpegExtractSubtitles reads every listed track out of src in one pass.
// Niced, and one film at a time (sweepFilmMedia), because it reads the whole
// file and this machine also serves the household's voice assistant.
func ffmpegExtractSubtitles(ctx context.Context, src string, outs []subtitleOut) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()
	args := []string{"-n", "10", "ffmpeg", "-v", "error", "-nostdin", "-y", "-i", src}
	for _, o := range outs {
		args = append(args, "-map", "0:"+strconv.Itoa(o.Index), "-c:s", "webvtt", "-f", "webvtt", o.Path)
	}
	out, err := exec.CommandContext(ctx, "nice", args...).CombinedOutput()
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
func (g *Gateway) sweepFilmMedia(ix *filmIndex) {
	if !g.films.sweeping.TryLock() {
		return
	}
	defer g.films.sweeping.Unlock()
	ctx := context.Background()

	for _, it := range ix.artworkItems() {
		if err := g.ensureFilmArt(ctx, it); err != nil {
			g.logger.Warn("film artwork", "film", it.Key, "error", err)
		}
	}
	for _, it := range ix.playable() {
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
	for kind, src := range want {
		dst := filepath.Join(g.mediaRoot, filmArtPath(it.Key, kind))
		if marker.Art[kind] == src {
			if _, err := os.Stat(dst); err == nil {
				continue
			}
		}
		size := artSize[kind]
		resp, err := g.films.lib.Image(ctx, src, size[0], size[1])
		if err != nil {
			return err
		}
		body, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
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
			m.Art[kind] = src
		}); err != nil {
			return err
		}
	}
	return nil
}

// ensureFilmSubtitles reads a film's subtitles onto the disk if they are not
// there yet, records them in the catalog, and returns them. One run per film at
// a time, shared between the sweep and somebody opening the film.
func (g *Gateway) ensureFilmSubtitles(ctx context.Context, key string) ([]filmSubtitle, error) {
	v, err, _ := g.films.making.Do(key, func() (any, error) {
		return g.makeFilmSubtitles(ctx, key)
	})
	if err != nil {
		return nil, err
	}
	return v.([]filmSubtitle), nil
}

func (g *Gateway) makeFilmSubtitles(ctx context.Context, key string) ([]filmSubtitle, error) {
	id := filmID(key)
	it, err := g.films.lib.Item(ctx, key)
	if err != nil {
		return nil, err
	}
	part, ok := it.FirstPart()
	if !ok {
		return nil, errors.New("no file")
	}
	marker := g.readFilmMarker(id)
	if marker.Part == part.ID && marker.Size == part.Size {
		return marker.Subtitles, nil
	}
	ix := g.films.index()
	if ix == nil || !insideRoots(part.File, ix.roots()) {
		return nil, fmt.Errorf("file outside the library: %s", part.File)
	}

	tracks := filmSubtitleTracks(part.Streams)
	dir := filepath.Join(g.mediaRoot, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	var outs []subtitleOut
	var subs []filmSubtitle
	for _, s := range tracks {
		lang := filmLanguage(s.Language)
		outs = append(outs, subtitleOut{Index: s.Index, Path: filepath.Join(dir, filmSubtitleName(lang)+".part")})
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
			if err := os.Rename(o.Path, strings.TrimSuffix(o.Path, ".part")); err != nil {
				return nil, err
			}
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
		m.Part, m.Size, m.Subtitles = part.ID, part.Size, subs
	}); err != nil {
		return nil, err
	}
	return subs, nil
}
