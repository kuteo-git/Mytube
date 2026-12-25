package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"connectrpc.com/connect"
	"golang.org/x/sync/singleflight"

	ingestv1 "github.com/lucnguyen/local-youtube/gen/go/ingest/v1"
)

// The pictures under MEDIA_ROOT are a cache of YouTube's. The catalog keeps
// only the local path, so a deleted one answered 404 until a scan happened to
// meet that video again, which for most of the library was never. A picture
// that is missing or is not a picture is therefore fetched again by the request
// that found it so.
var (
	thumbnailFile = regexp.MustCompile(`^thumbnails/([A-Za-z0-9_-]{11})\.jpg$`)
	channelFile   = regexp.MustCompile(`^channels/(UC[A-Za-z0-9_-]{22})/(avatar|banner)\.jpg$`)
)

const (
	artworkPatience = 3 * time.Second
	artworkTimeout  = 45 * time.Second
	// Long enough that a channel with no banner is not asked about on every
	// visit, short enough that a refusal is forgotten the same evening.
	artworkRetry    = 10 * time.Minute
	artworkMaxBytes = 16 << 20
	// A page of missing avatars is one request to YouTube each, and bursts are
	// what gets this address refused (CLAUDE.md §8, risk 6).
	artworkChannelsAtOnce = 2
)

type artworkFetcher struct {
	client   *http.Client
	patience time.Duration
	flight   singleflight.Group
	failed   askedRecently
	channels chan struct{}
}

func newArtworkFetcher() *artworkFetcher {
	return &artworkFetcher{
		client:   &http.Client{Timeout: 15 * time.Second},
		patience: artworkPatience,
		channels: make(chan struct{}, artworkChannelsAtOnce),
	}
}

// MediaHandler serves MEDIA_ROOT, putting back any artwork that has gone.
func (g *Gateway) MediaHandler() http.Handler {
	files := MediaHandler(g.mediaRoot)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rel := strings.TrimPrefix(r.URL.Path, "/")
		if (thumbnailFile.MatchString(rel) || channelFile.MatchString(rel)) &&
			!isPictureFile(filepath.Join(g.mediaRoot, rel)) && !g.restoreArtwork(r.Context(), rel) {
			w.Header().Set("Cache-Control", "no-store")
			http.NotFound(w, r)
			return
		}
		files.ServeHTTP(w, r)
	})
}

// restoreArtwork reports whether the picture is on disk now. The fetch outlives
// the wait: a browser has six connections to this host, and pictures that held
// them all would hold the page's own requests behind them.
func (g *Gateway) restoreArtwork(ctx context.Context, rel string) bool {
	// An unplugged drive makes every picture look deleted; see checkMedia.
	if _, err := os.Stat(g.mediaRoot); err != nil {
		return false
	}
	if g.artwork.failed.askedWithin(rel, time.Now(), artworkRetry) {
		return false
	}

	done := g.artwork.flight.DoChan(rel, func() (any, error) {
		fetchCtx, cancel := context.WithTimeout(context.Background(), artworkTimeout)
		defer cancel()
		path := filepath.Join(g.mediaRoot, rel)
		if isPictureFile(path) {
			return nil, nil
		}
		picture, err := g.fetchArtwork(fetchCtx, rel)
		if err == nil {
			err = writeFileAtomic(path, picture)
		}
		if err != nil {
			g.artwork.failed.claimFor(rel, time.Now(), artworkRetry)
			g.logger.Warn("artwork not restored", "path", rel, "error", err)
		}
		return nil, err
	})
	select {
	case res := <-done:
		return res.Err == nil
	case <-time.After(g.artwork.patience):
		return false
	case <-ctx.Done():
		return false
	}
}

func (g *Gateway) fetchArtwork(ctx context.Context, rel string) ([]byte, error) {
	if m := thumbnailFile.FindStringSubmatch(rel); m != nil {
		var errs error
		for _, size := range []string{"hq720", "maxresdefault", "sddefault", "hqdefault"} {
			picture, err := g.artwork.download(ctx, "https://i.ytimg.com/vi/"+m[1]+"/"+size+".jpg")
			if err == nil {
				return picture, nil
			}
			errs = errors.Join(errs, err)
		}
		return nil, errs
	}

	m := channelFile.FindStringSubmatch(rel)
	select {
	case g.artwork.channels <- struct{}{}:
		defer func() { <-g.artwork.channels }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	url, err := g.channelArtworkURL(ctx, m[1], m[2])
	if err != nil {
		return nil, err
	}
	if url == "" {
		return nil, fmt.Errorf("the channel has no %s", m[2])
	}
	return g.artwork.download(ctx, url)
}

// channelArtworkURL asks the listing for an avatar, one light request, because
// a page shows dozens of them. Only ResolveChannel knows the banner, and it
// runs yt-dlp; a banner is wanted one channel page at a time.
func (g *Gateway) channelArtworkURL(ctx context.Context, channelID, kind string) (string, error) {
	if kind == "avatar" {
		resp, err := g.ingest.ListChannelUploads(ctx, connect.NewRequest(
			&ingestv1.ListChannelUploadsRequest{Channel: channelID}))
		if err != nil {
			return "", err
		}
		return resp.Msg.GetAvatarUrl(), nil
	}
	resp, err := g.ingest.ResolveChannel(ctx, connect.NewRequest(
		&ingestv1.ResolveChannelRequest{Channel: channelID}))
	if err != nil {
		return "", err
	}
	return resp.Msg.GetBannerUrl(), nil
}

func (a *artworkFetcher) download(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, http.StatusText(resp.StatusCode))
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, artworkMaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > artworkMaxBytes || !isPicture(body) {
		return nil, fmt.Errorf("%s: not a picture", url)
	}
	return body, nil
}

func isPicture(head []byte) bool {
	return strings.HasPrefix(http.DetectContentType(head), "image/")
}

func isPictureFile(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	var head bytes.Buffer
	_, err = io.CopyN(&head, f, 512)
	return (err == nil || errors.Is(err, io.EOF)) && isPicture(head.Bytes())
}
