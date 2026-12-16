package plex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ErrNotFound is Plex saying it holds no such item.
var ErrNotFound = errors.New("plex: not found")

// ErrUnauthorized is Plex refusing the token.
var ErrUnauthorized = errors.New("plex: the token was refused")

// ErrNotConfigured means no Plex server was named, so there is no film library.
var ErrNotConfigured = errors.New("plex: not configured")

// Client talks to one Plex Media Server with one token.
type Client struct {
	base  string
	token string
	// For the JSON answers, which are small and quick.
	http *http.Client
	// For what is streamed through: artwork and transcoded video. No timeout,
	// for the same reason the gateway's own stream client has none.
	stream *http.Client
	// Identifies this gateway to Plex's transcoder, which keeps sessions per
	// client.
	clientID string
	// Plex's metadata service, which answers in any language.
	provider string
}

// New returns a client, or nil when either value is empty: an unconfigured
// library is an ordinary state, not an error at startup.
func New(baseURL, token string) *Client {
	if baseURL == "" || token == "" {
		return nil
	}
	return &Client{
		base:  strings.TrimRight(baseURL, "/"),
		token: token,
		http:  &http.Client{Timeout: 15 * time.Second},
		// A connection per segment. Measured 2026-12-16 on Plex 1.43.2: once a
		// player had given up on a segment (a seek aborts the one loading),
		// the next segment asked over a kept-alive connection hung for minutes
		// (hls.js waited 241 s for 01:30:00); asked over a fresh one, or of
		// Plex directly, it came in 0.86 s.
		stream:   &http.Client{Transport: &http.Transport{DisableKeepAlives: true}},
		clientID: "mytube-gateway",
		provider: "https://metadata.provider.plex.tv",
	}
}

// Localized is an item as Plex's metadata service writes it in lang: its
// title, summary, tagline and genres. A library holds them in its own
// language only, and the household's is Vietnamese. Only a title Plex's own
// agent matched has a "plex://" GUID to ask by; any other is ErrNotFound.
func (c *Client) Localized(ctx context.Context, guid, lang string) (Item, error) {
	rest, ok := strings.CutPrefix(guid, "plex://")
	_, id, found := strings.Cut(rest, "/")
	if !ok || !found || id == "" {
		return Item{}, ErrNotFound
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.provider+"/library/metadata/"+url.PathEscape(id), nil)
	if err != nil {
		return Item{}, err
	}
	req.Header.Set("X-Plex-Language", lang)
	resp, err := c.do(c.http, req)
	if err != nil {
		return Item{}, err
	}
	defer resp.Body.Close()
	var body container
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return Item{}, err
	}
	items := parseItems(body)
	if len(items) == 0 {
		return Item{}, ErrNotFound
	}
	return items[0], nil
}

// Sections lists the movie and show libraries.
func (c *Client) Sections(ctx context.Context) ([]Section, error) {
	var out container
	if err := c.getJSON(ctx, "/library/sections", nil, &out); err != nil {
		return nil, err
	}
	return parseSections(out), nil
}

// SectionItems lists every movie, or every show, in one library.
func (c *Client) SectionItems(ctx context.Context, sectionID string) ([]Item, error) {
	return c.items(ctx, "/library/sections/"+url.PathEscape(sectionID)+"/all")
}

// Item reads one item in full: cast, ratings and every stream of its file.
func (c *Client) Item(ctx context.Context, key string) (Item, error) {
	items, err := c.items(ctx, "/library/metadata/"+url.PathEscape(key))
	if err != nil {
		return Item{}, err
	}
	if len(items) == 0 {
		return Item{}, ErrNotFound
	}
	return items[0], nil
}

// Seasons lists a show's seasons, in order.
func (c *Client) Seasons(ctx context.Context, showKey string) ([]Item, error) {
	return c.items(ctx, "/library/metadata/"+url.PathEscape(showKey)+"/children")
}

// Episodes lists every episode of a show, in order: season by season.
func (c *Client) Episodes(ctx context.Context, showKey string) ([]Item, error) {
	return c.items(ctx, "/library/metadata/"+url.PathEscape(showKey)+"/allLeaves")
}

func (c *Client) items(ctx context.Context, path string) ([]Item, error) {
	var out container
	if err := c.getJSON(ctx, path, nil, &out); err != nil {
		return nil, err
	}
	return parseItems(out), nil
}

// Image fetches a piece of artwork scaled by Plex to fit width by height. The
// caller copies the body and closes it.
func (c *Client) Image(ctx context.Context, path string, width, height int) (*http.Response, error) {
	q := url.Values{
		"url":     {path},
		"width":   {strconv.Itoa(width)},
		"height":  {strconv.Itoa(height)},
		"minSize": {"1"},
		"upscale": {"0"},
		"format":  {"jpeg"},
		"quality": {"80"},
	}
	return c.send(ctx, c.stream, http.MethodGet, "/photo/:/transcode", q)
}

// SelectAudio makes a track the file's chosen one. Plex's transcoder reads the
// audio it converts from this choice and ignores any audio named on the
// request (measured on Plex 1.43.2), so a transcode in another language has to
// set it first. The choice is the token's account's, which is also what the
// Plex app on that account opens with next time.
func (c *Client) SelectAudio(ctx context.Context, partID, streamID int) error {
	q := url.Values{"audioStreamID": {strconv.Itoa(streamID)}, "allParts": {"1"}}
	resp, err := c.send(ctx, c.http, http.MethodPut, "/library/parts/"+strconv.Itoa(partID), q)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	return nil
}

// Delete removes an item from the library and its files from the disk. Plex
// refuses it (403) unless its "Allow media deletion" setting is on.
func (c *Client) Delete(ctx context.Context, key string) error {
	resp, err := c.send(ctx, c.http, http.MethodDelete, "/library/metadata/"+key, nil)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	return nil
}

// Transcode is what a converted stream is asked for with.
type Transcode struct {
	ItemKey string
	// Session names the stream; its segments live under session/<Session>/.
	Session string
	Width   int
	Height  int
	// In kilobits a second.
	MaxBitrate int
	// CopyVideo keeps the file's own video and converts only its audio
	// (Plex's directStream). Plex copies only for a client it believes can
	// decode the codec, so a copy is declared as iOS.
	CopyVideo bool
	// HEVC tells Plex the client decodes HEVC in HLS, which is what lets it
	// copy a 4K HEVC film instead of converting it to H.264.
	HEVC bool
}

// copyClientProfile is the profile addition that makes Plex copy HEVC into
// HLS. Measured on Plex 1.43.2 (docs/films-web-plan.md, Unit 0): without it,
// every declared client got H.264.
const copyClientProfile = "append-transcode-target-codec(type=videoProfile&context=streaming&videoCodec=hevc&protocol=hls)"

func (t Transcode) query(clientID string) url.Values {
	platform, directStream := "Chrome", "0"
	if t.CopyVideo {
		platform, directStream = "iOS", "1"
	}
	q := url.Values{
		"path":                      {"/library/metadata/" + t.ItemKey},
		"mediaIndex":                {"0"},
		"partIndex":                 {"0"},
		"protocol":                  {"hls"},
		"fastSeek":                  {"1"},
		"directPlay":                {"0"},
		"directStream":              {directStream},
		"directStreamAudio":         {"0"},
		"videoResolution":           {fmt.Sprintf("%dx%d", t.Width, t.Height)},
		"maxVideoBitrate":           {strconv.Itoa(t.MaxBitrate)},
		"subtitles":                 {"none"},
		"session":                   {t.Session},
		"X-Plex-Session-Identifier": {t.Session},
		"X-Plex-Client-Identifier":  {clientID + "-" + t.Session},
		"X-Plex-Product":            {"Mytube"},
		"X-Plex-Platform":           {platform},
		"X-Plex-Device":             {"Mytube"},
	}
	if t.CopyVideo && t.HEVC {
		q.Set("X-Plex-Client-Profile-Extra", copyClientProfile)
	}
	return q
}

// StartTranscode opens a converted HLS stream and returns its master playlist.
// Plex refuses a start that was not first put to its decision endpoint ("session
// lacking decision", 400), so both are asked, in that order.
func (c *Client) StartTranscode(ctx context.Context, t Transcode) ([]byte, error) {
	q := t.query(c.clientID)
	decision, err := c.send(ctx, c.http, http.MethodGet, "/video/:/transcode/universal/decision", q)
	if err != nil {
		return nil, err
	}
	_ = decision.Body.Close()

	resp, err := c.send(ctx, c.http, http.MethodGet, "/video/:/transcode/universal/start.m3u8", q)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(resp.Body)
}

// TranscodeFile fetches a playlist or a segment of a running transcode, by its
// path under the session ("session/<id>/base/00001.ts").
func (c *Client) TranscodeFile(ctx context.Context, rest string) (*http.Response, error) {
	if !strings.HasPrefix(rest, "session/") || strings.Contains(rest, "..") {
		return nil, ErrNotFound
	}
	return c.send(ctx, c.stream, http.MethodGet, "/video/:/transcode/universal/"+rest, nil)
}

// StopTranscode ends a session so Plex stops converting ahead.
func (c *Client) StopTranscode(ctx context.Context, session string) {
	resp, err := c.send(ctx, c.http, http.MethodGet, "/video/:/transcode/universal/stop", url.Values{"session": {session}})
	if err == nil {
		_ = resp.Body.Close()
	}
}

func (c *Client) getJSON(ctx context.Context, path string, q url.Values, into any) error {
	resp, err := c.send(ctx, c.http, http.MethodGet, path, q)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return json.NewDecoder(resp.Body).Decode(into)
}

// send carries the token in a header rather than the query, so it is never
// part of a URL anybody logs.
func (c *Client) send(ctx context.Context, hc *http.Client, method, path string, q url.Values) (*http.Response, error) {
	u := c.base + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, nil)
	if err != nil {
		return nil, err
	}
	return c.do(hc, req)
}

func (c *Client) do(hc *http.Client, req *http.Request) (*http.Response, error) {
	method, path := req.Method, req.URL.Path
	req.Header.Set("X-Plex-Token", c.token)
	req.Header.Set("Accept", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	switch {
	case resp.StatusCode == http.StatusNotFound:
		_ = resp.Body.Close()
		return nil, ErrNotFound
	case resp.StatusCode == http.StatusUnauthorized:
		_ = resp.Body.Close()
		return nil, ErrUnauthorized
	case resp.StatusCode >= 300:
		_ = resp.Body.Close()
		return nil, fmt.Errorf("plex %s %s: %s", method, path, resp.Status)
	}
	return resp, nil
}
