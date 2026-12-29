package catalog

import (
	"context"
	"testing"

	"connectrpc.com/connect"

	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
	"github.com/lucnguyen/local-youtube/gen/go/catalog/v1/catalogv1connect"
	"github.com/lucnguyen/local-youtube/services/clips/internal/domain"
)

type history struct {
	catalogv1connect.CatalogServiceClient
	videos []*catalogv1.Video
}

func (h history) ListHistory(context.Context, *connect.Request[catalogv1.ListHistoryRequest]) (*connect.Response[catalogv1.ListHistoryResponse], error) {
	return connect.NewResponse(&catalogv1.ListHistoryResponse{Videos: h.videos}), nil
}

func TestFilmsSayNothingOfWhatSomebodyLikesInAClip(t *testing.T) {
	lean, err := New(history{videos: []*catalogv1.Video{
		{SpokenLanguage: "vi", Topics: []string{"Music"}},
		{SpokenLanguage: "ko", Kind: catalogv1.VideoKind_VIDEO_KIND_YOUTUBE},
		{SpokenLanguage: "en", Topics: []string{"Film & Animation"}, Kind: catalogv1.VideoKind_VIDEO_KIND_MOVIE},
		{SpokenLanguage: "en", Kind: catalogv1.VideoKind_VIDEO_KIND_EPISODE},
	}}).Lean(context.Background(), "u")
	if err != nil || lean.Regions[domain.VN] != 1 || lean.Regions[domain.KR] != 1 || lean.Regions[domain.US] != 0 || lean.Genres[domain.Music] != 1 || len(lean.Genres) != 1 {
		t.Fatalf("%+v, %v", lean, err)
	}
}
