package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"

	"github.com/lucnguyen/local-youtube/services/gateway/internal/mkv"
	"github.com/lucnguyen/local-youtube/services/gateway/internal/plex"
)

// How a film plays.
//
// The file itself, as it is on the disk: the app plays through VLC, which
// opens every file in this library (MKV, HEVC, AC3, DTS) and picks the audio
// track itself. That costs this machine nothing. The phone's VLC has no
// TrueHD decoder (MobileVLCKit 3.7.5: "Codec `trhd' is not supported"), so
// each track says its codec and the app converts the ones it cannot play.
//
// Or converted by Plex's transcoder, when somebody picks a lower quality for a
// weak signal: HLS at 1080p, 720p or 480p, proxied through here so the token
// stays on this side. Measured without Plex Pass (software): a 4K HEVC film to
// 720p delivers its first segment in 0.75 s and runs about six times faster
// than it plays.

// filmStreamDTO is what a film's stream answer adds beside its `local` file.
type filmStreamDTO struct {
	// The converted stream; the app adds ?height= and &audio=.
	Transcode string         `json:"transcode"`
	Audio     []filmAudioDTO `json:"audio"`
	// The track the film opens with: Vietnamese when there is one.
	AudioID int `json:"audioId"`
}

type filmAudioDTO struct {
	ID int `json:"id"`
	// The track's place among the file's audio tracks, counted from 0: what
	// VLC's audio-track option takes.
	Position int    `json:"position"`
	Language string `json:"language"`
	Label    string `json:"label"`
	// Plex's name for the codec ("truehd", "eac3", "opus"): the app decides
	// which ones its player cannot decode.
	Codec string `json:"codec"`
}

// filmAudioTracks are a file's audio tracks in the order the file holds them,
// which is the order VLC numbers them in.
func filmAudioTracks(streams []plex.Stream) []plex.Stream {
	var out []plex.Stream
	for _, s := range streams {
		if s.Type == plex.StreamAudio {
			out = append(out, s)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Index < out[j].Index })
	return out
}

// filmDefaultAudio is the track a film opens with. Vietnamese first: a film
// that carries a Vietnamese track (a dub, or the household's own narration
// mixed in) is watched in it, and the player leaves narration off over it.
// Otherwise the file's own default, otherwise its first.
func filmDefaultAudio(tracks []plex.Stream) (plex.Stream, bool) {
	if len(tracks) == 0 {
		return plex.Stream{}, false
	}
	for _, s := range tracks {
		if s.Language == "vi" {
			return s, true
		}
	}
	for _, s := range tracks {
		if s.Default {
			return s, true
		}
	}
	return tracks[0], true
}

// filmAudioLabel is the menu's word for a track: the title somebody gave it
// ("Thuyết minh (TTS)") before Plex's description of it.
func filmAudioLabel(s plex.Stream) string {
	if s.Title != "" {
		return s.Title
	}
	return s.Display
}

// filmPart is the file a film plays from, refused when it is not inside the
// library's folders.
func (g *Gateway) filmPart(ctx context.Context, key string) (plex.Part, error) {
	ix, err := g.filmIndexNow(ctx)
	if err != nil {
		return plex.Part{}, err
	}
	fs := g.films()
	if fs == nil {
		return plex.Part{}, plex.ErrNotConfigured
	}
	it, err := fs.lib.Item(ctx, key)
	if err != nil {
		return plex.Part{}, err
	}
	part, ok := it.FirstPart()
	if !ok || !insideRoots(part.File, ix.roots()) {
		return plex.Part{}, plex.ErrNotFound
	}
	return part, nil
}

// streamFilm answers /api/videos/{id}/stream for a film. Its subtitles are
// asked for here too, in the background: a film opened before the sweep has
// reached it gets them now rather than in an hour.
func (g *Gateway) streamFilm(w http.ResponseWriter, r *http.Request, id, key string) {
	part, err := g.filmPart(r.Context(), key)
	if errors.Is(err, plex.ErrNotFound) {
		writeJSON(w, http.StatusOK, streamDTO{Unavailable: &unavailableDTO{Reason: "removed"}, CacheDisabled: true})
		return
	}
	if err != nil {
		g.writeFilmErr(w, r, err)
		return
	}
	go func() {
		if _, err := g.ensureFilmSubtitles(context.Background(), key); err != nil {
			g.logger.Warn("film subtitles", "film", id, "error", err)
		}
	}()

	film := &filmStreamDTO{Transcode: "/api/films/" + url.PathEscape(id) + "/hls/start.m3u8", Audio: []filmAudioDTO{}}
	tracks := filmAudioTracks(part.Streams)
	for i, s := range tracks {
		film.Audio = append(film.Audio, filmAudioDTO{ID: s.ID, Position: i, Language: s.Language, Label: filmAudioLabel(s), Codec: s.Codec})
	}
	if s, ok := filmDefaultAudio(tracks); ok {
		film.AudioID = s.ID
	}
	g.logger.Info("stream offered", "video", id, "tier", "film")
	writeJSON(w, http.StatusOK, filmStream{
		streamDTO: streamDTO{
			Local: &sourceDTO{URL: "/api/films/" + url.PathEscape(id) + "/file", MimeType: "video/x-matroska", Seekable: true},
			// Nothing is on its way: the answer will not change, so the player
			// stops asking.
			CacheDisabled: true,
		},
		Film: film,
	})
}

type filmStream struct {
	streamDTO
	Film *filmStreamDTO `json:"film"`
}

// handleFilmFile serves the film's file with ranges, which is how VLC seeks, its
// index holding only what VLC seeks by.
func (g *Gateway) handleFilmFile(w http.ResponseWriter, r *http.Request) {
	key, ok := plexKeyOf(r.PathValue("id"))
	if !ok {
		g.writeFilmErr(w, r, plex.ErrNotFound)
		return
	}
	part, err := g.filmPart(r.Context(), key)
	if err != nil {
		g.writeFilmErr(w, r, err)
		return
	}
	f, err := os.Open(part.File)
	if err != nil {
		g.writeFilmErr(w, r, plex.ErrNotFound)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		g.writeErr(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "video/x-matroska")
	http.ServeContent(w, r, "", info.ModTime(), mkv.VideoIndexed(f))
}

// filmQualities are the converted streams offered: the frame each fits in and
// the bitrate Plex is held to, in kilobits a second.
var filmQualities = map[string]struct{ width, height, kbps int }{
	"1080": {1920, 1080, 8000},
	"720":  {1280, 720, 4000},
	"480":  {854, 480, 1500},
}

// filmTranscode is how a film is asked of Plex for a player that wants
// `quality` ("original", "1080", "720" or "480"), told whether that player
// decodes HEVC.
//
// Original keeps the file's own video and converts only the audio, which no
// browser decodes as the library holds it (EAC3, DTS, Opus in MKV): H.264
// always, HEVC only for a browser that has it. A browser without HEVC gets a
// 4K HEVC film at 1080p H.264, converted at about six times real time on the
// M4 without Plex Pass (Unit 0 of docs/films-web-plan.md).
func filmTranscode(quality string, hevc bool, videoCodec string) (plex.Transcode, bool) {
	if quality == "original" {
		switch {
		case videoCodec == "h264":
			return plex.Transcode{Width: 3840, Height: 2160, MaxBitrate: 200000, CopyVideo: true}, true
		case videoCodec == "hevc" && hevc:
			return plex.Transcode{Width: 3840, Height: 2160, MaxBitrate: 200000, CopyVideo: true, HEVC: true}, true
		}
		quality = "1080"
	}
	q, ok := filmQualities[quality]
	if !ok {
		return plex.Transcode{}, false
	}
	return plex.Transcode{Width: q.width, Height: q.height, MaxBitrate: q.kbps}, true
}

// filmVideoCodec is Plex's name for the file's video codec ("h264", "hevc").
func filmVideoCodec(part plex.Part) string {
	for _, s := range part.Streams {
		if s.Type == plex.StreamVideo {
			return s.Codec
		}
	}
	return ""
}

// handleFilmTranscodeStart opens a stream for a player:
// ?quality=original|1080|720|480&audio=<id>&hevc=1. The app's ?height= is the
// same as a quality. Its playlist names its parts relatively
// (session/<id>/base/index.m3u8), so they resolve under this route's own
// folder and come back through handleFilmTranscodeFile.
func (g *Gateway) handleFilmTranscodeStart(w http.ResponseWriter, r *http.Request) {
	key, ok := plexKeyOf(r.PathValue("id"))
	if !ok {
		g.writeFilmErr(w, r, plex.ErrNotFound)
		return
	}
	query := r.URL.Query()
	quality := query.Get("quality")
	if quality == "" {
		quality = query.Get("height")
	}
	if _, offered := filmQualities[quality]; !offered && quality != "original" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "quality must be original, 1080, 720 or 480"})
		return
	}
	fs := g.films()
	if fs == nil {
		g.writeFilmErr(w, r, plex.ErrNotConfigured)
		return
	}
	part, err := g.filmPart(r.Context(), key)
	if err != nil {
		g.writeFilmErr(w, r, err)
		return
	}
	if audio, err := strconv.Atoi(query.Get("audio")); err == nil && audio > 0 {
		if !partHasAudio(part, audio) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "no such audio track"})
			return
		}
		if err := fs.lib.SelectAudio(r.Context(), part.ID, audio); err != nil {
			g.writeFilmErr(w, r, err)
			return
		}
	}
	t, _ := filmTranscode(quality, query.Get("hevc") == "1", filmVideoCodec(part))
	t.ItemKey, t.Session = key, newTranscodeSession()
	if old := fs.swapTranscode(g.userID(r), memberStream{session: t.Session, film: r.PathValue("id")}); old != "" {
		fs.lib.StopTranscode(context.WithoutCancel(r.Context()), old)
	}
	playlist, err := fs.lib.StartTranscode(r.Context(), t)
	if err != nil {
		g.writeFilmErr(w, r, err)
		return
	}
	g.logger.Info("film stream", "film", r.PathValue("id"), "quality", quality, "copy", t.CopyVideo, "hevc", t.HEVC)
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(playlist)
}

// handleFilmTranscodeStop ends the member's stream: ?film=plex-921 ends it
// only while it is still that film's. A session nobody reads is not
// throttled: Plex copied a quarter of a 23 GB film in seconds into its cache
// on the internal disk (Unit 0), so the web player stops its stream on
// closing, on an error and on leaving the page.
func (g *Gateway) handleFilmTranscodeStop(w http.ResponseWriter, r *http.Request) {
	fs := g.films()
	if fs == nil {
		g.writeFilmErr(w, r, plex.ErrNotConfigured)
		return
	}
	film := r.URL.Query().Get("film")
	if old := fs.endTranscode(g.userID(r), film); old != "" {
		fs.lib.StopTranscode(context.WithoutCancel(r.Context()), old)
		g.logger.Info("film stream stopped", "film", film)
	}
	w.WriteHeader(http.StatusNoContent)
}

func partHasAudio(part plex.Part, id int) bool {
	for _, s := range part.Streams {
		if s.Type == plex.StreamAudio && s.ID == id {
			return true
		}
	}
	return false
}

func newTranscodeSession() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "mytube-" + hex.EncodeToString(b)
}

func (g *Gateway) handleFilmTranscodeFile(w http.ResponseWriter, r *http.Request) {
	fs := g.films()
	if fs == nil {
		g.writeFilmErr(w, r, plex.ErrNotConfigured)
		return
	}
	resp, err := fs.lib.TranscodeFile(r.Context(), "session/"+r.PathValue("rest"))
	if err != nil {
		g.writeFilmErr(w, r, err)
		return
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.Copy(w, resp.Body)
}
