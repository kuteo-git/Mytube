package api

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
	"github.com/lucnguyen/local-youtube/gen/go/catalog/v1/catalogv1connect"
	"github.com/lucnguyen/local-youtube/services/gateway/internal/plex"
)

// fakeLibrary is a Plex library held in memory: one movie library and one show
// library, shaped like the household's.
type fakeLibrary struct {
	mu       sync.Mutex
	sections []plex.Section
	listed   map[string][]plex.Item
	full     map[string]plex.Item
	seasons  map[string][]plex.Item
	episodes map[string][]plex.Item
	images   []string
	// Pictures Plex lists and answers 404 for.
	missing map[string]bool
	// Plex's metadata service, in English, by GUID.
	english  map[string]plex.Item
	selected [][2]int
	started  []plex.Transcode
	stopped  []string
	deleted  []string
	// Items asked for by key, so a test can count Plex's work.
	asked int
}

func (f *fakeLibrary) itemCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.asked
}

func newFakeLibrary(root string) *fakeLibrary {
	added := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	movie := func(key, title string, daysAgo int, genres ...string) plex.Item {
		return plex.Item{
			Key: key, GUID: "plex://movie/m" + key, Kind: plex.KindMovie, Title: title, Year: 2025, Released: "2025-04-25",
			Duration: 2 * time.Hour, Thumb: "/library/metadata/" + key + "/thumb/1", Art: "/library/metadata/" + key + "/art/1",
			AddedAt: added.AddDate(0, 0, -daysAgo), Genres: genres,
			Media: []plex.Media{{ID: 1, Height: 1080, Parts: []plex.Part{{ID: 100, File: root + "/movie/" + title + ".mkv", Size: 1 << 30}}}},
		}
	}
	lib := &fakeLibrary{
		sections: []plex.Section{
			{ID: "1", Kind: plex.KindMovie, Title: "Phim ảnh", Roots: []string{root + "/movie"}},
			{ID: "2", Kind: plex.KindShow, Title: "Chương trình TV", Roots: []string{root + "/tvshow"}},
		},
		listed:   map[string][]plex.Item{},
		full:     map[string]plex.Item{},
		seasons:  map[string][]plex.Item{},
		episodes: map[string][]plex.Item{},
		english:  map[string]plex.Item{},
	}
	older := movie("868", "13 Giờ", 30, "Phim Hành Động", "Phim Chiến Tranh")
	newer := movie("923", "Mật Danh: Kế Toán 2", 1, "Phim Hành Động")
	show := plex.Item{Key: "284", Kind: plex.KindShow, Title: "Trò Chơi Vương Quyền", Year: 2011,
		Thumb: "/library/metadata/284/thumb/1", Art: "/library/metadata/284/art/1", AddedAt: added.AddDate(0, 0, -60),
		Genres: []string{"Phim Chính Kịch"}, EpisodeCount: 3, Children: 2}
	ep := func(key string, season, index int, seasonKey string) plex.Item {
		return plex.Item{Key: key, Kind: plex.KindEpisode, Title: "Tập " + key, Season: season, Index: index,
			ShowKey: "284", ShowTitle: show.Title, SeasonKey: seasonKey, Duration: time.Hour,
			Thumb: "/library/metadata/" + key + "/thumb/1", AddedAt: added.AddDate(0, 0, -2),
			Media: []plex.Media{{ID: 2, Parts: []plex.Part{{ID: 200, File: root + "/tvshow/got/" + key + ".mkv", Size: 1 << 29}}}}}
	}
	lib.listed["1"] = []plex.Item{older, newer}
	lib.listed["2"] = []plex.Item{show}
	lib.seasons["284"] = []plex.Item{
		{Key: "293", Kind: plex.KindSeason, Title: "Season 2", Index: 2, ShowKey: "284", Thumb: "/library/metadata/293/thumb/1", EpisodeCount: 2},
		{Key: "303", Kind: plex.KindSeason, Title: "Season 3", Index: 3, ShowKey: "284", Thumb: "/library/metadata/303/thumb/1", EpisodeCount: 1},
	}
	lib.episodes["284"] = []plex.Item{ep("294", 2, 1, "293"), ep("295", 2, 2, "293"), ep("304", 3, 1, "303")}
	for _, it := range []plex.Item{older, newer, show} {
		lib.full[it.Key] = it
	}
	for _, it := range lib.episodes["284"] {
		lib.full[it.Key] = it
	}
	return lib
}

// withStreams gives an item's file the tracks Plex would report for it.
func (f *fakeLibrary) withStreams(key string, streams ...plex.Stream) {
	f.mu.Lock()
	defer f.mu.Unlock()
	it := f.full[key]
	media := append([]plex.Media(nil), it.Media...)
	parts := append([]plex.Part(nil), media[0].Parts...)
	parts[0].Streams = streams
	media[0].Parts = parts
	it.Media = media
	f.full[key] = it
}

func (f *fakeLibrary) Sections(context.Context) ([]plex.Section, error) { return f.sections, nil }
func (f *fakeLibrary) SectionItems(_ context.Context, id string) ([]plex.Item, error) {
	return f.listed[id], nil
}
func (f *fakeLibrary) Item(_ context.Context, key string) (plex.Item, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked++
	it, ok := f.full[key]
	if !ok {
		return plex.Item{}, plex.ErrNotFound
	}
	return it, nil
}
func (f *fakeLibrary) Seasons(_ context.Context, key string) ([]plex.Item, error) {
	return f.seasons[key], nil
}
func (f *fakeLibrary) Episodes(_ context.Context, key string) ([]plex.Item, error) {
	return f.episodes[key], nil
}
func (f *fakeLibrary) Image(_ context.Context, path string, w, h int) (*http.Response, error) {
	f.mu.Lock()
	f.images = append(f.images, path)
	gone := f.missing[path]
	f.mu.Unlock()
	if gone {
		return nil, plex.ErrNotFound
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("jpeg:" + path))}, nil
}
func (f *fakeLibrary) SelectAudio(_ context.Context, part, stream int) error {
	f.mu.Lock()
	f.selected = append(f.selected, [2]int{part, stream})
	f.mu.Unlock()
	return nil
}
func (f *fakeLibrary) StartTranscode(_ context.Context, t plex.Transcode) ([]byte, error) {
	f.mu.Lock()
	f.started = append(f.started, t)
	f.mu.Unlock()
	return []byte("#EXTM3U\nsession/" + t.Session + "/base/index.m3u8\n"), nil
}
func (f *fakeLibrary) TranscodeFile(_ context.Context, rest string) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"video/mp2t"}}, Body: io.NopCloser(strings.NewReader("ts:" + rest))}, nil
}

// filmCatalog is the part of the catalog films use, in memory.
type filmCatalog struct {
	catalogv1connect.CatalogServiceClient
	mu        sync.Mutex
	channels  map[string]*catalogv1.Channel
	videos    map[string]*catalogv1.Video
	subtitles map[string][]*catalogv1.SubtitleTrack
	progress  map[string]*catalogv1.VideoUserState
	forgotten []string
}

func newFilmCatalog() *filmCatalog {
	return &filmCatalog{
		channels:  map[string]*catalogv1.Channel{},
		videos:    map[string]*catalogv1.Video{},
		subtitles: map[string][]*catalogv1.SubtitleTrack{},
		progress:  map[string]*catalogv1.VideoUserState{},
	}
}

func (c *filmCatalog) UpsertChannel(_ context.Context, r *connect.Request[catalogv1.UpsertChannelRequest]) (*connect.Response[catalogv1.UpsertChannelResponse], error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.channels[r.Msg.GetChannel().GetId()] = r.Msg.GetChannel()
	return connect.NewResponse(&catalogv1.UpsertChannelResponse{}), nil
}

func (c *filmCatalog) UpsertVideo(_ context.Context, r *connect.Request[catalogv1.UpsertVideoRequest]) (*connect.Response[catalogv1.UpsertVideoResponse], error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v := r.Msg.GetVideo()
	c.videos[v.GetId()] = v
	return connect.NewResponse(&catalogv1.UpsertVideoResponse{Video: v}), nil
}

func (c *filmCatalog) SetMediaState(_ context.Context, r *connect.Request[catalogv1.SetMediaStateRequest]) (*connect.Response[catalogv1.SetMediaStateResponse], error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(r.Msg.GetSubtitles()) > 0 {
		c.subtitles[r.Msg.GetVideoId()] = r.Msg.GetSubtitles()
	}
	return connect.NewResponse(&catalogv1.SetMediaStateResponse{}), nil
}

func (c *filmCatalog) row(id string) *catalogv1.Video {
	v, ok := c.videos[id]
	if !ok {
		return nil
	}
	out := &catalogv1.Video{
		Id: v.GetId(), Title: v.GetTitle(), DurationSeconds: v.GetDurationSeconds(), Kind: v.GetKind(),
		ThumbnailPath: v.GetThumbnailPath(), Description: v.GetDescription(), Topics: v.GetTopics(),
		PublishedAt: v.GetPublishedAt(), MediaState: v.GetMediaState(), Subtitles: c.subtitles[id],
		Channel: c.channels[v.GetChannel().GetId()], UserState: c.progress[id],
	}
	return out
}

func (c *filmCatalog) GetVideo(_ context.Context, r *connect.Request[catalogv1.GetVideoRequest]) (*connect.Response[catalogv1.GetVideoResponse], error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v := c.row(r.Msg.GetVideoId())
	if v == nil {
		return nil, connect.NewError(connect.CodeNotFound, nil)
	}
	return connect.NewResponse(&catalogv1.GetVideoResponse{Video: v}), nil
}

func (c *filmCatalog) BatchGetVideos(_ context.Context, r *connect.Request[catalogv1.BatchGetVideosRequest]) (*connect.Response[catalogv1.BatchGetVideosResponse], error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []*catalogv1.Video
	for _, id := range r.Msg.GetVideoIds() {
		if v := c.row(id); v != nil {
			out = append(out, v)
		}
	}
	return connect.NewResponse(&catalogv1.BatchGetVideosResponse{Videos: out}), nil
}

func (c *filmCatalog) RecordWatchProgress(_ context.Context, r *connect.Request[catalogv1.RecordWatchProgressRequest]) (*connect.Response[catalogv1.RecordWatchProgressResponse], error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.progress[r.Msg.GetVideoId()] = &catalogv1.VideoUserState{
		WatchProgress: r.Msg.GetWatchedFraction(), WatchPositionSeconds: r.Msg.GetPositionSeconds(),
	}
	return connect.NewResponse(&catalogv1.RecordWatchProgressResponse{}), nil
}

func (c *filmCatalog) ForgetWatchProgress(_ context.Context, r *connect.Request[catalogv1.ForgetWatchProgressRequest]) (*connect.Response[catalogv1.ForgetWatchProgressResponse], error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, id := range r.Msg.GetVideoIds() {
		delete(c.progress, id)
		c.forgotten = append(c.forgotten, id)
	}
	return connect.NewResponse(&catalogv1.ForgetWatchProgressResponse{}), nil
}

// watch records a member's progress through a film at a moment.
func (c *filmCatalog) watch(id string, fraction float32, position int32, at time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.progress[id] = &catalogv1.VideoUserState{
		WatchProgress: fraction, WatchPositionSeconds: position, LastWatchedAt: timestamppb.New(at),
	}
}

func (f *fakeLibrary) StopTranscode(_ context.Context, session string) {
	f.mu.Lock()
	f.stopped = append(f.stopped, session)
	f.mu.Unlock()
}

// Delete takes the item out of every list Plex would stop answering with.
func (f *fakeLibrary) Delete(_ context.Context, key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.full[key]; !ok {
		return plex.ErrNotFound
	}
	f.deleted = append(f.deleted, key)
	delete(f.full, key)
	without := func(items []plex.Item) []plex.Item {
		var out []plex.Item
		for _, it := range items {
			if it.Key != key {
				out = append(out, it)
			}
		}
		return out
	}
	for id, items := range f.listed {
		f.listed[id] = without(items)
	}
	for show, items := range f.episodes {
		f.episodes[show] = without(items)
	}
	return nil
}

func (f *fakeLibrary) Localized(_ context.Context, guid, lang string) (plex.Item, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	it, ok := f.english[guid]
	if !ok || lang != "en" {
		return plex.Item{}, plex.ErrNotFound
	}
	return it, nil
}
