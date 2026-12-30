package api

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"
)

func clipFolder(n int) string { return fmt.Sprintf("clip-77207192840490222%02d", n) }

func TestAClipIsTranslatedAfterEachVideoAndNeverAskedAboutTwice(t *testing.T) {
	sidecar := &fakeSidecar{}
	g := sweepGateway(t, sidecar)
	for i := range 3 {
		addSweepVideo(t, g.mediaRoot, fmt.Sprint("video", i), 5, 120, time.Now().Add(-time.Hour*time.Duration(i+1)))
		addSweepVideo(t, g.mediaRoot, clipFolder(i), 40, 60, time.Now().Add(-time.Minute*time.Duration(i+1)))
	}
	if !g.coldTranslateSweepOnce(context.Background()) {
		t.Fatal("the sidecar was reached")
	}
	want := []string{"video0", clipFolder(0), "video1", clipFolder(1), "video2", clipFolder(2)}
	if got := sidecar.videosAsked(); !slices.Equal(got, want) {
		t.Fatalf("translated in the order %v", got)
	}
	if again := sidecar.duplicates(); len(again) > 0 {
		t.Fatalf("asked twice for %v", again)
	}
}

// There is no length a clip stops at, and one of an hour is not to hold up the
// videos behind it.
func TestALongClipLetsVideosAndShortClipsByAndIsFinishedAfter(t *testing.T) {
	sidecar := &fakeSidecar{}
	g := sweepGateway(t, sidecar)
	long := clipFolder(9)
	addSweepVideo(t, g.mediaRoot, long, 60, 900, time.Now())
	addSweepVideo(t, g.mediaRoot, clipFolder(1), 5, 60, time.Now().Add(-time.Hour))
	for i := range 3 {
		addSweepVideo(t, g.mediaRoot, fmt.Sprint("video", i), 5, 120, time.Now().Add(-time.Hour*time.Duration(i+1)))
	}
	if !g.coldTranslateSweepOnce(context.Background()) {
		t.Fatal("the sidecar was reached")
	}
	want := []string{"video0", clipFolder(1), "video1", long, "video2", long}
	if got := slices.Compact(sidecar.videosAsked()); !slices.Equal(got, want) {
		t.Fatalf("translated in the order %v", got)
	}
	if again := sidecar.duplicates(); len(again) > 0 || !coldDone(g.mediaRoot, long) {
		t.Fatalf("asked twice for %v, the long one done: %v", again, coldDone(g.mediaRoot, long))
	}
}

// Five waiting stop the prefetch of the captions of YouTube's new videos.
func TestClipsWaitingAreNotTheLibrarysQueue(t *testing.T) {
	g := sweepGateway(t, &fakeSidecar{})
	for i := range 6 {
		addSweepVideo(t, g.mediaRoot, clipFolder(i), 5, 60, time.Now())
	}
	addSweepVideo(t, g.mediaRoot, "video", 5, 120, time.Now())
	if got := coldCandidateIDs(g); !slices.Equal(got, []string{"video"}) {
		t.Fatalf("the library's queue is %v", got)
	}
}
