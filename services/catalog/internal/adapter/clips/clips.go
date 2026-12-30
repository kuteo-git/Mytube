// Package clips is the catalogue's way to the clips service, for the sweep
// that keeps both under one limit.
package clips

import (
	"context"
	"net/http"
	"time"

	"connectrpc.com/connect"

	clipsv1 "github.com/lucnguyen/local-youtube/gen/go/clips/v1"
	"github.com/lucnguyen/local-youtube/gen/go/clips/v1/clipsv1connect"
	"github.com/lucnguyen/local-youtube/services/catalog/internal/domain"
)

type Client struct {
	service clipsv1connect.ClipsServiceClient
}

func New(url string) Client {
	return Client{clipsv1connect.NewClipsServiceClient(&http.Client{Timeout: 10 * time.Second}, url)}
}

func (c Client) Spare(ctx context.Context) ([]domain.SpareClip, error) {
	res, err := c.service.ListSpare(ctx, connect.NewRequest(&clipsv1.ListSpareRequest{}))
	if err != nil {
		return nil, err
	}
	out := make([]domain.SpareClip, len(res.Msg.GetClips()))
	for i, s := range res.Msg.GetClips() {
		out[i] = domain.SpareClip{ID: s.GetId(), Bytes: s.GetBytes(), UsedAt: s.GetUsedAt().AsTime(), Seen: s.GetSeen()}
	}
	return out, nil
}

func (c Client) Evict(ctx context.Context, id string) error {
	_, err := c.service.Evict(ctx, connect.NewRequest(&clipsv1.EvictRequest{ClipId: id}))
	return err
}
