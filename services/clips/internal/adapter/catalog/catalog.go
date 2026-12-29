// Package catalog is the clips service's way into the catalogue: what a
// profile has watched on Mytube, read and never written.
package catalog

import (
	"context"

	"connectrpc.com/connect"

	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
	"github.com/lucnguyen/local-youtube/gen/go/catalog/v1/catalogv1connect"
	"github.com/lucnguyen/local-youtube/services/clips/internal/domain"
)

type History struct {
	client catalogv1connect.CatalogServiceClient
}

func New(client catalogv1connect.CatalogServiceClient) History { return History{client} }

// Lean leaves films out: the household's Plex is no sign of what somebody
// likes in a clip.
func (h History) Lean(ctx context.Context, userID string) (domain.Lean, error) {
	res, err := h.client.ListHistory(ctx, connect.NewRequest(&catalogv1.ListHistoryRequest{UserId: userID, PageSize: 100}))
	if err != nil {
		return domain.Lean{}, err
	}
	var videos []domain.Video
	for _, v := range res.Msg.GetVideos() {
		switch v.GetKind() {
		case catalogv1.VideoKind_VIDEO_KIND_MOVIE, catalogv1.VideoKind_VIDEO_KIND_EPISODE:
		default:
			videos = append(videos, domain.Video{Language: v.GetSpokenLanguage(), Topics: v.GetTopics()})
		}
	}
	return domain.LeanOf(videos), nil
}
