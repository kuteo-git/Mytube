// Package rpc adapts the ranking use cases to ConnectRPC.
package rpc

import (
	"context"
	"strconv"
	"time"

	"connectrpc.com/connect"

	recsysv1 "github.com/lucnguyen/local-youtube/gen/go/recsys/v1"
	"github.com/lucnguyen/local-youtube/services/recsys/internal/domain"
	"github.com/lucnguyen/local-youtube/services/recsys/internal/usecase"
)

type Server struct {
	ranker *usecase.Ranker
}

func NewServer(ranker *usecase.Ranker) *Server {
	return &Server{ranker: ranker}
}

var reasons = map[domain.Reason]recsysv1.RecommendationReason{
	domain.ReasonContinueWatching:  recsysv1.RecommendationReason_RECOMMENDATION_REASON_CONTINUE_WATCHING,
	domain.ReasonRecentlyAdded:     recsysv1.RecommendationReason_RECOMMENDATION_REASON_RECENTLY_ADDED,
	domain.ReasonNeverWatched:      recsysv1.RecommendationReason_RECOMMENDATION_REASON_NEVER_WATCHED,
	domain.ReasonSubscribedChannel: recsysv1.RecommendationReason_RECOMMENDATION_REASON_SUBSCRIBED_CHANNEL,
	domain.ReasonRewatch:           recsysv1.RecommendationReason_RECOMMENDATION_REASON_REWATCH,
	domain.ReasonSameChannel:       recsysv1.RecommendationReason_RECOMMENDATION_REASON_SAME_CHANNEL,
	domain.ReasonSharedTags:        recsysv1.RecommendationReason_RECOMMENDATION_REASON_SHARED_TAGS,
	domain.ReasonBounced:           recsysv1.RecommendationReason_RECOMMENDATION_REASON_BOUNCED,
	domain.ReasonDiscovery:         recsysv1.RecommendationReason_RECOMMENDATION_REASON_DISCOVERY,
}

var signalTypes = map[recsysv1.SignalType]domain.SignalType{
	recsysv1.SignalType_SIGNAL_TYPE_WATCH:       domain.SignalWatch,
	recsysv1.SignalType_SIGNAL_TYPE_LIKE:        domain.SignalLike,
	recsysv1.SignalType_SIGNAL_TYPE_DISLIKE:     domain.SignalDislike,
	recsysv1.SignalType_SIGNAL_TYPE_SUBSCRIBE:   domain.SignalSubscribe,
	recsysv1.SignalType_SIGNAL_TYPE_UNSUBSCRIBE: domain.SignalUnsubscribe,
	recsysv1.SignalType_SIGNAL_TYPE_SEARCH:      domain.SignalSearch,
	recsysv1.SignalType_SIGNAL_TYPE_SKIP:        domain.SignalSkip,
}

func toProto(ranked []domain.RankedVideo) []*recsysv1.RankedVideo {
	out := make([]*recsysv1.RankedVideo, 0, len(ranked))
	for _, r := range ranked {
		out = append(out, &recsysv1.RankedVideo{
			VideoId: r.VideoID,
			Score:   float32(r.Score),
			Reason:  reasons[r.Reason],
		})
	}
	return out
}

func (s *Server) GetFeed(ctx context.Context, req *connect.Request[recsysv1.GetFeedRequest]) (*connect.Response[recsysv1.GetFeedResponse], error) {
	snapshotID, offset := decodeToken(req.Msg.GetPageToken())

	// An absent mix leaves every field zero, which normalised() reads as
	// "unset" and answers with the defaults — so a caller that has never heard
	// of the setting gets exactly the feed it always got.
	mix := usecase.FeedMix{
		Subscribed: int(req.Msg.GetMix().GetSubscribedPercent()),
		Affinity:   int(req.Msg.GetMix().GetAffinityPercent()),
		Discovery:  int(req.Msg.GetMix().GetDiscoveryPercent()),
	}

	page, err := s.ranker.GetFeedPage(ctx, req.Msg.GetUserId(), req.Msg.GetCategory(),
		snapshotID, req.Msg.GetPageSize(), offset, mix, req.Msg.GetLanguages(),
		tuningFrom(req.Msg.GetTuning()))
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	next := ""
	if page.Remaining > 0 {
		next = encodeToken(page.SnapshotID, offset+int32(len(page.Videos)))
	}
	return connect.NewResponse(&recsysv1.GetFeedResponse{
		Videos:         toProto(page.Videos),
		NextPageToken:  next,
		RemainingCount: int32(page.Remaining),
	}), nil
}

// GetMissed pages a plain ordering rather than a frozen one, so its token
// carries only two things: which channel the list started at, and how far into
// it the reader is. See usecase.GetMissed for why there is no snapshot to name.
//
// **The rotation is minted here, on the first page of a pull, and then carried.**
// A refresh arrives with no token and gets a new one, which is what makes
// pulling the list down change it; every later page of that same pull sends the
// token back and keeps the ordering it started reading. Choosing it per request
// instead would reshuffle underneath a reader between page one and page two.
//
// The clock is the source. Nothing here needs randomness that anybody could not
// predict — it needs a different number than last time, and the nanosecond is
// that with no seeded generator to hold.
func (s *Server) GetMissed(ctx context.Context, req *connect.Request[recsysv1.GetMissedRequest]) (*connect.Response[recsysv1.GetMissedResponse], error) {
	carried, offset := decodeToken(req.Msg.GetPageToken())
	rotation, err := strconv.ParseInt(carried, 10, 64)
	if err != nil || rotation < 0 {
		rotation = time.Now().UnixNano()
	}

	page, err := s.ranker.GetMissed(ctx, req.Msg.GetUserId(),
		time.Duration(req.Msg.GetWithinHours())*time.Hour,
		req.Msg.GetPageSize(), offset, req.Msg.GetLanguages(), rotation)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	next := ""
	if page.Remaining > 0 {
		next = encodeToken(strconv.FormatInt(rotation, 10), offset+int32(len(page.Videos)))
	}
	return connect.NewResponse(&recsysv1.GetMissedResponse{
		Videos:         toProto(page.Videos),
		NextPageToken:  next,
		RemainingCount: int32(page.Remaining),
	}), nil
}

func (s *Server) GetUpNext(ctx context.Context, req *connect.Request[recsysv1.GetUpNextRequest]) (*connect.Response[recsysv1.GetUpNextResponse], error) {
	ranked, nextToken, err := s.ranker.GetUpNext(ctx, req.Msg.GetUserId(), req.Msg.GetCurrentVideoId(),
		req.Msg.GetChannelFilter(), req.Msg.GetPageSize(), req.Msg.GetPageToken())
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&recsysv1.GetUpNextResponse{
		Videos:        toProto(ranked),
		NextPageToken: nextToken,
	}), nil
}

func (s *Server) GetMostWatched(ctx context.Context, req *connect.Request[recsysv1.GetMostWatchedRequest]) (*connect.Response[recsysv1.GetMostWatchedResponse], error) {
	ranked, err := s.ranker.MostWatched(ctx, req.Msg.GetUserId(), req.Msg.GetLimit(), unixOrZero(req.Msg.GetSince()), unixOrZero(req.Msg.GetUntil()))
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&recsysv1.GetMostWatchedResponse{Videos: toProto(ranked)}), nil
}

func (s *Server) RecordSignal(ctx context.Context, req *connect.Request[recsysv1.RecordSignalRequest]) (*connect.Response[recsysv1.RecordSignalResponse], error) {
	signal := domain.Signal{
		UserID:          req.Msg.GetUserId(),
		Type:            signalTypes[req.Msg.GetType()],
		VideoID:         req.Msg.GetVideoId(),
		Query:           req.Msg.GetQuery(),
		WatchedFraction: req.Msg.GetWatchedFraction(),
	}
	if ts := req.Msg.GetOccurredAt(); ts != nil {
		signal.OccurredAt = ts.AsTime()
	}
	if signal.Type == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errUnknownSignal)
	}

	if err := s.ranker.RecordSignal(ctx, signal); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&recsysv1.RecordSignalResponse{}), nil
}

func (s *Server) DeleteUserData(ctx context.Context, req *connect.Request[recsysv1.DeleteUserDataRequest]) (*connect.Response[recsysv1.DeleteUserDataResponse], error) {
	signals, impressions, err := s.ranker.DeleteUserData(ctx, req.Msg.GetUserId(), req.Msg.GetDryRun())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	return connect.NewResponse(&recsysv1.DeleteUserDataResponse{
		Signals:     signals,
		Impressions: impressions,
	}), nil
}

func (s *Server) RecordImpressions(ctx context.Context, req *connect.Request[recsysv1.RecordImpressionsRequest]) (*connect.Response[recsysv1.RecordImpressionsResponse], error) {
	if err := s.ranker.RecordImpressions(ctx, req.Msg.GetUserId(), req.Msg.GetVideoIds()); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&recsysv1.RecordImpressionsResponse{}), nil
}

// ExplainFeed hands back the ranker's working, unchanged.
//
// No shaping happens here beyond turning the breakdown into protobuf. The
// endpoint's only value is that it says exactly what the ranker did, and an
// adapter that tidied the numbers on the way out would remove the reason to have
// it at all.
func (s *Server) ExplainFeed(
	ctx context.Context, req *connect.Request[recsysv1.ExplainFeedRequest],
) (*connect.Response[recsysv1.ExplainFeedResponse], error) {
	mix := usecase.FeedMix{
		Subscribed: int(req.Msg.GetMix().GetSubscribedPercent()),
		Affinity:   int(req.Msg.GetMix().GetAffinityPercent()),
		Discovery:  int(req.Msg.GetMix().GetDiscoveryPercent()),
	}

	breakdowns, err := s.ranker.ExplainFeed(ctx, req.Msg.GetUserId(),
		req.Msg.GetCategory(), mix, req.Msg.GetLanguages(),
		tuningFrom(req.Msg.GetTuning()))
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	out := make([]*recsysv1.VideoExplanation, 0, len(breakdowns))
	for _, b := range breakdowns {
		out = append(out, &recsysv1.VideoExplanation{
			VideoId:        b.VideoID,
			ExcludedReason: b.Excluded,
			Components:     b.Components(),
			Score:          b.Score,
			Reason:         reasons[b.Reason],
			Slot:           b.Slot.String(),
			Position:       int32(b.Position),
		})
	}
	return connect.NewResponse(&recsysv1.ExplainFeedResponse{Videos: out}), nil
}

// tuningFrom carries protobuf's optional fields across as pointers.
//
// The presence distinction survives the whole way, and it has to: a session
// blend of zero is a real setting — "ignore what I am watching right now" — and
// an absent field means "use the built-in value". Flattening them would make an
// older gateway that sends no tuning at all look like one asking for zeros, and
// a zero maximum age is a feed with nothing in it.
func tuningFrom(t *recsysv1.RankingTuning) usecase.Tuning {
	if t == nil {
		return usecase.Tuning{}
	}
	out := usecase.Tuning{
		SessionBlend:        t.SessionBlend,
		RecencyHalfLifeDays: t.RecencyHalfLifeDays,
		SoftmaxTemperature:  t.SoftmaxTemperature,
		ChannelBalance:      t.ChannelBalance,
	}
	if t.FreshSubscribedPercent != nil {
		v := int(*t.FreshSubscribedPercent)
		out.FreshSubscribedPercent = &v
	}
	if t.FreshnessWindowHours != nil {
		v := int(*t.FreshnessWindowHours)
		out.FreshnessWindowHours = &v
	}
	if t.MaxPublishedAgeDays != nil {
		v := int(*t.MaxPublishedAgeDays)
		out.MaxPublishedAgeDays = &v
	}
	if t.SamplePoolSize != nil {
		v := int(*t.SamplePoolSize)
		out.SamplePoolSize = &v
	}
	return out
}

// unixOrZero is the zero time for 0: an open side of a range.
func unixOrZero(seconds int64) time.Time {
	if seconds == 0 {
		return time.Time{}
	}
	return time.Unix(seconds, 0)
}
