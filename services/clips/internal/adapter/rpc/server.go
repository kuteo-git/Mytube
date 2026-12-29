// Package rpc serves the clips service over ConnectRPC.
package rpc

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	clipsv1 "github.com/lucnguyen/local-youtube/gen/go/clips/v1"
	"github.com/lucnguyen/local-youtube/services/clips/internal/domain"
	"github.com/lucnguyen/local-youtube/services/clips/internal/usecase"
)

const (
	mostAtOnce = 30
	savedPage  = 60
)

type Server struct {
	clips  *usecase.Clips
	keeper *usecase.Keeper
}

func NewServer(clips *usecase.Clips, keeper *usecase.Keeper) *Server { return &Server{clips, keeper} }

func toConnect(err error) error {
	if errors.Is(err, domain.ErrNotFound) {
		return connect.NewError(connect.CodeNotFound, err)
	}
	return connect.NewError(connect.CodeInternal, err)
}

// done answers a call that has nothing to say but whether it worked.
func done[T any](err error) (*connect.Response[T], error) {
	if err != nil {
		return nil, toConnect(err)
	}
	return connect.NewResponse(new(T)), nil
}

// RequireProfile refuses a call for a profile that names none: to the store,
// no profile is all of them.
func RequireProfile() connect.UnaryInterceptorFunc {
	return func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			if of, ok := req.Any().(interface{ GetUserId() string }); ok && of.GetUserId() == "" {
				return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("which profile?"))
			}
			return next(ctx, req)
		}
	}
}

func (s *Server) Next(ctx context.Context, req *connect.Request[clipsv1.NextRequest]) (*connect.Response[clipsv1.NextResponse], error) {
	count := min(max(int(req.Msg.GetCount()), 1), mostAtOnce)
	clips, err := s.clips.Next(ctx, req.Msg.GetUserId(), count, req.Msg.GetHave())
	if err != nil {
		return nil, toConnect(err)
	}
	return connect.NewResponse(&clipsv1.NextResponse{Clips: toClips(clips)}), nil
}

func (s *Server) Covers(ctx context.Context, req *connect.Request[clipsv1.CoversRequest]) (*connect.Response[clipsv1.CoversResponse], error) {
	count := min(max(int(req.Msg.GetCount()), 1), mostAtOnce)
	keep := req.Msg.GetKeep()
	clips, err := s.clips.Covers(ctx, req.Msg.GetUserId(), count, keep[:min(len(keep), mostAtOnce)])
	if err != nil {
		return nil, toConnect(err)
	}
	return connect.NewResponse(&clipsv1.CoversResponse{Clips: toClips(clips)}), nil
}

func (s *Server) RecordView(ctx context.Context, req *connect.Request[clipsv1.RecordViewRequest]) (*connect.Response[clipsv1.RecordViewResponse], error) {
	return done[clipsv1.RecordViewResponse](s.clips.RecordView(ctx, domain.View{
		UserID: req.Msg.GetUserId(), ClipID: req.Msg.GetClipId(), WatchedS: req.Msg.GetWatchedS(), Loops: int(req.Msg.GetLoops()),
		Picked: req.Msg.GetPicked(),
	}))
}

var reactions = map[clipsv1.Reaction]domain.Reaction{
	clipsv1.Reaction_REACTION_UNSPECIFIED: domain.NoReaction,
	clipsv1.Reaction_REACTION_LIKE:        domain.Like,
	clipsv1.Reaction_REACTION_DISLIKE:     domain.Dislike,
}

func (s *Server) SetReaction(ctx context.Context, req *connect.Request[clipsv1.SetReactionRequest]) (*connect.Response[clipsv1.SetReactionResponse], error) {
	return done[clipsv1.SetReactionResponse](s.clips.SetReaction(ctx, req.Msg.GetUserId(), req.Msg.GetClipId(), reactions[req.Msg.GetReaction()]))
}

func (s *Server) SetSaved(ctx context.Context, req *connect.Request[clipsv1.SetSavedRequest]) (*connect.Response[clipsv1.SetSavedResponse], error) {
	return done[clipsv1.SetSavedResponse](s.clips.SetSaved(ctx, req.Msg.GetUserId(), req.Msg.GetClipId(), req.Msg.GetSaved()))
}

func (s *Server) ListSaved(ctx context.Context, req *connect.Request[clipsv1.ListSavedRequest]) (*connect.Response[clipsv1.ListSavedResponse], error) {
	limit := int(req.Msg.GetLimit())
	if limit <= 0 || limit > savedPage {
		limit = savedPage
	}
	clips, err := s.clips.Saved(ctx, req.Msg.GetUserId(), limit, max(int(req.Msg.GetOffset()), 0))
	if err != nil {
		return nil, toConnect(err)
	}
	return connect.NewResponse(&clipsv1.ListSavedResponse{Clips: toClips(clips)}), nil
}

func (s *Server) SetFollowed(ctx context.Context, req *connect.Request[clipsv1.SetFollowedRequest]) (*connect.Response[clipsv1.SetFollowedResponse], error) {
	return done[clipsv1.SetFollowedResponse](s.clips.SetFollowed(ctx, req.Msg.GetUserId(), req.Msg.GetHandle(), req.Msg.GetFollowed()))
}

func (s *Server) ListFollowed(ctx context.Context, req *connect.Request[clipsv1.ListFollowedRequest]) (*connect.Response[clipsv1.ListFollowedResponse], error) {
	channels, err := s.clips.Followed(ctx, req.Msg.GetUserId())
	if err != nil {
		return nil, toConnect(err)
	}
	res := &clipsv1.ListFollowedResponse{}
	for _, c := range channels {
		res.Channels = append(res.Channels, &clipsv1.FollowedChannel{Handle: c.Handle, Name: c.Name})
	}
	return connect.NewResponse(res), nil
}

func (s *Server) ListGenres(ctx context.Context, req *connect.Request[clipsv1.ListGenresRequest]) (*connect.Response[clipsv1.ListGenresResponse], error) {
	chosen, err := s.clips.Genres(ctx, req.Msg.GetUserId())
	if err != nil {
		return nil, toConnect(err)
	}
	res := &clipsv1.ListGenresResponse{}
	for _, g := range domain.Genres {
		res.Genres = append(res.Genres, &clipsv1.Genre{Key: string(g), Chosen: chosen[g]})
	}
	return connect.NewResponse(res), nil
}

func (s *Server) ChooseGenres(ctx context.Context, req *connect.Request[clipsv1.ChooseGenresRequest]) (*connect.Response[clipsv1.ChooseGenresResponse], error) {
	genres := []domain.Genre{}
	for _, key := range req.Msg.GetKeys() {
		if !domain.KnownGenre(key) {
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("%q is no genre", key))
		}
		genres = append(genres, domain.Genre(key))
	}
	return done[clipsv1.ChooseGenresResponse](s.clips.ChooseGenres(ctx, req.Msg.GetUserId(), genres))
}

func (s *Server) ListRegions(ctx context.Context, req *connect.Request[clipsv1.ListRegionsRequest]) (*connect.Response[clipsv1.ListRegionsResponse], error) {
	chosen, err := s.clips.Regions(ctx, req.Msg.GetUserId())
	if err != nil {
		return nil, toConnect(err)
	}
	res := &clipsv1.ListRegionsResponse{}
	for _, r := range domain.Regions {
		res.Regions = append(res.Regions, &clipsv1.RegionChoice{Region: regions[r], Chosen: slices.Contains(chosen, r)})
	}
	return connect.NewResponse(res), nil
}

func (s *Server) ChooseRegions(ctx context.Context, req *connect.Request[clipsv1.ChooseRegionsRequest]) (*connect.Response[clipsv1.ChooseRegionsResponse], error) {
	var chosen []domain.Region
	for _, r := range domain.Regions {
		if slices.Contains(req.Msg.GetRegions(), regions[r]) {
			chosen = append(chosen, r)
		}
	}
	if len(chosen) == 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("no region chosen"))
	}
	return done[clipsv1.ChooseRegionsResponse](s.clips.ChooseRegions(ctx, req.Msg.GetUserId(), chosen))
}

func (s *Server) DeleteUserData(ctx context.Context, req *connect.Request[clipsv1.DeleteUserDataRequest]) (*connect.Response[clipsv1.DeleteUserDataResponse], error) {
	return done[clipsv1.DeleteUserDataResponse](s.clips.DeleteUserData(ctx, req.Msg.GetUserId()))
}

var regions = map[domain.Region]clipsv1.Region{
	domain.VN: clipsv1.Region_REGION_VN,
	domain.US: clipsv1.Region_REGION_US,
	domain.KR: clipsv1.Region_REGION_KR,
	domain.JP: clipsv1.Region_REGION_JP,
}

func toClips(clips []domain.MarkedClip) []*clipsv1.Clip {
	out := make([]*clipsv1.Clip, len(clips))
	for i, c := range clips {
		out[i] = &clipsv1.Clip{
			Id: c.ID, Handle: c.Handle, ChannelName: c.ChannelName, Text: c.Caption, Genre: string(c.Genre),
			Region: regions[c.Region], Width: int32(c.Width), Height: int32(c.Height), DurationS: c.DurationS,
			Likes: c.Likes, Saved: c.Saved, Followed: c.Followed, CaptionLanguage: c.CaptionLanguage,
		}
		for wire, r := range reactions {
			if r == c.Reaction {
				out[i].Reaction = wire
			}
		}
		if !c.PublishedAt.IsZero() {
			out[i].PublishedAt = timestamppb.New(c.PublishedAt)
		}
	}
	return out
}

func (s *Server) ListSpare(ctx context.Context, _ *connect.Request[clipsv1.ListSpareRequest]) (*connect.Response[clipsv1.ListSpareResponse], error) {
	spare, err := s.keeper.Spare(ctx)
	if err != nil {
		return nil, toConnect(err)
	}
	res := &clipsv1.ListSpareResponse{}
	for _, c := range spare {
		res.Clips = append(res.Clips, &clipsv1.SpareClip{Id: c.ID, Bytes: c.Bytes, UsedAt: timestamppb.New(c.UsedAt), Seen: c.Seen})
	}
	return connect.NewResponse(res), nil
}

func (s *Server) Evict(ctx context.Context, req *connect.Request[clipsv1.EvictRequest]) (*connect.Response[clipsv1.EvictResponse], error) {
	return done[clipsv1.EvictResponse](s.keeper.Evict(ctx, req.Msg.GetClipId()))
}
