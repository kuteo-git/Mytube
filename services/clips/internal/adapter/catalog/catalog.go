// Package catalog is the clips service's way into the catalogue: what a
// profile has watched on Mytube, read and never written.
package catalog

import (
	"context"

	"connectrpc.com/connect"

	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
	"github.com/lucnguyen/local-youtube/gen/go/catalog/v1/catalogv1connect"
)

type History struct {
	client catalogv1connect.CatalogServiceClient
}

func New(client catalogv1connect.CatalogServiceClient) History { return History{client} }

func (h History) Topics(ctx context.Context, userID string) ([]string, error) {
	res, err := h.client.ListHistory(ctx, connect.NewRequest(&catalogv1.ListHistoryRequest{UserId: userID, PageSize: 100}))
	if err != nil {
		return nil, err
	}
	var topics []string
	for _, video := range res.Msg.GetVideos() {
		topics = append(topics, video.GetTopics()...)
	}
	return topics, nil
}
