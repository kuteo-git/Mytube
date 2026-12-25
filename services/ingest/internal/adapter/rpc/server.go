// Package rpc adapts the ingest use cases to ConnectRPC.
package rpc

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	ingestv1 "github.com/lucnguyen/local-youtube/gen/go/ingest/v1"
	"github.com/lucnguyen/local-youtube/services/ingest/internal/domain"
	"github.com/lucnguyen/local-youtube/services/ingest/internal/usecase"
)

type Server struct {
	ingest   *usecase.Ingest
	scanner  *usecase.Scanner
	expander *usecase.Expander
	// The household's YouTube sessions, and the pass that uses them. Both nil
	// in a deployment that has pasted no cookies, which must keep working.
	accounts       domain.AccountStore
	accountScanner *usecase.AccountScanner
	// Nil until WithSpokenLanguages: SpokenLanguage then answers nothing.
	spoken *usecase.SpokenLanguages
}

// WithSpokenLanguages attaches the asking of which language a video speaks.
func (s *Server) WithSpokenLanguages(spoken *usecase.SpokenLanguages) *Server {
	s.spoken = spoken
	return s
}

func (s *Server) SpokenLanguage(ctx context.Context, req *connect.Request[ingestv1.SpokenLanguageRequest]) (*connect.Response[ingestv1.SpokenLanguageResponse], error) {
	var lang string
	if s.spoken != nil {
		lang = s.spoken.Ask(ctx, req.Msg.GetVideoId())
	}
	return connect.NewResponse(&ingestv1.SpokenLanguageResponse{Language: lang}), nil
}

func NewServer(ingest *usecase.Ingest, scanner *usecase.Scanner, expander *usecase.Expander) *Server {
	return &Server{ingest: ingest, scanner: scanner, expander: expander}
}

// WithAccounts attaches the household's YouTube sessions.
//
// Optional and set separately, like the scan store: everything else this
// service does works without an account, and a deployment that has pasted no
// cookies must keep scanning, ranking and playing exactly as before.
func (s *Server) WithAccounts(store domain.AccountStore, scanner *usecase.AccountScanner) *Server {
	s.accounts = store
	s.accountScanner = scanner
	return s
}

func (s *Server) SetAccountCookies(
	ctx context.Context, req *connect.Request[ingestv1.SetAccountCookiesRequest],
) (*connect.Response[ingestv1.SetAccountCookiesResponse], error) {
	if s.accounts == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("accounts are not configured"))
	}
	err := s.accounts.Save(ctx, req.Msg.GetUserId(), req.Msg.GetLabel(), req.Msg.GetCookies())
	if err != nil {
		return nil, toConnectErr(err)
	}
	return connect.NewResponse(&ingestv1.SetAccountCookiesResponse{}), nil
}

func (s *Server) ListAccounts(
	ctx context.Context, _ *connect.Request[ingestv1.ListAccountsRequest],
) (*connect.Response[ingestv1.ListAccountsResponse], error) {
	if s.accounts == nil {
		return connect.NewResponse(&ingestv1.ListAccountsResponse{}), nil
	}
	list, err := s.accounts.List(ctx)
	if err != nil {
		return nil, toConnectErr(err)
	}
	out := make([]*ingestv1.Account, 0, len(list))
	for _, a := range list {
		entry := &ingestv1.Account{
			UserId:     a.UserID,
			Label:      a.Label,
			LastResult: a.LastResult,
			State:      string(a.State),
		}
		if !a.AddedAt.IsZero() {
			entry.AddedAt = timestamppb.New(a.AddedAt)
		}
		if !a.LastScanAt.IsZero() {
			entry.LastScanAt = timestamppb.New(a.LastScanAt)
		}
		out = append(out, entry)
	}
	return connect.NewResponse(&ingestv1.ListAccountsResponse{Accounts: out}), nil
}

func (s *Server) RemoveAccount(
	ctx context.Context, req *connect.Request[ingestv1.RemoveAccountRequest],
) (*connect.Response[ingestv1.RemoveAccountResponse], error) {
	if s.accounts == nil {
		return connect.NewResponse(&ingestv1.RemoveAccountResponse{}), nil
	}
	if err := s.accounts.Remove(ctx, req.Msg.GetUserId()); err != nil {
		return nil, toConnectErr(err)
	}
	return connect.NewResponse(&ingestv1.RemoveAccountResponse{}), nil
}

// ScanAccounts starts a pass and returns; it does not wait for it.
//
// A first fill reads every playlist a member has, three seconds apart, so this
// used to hold a browser request open for minutes and lose everything if the
// page reloaded. The caller polls GetAccountScanStatus instead.
//
// The pass runs on context.Background() rather than the request's: the request
// is over the moment this returns, and cancelling the pass with it would mean
// no pass ever finished.
func (s *Server) ScanAccounts(
	_ context.Context, req *connect.Request[ingestv1.ScanAccountsRequest],
) (*connect.Response[ingestv1.ScanAccountsResponse], error) {
	if s.accountScanner == nil {
		return connect.NewResponse(&ingestv1.ScanAccountsResponse{}), nil
	}
	userID := req.Msg.GetUserId()
	// The error is not dropped: ScanAll records it in the status this caller is
	// about to poll, which is the only place a detached pass can be seen.
	go func() { _, _ = s.accountScanner.ScanAll(context.Background(), userID) }()
	return connect.NewResponse(&ingestv1.ScanAccountsResponse{}), nil
}

func (s *Server) GetAccountScanStatus(
	_ context.Context, _ *connect.Request[ingestv1.GetAccountScanStatusRequest],
) (*connect.Response[ingestv1.GetAccountScanStatusResponse], error) {
	if s.accountScanner == nil {
		return connect.NewResponse(&ingestv1.GetAccountScanStatusResponse{
			Status: &ingestv1.AccountScanStatus{},
		}), nil
	}
	st := s.accountScanner.Status()
	out := &ingestv1.AccountScanStatus{
		Running:        st.Running,
		DurationMs:     st.DurationMs,
		Phase:          st.Phase,
		PlaylistsRead:  int32(st.PlaylistsRead),
		PlaylistsTotal: int32(st.PlaylistsTotal),
		Accounts:       int32(st.Accounts),
		Subscriptions:  int32(st.Subscriptions),
		Playlists:      int32(st.Playlists),
		Videos:         int32(st.Videos),
		PlaylistVideos: int32(st.PlaylistVideos),
		Expired:        int32(st.Expired),
		Errors:         st.Errors,
	}
	if !st.StartedAt.IsZero() {
		out.StartedAt = timestamppb.New(st.StartedAt)
	}
	return connect.NewResponse(&ingestv1.GetAccountScanStatusResponse{Status: out}), nil
}

func videoToProto(v domain.ExternalVideo) *ingestv1.ExternalVideo {
	return &ingestv1.ExternalVideo{
		Id:              v.ID,
		Title:           v.Title,
		ChannelId:       v.ChannelID,
		ChannelName:     v.ChannelName,
		DurationSeconds: v.DurationSeconds,
		ViewCount:       v.ViewCount,
		ThumbnailUrl:    v.ThumbnailURL,
		SourceUrl:       v.SourceURL,
		PublishedAt:     timestamppb.New(v.PublishedAt),
		Description:     v.Description,
		Topics:          v.Topics,
		Hashtags:        v.Hashtags,
		InLibrary:       v.InLibrary,
	}
}

// videoFromProto is a row a caller read off YouTube earlier, handed back to be
// written. Only what a metadata row holds; topics and hashtags stay unfiled, as
// for every related video.
func videoFromProto(v *ingestv1.ExternalVideo) domain.ExternalVideo {
	video := domain.ExternalVideo{
		ID:              v.GetId(),
		Title:           v.GetTitle(),
		ChannelID:       v.GetChannelId(),
		ChannelName:     v.GetChannelName(),
		DurationSeconds: v.GetDurationSeconds(),
		ViewCount:       v.GetViewCount(),
		ThumbnailURL:    v.GetThumbnailUrl(),
		SourceURL:       v.GetSourceUrl(),
	}
	if at := v.GetPublishedAt(); at != nil && at.AsTime().Unix() > 0 {
		video.PublishedAt = at.AsTime()
	}
	return video
}

func (s *Server) Search(ctx context.Context, req *connect.Request[ingestv1.SearchRequest]) (*connect.Response[ingestv1.SearchResponse], error) {
	videos, err := s.ingest.Search(ctx, req.Msg.GetQuery(), req.Msg.GetLimit(), uploadWindow(req.Msg.GetUploadedWithin()))
	if err != nil {
		return nil, toConnectErr(err)
	}

	out := make([]*ingestv1.ExternalVideo, 0, len(videos))
	for _, v := range videos {
		out = append(out, videoToProto(v))
	}
	return connect.NewResponse(&ingestv1.SearchResponse{Videos: out}), nil
}

func (s *Server) SearchChannel(ctx context.Context, req *connect.Request[ingestv1.SearchChannelRequest]) (*connect.Response[ingestv1.SearchChannelResponse], error) {
	videos, err := s.ingest.SearchChannel(ctx, req.Msg.GetChannelId(), req.Msg.GetQuery(), req.Msg.GetLimit())
	if err != nil {
		return nil, toConnectErr(err)
	}
	out := make([]*ingestv1.ExternalVideo, 0, len(videos))
	for _, v := range videos {
		out = append(out, videoToProto(v))
	}
	return connect.NewResponse(&ingestv1.SearchChannelResponse{Videos: out}), nil
}

func uploadWindow(w ingestv1.UploadedWithin) domain.UploadWindow {
	switch w {
	case ingestv1.UploadedWithin_UPLOADED_WITHIN_TODAY:
		return domain.UploadedToday
	case ingestv1.UploadedWithin_UPLOADED_WITHIN_WEEK:
		return domain.UploadedThisWeek
	case ingestv1.UploadedWithin_UPLOADED_WITHIN_MONTH:
		return domain.UploadedThisMonth
	case ingestv1.UploadedWithin_UPLOADED_WITHIN_YEAR:
		return domain.UploadedThisYear
	}
	return domain.AnyTime
}

// PreviewVideo reads one video upstream and writes nothing. See the proto for
// why a pasted link is fetched rather than searched for.
func (s *Server) PreviewVideo(ctx context.Context, req *connect.Request[ingestv1.PreviewVideoRequest]) (*connect.Response[ingestv1.PreviewVideoResponse], error) {
	video, err := s.ingest.Preview(ctx, req.Msg.GetUrl())
	if err != nil {
		return nil, toConnectErr(err)
	}
	return connect.NewResponse(&ingestv1.PreviewVideoResponse{Video: videoToProto(video)}), nil
}

func (s *Server) EnsureVideo(ctx context.Context, req *connect.Request[ingestv1.EnsureVideoRequest]) (*connect.Response[ingestv1.EnsureVideoResponse], error) {
	videoID, err := s.ingest.EnsureVideo(ctx, req.Msg.GetUrl())
	if err != nil {
		return nil, toConnectErr(err)
	}
	return connect.NewResponse(&ingestv1.EnsureVideoResponse{VideoId: videoID}), nil
}

func (s *Server) RefreshVideoMetadata(
	ctx context.Context, req *connect.Request[ingestv1.RefreshVideoMetadataRequest],
) (*connect.Response[ingestv1.RefreshVideoMetadataResponse], error) {
	updated, err := s.ingest.RefreshVideoMetadata(ctx, req.Msg.GetVideoId())
	if err != nil {
		return nil, toConnectErr(err)
	}
	return connect.NewResponse(&ingestv1.RefreshVideoMetadataResponse{Updated: updated}), nil
}

func (s *Server) VideoStoryboard(
	ctx context.Context, req *connect.Request[ingestv1.VideoStoryboardRequest],
) (*connect.Response[ingestv1.VideoStoryboardResponse], error) {
	board, err := s.ingest.VideoStoryboard(ctx, req.Msg.GetVideoId())
	if err != nil {
		return nil, toConnectErr(err)
	}
	return connect.NewResponse(&ingestv1.VideoStoryboardResponse{
		TileWidth:       board.TileWidth,
		TileHeight:      board.TileHeight,
		Rows:            board.Rows,
		Columns:         board.Columns,
		IntervalSeconds: board.IntervalSeconds,
		Sprites:         board.Sprites,
	}), nil
}

func scanToProto(r domain.ScanResult) *ingestv1.ScanStatus {
	return &ingestv1.ScanStatus{
		StartedAt:      timestamppb.New(r.StartedAt),
		DurationMs:     r.Duration.Milliseconds(),
		SourcesScanned: r.SourcesScanned,
		SourcesFailed:  r.SourcesFailed,
		VideosSeen:     int32(r.VideosSeen),
		VideosAdded:    int32(r.VideosAdded),
		Errors:         r.Errors,
		Running:        r.Running,
	}
}

func (s *Server) Refresh(ctx context.Context, _ *connect.Request[ingestv1.RefreshRequest]) (*connect.Response[ingestv1.RefreshResponse], error) {
	result, err := s.scanner.ScanNow(ctx)
	if err != nil {
		return nil, toConnectErr(err)
	}
	return connect.NewResponse(&ingestv1.RefreshResponse{Status: scanToProto(result)}), nil
}

func (s *Server) BackfillTopics(ctx context.Context, req *connect.Request[ingestv1.BackfillTopicsRequest]) (*connect.Response[ingestv1.BackfillTopicsResponse], error) {
	result, err := s.ingest.BackfillTopics(ctx, req.Msg.GetLimit())
	if err != nil {
		return nil, toConnectErr(err)
	}
	return connect.NewResponse(&ingestv1.BackfillTopicsResponse{Status: backfillToProto(result)}), nil
}

func (s *Server) GetBackfillStatus(_ context.Context, _ *connect.Request[ingestv1.GetBackfillStatusRequest]) (*connect.Response[ingestv1.GetBackfillStatusResponse], error) {
	return connect.NewResponse(&ingestv1.GetBackfillStatusResponse{Status: backfillToProto(s.ingest.BackfillStatus())}), nil
}

func backfillToProto(r usecase.BackfillResult) *ingestv1.BackfillStatus {
	out := &ingestv1.BackfillStatus{
		Examined: r.Examined,
		Updated:  r.Updated,
		Failed:   r.Failed,
		Running:  r.Running,
	}
	if !r.StartedAt.IsZero() {
		out.StartedAt = timestamppb.New(r.StartedAt)
	}
	if !r.FinishedAt.IsZero() {
		out.FinishedAt = timestamppb.New(r.FinishedAt)
	}
	return out
}

func (s *Server) GetScanStatus(_ context.Context, _ *connect.Request[ingestv1.GetScanStatusRequest]) (*connect.Response[ingestv1.GetScanStatusResponse], error) {
	return connect.NewResponse(&ingestv1.GetScanStatusResponse{
		Status: scanToProto(s.scanner.LastScan()),
	}), nil
}

func (s *Server) CancelVideoDownload(ctx context.Context, req *connect.Request[ingestv1.CancelVideoDownloadRequest]) (*connect.Response[ingestv1.CancelVideoDownloadResponse], error) {
	cancelled, err := s.ingest.CancelVideoDownload(ctx, req.Msg.GetVideoId())
	if err != nil {
		return nil, toConnectErr(err)
	}
	return connect.NewResponse(&ingestv1.CancelVideoDownloadResponse{
		Cancelled: int32(cancelled),
	}), nil
}

func toConnectErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, domain.ErrNotFound):
		return connect.NewError(connect.CodeNotFound, err)
	case errors.Is(err, domain.ErrInvalid):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, domain.ErrUnavailable):
		// Nothing here is broken. YouTube gave a clear answer — this video is
		// not ours to fetch — and reporting it as an internal error is what
		// made the browser show a 500 for a members-only video and try again.
		// Aborted rather than FailedPrecondition so the gateway can tell the
		// two apart: one means "wait", this one means "never".
		return connect.NewError(connect.CodeAborted, err)
	case errors.Is(err, domain.ErrNoProgressiveFormat):
		// Not a failure of this service: upstream simply has nothing a bare
		// video element can play, so the client should wait for the download.
		return connect.NewError(connect.CodeFailedPrecondition, err)
	default:
		return connect.NewError(connect.CodeInternal, err)
	}
}

var jobStates = map[domain.JobState]ingestv1.JobState{
	domain.JobQueued:    ingestv1.JobState_JOB_STATE_QUEUED,
	domain.JobRunning:   ingestv1.JobState_JOB_STATE_RUNNING,
	domain.JobSucceeded: ingestv1.JobState_JOB_STATE_SUCCEEDED,
	domain.JobFailed:    ingestv1.JobState_JOB_STATE_FAILED,
	domain.JobCancelled: ingestv1.JobState_JOB_STATE_CANCELLED,
}

func jobToProto(j domain.Job) *ingestv1.Job {
	job := &ingestv1.Job{
		Id:              j.ID,
		SourceUrl:       j.SourceURL,
		VideoId:         j.VideoID,
		Title:           j.Title,
		State:           jobStates[j.State],
		Progress:        j.Progress,
		DownloadedBytes: j.DownloadedBytes,
		TotalBytes:      j.TotalBytes,
		ErrorMessage:    j.ErrorMessage,
		Attempts:        j.Attempts,
		CreatedAt:       timestamppb.New(j.CreatedAt),
	}
	if j.FinishedAt != nil {
		job.FinishedAt = timestamppb.New(*j.FinishedAt)
	}
	return job
}

func (s *Server) ResolveStream(ctx context.Context, req *connect.Request[ingestv1.ResolveStreamRequest]) (*connect.Response[ingestv1.ResolveStreamResponse], error) {
	location, err := s.ingest.ResolveStream(ctx, req.Msg.GetVideoId(), req.Msg.GetRefresh())
	if err != nil {
		return nil, toConnectErr(err)
	}
	return connect.NewResponse(&ingestv1.ResolveStreamResponse{
		Url:       location.URL,
		Height:    location.Height,
		MimeType:  location.MimeType,
		ExpiresAt: timestamppb.New(location.ExpiresAt),
	}), nil
}

func (s *Server) Submit(ctx context.Context, req *connect.Request[ingestv1.SubmitRequest]) (*connect.Response[ingestv1.SubmitResponse], error) {
	job, err := s.ingest.Submit(ctx, req.Msg.GetUrl(), req.Msg.GetRequestedBy(), req.Msg.GetPreferredHeight())
	if err != nil {
		return nil, toConnectErr(err)
	}
	return connect.NewResponse(&ingestv1.SubmitResponse{Job: jobToProto(job)}), nil
}

func (s *Server) GetJob(ctx context.Context, req *connect.Request[ingestv1.GetJobRequest]) (*connect.Response[ingestv1.GetJobResponse], error) {
	job, err := s.ingest.GetJob(ctx, req.Msg.GetJobId())
	if err != nil {
		return nil, toConnectErr(err)
	}
	return connect.NewResponse(&ingestv1.GetJobResponse{Job: jobToProto(job)}), nil
}

func (s *Server) ListJobs(ctx context.Context, req *connect.Request[ingestv1.ListJobsRequest]) (*connect.Response[ingestv1.ListJobsResponse], error) {
	jobs, err := s.ingest.ListJobs(ctx, req.Msg.GetActiveOnly(),
		req.Msg.GetHideDismissed(), req.Msg.GetLimit())
	if err != nil {
		return nil, toConnectErr(err)
	}
	out := make([]*ingestv1.Job, 0, len(jobs))
	for _, j := range jobs {
		out = append(out, jobToProto(j))
	}
	return connect.NewResponse(&ingestv1.ListJobsResponse{Jobs: out}), nil
}

func (s *Server) CancelJob(ctx context.Context, req *connect.Request[ingestv1.CancelJobRequest]) (*connect.Response[ingestv1.CancelJobResponse], error) {
	if err := s.ingest.CancelJob(ctx, req.Msg.GetJobId()); err != nil {
		return nil, toConnectErr(err)
	}
	return connect.NewResponse(&ingestv1.CancelJobResponse{}), nil
}

func (s *Server) DismissJob(ctx context.Context, req *connect.Request[ingestv1.DismissJobRequest]) (*connect.Response[ingestv1.DismissJobResponse], error) {
	if err := s.ingest.DismissJob(ctx, req.Msg.GetJobId()); err != nil {
		return nil, toConnectErr(err)
	}
	return connect.NewResponse(&ingestv1.DismissJobResponse{}), nil
}

func (s *Server) DismissJobs(ctx context.Context, req *connect.Request[ingestv1.DismissJobsRequest]) (*connect.Response[ingestv1.DismissJobsResponse], error) {
	count, err := s.ingest.DismissJobs(ctx, req.Msg.GetState())
	if err != nil {
		return nil, toConnectErr(err)
	}
	return connect.NewResponse(&ingestv1.DismissJobsResponse{Dismissed: count}), nil
}

func (s *Server) RetryJob(ctx context.Context, req *connect.Request[ingestv1.RetryJobRequest]) (*connect.Response[ingestv1.RetryJobResponse], error) {
	job, err := s.ingest.RetryJob(ctx, req.Msg.GetJobId(), req.Msg.GetRequestedBy())
	if err != nil {
		return nil, toConnectErr(err)
	}
	return connect.NewResponse(&ingestv1.RetryJobResponse{Job: jobToProto(job)}), nil
}

func (s *Server) ListScans(ctx context.Context, req *connect.Request[ingestv1.ListScansRequest]) (*connect.Response[ingestv1.ListScansResponse], error) {
	scans, total, err := s.ingest.ListScans(ctx, req.Msg.GetLimit(), req.Msg.GetOffset())
	if err != nil {
		return nil, toConnectErr(err)
	}
	out := make([]*ingestv1.ScanStatus, 0, len(scans))
	for _, r := range scans {
		out = append(out, scanToProto(r))
	}
	return connect.NewResponse(&ingestv1.ListScansResponse{Scans: out, Total: total}), nil
}

func (s *Server) ClearScans(ctx context.Context, req *connect.Request[ingestv1.ClearScansRequest]) (*connect.Response[ingestv1.ClearScansResponse], error) {
	if err := s.ingest.ClearScans(ctx); err != nil {
		return nil, toConnectErr(err)
	}
	return connect.NewResponse(&ingestv1.ClearScansResponse{}), nil
}

func (s *Server) ResolveLive(ctx context.Context, req *connect.Request[ingestv1.ResolveLiveRequest]) (*connect.Response[ingestv1.ResolveLiveResponse], error) {
	live, err := s.ingest.ResolveLive(ctx, req.Msg.GetUrl(), req.Msg.GetMaxHeight())
	if err != nil {
		return nil, toConnectErr(err)
	}
	out := make([]*ingestv1.LiveRendition, 0, len(live.Renditions))
	for _, r := range live.Renditions {
		out = append(out, &ingestv1.LiveRendition{
			Url: r.URL, Codec: r.Codec,
			Width: int32(r.Width), Height: int32(r.Height),
			Bitrate: int32(r.Bitrate), AudioOnly: r.AudioOnly,
		})
	}
	return connect.NewResponse(&ingestv1.ResolveLiveResponse{
		IsLive: live.IsLive, Renditions: out,
		CaptionsUrl: live.CaptionsURL, CaptionsLang: live.CaptionsLang,
	}), nil
}

func (s *Server) FetchSubtitles(_ context.Context, req *connect.Request[ingestv1.FetchSubtitlesRequest]) (*connect.Response[ingestv1.FetchSubtitlesResponse], error) {
	if err := s.ingest.FetchSubtitles(req.Msg.GetUrl(), req.Msg.GetPreferredHeight()); err != nil {
		return nil, toConnectErr(err)
	}
	return connect.NewResponse(&ingestv1.FetchSubtitlesResponse{}), nil
}

func (s *Server) ResolveChannel(ctx context.Context, req *connect.Request[ingestv1.ResolveChannelRequest]) (*connect.Response[ingestv1.ResolveChannelResponse], error) {
	meta, err := s.ingest.ResolveChannel(ctx, req.Msg.GetChannel())
	if err != nil {
		return nil, toConnectErr(err)
	}
	return connect.NewResponse(&ingestv1.ResolveChannelResponse{
		ChannelId:       meta.ID,
		Name:            meta.Name,
		Handle:          meta.Handle,
		AvatarUrl:       meta.AvatarURL,
		SubscriberCount: meta.SubscriberCount,
		BannerUrl:       meta.BannerURL,
	}), nil
}

func (s *Server) ListChannelUploads(ctx context.Context, req *connect.Request[ingestv1.ListChannelUploadsRequest]) (*connect.Response[ingestv1.ListChannelUploadsResponse], error) {
	uploads, err := s.ingest.ListChannelUploads(ctx, req.Msg.GetChannel(), req.Msg.GetPageToken())
	if err != nil {
		return nil, toConnectErr(err)
	}

	out := make([]*ingestv1.ExternalVideo, 0, len(uploads.Videos))
	for _, v := range uploads.Videos {
		out = append(out, videoToProto(v))
	}
	sorts := make([]*ingestv1.SortOption, 0, len(uploads.SortOptions))
	for _, o := range uploads.SortOptions {
		sorts = append(sorts, &ingestv1.SortOption{Label: o.Label, Token: o.Token})
	}

	return connect.NewResponse(&ingestv1.ListChannelUploadsResponse{
		Videos:        out,
		SortOptions:   sorts,
		NextPageToken: uploads.NextPageToken,
		AvatarUrl:     uploads.AvatarURL,
	}), nil
}

func (s *Server) ListChannelPlaylists(ctx context.Context, req *connect.Request[ingestv1.ListChannelPlaylistsRequest]) (*connect.Response[ingestv1.ListChannelPlaylistsResponse], error) {
	page, err := s.ingest.ListChannelPlaylists(ctx, req.Msg.GetChannel(), req.Msg.GetPageToken())
	if err != nil {
		return nil, toConnectErr(err)
	}

	out := make([]*ingestv1.ChannelPlaylist, 0, len(page.Playlists))
	for _, p := range page.Playlists {
		out = append(out, &ingestv1.ChannelPlaylist{
			Id:           p.ID,
			Title:        p.Title,
			ThumbnailUrl: p.ThumbnailURL,
			VideoCount:   p.VideoCount,
		})
	}

	return connect.NewResponse(&ingestv1.ListChannelPlaylistsResponse{
		Playlists:     out,
		NextPageToken: page.NextPageToken,
	}), nil
}

func (s *Server) ListPlaylistVideos(ctx context.Context, req *connect.Request[ingestv1.ListPlaylistVideosRequest]) (*connect.Response[ingestv1.ListPlaylistVideosResponse], error) {
	page, err := s.ingest.ListPlaylistVideos(ctx, req.Msg.GetPlaylistId(), req.Msg.GetPageToken())
	if err != nil {
		return nil, toConnectErr(err)
	}

	out := make([]*ingestv1.ExternalVideo, 0, len(page.Videos))
	for _, v := range page.Videos {
		out = append(out, videoToProto(v))
	}

	return connect.NewResponse(&ingestv1.ListPlaylistVideosResponse{
		Title:         page.Title,
		Videos:        out,
		NextPageToken: page.NextPageToken,
	}), nil
}

func (s *Server) ExpandLibrary(ctx context.Context, req *connect.Request[ingestv1.ExpandLibraryRequest]) (*connect.Response[ingestv1.ExpandLibraryResponse], error) {
	added, err := s.expander.Expand(ctx, req.Msg.GetTopic(), req.Msg.GetSeedVideoIds())
	if err != nil {
		return nil, toConnectErr(err)
	}
	return connect.NewResponse(&ingestv1.ExpandLibraryResponse{VideosAdded: int32(added)}), nil
}

func (s *Server) RelatedVideos(ctx context.Context, req *connect.Request[ingestv1.RelatedVideosRequest]) (*connect.Response[ingestv1.RelatedVideosResponse], error) {
	page, err := s.expander.Related(ctx, req.Msg.GetVideoId(), req.Msg.GetPageToken())
	if err != nil {
		return nil, toConnectErr(err)
	}
	out := make([]*ingestv1.ExternalVideo, 0, len(page.Videos))
	for _, v := range page.Videos {
		out = append(out, videoToProto(v))
	}
	return connect.NewResponse(&ingestv1.RelatedVideosResponse{Videos: out, NextPageToken: page.NextPageToken}), nil
}

func (s *Server) AddRelatedVideos(ctx context.Context, req *connect.Request[ingestv1.AddRelatedVideosRequest]) (*connect.Response[ingestv1.AddRelatedVideosResponse], error) {
	videos := make([]domain.ExternalVideo, 0, len(req.Msg.GetVideos()))
	for _, v := range req.Msg.GetVideos() {
		videos = append(videos, videoFromProto(v))
	}
	return connect.NewResponse(&ingestv1.AddRelatedVideosResponse{VideoIds: s.expander.AddRelated(ctx, videos)}), nil
}

func (s *Server) FetchComments(ctx context.Context, req *connect.Request[ingestv1.FetchCommentsRequest]) (*connect.Response[ingestv1.FetchCommentsResponse], error) {
	comments, err := s.ingest.FetchComments(ctx, req.Msg.GetVideoId(), int(req.Msg.GetMaxComments()))
	if err != nil {
		return nil, toConnectErr(err)
	}
	pb := make([]*ingestv1.YouTubeComment, len(comments))
	for i, c := range comments {
		pb[i] = &ingestv1.YouTubeComment{
			Id:              c.ID,
			ParentId:        c.ParentID,
			Author:          c.Author,
			AuthorId:        c.AuthorID,
			Text:            c.Text,
			PublishedAtUnix: c.PublishedAtUnix,
			LikeCount:       c.LikeCount,
			PinnedBy:        c.PinnedBy,
		}
	}
	return connect.NewResponse(&ingestv1.FetchCommentsResponse{Comments: pb}), nil
}
