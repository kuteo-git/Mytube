package timedtext

import (
	"context"
	"log/slog"

	"github.com/lucnguyen/local-youtube/services/ingest/internal/domain"
)

// captionSource is the one thing both ways of fetching captions have in common.
type captionSource interface {
	FetchSubtitles(ctx context.Context, videoURL, videoID string, height int32) ([]domain.SubtitleTrack, bool)
}

// remoteSource is the proxied helper. Beside its tracks it can pass on YouTube's
// own answer about the video's captions, which the local path cannot tell
// apart from a response it no longer knows how to read.
type remoteSource interface {
	Transcript(ctx context.Context, videoID string, height int32) (tracks []domain.SubtitleTrack, settled bool)
}

// First tries three ways of getting captions, cheapest and nearest first.
//
//  1. the local player call — one request to list, one to take;
//  2. the same lookup sent out through a proxy, if one is configured;
//  3. yt-dlp.
//
// Each is there for a different failure. The local path is right nearly always
// and reads YouTube's own player response, a shape nobody promised will stay
// the same. yt-dlp is behind it because keeping up with that shape is that
// project's whole business — the day it changes, captions must go on working
// rather than stop for everybody until somebody notices.
//
// The proxied path sits between them because it answers the one failure neither
// of the others can: YouTube refusing this **address**. Measured on 2026-08-27,
// that lasted thirteen hours while videos played normally throughout, and on
// 2026-08-28 four videos in one minute were refused 4 of 4 directly and answered
// 4 of 4 through a rotating residential proxy. Both local paths leave by the
// same front door, so when it is shut they are shut together.
//
// It was written as "another machine", and that premise was wrong: another
// machine in the same house has the same public address and is refused in the
// same minute — measured on this household's Home Assistant box. A second door
// in the same wall is not a second door. What the helper on :8185 provides is
// not a different computer but a library that can be pointed at a proxy.
//
// The order is the point twice over. yt-dlp costs four hits on the endpoint
// that is refusing us, so it is what happens last, never first. And a refusal
// **skips** it: asking the same endpoint four more times in the same minute
// gets refused too, louder. So does the helper passing on YouTube's own answer
// about the video (captions off, unplayable, blocked): yt-dlp has never changed
// that answer, and its passes are what YouTube meets with a bot check.
type First struct {
	cheap    captionSource
	remote   remoteSource
	fallback captionSource
	logger   *slog.Logger
}

// NewFirst wires the three. `remote` may be nil, and it answers nothing until a
// proxy is configured — which is the ordinary state on a fresh install.
func NewFirst(cheap captionSource, remote remoteSource, fallback captionSource, logger *slog.Logger) *First {
	return &First{cheap: cheap, remote: remote, fallback: fallback, logger: logger}
}

func (f *First) FetchSubtitles(ctx context.Context, videoURL, videoID string, height int32) ([]domain.SubtitleTrack, bool) {
	tracks, refused := f.cheap.FetchSubtitles(ctx, videoURL, videoID, height)
	if len(tracks) > 0 {
		return tracks, false
	}

	// The refusal is exactly what the proxy is for, so this is tried *before*
	// the refusal is passed on rather than after everything else has failed.
	// With no proxy configured it answers nothing and costs nothing.
	//
	// It used to be described as "the other machine", which is what this was
	// before the premise was measured: another machine in the same house has
	// the same public address and is refused in the same minute. What differs
	// now is the address the request leaves by, not which computer makes it.
	settled := false
	if f.remote != nil {
		var remoteTracks []domain.SubtitleTrack
		remoteTracks, settled = f.remote.Transcript(ctx, videoID, height)
		if len(remoteTracks) > 0 {
			f.logger.Info("captions came through the proxy", "video", videoID)
			return remoteTracks, false
		}
	}

	// Still refused, and nobody else could help. Not yt-dlp: it leaves by the
	// same door. The retry table waits the block out.
	if refused {
		return nil, true
	}

	// yt-dlp is behind the local path for the day YouTube's response changes
	// shape and the local path reads "no tracks" out of a video that has them.
	// A second reader, maintained by other people, answering for the video is
	// not that day. Asked anyway, yt-dlp found nothing in 121 tries of 121
	// and drew every bot check, each shutting this address for two minutes.
	if settled {
		f.logger.Info("captions: none upstream", "video", videoID)
		return nil, false
	}

	f.logger.Info("captions: falling back to yt-dlp", "video", videoID)
	return f.fallback.FetchSubtitles(ctx, videoURL, videoID, height)
}
