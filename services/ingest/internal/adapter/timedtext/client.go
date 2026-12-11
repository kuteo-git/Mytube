// Package timedtext fetches captions the cheap way: ask once what exists, then
// download exactly one file.
//
// Why this exists beside the yt-dlp path, which already fetched captions: cost,
// measured on the endpoint that is actually refusing us. yt-dlp runs two passes
// (authored and automatic, because the two live in different places in
// YouTube's data and it cannot ask for both at once) and each pass downloads
// every language asked for. That is a full metadata extract twice over and
// **four hits on `timedtext`** per video — for `en,vi`, where one file is what
// the player ends up using.
//
// `timedtext` is rate-limited by address, hard, and separately from everything
// else: video bytes come from googlevideo on signed URLs and were never
// affected, which is why videos kept playing while captions did not. Measured
// on one evening: 70 refusals across 20 videos, and a plain yt-dlp run outside
// this app refusing identically.
//
// So: one player call lists the tracks, and one download takes the best of
// them. Vietnamese if YouTube has it — its own translation is better than ours
// — English otherwise, which the app translates itself.
package timedtext

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/lucnguyen/local-youtube/services/ingest/internal/domain"
)

// The client YouTube's own Android app identifies as.
//
// Not WEB: asked as WEB without the key and version from a real page load, the
// player answers with an empty caption list — measured, zero tracks on a video
// that plainly has them. This pair is what the widely-used Python client sends,
// and it lists the tracks reliably.
const (
	clientName    = "ANDROID"
	clientVersion = "20.10.38"
	watchURL      = "https://www.youtube.com/watch?v=%s"
	playerURL     = "https://www.youtube.com/youtubei/v1/player?key=%s"
)

// apiKey is stamped into every watch page. It is not a secret and not ours; it
// is read rather than hard-coded because YouTube rotates it.
var apiKey = regexp.MustCompile(`"INNERTUBE_API_KEY":"([^"]+)"`)

// Preference order. Vietnamese first because this household reads it and
// YouTube's own translation beats the one this app would make; English second
// because the translation pass reads it best. Anything else is taken in its
// original language (see pick).
var wanted = []string{"vi", "en"}

type Client struct {
	http   *http.Client
	root   string
	logger *slog.Logger
	// The two addresses, as fields rather than constants so a test can point
	// them at itself. Nothing else sets them: a caption fetcher that can be
	// aimed anywhere by configuration is a way to leak the library's requests
	// to somebody else's server.
	watch  string
	player string
	// listed is told what every caption fetch's listing said about the
	// language spoken — the language, nothing, or a refusal — so the fetch
	// records it for no request of its own, and a play straight after it
	// does not list again. Nil until OnListed.
	listed func(ctx context.Context, videoID, language string, refused bool)
}

// OnListed has every caption fetch report what its listing said about the
// language spoken in the video.
func (c *Client) OnListed(listed func(ctx context.Context, videoID, language string, refused bool)) {
	c.listed = listed
}

// SpokenLanguage asks YouTube which language is spoken in a video: one
// listing, the same one a caption fetch begins with, and no download. Empty
// when it has no automatic captions; refused when the endpoint said no.
// Recorded by the caller, not through [Client.OnListed].
func (c *Client) SpokenLanguage(ctx context.Context, videoID string) (language string, refused bool, err error) {
	l, err := c.list(ctx, videoID)
	if err != nil {
		return "", errors.Is(err, errRefused), err
	}
	return l.spoken, false, nil
}

// spokenOf is the language spoken in a listed video: the language of
// YouTube's automatic captions, which it makes from the sound, where an
// uploaded track is only the language somebody wrote. A dubbed video has an
// automatic track per audio track, so there it is the default audio track's
// language, which is the original. One listed (EhHvt1dhuV0): automatic en
// and vi, audio en-US.10 and vi.4, default vi.4 — and the HLS ladder's
// original audio is vi. Empty when the listing does not say.
func spokenOf(r captionRenderer) string {
	if len(r.AudioTracks) > 1 {
		if d := r.DefaultAudio; d >= 0 && d < len(r.AudioTracks) {
			id, _, _ := strings.Cut(r.AudioTracks[d].ID, ".")
			return strings.ToLower(primary(id))
		}
		return ""
	}
	for _, t := range r.Tracks {
		if t.Kind == "asr" {
			return strings.ToLower(primary(t.Lang))
		}
	}
	return ""
}

func New(root string, logger *slog.Logger) *Client {
	// A cookie jar, because the watch page sets six of them and the player call
	// is expected to carry them. Without one every request arrives as a stranger.
	// Shared for the life of the process, like a browser's.
	jar, _ := cookiejar.New(nil)
	return &Client{
		http:   &http.Client{Timeout: 30 * time.Second, Jar: jar},
		root:   root,
		logger: logger,
		watch:  watchURL,
		player: playerURL,
	}
}

// errRefused is upstream turning this address away, as distinct from a video
// having no captions. The two look identical from the outside and want opposite
// responses: one is worth asking about again later, the other is finished.
var errRefused = errors.New("upstream refused the caption endpoint")

type captionTrack struct {
	BaseURL string `json:"baseUrl"`
	Lang    string `json:"languageCode"`
	Kind    string `json:"kind"`
	Name    struct {
		SimpleText string `json:"simpleText"`
		Runs       []struct {
			Text string `json:"text"`
		} `json:"runs"`
	} `json:"name"`
}

func (t captionTrack) label() string {
	if t.Name.SimpleText != "" {
		return t.Name.SimpleText
	}
	if len(t.Name.Runs) > 0 {
		return t.Name.Runs[0].Text
	}
	return strings.ToUpper(t.Lang)
}

type playerResponse struct {
	Captions struct {
		Renderer captionRenderer `json:"playerCaptionsTracklistRenderer"`
	} `json:"captions"`
}

type captionRenderer struct {
	Tracks []captionTrack `json:"captionTracks"`
	// A dubbed video's audio tracks ("vi.4", "en-US.10"), and the one played
	// by default, which is the original.
	AudioTracks []struct {
		ID string `json:"audioTrackId"`
	} `json:"audioTracks"`
	DefaultAudio int `json:"defaultAudioTrackIndex"`
}

// listing is what one listing says: the caption tracks, and the language
// spoken in the video, or empty when it does not say.
type listing struct {
	tracks []captionTrack
	spoken string
}

// FetchSubtitles has the same shape as the yt-dlp downloader's, so the two are
// interchangeable and a caller can try one and fall back to the other.
func (c *Client) FetchSubtitles(ctx context.Context, videoURL, videoID string, height int32) ([]domain.SubtitleTrack, bool) {
	if height <= 0 {
		height = 1080
	}
	dir := filepath.Join(c.root, videoID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, false
	}

	l, err := c.list(ctx, videoID)
	if err != nil {
		c.logger.Warn("caption list", "video", videoID, "error", err)
		if c.listed != nil {
			c.listed(ctx, videoID, "", errors.Is(err, errRefused))
		}
		return nil, errors.Is(err, errRefused)
	}
	if c.listed != nil {
		c.listed(ctx, videoID, l.spoken, false)
	}
	tracks := l.tracks
	if len(tracks) == 0 {
		// Nothing to fetch, and nothing refused us. A video with no captions is
		// a finished question, not one to come back to.
		return nil, false
	}

	best, ok := pick(tracks, l.spoken)
	if !ok {
		return nil, false
	}

	// What the one listing request bought, before the one download is spent.
	// This is the whole claim of this package — ask once, take one — and it is
	// the line that shows it happening rather than yt-dlp's four.
	c.logger.Info("caption tracks",
		"video", videoID, "offered", languages(tracks), "taking", best.Lang)

	vtt, err := c.download(ctx, best.BaseURL)
	if err != nil {
		c.logger.Warn("caption download", "video", videoID, "lang", best.Lang, "error", err)
		return nil, errors.Is(err, errRefused)
	}

	// Named by the primary subtag, not by whatever YouTube called the track.
	//
	// It answers `en-US` as readily as `en`, and the web app matches subtitle
	// languages exactly — `/^(en|eng|vi|vie|vi-x-mt)$/` decides whether a track
	// becomes a row in the subtitle menu, and `desiredTrackMode` compares
	// against the literal 'vi'. A file called `1080p.mp4.en-US.vtt` would be
	// fetched, written, published, and then offered to nobody. yt-dlp
	// normalised this on the way past and the app never had to know.
	lang := primary(best.Lang)
	name := fmt.Sprintf("%dp.mp4.%s.vtt", height, lang)
	if err := os.WriteFile(filepath.Join(dir, name), vtt, 0o644); err != nil {
		c.logger.Warn("write captions", "video", videoID, "error", err)
		return nil, false
	}

	return []domain.SubtitleTrack{{
		Language: lang,
		Label:    best.label(),
		Path:     filepath.Join(videoID, name),
		// "asr" is YouTube's own word for a machine transcription.
		Generated: best.Kind == "asr",
	}}, false
}

// pick takes the first language this household reads, in preference order,
// and otherwise the original, which the app translates itself.
//
// One track, not all of them. Every extra language is another hit on the
// endpoint that is refusing us, and the player shows one caption at a time.
//
// The original rather than YouTube's translation of it: asked for English, a
// video captioned only in Spanish (XBRZRrlzwDU, 2026-12-03) left yt-dlp asking
// YouTube to machine-translate it, and that request was refused with HTTP 429
// three times in three minutes while other videos' captions landed.
func pick(tracks []captionTrack, spoken string) (captionTrack, bool) {
	for _, want := range wanted {
		for _, t := range tracks {
			// "en-US" and "en" are one language; the primary subtag decides,
			// the same rule the feed's language filter uses.
			if strings.EqualFold(primary(t.Lang), want) {
				return t, true
			}
		}
	}
	if len(tracks) == 0 {
		return captionTrack{}, false
	}
	best := tracks[0]
	for _, t := range tracks[1:] {
		if originalRank(t, spoken) > originalRank(best, spoken) {
			best = t
		}
	}
	return best, true
}

// originalRank orders the tracks of a video captioned in nothing this household
// reads: the language spoken first, and a written track before YouTube's
// transcription of the sound.
func originalRank(t captionTrack, spoken string) int {
	rank := 0
	if spoken != "" && strings.EqualFold(primary(t.Lang), primary(spoken)) {
		rank += 2
	}
	if t.Kind != "asr" {
		rank++
	}
	return rank
}

func primary(lang string) string {
	if i := strings.IndexAny(lang, "-_"); i > 0 {
		return lang[:i]
	}
	return lang
}

func languages(tracks []captionTrack) string {
	out := make([]string, 0, len(tracks))
	for _, t := range tracks {
		out = append(out, t.Lang)
	}
	return strings.Join(out, ",")
}

// list asks once what captions exist, and which language is spoken.
func (c *Client) list(ctx context.Context, videoID string) (listing, error) {
	html, err := c.get(ctx, fmt.Sprintf(c.watch, videoID))
	if err != nil {
		return listing{}, fmt.Errorf("watch page: %w", err)
	}
	m := apiKey.FindSubmatch(html)
	if m == nil {
		return listing{}, errors.New("no innertube key in the watch page")
	}

	body, _ := json.Marshal(map[string]any{
		"context": map[string]any{"client": map[string]any{
			"clientName": clientName, "clientVersion": clientVersion,
		}},
		"videoId": videoID,
	})
	raw, err := c.post(ctx, fmt.Sprintf(c.player, m[1]), body)
	if err != nil {
		return listing{}, fmt.Errorf("player: %w", err)
	}

	var p playerResponse
	if err := json.Unmarshal(raw, &p); err != nil {
		return listing{}, fmt.Errorf("player response: %w", err)
	}
	r := p.Captions.Renderer
	return listing{tracks: r.Tracks, spoken: spokenOf(r)}, nil
}

// download takes the one file, asking for WebVTT directly.
//
// `fmt=vtt` is what makes this a drop-in for the yt-dlp path: without it the
// endpoint answers in YouTube's own XML and something here would have to
// convert it, which is a second parser to keep correct for no gain.
//
// **Set, not appended, and that distinction was a live bug.** The track URLs in
// a player response already carry a format — `fmt=srv3` — and appending a second
// one leaves two `fmt` parameters in the query, of which YouTube takes the
// first. Measured on the URL from a real video: `…&fmt=srv3&fmt=vtt` answers
// `<?xml …><timedtext format="3">`, and the same URL with the single parameter
// replaced answers `WEBVTT`.
//
// What that produced was an 81 KB file called `.vtt` holding XML. Everything
// downstream did exactly what it should with it and the result was silence: the
// browser parsed zero cues, the subtitle menu listed a track that showed
// nothing, and the translation pass reported "no subtitles available" over a
// file that was plainly there. Nothing logged an error anywhere, because
// nothing had failed.
func (c *Client) download(ctx context.Context, baseURL string) ([]byte, error) {
	asked, err := withFormat(baseURL, "vtt")
	if err != nil {
		return nil, err
	}
	body, err := c.get(ctx, asked)
	if err != nil {
		return nil, err
	}
	// A file that does not begin WEBVTT is not a subtitle file, whatever it is
	// called. Refused here rather than written, because on disk it is
	// indistinguishable from a real one until somebody opens it — and the app
	// treats a file that exists as captions that arrived.
	//
	// The remote helper already refuses on the same test, for the same reason.
	if !bytes.HasPrefix(bytes.TrimSpace(body), []byte("WEBVTT")) {
		return nil, fmt.Errorf("timedtext answered with something that is not WebVTT")
	}
	return body, nil
}

// withFormat replaces the `fmt` parameter rather than adding one.
//
// Its own function so the rule can be asserted without a network. See download
// for what appending cost.
func withFormat(rawURL, format string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("timedtext url: %w", err)
	}
	q := u.Query()
	q.Set("fmt", format)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func (c *Client) get(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	return c.do(req)
}

func (c *Client) post(ctx context.Context, url string, body []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(string(body)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	return c.do(req)
}

func (c *Client) do(req *http.Request) ([]byte, error) {
	req.Header.Set("Accept-Language", "en-US")
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; local-mytube/1.0)")
	}

	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()

	// 429 is the one that matters, and it is reported as a refusal rather than
	// as an error so the retry table can hold it. 403 travels with it: on this
	// endpoint it is the same weather under a different name.
	if res.StatusCode == http.StatusTooManyRequests || res.StatusCode == http.StatusForbidden {
		return nil, fmt.Errorf("%w: %s", errRefused, res.Status)
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("upstream said %s", res.Status)
	}
	// Bounded: a caption file is tens of kilobytes and a watch page a couple of
	// megabytes. Without a limit a redirect to something enormous is this
	// process's memory.
	return io.ReadAll(io.LimitReader(res.Body, 8<<20))
}

// watchHost is the scheme and host the client is pointed at, for tests that
// need to hand it a caption URL on the same server.
func (c *Client) watchHost() string {
	if i := strings.Index(c.watch, "/watch"); i > 0 {
		return c.watch[:i]
	}
	return "https://www.youtube.com"
}
