// Package catalogclient pulls the video projection from the catalog service.
//
// This is the only channel between the two services. Recsys never touches the
// catalog database; it asks over RPC and caches the answer briefly, because a
// library of a few hundred videos changes far more slowly than the feed is
// requested.
package catalogclient

import (
	"context"
	"net/http"
	"sync"
	"time"

	"connectrpc.com/connect"
	"golang.org/x/sync/singleflight"

	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
	"github.com/lucnguyen/local-youtube/gen/go/catalog/v1/catalogv1connect"
	"github.com/lucnguyen/local-youtube/services/recsys/internal/domain"
)

const pageSize = 500

// How long a background refresh may take before it is abandoned. Generous,
// because nothing is waiting on it; bounded, because a hung catalog must not
// hold every refresh after it for ever.
const refreshTimeout = 2 * time.Minute

type FeatureSource struct {
	client catalogv1connect.CatalogServiceClient
	ttl    time.Duration

	mu       sync.Mutex
	cached   []domain.VideoFeatures
	cachedAt time.Time
	loaded   bool

	walk singleflight.Group
}

func New(httpClient *http.Client, baseURL string, ttl time.Duration) *FeatureSource {
	return &FeatureSource{
		client: catalogv1connect.NewCatalogServiceClient(httpClient, baseURL),
		ttl:    ttl,
	}
}

// ListVideoFeatures answers from the projection, refreshing it in the
// background rather than in front of the caller.
//
// The refresh reads the whole library — measured at 43,079 videos, about 1.3s —
// and blocking on it once per TTL put that second and a third onto one feed
// request in every thirty. A viewer pulling the grid down cannot tell a slow
// server from a broken one, and the projection they would have been served
// instead is a few seconds out of date on a library that changes hourly. So a
// stale answer is served and the refresh runs behind it.
//
// The one caller that still waits is the first after a restart, which has
// nothing stale to be served.
//
// Those who come while nothing is held wait for one walk between them.
func (f *FeatureSource) ListVideoFeatures(ctx context.Context) ([]domain.VideoFeatures, error) {
	f.mu.Lock()
	cached, loaded, fresh := f.cached, f.loaded, time.Since(f.cachedAt) < f.ttl
	f.mu.Unlock()
	if loaded && fresh {
		return cached, nil
	}

	walked := f.walk.DoChan("library", f.refresh)
	if loaded {
		return cached, nil
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case r := <-walked:
		if r.Err != nil {
			return nil, r.Err
		}
		return r.Val.([]domain.VideoFeatures), nil
	}
}

// refresh replaces the projection. Its context is its own: hung off the
// request that started it, the walk would end for everybody waiting on it the
// moment that viewer left. A walk that fails leaves what is held, and the next
// request tries again.
func (f *FeatureSource) refresh() (any, error) {
	ctx, cancel := context.WithTimeout(context.Background(), refreshTimeout)
	defer cancel()

	features, err := f.fetchAll(ctx)
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cached, f.cachedAt, f.loaded = features, time.Now(), true
	return features, nil
}

func (f *FeatureSource) fetchAll(ctx context.Context) ([]domain.VideoFeatures, error) {
	var (
		out   []domain.VideoFeatures
		token string
	)

	for {
		resp, err := f.client.ListVideoFeatures(ctx, connect.NewRequest(&catalogv1.ListVideoFeaturesRequest{
			PageSize:  pageSize,
			PageToken: token,
		}))
		if err != nil {
			return nil, err
		}

		for _, v := range resp.Msg.GetVideos() {
			out = append(out, domain.VideoFeatures{
				VideoID:         v.GetVideoId(),
				ChannelID:       v.GetChannelId(),
				Topics:          v.GetTopics(),
				Hashtags:        v.GetHashtags(),
				PublishedAt:     v.GetPublishedAt().AsTime(),
				AddedAt:         v.GetAddedAt().AsTime(),
				DurationSeconds: v.GetDurationSeconds(),
				IsShort:         v.GetIsShort(),
				IsLive:          v.GetIsLiveNow(),
				DiscoveredVia:   v.GetDiscoveredVia(),
				MediaState:      v.GetMediaState().String(),
				Language:        v.GetLanguage(),
				ViewCount:       v.GetViewCount(),
			})
		}

		token = resp.Msg.GetNextPageToken()
		if token == "" {
			return out, nil
		}
	}
}
