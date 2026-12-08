package timedtext

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/lucnguyen/local-youtube/services/ingest/internal/domain"
)

type stub struct {
	calls   int
	tracks  []domain.SubtitleTrack
	refused bool
}

func (s *stub) FetchSubtitles(context.Context, string, string, int32) ([]domain.SubtitleTrack, bool) {
	s.calls++
	return s.tracks, s.refused
}

// remoteStub is the proxied helper: it answers tracks, or passes on YouTube's
// own answer about the video, or fails without saying either.
type remoteStub struct {
	calls   int
	tracks  []domain.SubtitleTrack
	settled bool
}

func (s *remoteStub) Transcript(context.Context, string, int32) ([]domain.SubtitleTrack, bool) {
	s.calls++
	return s.tracks, s.settled
}

func chain(cheap, fallback *stub) *First {
	return NewFirst(cheap, nil, fallback, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func chainWithRemote(cheap *stub, remote *remoteStub, fallback *stub) *First {
	return NewFirst(cheap, remote, fallback, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func TestTheCheapPathIsEnoughWhenItWorks(t *testing.T) {
	cheap := &stub{tracks: []domain.SubtitleTrack{{Language: "vi"}}}
	fallback := &stub{}

	tracks, refused := chain(cheap, fallback).FetchSubtitles(context.Background(), "", "v", 1080)

	if len(tracks) != 1 || refused {
		t.Fatalf("tracks=%+v refused=%v", tracks, refused)
	}
	// yt-dlp costs four hits on the endpoint that is refusing us. It must not
	// run when the one hit already worked.
	if fallback.calls != 0 {
		t.Errorf("fell back %d times, want 0", fallback.calls)
	}
}

// A refusal must not be answered by asking the same endpoint four more times in
// the same minute. That is the retry table's job, minutes later.
func TestARefusalDoesNotFallBack(t *testing.T) {
	cheap := &stub{refused: true}
	fallback := &stub{}

	_, refused := chain(cheap, fallback).FetchSubtitles(context.Background(), "", "v", 1080)

	if !refused {
		t.Error("refusal not passed on")
	}
	if fallback.calls != 0 {
		t.Errorf("fell back %d times into a refusal, want 0", fallback.calls)
	}
}

// The cheap path reads YouTube's own player response, a shape nobody promised
// will stay the same. The day it changes, captions must go on working — yt-dlp
// is a project whose whole business is keeping up with that.
func TestNothingFoundFallsBackToYtDlp(t *testing.T) {
	cheap := &stub{}
	fallback := &stub{tracks: []domain.SubtitleTrack{{Language: "en"}}}

	tracks, _ := chain(cheap, fallback).FetchSubtitles(context.Background(), "", "v", 1080)

	if fallback.calls != 1 {
		t.Fatalf("fell back %d times, want 1", fallback.calls)
	}
	if len(tracks) != 1 || tracks[0].Language != "en" {
		t.Errorf("got %+v, want the fallback's answer", tracks)
	}
}

// The other machine exists for exactly one failure: YouTube refusing this
// address. Measured at thirteen hours straight, while videos played normally —
// both local paths leave by the same front door, so when it is shut they are
// shut together.
func TestARefusalGoesToTheOtherMachine(t *testing.T) {
	cheap := &stub{refused: true}
	remote := &remoteStub{tracks: []domain.SubtitleTrack{{Language: "vi"}}}
	fallback := &stub{}

	tracks, refused := chainWithRemote(cheap, remote, fallback).
		FetchSubtitles(context.Background(), "", "v", 1080)

	if refused {
		t.Error("refused=true although the other machine answered")
	}
	if len(tracks) != 1 || tracks[0].Language != "vi" {
		t.Fatalf("got %+v, want the remote's answer", tracks)
	}
	// yt-dlp leaves by the same door as the path that was just refused.
	if fallback.calls != 0 {
		t.Errorf("fell back %d times, want 0", fallback.calls)
	}
}

// A remote that cannot help must not turn a refusal into something else. The
// video still belongs in the retry queue, and yt-dlp is still the wrong answer.
func TestARemoteThatCannotHelpLeavesTheRefusalStanding(t *testing.T) {
	cheap := &stub{refused: true}
	remote := &remoteStub{}
	fallback := &stub{}

	_, refused := chainWithRemote(cheap, remote, fallback).
		FetchSubtitles(context.Background(), "", "v", 1080)

	if !refused {
		t.Error("refusal lost")
	}
	if fallback.calls != 0 {
		t.Errorf("fell back %d times into a refusal, want 0", fallback.calls)
	}
}

// Nobody has to run a second machine. Unconfigured is the ordinary state and
// must cost nothing.
func TestNoRemoteConfiguredChangesNothing(t *testing.T) {
	cheap := &stub{}
	fallback := &stub{tracks: []domain.SubtitleTrack{{Language: "en"}}}

	tracks, _ := chain(cheap, fallback).FetchSubtitles(context.Background(), "", "v", 1080)

	if len(tracks) != 1 || fallback.calls != 1 {
		t.Errorf("tracks=%+v fallbackCalls=%d", tracks, fallback.calls)
	}
}

// The remote is not asked when the local path already worked: it is a second
// door, not a second opinion.
func TestTheRemoteIsNotAskedWhenTheLocalPathWorked(t *testing.T) {
	cheap := &stub{tracks: []domain.SubtitleTrack{{Language: "vi"}}}
	remote := &remoteStub{}
	fallback := &stub{}

	chainWithRemote(cheap, remote, fallback).FetchSubtitles(context.Background(), "", "v", 1080)

	if remote.calls != 0 || fallback.calls != 0 {
		t.Errorf("remote=%d fallback=%d, want 0 and 0", remote.calls, fallback.calls)
	}
}

// The local path finding no tracks and youtube_transcript_api passing on
// YouTube's own answer ("TranscriptsDisabled", "RequestBlocked") is the
// question answered. yt-dlp was asked anyway 121 times from 2026-12-05 to
// 12-08, found nothing every time, and its caption passes are what YouTube
// answered with a bot check, shutting this address for two minutes and every
// playback of a video not yet downloaded with it.
func TestCaptionsUpstreamSaysAreAbsentAreNotAskedForAgain(t *testing.T) {
	cheap := &stub{}
	remote := &remoteStub{settled: true}
	fallback := &stub{tracks: []domain.SubtitleTrack{{Language: "en"}}}

	tracks, refused := chainWithRemote(cheap, remote, fallback).
		FetchSubtitles(context.Background(), "", "v", 1080)

	if fallback.calls != 0 {
		t.Errorf("fell back %d times for a video with no captions, want 0", fallback.calls)
	}
	if len(tracks) != 0 || refused {
		t.Errorf("tracks=%+v refused=%v, want none and not refused", tracks, refused)
	}
}

// A helper that failed for its own reasons (its proxy, its connection) has said
// nothing about the video, so the local path's empty answer is still the one
// that might be a changed response shape.
func TestARemoteThatSaidNothingStillFallsBack(t *testing.T) {
	cheap := &stub{}
	remote := &remoteStub{}
	fallback := &stub{tracks: []domain.SubtitleTrack{{Language: "en"}}}

	tracks, _ := chainWithRemote(cheap, remote, fallback).
		FetchSubtitles(context.Background(), "", "v", 1080)

	if fallback.calls != 1 || len(tracks) != 1 {
		t.Errorf("fallbackCalls=%d tracks=%+v, want the fallback's answer", fallback.calls, tracks)
	}
}

// This address being refused outranks the helper's answer: the video belongs in
// the retry queue, which a settled answer would take it out of.
func TestARefusalOutranksASettledAnswer(t *testing.T) {
	cheap := &stub{refused: true}
	remote := &remoteStub{settled: true}
	fallback := &stub{}

	_, refused := chainWithRemote(cheap, remote, fallback).
		FetchSubtitles(context.Background(), "", "v", 1080)

	if !refused || fallback.calls != 0 {
		t.Errorf("refused=%v fallbackCalls=%d, want true and 0", refused, fallback.calls)
	}
}
