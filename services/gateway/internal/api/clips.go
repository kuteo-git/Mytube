package api

import (
	"encoding/json"
	"net/http"
	"net/http/httputil"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"

	clipsv1 "github.com/lucnguyen/local-youtube/gen/go/clips/v1"
	"github.com/lucnguyen/local-youtube/internal/mediaroot"
)

// The clips routes: short TikTok videos, for the phone app alone. The clips
// service finds, keeps and chooses them; here they are only spoken to in JSON.
func (g *Gateway) clipRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/clips/next", g.handleNextClips)
	mux.HandleFunc("GET /api/clips/covers", g.handleClipCovers)
	mux.HandleFunc("GET /api/clips/saved", g.handleSavedClips)
	mux.HandleFunc("GET /api/clip-channels", g.handleClipChannels)
	mux.HandleFunc("PUT /api/clip-channels/{handle}", g.followClipChannel(true))
	mux.HandleFunc("DELETE /api/clip-channels/{handle}", g.followClipChannel(false))
	mux.HandleFunc("GET /api/clips/genres", g.handleClipGenres)
	mux.HandleFunc("PUT /api/clips/genres", g.handleChooseClipGenres)
	mux.HandleFunc("GET /api/clips/regions", g.handleClipRegions)
	mux.HandleFunc("PUT /api/clips/regions", g.handleChooseClipRegions)
	mux.HandleFunc("POST /api/clips/{id}/view", g.handleClipView)
	mux.HandleFunc("PUT /api/clips/{id}/reaction", g.handleClipReaction)
	mux.HandleFunc("PUT /api/clips/{id}/saved", g.saveClip(true))
	mux.HandleFunc("DELETE /api/clips/{id}/saved", g.saveClip(false))
	mux.HandleFunc("POST /api/clips/{id}/speech", g.handlePrepareClipSpeech)
	mux.Handle("GET /api/clips/{id}/file", g.clipMedia(".mp4"))
	mux.Handle("GET /api/clips/{id}/cover", g.clipMedia(".jpg"))
	mux.Handle("GET /api/clips/{id}/avatar", g.clipMedia("-avatar.jpg"))
}

type clipDTO struct {
	ID              string  `json:"id"`
	Handle          string  `json:"handle"`
	ChannelName     string  `json:"channelName"`
	Text            string  `json:"text"`
	Genre           string  `json:"genre"`
	Region          string  `json:"region"`
	Width           int32   `json:"width"`
	Height          int32   `json:"height"`
	DurationSeconds float64 `json:"durationSeconds"`
	Likes           int64   `json:"likes"`
	ViewCount       int64   `json:"viewCount"`
	// Empty when TikTok did not say.
	PublishedAt string `json:"publishedAt"`
	Reaction    string `json:"reaction"`
	Saved       bool   `json:"saved"`
	Followed    bool   `json:"followed"`
	// Nil for a clip nobody speaks in, or whose captions TikTok did not give.
	Captions *clipCaptionsDTO `json:"captions,omitempty"`
}

// clipCaptionsDTO is where a clip's captions are, and under which id the
// narration's own routes know it.
type clipCaptionsDTO struct {
	Language string `json:"language"`
	VideoID  string `json:"videoId"`
	URL      string `json:"url"`
	// Not there until the clip is translated; none for one that speaks it.
	VietnameseURL string `json:"vietnameseUrl,omitempty"`
}

func clipCaptions(c *clipsv1.Clip) *clipCaptionsDTO {
	language := c.GetCaptionLanguage()
	if language == "" {
		return nil
	}
	id := mediaroot.ClipFolder(c.GetId())
	out := &clipCaptionsDTO{Language: language, VideoID: id, URL: "/media/" + id + "/clip." + language + ".vtt"}
	if language != "vi" {
		out.VietnameseURL = "/media/" + id + "/clip" + machineVTTSuffix
	}
	return out
}

var clipRegions = map[clipsv1.Region]string{
	clipsv1.Region_REGION_VN: "vn",
	clipsv1.Region_REGION_US: "us",
	clipsv1.Region_REGION_KR: "kr",
	clipsv1.Region_REGION_JP: "jp",
}

var clipReactions = map[string]clipsv1.Reaction{
	"none":    clipsv1.Reaction_REACTION_UNSPECIFIED,
	"like":    clipsv1.Reaction_REACTION_LIKE,
	"dislike": clipsv1.Reaction_REACTION_DISLIKE,
}

func toClips(clips []*clipsv1.Clip) map[string][]clipDTO {
	out := make([]clipDTO, len(clips))
	for i, c := range clips {
		out[i] = clipDTO{
			ID: c.GetId(), Handle: c.GetHandle(), ChannelName: c.GetChannelName(), Text: c.GetText(), Genre: c.GetGenre(),
			Region: clipRegions[c.GetRegion()], Width: c.GetWidth(), Height: c.GetHeight(), DurationSeconds: c.GetDurationS(),
			Likes: c.GetLikes(), ViewCount: c.GetPlays(), Saved: c.GetSaved(), Followed: c.GetFollowed(),
			Captions: clipCaptions(c),
		}
		if at := c.GetPublishedAt(); at != nil {
			out[i].PublishedAt = at.AsTime().Format(time.RFC3339)
		}
		for word, reaction := range clipReactions {
			if reaction == c.GetReaction() {
				out[i].Reaction = word
			}
		}
	}
	return map[string][]clipDTO{"clips": out}
}

// clipIDs is a list of them in the address, as "1,2".
func clipIDs(r *http.Request, name string) []string {
	return strings.FieldsFunc(r.URL.Query().Get(name), func(c rune) bool { return c == ',' })
}

func (g *Gateway) handleNextClips(w http.ResponseWriter, r *http.Request) {
	count, _ := strconv.ParseInt(r.URL.Query().Get("count"), 10, 32)
	resp, err := g.clips.Next(r.Context(), connect.NewRequest(&clipsv1.NextRequest{
		UserId: g.userID(r), Count: int32(count), Have: clipIDs(r, "have"),
	}))
	if err != nil {
		g.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toClips(resp.Msg.GetClips()))
}

func (g *Gateway) handleClipCovers(w http.ResponseWriter, r *http.Request) {
	count, _ := strconv.ParseInt(r.URL.Query().Get("count"), 10, 32)
	resp, err := g.clips.Covers(r.Context(), connect.NewRequest(&clipsv1.CoversRequest{
		UserId: g.userID(r), Count: int32(count), Keep: clipIDs(r, "keep"),
	}))
	if err != nil {
		g.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toClips(resp.Msg.GetClips()))
}

func (g *Gateway) handleSavedClips(w http.ResponseWriter, r *http.Request) {
	offset, _ := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 32)
	resp, err := g.clips.ListSaved(r.Context(), connect.NewRequest(&clipsv1.ListSavedRequest{
		UserId: g.userID(r), Offset: int32(offset),
	}))
	if err != nil {
		g.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toClips(resp.Msg.GetClips()))
}

func (g *Gateway) handleClipView(w http.ResponseWriter, r *http.Request) {
	var body struct {
		WatchedSeconds float64 `json:"watchedSeconds"`
		Loops          int32   `json:"loops"`
		Picked         bool    `json:"picked"`
	}
	if !readBody(w, r, &body) {
		return
	}
	_, err := g.clips.RecordView(r.Context(), connect.NewRequest(&clipsv1.RecordViewRequest{
		UserId: g.userID(r), ClipId: r.PathValue("id"), WatchedS: body.WatchedSeconds, Loops: body.Loops, Picked: body.Picked,
	}))
	g.writeDone(w, r, err)
}

func (g *Gateway) handleClipReaction(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Reaction string `json:"reaction"`
	}
	if !readBody(w, r, &body) {
		return
	}
	reaction, known := clipReactions[body.Reaction]
	if !known {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "like, dislike or none"})
		return
	}
	_, err := g.clips.SetReaction(r.Context(), connect.NewRequest(&clipsv1.SetReactionRequest{
		UserId: g.userID(r), ClipId: r.PathValue("id"), Reaction: reaction,
	}))
	g.writeDone(w, r, err)
}

func (g *Gateway) saveClip(saved bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, err := g.clips.SetSaved(r.Context(), connect.NewRequest(&clipsv1.SetSavedRequest{
			UserId: g.userID(r), ClipId: r.PathValue("id"), Saved: saved,
		}))
		g.writeDone(w, r, err)
	}
}

type clipChannelDTO struct {
	Handle string `json:"handle"`
	Name   string `json:"name"`
}

func (g *Gateway) handleClipChannels(w http.ResponseWriter, r *http.Request) {
	resp, err := g.clips.ListFollowed(r.Context(), connect.NewRequest(&clipsv1.ListFollowedRequest{UserId: g.userID(r)}))
	if err != nil {
		g.writeErr(w, r, err)
		return
	}
	channels := []clipChannelDTO{}
	for _, c := range resp.Msg.GetChannels() {
		channels = append(channels, clipChannelDTO{Handle: c.GetHandle(), Name: c.GetName()})
	}
	writeJSON(w, http.StatusOK, map[string]any{"channels": channels})
}

func (g *Gateway) followClipChannel(followed bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, err := g.clips.SetFollowed(r.Context(), connect.NewRequest(&clipsv1.SetFollowedRequest{
			UserId: g.userID(r), Handle: r.PathValue("handle"), Followed: followed,
		}))
		g.writeDone(w, r, err)
	}
}

// clipChoiceDTO is a genre or a country, and whether the profile wants it.
type clipChoiceDTO struct {
	Key    string `json:"key"`
	Chosen bool   `json:"chosen"`
}

func (g *Gateway) handleClipGenres(w http.ResponseWriter, r *http.Request) {
	resp, err := g.clips.ListGenres(r.Context(), connect.NewRequest(&clipsv1.ListGenresRequest{UserId: g.userID(r)}))
	if err != nil {
		g.writeErr(w, r, err)
		return
	}
	genres := []clipChoiceDTO{}
	for _, genre := range resp.Msg.GetGenres() {
		genres = append(genres, clipChoiceDTO{Key: genre.GetKey(), Chosen: genre.GetChosen()})
	}
	writeJSON(w, http.StatusOK, map[string]any{"genres": genres})
}

func (g *Gateway) handleChooseClipGenres(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Keys []string `json:"keys"`
	}
	if !readBody(w, r, &body) {
		return
	}
	_, err := g.clips.ChooseGenres(r.Context(), connect.NewRequest(&clipsv1.ChooseGenresRequest{
		UserId: g.userID(r), Keys: body.Keys,
	}))
	g.writeDone(w, r, err)
}

func (g *Gateway) handleClipRegions(w http.ResponseWriter, r *http.Request) {
	resp, err := g.clips.ListRegions(r.Context(), connect.NewRequest(&clipsv1.ListRegionsRequest{UserId: g.userID(r)}))
	if err != nil {
		g.writeErr(w, r, err)
		return
	}
	regions := []clipChoiceDTO{}
	for _, choice := range resp.Msg.GetRegions() {
		regions = append(regions, clipChoiceDTO{Key: clipRegions[choice.GetRegion()], Chosen: choice.GetChosen()})
	}
	writeJSON(w, http.StatusOK, map[string]any{"regions": regions})
}

func (g *Gateway) handleChooseClipRegions(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Keys []string `json:"keys"`
	}
	if !readBody(w, r, &body) {
		return
	}
	chosen := &clipsv1.ChooseRegionsRequest{UserId: g.userID(r)}
	for region, key := range clipRegions {
		if slices.Contains(body.Keys, key) {
			chosen.Regions = append(chosen.Regions, region)
		}
	}
	if len(chosen.Regions) != len(body.Keys) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "no such country"})
		return
	}
	_, err := g.clips.ChooseRegions(r.Context(), connect.NewRequest(chosen))
	g.writeDone(w, r, err)
}

func readBody(w http.ResponseWriter, r *http.Request, into any) bool {
	if err := json.NewDecoder(r.Body).Decode(into); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid body"})
		return false
	}
	return true
}

func (g *Gateway) writeDone(w http.ResponseWriter, r *http.Request, err error) {
	if err != nil {
		g.writeErr(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// clipMedia passes a clip's bytes on as the clips service sends them, ranges
// and all, for as long as the phone takes to read them.
func (g *Gateway) clipMedia(kind string) http.Handler {
	service, err := url.Parse(g.clipsBaseURL)
	if err != nil {
		g.logger.Error("CLIPS_URL cannot be read: no clip will play", "error", err)
		return http.NotFoundHandler()
	}
	return &httputil.ReverseProxy{
		Rewrite: func(p *httputil.ProxyRequest) {
			p.SetURL(service)
			p.Out.URL.Path = "/media/" + p.In.PathValue("id") + kind
			p.Out.URL.RawPath, p.Out.URL.RawQuery = "", ""
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if r.Context().Err() == nil {
				g.logger.Warn("clip bytes", "path", r.URL.Path, "error", err)
			}
			http.Error(w, "cannot open the clip", http.StatusBadGateway)
		},
	}
}
