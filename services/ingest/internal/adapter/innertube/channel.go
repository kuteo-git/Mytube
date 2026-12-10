package innertube

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/lucnguyen/local-youtube/services/ingest/internal/domain"
)

const (
	browseEndpoint  = "https://www.youtube.com/youtubei/v1/browse"
	resolveEndpoint = "https://www.youtube.com/youtubei/v1/navigation/resolve_url"
	// Selects a channel's Videos tab. Everything else about ordering and paging
	// comes from tokens YouTube hands back, so this is the only encoded blob the
	// code has to know.
	videosTabParams = "EgZ2aWRlb3PyBgQKAjoA"
	// Selects a channel's Playlists tab. The same kind of blob as videosTabParams
	// and chosen the same way: paging continues on tokens YouTube returns.
	playlistsTabParams = "EglwbGF5bGlzdHPyBgQKAkIA"
)

// channelPage is the raw shape collected while walking the response, before it
// is turned into the domain type.
//
// Sort tokens are read out of the response rather than constructed: YouTube
// ships the Latest/Popular/Oldest chips with their own continuation tokens, so
// sorting never depends on guessing an encoded parameter that could change.
type channelPage struct {
	videos        []domain.ExternalVideo
	sortOrder     []string
	sortTokens    map[string]string
	nextPageToken string
	avatarURL     string
}

type browseRequest struct {
	BrowseID     string      `json:"browseId,omitempty"`
	Params       string      `json:"params,omitempty"`
	Continuation string      `json:"continuation,omitempty"`
	Context      nextContext `json:"context"`
}

type resolveRequest struct {
	URL     string      `json:"url"`
	Context nextContext `json:"context"`
}

func webContext() nextContext {
	return nextContext{Client: nextClient{
		ClientName:    clientName,
		ClientVersion: clientVersion,
		Hl:            "en",
		Gl:            "US",
	}}
}

func (c *Client) post(ctx context.Context, endpoint string, payload any) (map[string]any, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Youtube-Client-Name", "1")
	req.Header.Set("X-Youtube-Client-Version", clientVersion)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("innertube %s: status %d", endpoint, resp.StatusCode)
	}

	var decoded map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&decoded); err != nil {
		return nil, err
	}
	return decoded, nil
}

// ResolveChannelID turns a handle ("@mkbhd") into the UC… id that browse needs.
// A value that is already a channel id is returned untouched.
func (c *Client) ResolveChannelID(ctx context.Context, channel string) (string, error) {
	if strings.HasPrefix(channel, "UC") {
		return channel, nil
	}

	handle := channel
	if !strings.HasPrefix(handle, "@") {
		handle = "@" + handle
	}

	decoded, err := c.post(ctx, c.resolveURL, resolveRequest{
		URL:     "https://www.youtube.com/" + handle,
		Context: webContext(),
	})
	if err != nil {
		return "", err
	}

	if id, ok := findString(decoded, "browseId"); ok && strings.HasPrefix(id, "UC") {
		return id, nil
	}
	return "", fmt.Errorf("innertube: could not resolve %q to a channel id", channel)
}

// ChannelUploads lists a channel's videos. An empty pageToken starts at the
// Videos tab in YouTube's default order; any token — a sort chip's or the next
// page's — continues from there.
func (c *Client) ChannelUploads(ctx context.Context, browseID, pageToken string) (domain.ChannelUploads, error) {
	payload := browseRequest{Context: webContext()}
	if pageToken == "" {
		payload.BrowseID = browseID
		payload.Params = videosTabParams
	} else {
		payload.Continuation = pageToken
	}

	decoded, err := c.post(ctx, c.browseURL, payload)
	if err != nil {
		return domain.ChannelUploads{}, err
	}

	page := channelPage{sortTokens: map[string]string{}}
	collectChannelPage(decoded, &page)
	collectAvatar(decoded, &page)

	out := domain.ChannelUploads{
		Videos:        page.videos,
		NextPageToken: page.nextPageToken,
		AvatarURL:     page.avatarURL,
	}
	// Preserve YouTube's own chip order rather than a map's iteration order, so
	// the control does not reshuffle itself between requests.
	for _, label := range page.sortOrder {
		out.SortOptions = append(out.SortOptions, domain.SortOption{
			Label: label,
			Token: page.sortTokens[label],
		})
	}
	return out, nil
}

// playlistPage is the raw shape collected while walking a Playlists-tab
// response, before it is turned into the domain type.
type playlistPage struct {
	playlists     []domain.ChannelPlaylist
	nextPageToken string
}

// ChannelPlaylists lists the playlists a channel published. An empty pageToken
// starts at the Playlists tab; a token continues from the previous page.
//
// There is no flat fallback: a channel's playlists are only reachable through
// the browse API, so a failure here is a failure, not a cue to try something
// cheaper. The caller treats it as "no playlists".
func (c *Client) ChannelPlaylists(ctx context.Context, browseID, pageToken string) (domain.ChannelPlaylists, error) {
	payload := browseRequest{Context: webContext()}
	if pageToken == "" {
		payload.BrowseID = browseID
		payload.Params = playlistsTabParams
	} else {
		payload.Continuation = pageToken
	}

	decoded, err := c.post(ctx, c.browseURL, payload)
	if err != nil {
		return domain.ChannelPlaylists{}, err
	}

	page := playlistPage{}
	collectChannelPlaylists(decoded, &page)
	return domain.ChannelPlaylists{
		Playlists:     page.playlists,
		NextPageToken: page.nextPageToken,
	}, nil
}

// PlaylistVideos lists the videos inside one playlist. An empty pageToken starts
// at the first page; a token continues from the previous page.
//
// The browse id for a playlist is the playlist id with a "VL" prefix. The
// videos arrive as the same lockups a channel's uploads do, so this reuses
// collectChannelPage and only adds the playlist's own title, which the uploads
// path has no use for.
func (c *Client) PlaylistVideos(ctx context.Context, playlistID, pageToken string) (domain.PlaylistVideos, error) {
	payload := browseRequest{Context: webContext()}
	if pageToken == "" {
		payload.BrowseID = "VL" + playlistID
	} else {
		payload.Continuation = pageToken
	}

	decoded, err := c.post(ctx, c.browseURL, payload)
	if err != nil {
		return domain.PlaylistVideos{}, err
	}

	page := channelPage{sortTokens: map[string]string{}}
	collectChannelPage(decoded, &page)
	return domain.PlaylistVideos{
		Title:         playlistHeaderTitle(decoded),
		Videos:        page.videos,
		NextPageToken: page.nextPageToken,
	}, nil
}

// collectChannelPlaylists walks a Playlists-tab response once, picking up the
// playlist cards and the next page's token. Searched by key rather than by an
// asserted path, for the same reason collectChannelPage is: the shape is
// undocumented and deeply nested.
func collectChannelPlaylists(node any, page *playlistPage) {
	switch v := node.(type) {
	case map[string]any:
		if lockup, ok := v["lockupViewModel"].(map[string]any); ok {
			if playlist, ok := parsePlaylistLockup(lockup); ok {
				page.playlists = append(page.playlists, playlist)
			}
		}
		if cont, ok := v["continuationItemRenderer"].(map[string]any); ok {
			if token, ok := stringAt(cont, "continuationEndpoint", "continuationCommand", "token"); ok {
				page.nextPageToken = token
			}
		}
		for _, child := range v {
			collectChannelPlaylists(child, page)
		}
	case []any:
		for _, child := range v {
			collectChannelPlaylists(child, page)
		}
	}
}

// parsePlaylistLockup reads one playlist card. Like parseLockup, the title sits
// at a known path rather than being searched for, because the card embeds a
// context menu whose entries carry their own "content" fields.
func parsePlaylistLockup(lockup map[string]any) (domain.ChannelPlaylist, bool) {
	if t, _ := lockup["contentType"].(string); t != "LOCKUP_CONTENT_TYPE_PLAYLIST" {
		return domain.ChannelPlaylist{}, false
	}
	id, _ := lockup["contentId"].(string)
	if id == "" {
		return domain.ChannelPlaylist{}, false
	}

	playlist := domain.ChannelPlaylist{ID: id}
	if title, ok := stringAt(lockup, "metadata", "lockupMetadataViewModel", "title", "content"); ok {
		playlist.Title = title
	}
	if url, ok := largestThumbnail(lockup); ok {
		playlist.ThumbnailURL = url
	}
	playlist.VideoCount = playlistVideoCount(lockup)
	return playlist, true
}

var playlistCount = regexp.MustCompile(`([\d,]+)\s+video`)

// playlistVideoCount reads the "6 videos" badge overlaid on the card's
// thumbnail. Walked rather than path-asserted because the badge sits several
// view-models deep and alongside unrelated badges; a count that cannot be read
// is zero.
func playlistVideoCount(lockup map[string]any) int32 {
	var found int32
	var walk func(any)
	walk = func(node any) {
		switch v := node.(type) {
		case map[string]any:
			if badge, ok := v["thumbnailBadgeViewModel"].(map[string]any); ok {
				if text, ok := badge["text"].(string); ok {
					if n := parsePlaylistCount(text); n > 0 && found == 0 {
						found = n
					}
				}
			}
			for _, child := range v {
				walk(child)
			}
		case []any:
			for _, child := range v {
				walk(child)
			}
		}
	}
	walk(lockup["contentImage"])
	return found
}

// parsePlaylistCount reads "6 videos" and "1,024 videos". A badge that is not a
// video count (a duration, "LIVE", "Updated today") yields zero.
func parsePlaylistCount(text string) int32 {
	m := playlistCount.FindStringSubmatch(text)
	if m == nil {
		return 0
	}
	n, err := strconv.Atoi(strings.ReplaceAll(m[1], ",", ""))
	if err != nil {
		return 0
	}
	return int32(n)
}

// playlistHeaderTitle reads a playlist's own title from the page header. Empty
// on a continuation page, which carries no header at all.
func playlistHeaderTitle(node any) string {
	if title, ok := stringAt(node, "header", "pageHeaderRenderer", "pageTitle"); ok {
		return title
	}
	// The web client ships the title through a pageHeaderViewModel whose own
	// path varies; a scoped search for its dynamic text is steadier than an
	// asserted path, and the header is the only pageHeaderViewModel in the tree.
	if found := findHeaderTitle(node); found != "" {
		return found
	}
	return ""
}

func findHeaderTitle(node any) string {
	switch v := node.(type) {
	case map[string]any:
		if header, ok := v["pageHeaderViewModel"].(map[string]any); ok {
			if title, ok := stringAt(header, "title", "dynamicTextViewModel", "text", "content"); ok {
				return title
			}
		}
		for _, child := range v {
			if found := findHeaderTitle(child); found != "" {
				return found
			}
		}
	case []any:
		for _, child := range v {
			if found := findHeaderTitle(child); found != "" {
				return found
			}
		}
	}
	return ""
}

// collectChannelPage walks the response once, picking up the three things worth
// having: the videos, the sort chips, and the token for the next page. The shape
// is undocumented and deeply nested, so this searches by key rather than
// asserting a path that a redesign would silently break.
// collectAvatar picks the channel picture out of the same response.
//
// It is already here — the header carries it — and taking it costs nothing,
// which matters because artwork is otherwise only fetched for the sixty-three
// channels named in topics.yaml. Everything arriving through search, feed
// expansion or a video being opened had no picture at all: 63 of 288 channels
// had one.
//
// The largest source wins, and the URL is stored rather than downloaded. That
// is the same trade already made for video thumbnails: fetching an image for
// every channel would cost more disk than it is worth, and these are served
// straight from Google.
func collectAvatar(node any, page *channelPage) {
	switch value := node.(type) {
	case map[string]any:
		if avatar, ok := value["avatarViewModel"].(map[string]any); ok {
			if image, ok := avatar["image"].(map[string]any); ok {
				if sources, ok := image["sources"].([]any); ok && len(sources) > 0 {
					if last, ok := sources[len(sources)-1].(map[string]any); ok {
						if url, ok := last["url"].(string); ok && url != "" && page.avatarURL == "" {
							page.avatarURL = url
						}
					}
				}
			}
		}
		for _, child := range value {
			collectAvatar(child, page)
		}
	case []any:
		for _, child := range value {
			collectAvatar(child, page)
		}
	}
}

func collectChannelPage(node any, page *channelPage) {
	switch v := node.(type) {
	case map[string]any:
		if lockup, ok := v["lockupViewModel"].(map[string]any); ok {
			if video, ok := parseLockup(lockup); ok {
				page.videos = append(page.videos, video)
			}
		}
		if chip, ok := v["chipViewModel"].(map[string]any); ok {
			label, _ := chip["text"].(string)
			token, hasToken := stringAt(chip,
				"tapCommand", "innertubeCommand", "continuationCommand", "token")
			if hasToken && label != "" {
				if _, seen := page.sortTokens[label]; !seen {
					page.sortOrder = append(page.sortOrder, label)
				}
				page.sortTokens[label] = token
			}
		}
		if cont, ok := v["continuationItemRenderer"].(map[string]any); ok {
			if token, ok := stringAt(cont, "continuationEndpoint", "continuationCommand", "token"); ok {
				page.nextPageToken = token
			}
		}
		for _, child := range v {
			collectChannelPage(child, page)
		}
	case []any:
		for _, child := range v {
			collectChannelPage(child, page)
		}
	}
}

func parseLockup(lockup map[string]any) (domain.ExternalVideo, bool) {
	if t, _ := lockup["contentType"].(string); t != "LOCKUP_CONTENT_TYPE_VIDEO" {
		return domain.ExternalVideo{}, false
	}
	id, _ := lockup["contentId"].(string)
	if id == "" {
		return domain.ExternalVideo{}, false
	}

	video := domain.ExternalVideo{
		ID:        id,
		SourceURL: "https://www.youtube.com/watch?v=" + id,
	}

	// Walked by an exact path, not searched for. Each lockup embeds a whole
	// context menu whose entries also have "content" fields ("Add to queue",
	// "Save to Watch later"), and Go randomises map iteration order — so a
	// search finds one of those instead of the title, at random.
	if title, ok := stringAt(lockup, "metadata", "lockupMetadataViewModel", "title", "content"); ok {
		video.Title = title
	}

	// The metadata row is a list of free-text parts — "Marques Brownlee",
	// "1.5M views" and "21 hours ago" — in whichever order and quantity the
	// client decided on. Classifying by content rather than position is what
	// keeps this working when a row omits one of them: a channel's own Videos
	// tab drops the uploader (you are already on the channel), while a playlist
	// keeps it, because a playlist mixes channels and the name is the only way
	// to tell whose video a card is.
	for _, part := range metadataParts(lockup) {
		switch {
		case strings.Contains(part, "view"):
			video.ViewCount = parseCompactCount(part)
		case strings.Contains(part, "ago"):
			video.PublishedAt = parseRelativeTime(part, time.Now())
		case video.ChannelName != "" && bareCount.MatchString(part):
			// The watch page's panel draws its count beside a play icon and
			// drops the word: "34K". Only after the uploader's name, so a
			// channel called "1975" on a row that omits the name is not read
			// as a number.
			video.ViewCount = parseCompactCount(part)
		case video.ChannelName == "":
			// Neither a count nor a date: the uploader's name. Taken only once,
			// so a stray trailing part cannot overwrite it.
			video.ChannelName = part
		}
	}

	if url, ok := largestThumbnail(lockup); ok {
		video.ThumbnailURL = url
	}
	// The uploader's id, from the avatar beside the title. Only the watch
	// page's panel draws one; a channel's own pages know their channel already.
	if id, ok := stringAt(lockup, "metadata", "lockupMetadataViewModel", "image", "decoratedAvatarViewModel",
		"rendererContext", "commandContext", "onTap", "innertubeCommand", "browseEndpoint", "browseId"); ok {
		video.ChannelID = id
	}
	if d, ok := badgeDuration(lockup); ok {
		video.DurationSeconds = d
	}
	return video, true
}

// metadataParts reads the "1.5M views • 21 hours ago" row.
//
// Reached by an exact path for the same reason the title is: the surrounding
// context menu carries its own text fields, and a search would return those
// instead on some runs and not others.
func metadataParts(lockup map[string]any) []string {
	node, ok := valueAt(lockup,
		"metadata", "lockupMetadataViewModel", "metadata", "contentMetadataViewModel", "metadataRows")
	if !ok {
		return nil
	}
	rows, ok := node.([]any)
	if !ok {
		return nil
	}

	var out []string
	for _, row := range rows {
		parts, ok := valueAt(row, "metadataParts")
		if !ok {
			continue
		}
		list, ok := parts.([]any)
		if !ok {
			continue
		}
		for _, p := range list {
			if text, ok := stringAt(p, "text", "content"); ok {
				out = append(out, text)
			}
		}
	}
	return out
}

func largestThumbnail(lockup map[string]any) (string, bool) {
	image, ok := lockup["contentImage"].(map[string]any)
	if !ok {
		return "", false
	}

	best, bestWidth := "", -1.0
	var walk func(any)
	walk = func(node any) {
		switch v := node.(type) {
		case map[string]any:
			url, hasURL := v["url"].(string)
			width, hasWidth := v["width"].(float64)
			if hasURL && hasWidth && width > bestWidth {
				best, bestWidth = url, width
			}
			for _, child := range v {
				walk(child)
			}
		case []any:
			for _, child := range v {
				walk(child)
			}
		}
	}
	walk(image)
	return best, best != ""
}

func badgeDuration(lockup map[string]any) (int32, bool) {
	var found int32
	var walk func(any)
	walk = func(node any) {
		switch v := node.(type) {
		case map[string]any:
			if badge, ok := v["thumbnailBadgeViewModel"].(map[string]any); ok {
				if text, ok := badge["text"].(string); ok {
					if d := parseDuration(text); d > 0 && found == 0 {
						found = d
					}
				}
			}
			for _, child := range v {
				walk(child)
			}
		case []any:
			for _, child := range v {
				walk(child)
			}
		}
	}
	walk(lockup["contentImage"])
	return found, found > 0
}

// valueAt walks an exact path and returns whatever is there.
func valueAt(node any, path ...string) (any, bool) {
	current := node
	for _, key := range path {
		m, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		current, ok = m[key]
		if !ok {
			return nil, false
		}
	}
	return current, true
}

// stringAt reads a string down an exact path. Use this wherever the value has a
// known home: a search would pick an arbitrary same-named field out of the
// surrounding menus and overlays, and pick a different one on the next run.
func stringAt(node any, path ...string) (string, bool) {
	value, ok := valueAt(node, path...)
	if !ok {
		return "", false
	}
	s, ok := value.(string)
	return s, ok && s != ""
}

// findString returns the first string value stored under key anywhere in node.
func findString(node any, key string) (string, bool) {
	switch v := node.(type) {
	case map[string]any:
		if s, ok := v[key].(string); ok && s != "" {
			return s, true
		}
		for _, child := range v {
			if s, ok := findString(child, key); ok {
				return s, true
			}
		}
	case []any:
		for _, child := range v {
			if s, ok := findString(child, key); ok {
				return s, true
			}
		}
	}
	return "", false
}

var compactCount = regexp.MustCompile(`([\d.,]+)\s*([KMB]?)`)

// parseCompactCount reads "1.5M views" and "12,345 views". A view count that
// cannot be read becomes zero, which the UI renders as "no count" rather than
// as the lie that the video has never been watched.
func parseCompactCount(text string) int64 {
	m := compactCount.FindStringSubmatch(strings.ToUpper(text))
	if m == nil {
		return 0
	}

	digits := strings.ReplaceAll(m[1], ",", "")
	value, err := strconv.ParseFloat(digits, 64)
	if err != nil {
		return 0
	}

	switch m[2] {
	case "K":
		value *= 1_000
	case "M":
		value *= 1_000_000
	case "B":
		value *= 1_000_000_000
	}
	return int64(value)
}

var bareCount = regexp.MustCompile(`^[\d.,]+[KMB]?$`)

// Both spellings YouTube uses: "2 years ago" on a channel's pages and "2y ago"
// in the watch page's panel. Longer words first, so "mo" is a month and never
// "m" followed by a stray letter.
var relativeTime = regexp.MustCompile(`(\d+)\s*(second|sec|minute|min|hour|hr|day|week|wk|month|mo|year|yr|s|m|h|d|w|y)s?\s+ago`)

// parseRelativeTime turns "2 years ago" into an absolute instant.
//
// The result is approximate by nature — that is all YouTube discloses here —
// but storing an instant rather than the phrase is what keeps the display
// honest over time: "21 hours ago" saved today would still claim 21 hours
// tomorrow, whereas a timestamp re-renders itself as "2 days ago" on its own.
func parseRelativeTime(text string, now time.Time) time.Time {
	m := relativeTime.FindStringSubmatch(strings.ToLower(text))
	if m == nil {
		return time.Time{}
	}
	n, err := strconv.Atoi(m[1])
	if err != nil {
		return time.Time{}
	}

	switch m[2] {
	case "second", "sec", "s":
		return now.Add(-time.Duration(n) * time.Second)
	case "minute", "min", "m":
		return now.Add(-time.Duration(n) * time.Minute)
	case "hour", "hr", "h":
		return now.Add(-time.Duration(n) * time.Hour)
	case "day", "d":
		return now.AddDate(0, 0, -n)
	case "week", "wk", "w":
		return now.AddDate(0, 0, -7*n)
	case "month", "mo":
		return now.AddDate(0, -n, 0)
	case "year", "yr", "y":
		return now.AddDate(-n, 0, 0)
	}
	return time.Time{}
}
