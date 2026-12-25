package httpapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lucnguyen/local-youtube/services/ingest/internal/domain"
)

// HLS: the browser combines the two tracks, so nothing here has to.
//
// Three routes, and the shape of the playlist is what makes them few:
//
//	/hls/{id}/master.m3u8    the video rendition and the audio group
//	/hls/{id}/{kind}.m3u8    one track, as a list of byte ranges
//	/hls/{id}/{kind}         those bytes, proxied (the range in `?bytes=`)
//
// The URIs inside the playlists are relative, so a playlist served under the
// gateway's path keeps pointing at the gateway without knowing what that path
// is. That matters more than it sounds: these files are signed to the address
// that resolved them (CLAUDE.md §4), so every byte has to come back through us.

// TrackResolver is the part of the downloader that can describe the two
// adaptive files rather than merely locate them.
//
// Asserted rather than required, so the fakes in this package's other tests —
// which stand in for a muxer — do not have to grow a method they have nothing
// to do with. The same shape as the Stderr() assertion in remux.go.
type TrackResolver interface {
	// ResolveTracks answers with tracks whose every URL has served a byte.
	ResolveTracks(ctx context.Context, videoURL string, height int32) (domain.MediaTracks, error)
	// FindTracks answers sooner, with none of them tried: the caller probes
	// what it uses (hls_heads.go) and goes back to ResolveTracks on a refusal.
	FindTracks(ctx context.Context, videoURL string, height int32) (domain.MediaTracks, error)
}

// The top of the HLS ladder.
//
// Deliberately not `liveHeight`, which is the muxed tier's and is 720. That
// number was chosen when a rendition cost an ffmpeg process and the height had
// to be picked once, on the viewer's behalf, to keep preparation short enough
// that the stream was ready before they reached its mark.
//
// Nothing is prepared here. The browser fetches segments from files YouTube
// already published, so a second rendition costs one more URL to resolve and
// the choice between them belongs to the player — which is the whole reason
// CLAUDE.md §4 wanted HLS: "real ABR at ~0 CPU".
//
// **2160, and it used to be 1080 to match what goes on disk.** That argument
// was real and has been overtaken: the download is on its way out, and until it
// goes the player simply declines to climb down to a local file that is smaller
// than the rung it is playing. Nothing about the disk budget is affected — this
// ceiling governs bytes that are streamed and never stored.
//
// Above 1080p YouTube publishes only VP9 and AV1; see resolveTracksOnce for why
// that resolves to AV1 alone and why 1080p and below are untouched by it.
const hlsMaxHeight = int32(2160)

// What a device may be capped to, named on the playlist URL as `?max=720`.
//
// It exists because **a cap cannot be applied in the browser on an iPhone**.
// There, HLS plays natively and a page has no way to pin or limit a level —
// Safari decides for itself from the ladder it is given. So the only place a
// per-device ceiling can be enforced is the master playlist, by not writing the
// rungs above it.
//
// Applied when the master is written rather than when the tracks are resolved,
// so a phone and a desktop watching the same video share one resolve and one
// cache entry. Resolving per cap would double the requests to upstream for a
// difference that is three lines of text.
func cappedRenditions(videos []domain.MediaTrack, max int32) []domain.MediaTrack {
	if max <= 0 {
		return videos
	}
	kept := make([]domain.MediaTrack, 0, len(videos))
	for _, v := range videos {
		if int32(v.Height) <= max {
			kept = append(kept, v)
		}
	}
	// A cap below every rung this video publishes would leave the player with
	// nothing to play, which is worse than a picture larger than the screen.
	if len(kept) == 0 {
		return videos
	}
	return kept
}

// parseMaxHeight reads `?max=` and refuses anything that is not a rung.
//
// Absent means no cap, which is what a desktop sends.
func parseMaxHeight(raw string) int32 {
	if raw == "" {
		return 0
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 || n > int(hlsMaxHeight) {
		return 0
	}
	return int32(n)
}

// How long a resolved pair of track URLs is reused when they do not say.
//
// The same reasoning and the same window as the muxer's cache: the playlist is
// fetched once and then every segment of the video is fetched against those
// URLs, so resolving per request would mean a yt-dlp process per segment.
const hlsTrackTTL = 90 * time.Minute

// How long before its URLs expire an entry is dropped, and the bounds on what
// an `expire` parameter is believed for.
//
// YouTube signs each URL with its own expiry, measured at six hours from the
// resolve on 2026-12-15. Ninety minutes threw away four and a half hours of
// good URLs, and every video reopened after that paid for yt-dlp again. The
// margin leaves a video opened just before the drop time to play on; a segment
// asked for after the real expiry is refused, and a refusal resolves again
// (proxyTrackBytes), which is the same path a refusal for any other reason
// takes.
const (
	hlsExpiryMargin = 30 * time.Minute
	hlsMinTTL       = 5 * time.Minute
	hlsMaxTTL       = 6 * time.Hour
)

// tracksExpireAt is when a resolve's URLs stop being worth reusing: the
// earliest `expire` among them less the margin, or hlsTrackTTL from now when
// none carries one.
func tracksExpireAt(tracks domain.MediaTracks, now time.Time) time.Time {
	var earliest time.Time
	consider := func(raw string) {
		u, err := url.Parse(raw)
		if err != nil {
			return
		}
		sec, err := strconv.ParseInt(u.Query().Get("expire"), 10, 64)
		if err != nil || sec <= 0 {
			return
		}
		if at := time.Unix(sec, 0); earliest.IsZero() || at.Before(earliest) {
			earliest = at
		}
	}
	consider(tracks.Audio.URL)
	for _, v := range tracks.Videos {
		consider(v.URL)
	}
	if earliest.IsZero() {
		return now.Add(hlsTrackTTL)
	}
	at := earliest.Add(-hlsExpiryMargin)
	if lo := now.Add(hlsMinTTL); at.Before(lo) {
		return lo
	}
	if hi := now.Add(hlsMaxTTL); at.After(hi) {
		return hi
	}
	return at
}

type hlsEntry struct {
	tracks    domain.MediaTracks
	expiresAt time.Time
}

type hlsCache struct {
	mu      sync.Mutex
	entries map[string]hlsEntry
	// When this key was last re-resolved after a refusal. Separate from the
	// entry itself, which is deleted by the re-resolve it is rate-limiting.
	resolvedAt map[string]time.Time
}

func (c *hlsCache) get(key string) (domain.MediaTracks, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	if !ok || time.Now().After(e.expiresAt) {
		return domain.MediaTracks{}, false
	}
	return e.tracks, true
}

func (c *hlsCache) put(key string, tracks domain.MediaTracks) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = map[string]hlsEntry{}
	}
	c.entries[key] = hlsEntry{tracks: tracks, expiresAt: tracksExpireAt(tracks, time.Now())}
	// Bounded rather than swept on a timer, as elsewhere here: a household
	// watches a handful of videos at a time, and a map that only grows while the
	// process lives is a leak however slow.
	if len(c.entries) > 256 {
		for k, e := range c.entries {
			if time.Now().After(e.expiresAt) {
				delete(c.entries, k)
			}
		}
	}
}

// mayResolve reports whether this key may be resolved again yet, and records
// the attempt when it may. One caller wins per cooldown; everyone else reads
// what it puts back in the cache.
func (c *hlsCache) mayResolve(key string, cooldown time.Duration) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.resolvedAt == nil {
		c.resolvedAt = map[string]time.Time{}
	}
	if at, ok := c.resolvedAt[key]; ok && time.Since(at) < cooldown {
		return false
	}
	c.resolvedAt[key] = time.Now()
	return true
}

// replaced reports whether the cached resolve for key no longer holds url:
// another request has already resolved again past it.
func (c *hlsCache) replaced(key, url string) bool {
	tracks, ok := c.get(key)
	return ok && !holdsURL(tracks, url)
}

func (c *hlsCache) forget(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, key)
}

// resolveOnce resolves a video's tracks, collapsing the requests that arrive
// together into one run of yt-dlp.
//
// Opening a video is three cache misses at once — the master playlist and both
// media playlists — and before this each of them went upstream on its own.
// Measured on a cold video: 3.01s, 3.05s and 3.50s, three yt-dlp processes and
// three requests to YouTube to answer one press of a thumbnail.
//
// The shared call runs on a context of its own rather than on the winner's.
// A player that gives up on the master playlist would otherwise cancel the
// resolve the other two requests are waiting on, and the answer that was
// seconds away would be thrown away unused.
func (h *Handler) resolveOnce(
	ctx context.Context, videoID, key string, resolver TrackResolver, sourceURL string,
) (domain.MediaTracks, error) {
	shared, err, _ := h.resolving.Do(key, func() (any, error) {
		runCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), resolveTimeout)
		defer cancel()

		tracks, err := resolver.FindTracks(runCtx, sourceURL, hlsMaxHeight)
		if err != nil {
			return domain.MediaTracks{}, err
		}

		// What the ladder came out as, said once per resolve.
		//
		// Inside the shared call rather than after it: the callers that lost the
		// race are handed this same answer, and logging where they read it said
		// "resolved" three times for one run of yt-dlp — which is precisely the
		// thing the sharing was added to stop, now merely invisible.
		//
		// The audio language above all: YouTube auto-dubs, and one video of this
		// library publishes twenty-one audio tracks at an identical bitrate. A
		// wrong pick there is not subtly wrong — it is an English video playing
		// in Arabic — and from the server side it looked exactly like a right
		// one until this line existed.
		heights := make([]int, 0, len(tracks.Videos))
		for _, v := range tracks.Videos {
			heights = append(heights, v.Height)
		}
		h.logger.Info("hls tracks resolved",
			"video", videoID, "heights", heights,
			"audio_language", tracks.Audio.Language, "audio_bitrate", tracks.Audio.Bitrate)

		// Put inside the shared call, so the losers find it cached rather than
		// racing to write the same entry back.
		h.hls.put(key, tracks)
		return tracks, nil
	})
	if err != nil {
		return domain.MediaTracks{}, err
	}
	return shared.(domain.MediaTracks), nil
}

// handleHLS answers all three routes, told apart by what was asked for.
func (h *Handler) handleHLS(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	videoID := r.PathValue("videoId")
	name := r.PathValue("name")

	resolver, ok := h.remux.remux.(TrackResolver)
	if !ok {
		http.Error(w, "hls not available", http.StatusNotImplemented)
		return
	}

	sourceURL, err := h.sources.SourceURLFor(ctx, videoID)
	if err != nil || sourceURL == "" {
		http.Error(w, "unknown video", http.StatusNotFound)
		return
	}
	if h.refuseKnown(w, ctx, sourceURL) {
		return
	}

	key := sourceURL + "|hls|" + strconv.Itoa(int(hlsMaxHeight))
	tracks, cached := h.hls.get(key)
	if !cached {
		tracks, err = h.resolveOnce(ctx, videoID, key, resolver, sourceURL)
		if err != nil {
			h.logger.Warn("resolve hls tracks", "video", videoID, "error", err)
			if h.refuse(w, ctx, sourceURL, videoID, err) {
				return
			}
			http.Error(w, "cannot resolve media", http.StatusBadGateway)
			return
		}
	}
	if name == "master.m3u8" {
		h.probeAll(tracks, parseMaxHeight(r.URL.Query().Get("max")))
	}

	switch {
	case name == "master.m3u8":
		h.writeMasterPlaylist(w, videoID, tracks, parseMaxHeight(r.URL.Query().Get("max")))
	case strings.HasSuffix(name, ".m3u8"):
		h.writeMediaPlaylist(w, r, videoID, key, tracks, strings.TrimSuffix(name, ".m3u8"), resolver, sourceURL)
	default:
		h.proxyTrackBytes(w, r, videoID, key, tracks, name, resolver, sourceURL)
	}
}

func (h *Handler) writeMasterPlaylist(
	w http.ResponseWriter, videoID string, tracks domain.MediaTracks, maxHeight int32,
) {
	// Refused rather than written wrong. A player reads CODECS to decide
	// whether it can play this at all, so a value it does not understand is a
	// silent refusal — no request, no log line, a generic element error — and
	// on iPhone there is no MediaSource behind it to catch the fall. yt-dlp
	// says "vp9" and "none" as readily as it says "avc1.4d401f", and neither of
	// those is an RFC 6381 value.
	if !domain.ValidCodec(tracks.Audio.Codec) {
		h.logger.Warn("hls audio codec not usable in a playlist",
			"video", videoID, "audio_codec", tracks.Audio.Codec)
		http.Error(w, "media codec cannot be described", http.StatusBadGateway)
		return
	}

	// A rung whose codec cannot be described is dropped rather than taking the
	// playlist down with it. The ladder is a convenience; the top rung playing
	// is the requirement.
	offered := cappedRenditions(tracks.Videos, maxHeight)
	renditions := make([]domain.Rendition, 0, len(offered))
	for _, v := range offered {
		if !domain.ValidCodec(v.Codec) {
			h.logger.Warn("hls rendition dropped, codec not usable",
				"video", videoID, "height", v.Height, "codec", v.Codec)
			continue
		}
		renditions = append(renditions, domain.Rendition{
			URI:       videoTrackName(v) + ".m3u8",
			Codecs:    v.Codec,
			Bandwidth: v.Bitrate + tracks.Audio.Bitrate,
			Width:     v.Width,
			Height:    v.Height,
		})
	}
	if len(renditions) == 0 {
		h.logger.Warn("hls no usable rendition", "video", videoID)
		http.Error(w, "media codec cannot be described", http.StatusBadGateway)
		return
	}

	writePlaylist(w, domain.MasterPlaylist(renditions, "audio.m3u8", tracks.Audio.Codec))
}

func (h *Handler) writeMediaPlaylist(
	w http.ResponseWriter, r *http.Request, videoID, key string, tracks domain.MediaTracks, kind string,
	resolver TrackResolver, sourceURL string,
) {
	ctx := r.Context()
	track, ok := rungFor(tracks, kind)
	if !ok {
		http.Error(w, "unknown track", http.StatusNotFound)
		return
	}
	err := h.heads.served(ctx, track.URL)
	if err != nil && ctx.Err() == nil {
		// The probe is the verification FindTracks left out. A URL that
		// failed it is not handed to the player: the video is resolved again,
		// verified, and this playlist written from the new URL.
		h.logger.Warn("hls track refused, resolving again",
			"video", videoID, "kind", kind, "error", err)
		fresh, resolveErr := h.resolveAgain(ctx, videoID, key, resolver, sourceURL, track.URL)
		if resolveErr != nil {
			if ctx.Err() == nil {
				h.logger.Warn("resolve hls tracks again", "video", videoID, "error", resolveErr)
				if !h.refuse(w, ctx, sourceURL, videoID, resolveErr) {
					http.Error(w, "cannot read media", http.StatusBadGateway)
				}
			}
			return
		}
		if track, ok = rungFor(fresh, kind); !ok {
			http.Error(w, "unknown track", http.StatusNotFound)
			return
		}
		err = h.heads.served(ctx, track.URL)
	}
	if err != nil {
		if ctx.Err() == nil {
			h.logger.Warn("read hls track", "video", videoID, "kind", kind, "error", err)
			http.Error(w, "cannot read media", http.StatusBadGateway)
		}
		return
	}
	indexed, err := h.heads.index(ctx, track.URL)
	if err != nil {
		if ctx.Err() == nil {
			h.logger.Warn("index hls track", "video", videoID, "kind", kind, "error", err)
			http.Error(w, "cannot read media", http.StatusBadGateway)
		}
		return
	}
	// Relative, so the playlist points back through whatever path it was served
	// under without being told what that path is.
	// Segments are named after the file the playlist was indexed from, which
	// is not the rung asked for when that rung is gone (rungFor): byte ranges
	// of one file are never asked of another under a shared name.
	name := kind
	if strings.HasPrefix(kind, "video-") {
		name = videoTrackName(track)
	}
	if v := fileVersion(track.URL); v != "" {
		name += "?v=" + v
	}
	writePlaylist(w, domain.MediaPlaylist(indexed, name))
}

// probeAll starts reading the head of the audio and of every rung a master
// playlist asked with maxHeight offers, at once, so that each media playlist
// finds its own already on the way. Asked on every master playlist: a probe
// already running is not started again.
//
// Without a ceiling (the gateway's warm-up, a desktop) it stops at 1080p, the
// television's. A rung above that (a 2160p AV1 file) is probed only when it is
// asked for.
func (h *Handler) probeAll(tracks domain.MediaTracks, maxHeight int32) {
	if maxHeight <= 0 {
		maxHeight = 1080
	}
	h.heads.start(tracks.Audio.URL)
	for _, v := range cappedRenditions(tracks.Videos, maxHeight) {
		h.heads.start(v.URL)
	}
}

// resolveAgain replaces a resolve one of whose URLs was refused, with one whose
// every URL has served. Every re-resolve after a refusal comes here: a probe's,
// a segment's and a speaker's. Requests that arrive together share one run, and
// a request that arrives after another has already replaced the URL it holds
// takes the replacement rather than resolving a third time.
func (h *Handler) resolveAgain(
	ctx context.Context, videoID, key string, resolver TrackResolver, sourceURL, refusedURL string,
) (domain.MediaTracks, error) {
	shared, err, _ := h.resolving.Do(key+"|again", func() (any, error) {
		if current, ok := h.hls.get(key); ok && !holdsURL(current, refusedURL) {
			return current, nil
		}
		// The refused entry stays in the cache until its replacement is in.
		// Dropped, a request arriving meanwhile would miss the cache and start
		// a resolve of its own, unverified, which could land after this one
		// and put the refused URL back.
		runCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), resolveTimeout)
		defer cancel()
		fresh, err := resolver.ResolveTracks(runCtx, sourceURL, hlsMaxHeight)
		if err != nil {
			return domain.MediaTracks{}, err
		}
		h.logger.Info("hls tracks resolved again", "video", videoID)
		h.hls.put(key, fresh)
		return fresh, nil
	})
	if err != nil {
		return domain.MediaTracks{}, err
	}
	return shared.(domain.MediaTracks), nil
}

func holdsURL(tracks domain.MediaTracks, u string) bool {
	if tracks.Audio.URL == u {
		return true
	}
	for _, v := range tracks.Videos {
		if v.URL == u {
			return true
		}
	}
	return false
}

// proxyTrackBytes serves the byte range the player asked for.
//
// The range is the player's, taken from the playlist this handler wrote, so it
// is already exact. It is bounded anyway: an open-ended request is what
// googlevideo answers with a redirect to a host that then refuses, and a
// playlist is not the only thing that can put a request here.
func (h *Handler) proxyTrackBytes(
	w http.ResponseWriter, r *http.Request, videoID, key string, tracks domain.MediaTracks, kind string,
	resolver TrackResolver, sourceURL string,
) {
	version := r.URL.Query().Get("v")
	track, ok := segmentTrack(w, tracks, kind, version)
	if !ok {
		return
	}

	start, end, whole, ok := segmentRange(r)
	if !ok {
		http.Error(w, "a range is required", http.StatusRequestedRangeNotSatisfiable)
		return
	}

	if head, ok := h.heads.within(r.Context(), track.URL, start, end); ok {
		serveFromHead(w, head, start, end, whole)
		return
	}
	body, status, header, err := openRange(r.Context(), track.URL, start, end)

	// A refused segment is almost always a signed URL that has expired: the
	// cache holds it until shortly before its `expire` (tracksExpireAt), and a
	// sitting can outlast that.
	//
	// Only the playlist path used to drop the entry, and a playlist is fetched
	// once at the start — so a URL that died halfway through a video broke every
	// remaining segment until the cache aged out, with the player reporting
	// nothing but a stream that stopped. Nothing re-resolved, because nothing
	// asked for the playlist again.
	//
	// Once, deliberately. A second refusal is a real answer — the wave §4
	// documents refuses everything from this address for a few minutes — and
	// asking a third time only adds to whatever count upstream is keeping.
	if refusedUpstream(err) && (h.hls.replaced(key, track.URL) || h.hls.mayResolve(key, resolveCooldown)) {
		h.logger.Warn("hls segment refused, resolving again",
			"video", videoID, "kind", kind, "error", err)
		fresh, resolveErr := h.resolveAgain(r.Context(), videoID, key, resolver, sourceURL, track.URL)
		if resolveErr != nil {
			h.logger.Warn("resolve hls tracks again", "video", videoID, "error", resolveErr)
			http.Error(w, "cannot read media", http.StatusBadGateway)
			return
		}
		if track, ok = segmentTrack(w, fresh, kind, version); !ok {
			return
		}
		body, status, header, err = openRange(r.Context(), track.URL, start, end)
	}

	if err != nil {
		// A request the client abandoned is not a fault. hls.js cancels segment
		// fetches routinely — on a seek, on a quality change, on tearing down —
		// and answering those with a 502 filled the log with alarming lines
		// about a player that was working perfectly.
		if r.Context().Err() != nil {
			return
		}
		h.logger.Warn("hls segment", "video", videoID, "kind", kind, "error", err)
		http.Error(w, "cannot read media", http.StatusBadGateway)
		return
	}
	defer func() { _ = body.Close() }()

	copied := []string{"Content-Type", "Content-Length", "Content-Range"}
	if whole {
		copied, status = copied[:2], http.StatusOK
	}
	for _, name := range copied {
		if v := header.Get(name); v != "" {
			w.Header().Set(name, v)
		}
	}
	w.Header().Set("Accept-Ranges", "bytes")
	w.WriteHeader(status)
	_, _ = io.Copy(w, body)
}

// segmentTrack is the track a segment is cut from, or the refusal it answers
// with when there is none.
//
// The byte ranges in a playlist belong to the file it was indexed from. When
// the resolve now held names another file, or no such rung, the player is told
// the playlist is gone (410) and opens it again; cutting the new file at the
// old offsets would answer 200 with bytes that decode to nothing.
func segmentTrack(w http.ResponseWriter, tracks domain.MediaTracks, kind, version string) (domain.MediaTrack, bool) {
	track, ok := trackOf(tracks, kind)
	switch {
	case version != "" && (!ok || fileVersion(track.URL) != version):
		http.Error(w, "the file behind this playlist was replaced", http.StatusGone)
		return domain.MediaTrack{}, false
	case !ok:
		http.Error(w, "unknown track", http.StatusNotFound)
		return domain.MediaTrack{}, false
	}
	return track, true
}

// fileVersion names the file a googlevideo URL points at, whatever host and
// signature it came with: the format, and when YouTube wrote it (`lmt`). Empty
// when the URL does not say.
func fileVersion(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	q := u.Query()
	if q.Get("lmt") == "" {
		return ""
	}
	return url.QueryEscape(q.Get("itag") + "-" + q.Get("lmt"))
}

// segmentRange is the bytes a segment request asks for: the range its URL
// names (`?bytes=`, as MediaPlaylist writes it), which is then the whole of
// what was asked for, or else its Range header, which a playlist written
// before the range moved into the URL still sends.
func segmentRange(r *http.Request) (start, end int64, whole, ok bool) {
	if q := r.URL.Query().Get("bytes"); q != "" {
		start, end, ok = parseByteRange("bytes=" + q)
		return start, end, true, ok
	}
	start, end, ok = parseByteRange(r.Header.Get("Range"))
	return start, end, false, ok
}

// serveFromHead answers a range the probe already read, as upstream would have,
// or as a whole resource when the range was the URL's.
func serveFromHead(w http.ResponseWriter, head trackHead, start, end int64, whole bool) {
	if head.contentType != "" {
		w.Header().Set("Content-Type", head.contentType)
	}
	w.Header().Set("Content-Length", strconv.FormatInt(end-start+1, 10))
	w.Header().Set("Accept-Ranges", "bytes")
	if whole {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(head.bytes[start : end+1])
		return
	}
	size := "*"
	if head.size > 0 {
		size = strconv.FormatInt(head.size, 10)
	}
	w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%s", start, end, size))
	w.WriteHeader(http.StatusPartialContent)
	_, _ = w.Write(head.bytes[start : end+1])
}

// One client for both, with redirects followed: googlevideo hands a reader to
// the CDN host that actually holds the bytes, and refusing to follow that is
// how a working URL gets mistaken for a dead one (see ytdlp/verify.go).
var hlsClient = &http.Client{Timeout: 60 * time.Second}

func openRange(ctx context.Context, url string, start, end int64) (io.ReadCloser, int, http.Header, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, 0, nil, err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, end))
	resp, err := hlsClient.Do(req)
	if err != nil {
		return nil, 0, nil, err
	}
	if resp.StatusCode >= http.StatusBadRequest {
		_ = resp.Body.Close()
		// The status travels with the error rather than being flattened into
		// its text. A refusal and a genuine fault arrive the same way here — a
		// successful round trip carrying bad news — and only the caller knows
		// that one of them is worth a fresh URL.
		return nil, 0, nil, upstreamStatus{code: resp.StatusCode}
	}
	return resp.Body, resp.StatusCode, resp.Header, nil
}

func fetchRange(ctx context.Context, url string, start, end int64) ([]byte, error) {
	body, _, _, err := openRange(ctx, url, start, end)
	if err != nil {
		return nil, err
	}
	defer func() { _ = body.Close() }()
	return io.ReadAll(body)
}

// trackOf resolves a playlist name to the track it stands for.
//
// "audio" is the shared sound. A video rung is named by its height —
// "video-1080", "video-720" — because the master playlist has to point at each
// one separately and the name is the only thing carrying which. Bare "video" is
// still accepted and means the best rung: a player that fetched a master
// playlist written before the ladder existed is still holding that URL.
func trackOf(tracks domain.MediaTracks, kind string) (domain.MediaTrack, bool) {
	if kind == "audio" {
		return tracks.Audio, true
	}
	if kind == "video" {
		best := tracks.Best()
		return best, best.URL != ""
	}
	height, ok := strings.CutPrefix(kind, "video-")
	if !ok {
		return domain.MediaTrack{}, false
	}
	want, err := strconv.Atoi(height)
	if err != nil {
		return domain.MediaTrack{}, false
	}
	for _, v := range tracks.Videos {
		if v.Height == want {
			return v, true
		}
	}
	return domain.MediaTrack{}, false
}

// rungFor is the track a media playlist for kind is written from: trackOf's,
// or the nearest rung when that height is gone. A master playlist offered it
// from one resolve, and a refusal can replace that resolve with one whose
// ladder differs. The tallest below it, else the shortest above.
func rungFor(tracks domain.MediaTracks, kind string) (domain.MediaTrack, bool) {
	if track, ok := trackOf(tracks, kind); ok {
		return track, true
	}
	height, ok := strings.CutPrefix(kind, "video-")
	if !ok {
		return domain.MediaTrack{}, false
	}
	want, err := strconv.Atoi(height)
	if err != nil {
		return domain.MediaTrack{}, false
	}
	var below, above domain.MediaTrack
	for _, v := range tracks.Videos {
		switch {
		case v.Height < want && v.Height > below.Height:
			below = v
		case v.Height > want && (above.URL == "" || v.Height < above.Height):
			above = v
		}
	}
	if below.URL != "" {
		return below, true
	}
	return above, above.URL != ""
}

// videoTrackName is the other direction, and the two must agree: this is what
// the master playlist writes and `trackOf` reads back.
func videoTrackName(t domain.MediaTrack) string {
	return "video-" + strconv.Itoa(t.Height)
}

func writePlaylist(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, body)
}

// parseByteRange reads "bytes=start-end", and only that shape.
//
// An open-ended or absent range is refused rather than widened to the whole
// file: every request this route serves comes from a playlist that named an
// exact range, so anything else is a caller that has not read the playlist.
func parseByteRange(header string) (start, end int64, ok bool) {
	spec, found := strings.CutPrefix(strings.TrimSpace(header), "bytes=")
	if !found {
		return 0, 0, false
	}
	from, to, found := strings.Cut(spec, "-")
	if !found || from == "" || to == "" {
		return 0, 0, false
	}
	start, err := strconv.ParseInt(strings.TrimSpace(from), 10, 64)
	if err != nil {
		return 0, 0, false
	}
	end, err = strconv.ParseInt(strings.TrimSpace(to), 10, 64)
	if err != nil || end < start {
		return 0, 0, false
	}
	return start, end, true
}

// upstreamStatus is a status googlevideo answered with, kept as a value so the
// caller can tell a refusal from a fault.
type upstreamStatus struct{ code int }

func (e upstreamStatus) Error() string { return fmt.Sprintf("upstream answered %d", e.code) }

// refusedUpstream reports whether googlevideo turned this request away in a way
// a freshly resolved URL might answer.
//
// 403 is the refusal §4 is about and by far the common one; 401 and 410 mean
// the same thing here — the URL is no longer good.
//
// 5xx joins them on measurement rather than on principle. Observed while
// watching through the app: `upstream answered 500` on a segment, which reached
// the browser as a 502, stalled hls.js and paused the picture mid-video. A
// fresh URL is usually on a different CDN host, which is exactly what a 500
// from one host wants. Not free — see resolveCooldown — but a stall that fixes
// itself only when the viewer reloads is not free either.
//
// 404 is a file YouTube has written again. It does so for a young upload,
// within hours of publishing, and the URLs of the old file then answer 404 for
// some of their ranges until they expire (ZAR4DpkabIg, 2026-12-24: 38 of them
// in forty minutes, and a reload read the same cached resolve). The new file's
// ranges are not the old one's, which segmentTrack sees to.
//
// Deliberately not 416: that is about what was asked for rather than about the
// URL, and re-resolving would ask again identically.
func refusedUpstream(err error) bool {
	var status upstreamStatus
	if !errors.As(err, &status) {
		return false
	}
	return status.code == http.StatusUnauthorized ||
		status.code == http.StatusForbidden ||
		status.code == http.StatusNotFound ||
		status.code == http.StatusGone ||
		status.code >= http.StatusInternalServerError
}

// How long after a re-resolve another one is refused, per video.
//
// A player fetches a segment every few seconds, and a bad minute upstream
// refuses all of them. Without this, each failing segment would start its own
// yt-dlp process — a resolve per segment, against the address §8 risk 6 counts,
// at the exact moment upstream is already unhappy. One re-resolve serves every
// request that follows it, because they all read the same cache.
const resolveCooldown = 15 * time.Second

// How long a shared resolve may run. It is detached from the request that
// started it, so without a bound a hung yt-dlp would hold every later request
// for this video behind it for as long as the process lived.
const resolveTimeout = 90 * time.Second
