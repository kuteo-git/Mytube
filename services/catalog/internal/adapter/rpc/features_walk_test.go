package rpc

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"connectrpc.com/connect"

	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
	"github.com/lucnguyen/local-youtube/services/catalog/internal/domain"
	"github.com/lucnguyen/local-youtube/services/catalog/internal/usecase"
)

// libraryRepo is a library sorted by id that changes between two pages.
type libraryRepo struct {
	domain.Repository
	ids     []string
	between func(r *libraryRepo)
}

func (r *libraryRepo) ListVideoFeatures(_ context.Context, after string, limit int32) ([]domain.VideoFeatures, error) {
	var out []domain.VideoFeatures
	for _, id := range r.ids {
		if id > after && len(out) < int(limit) {
			out = append(out, domain.VideoFeatures{VideoID: id})
		}
	}
	if r.between != nil {
		r.between(r)
		r.between = nil
	}
	return out, nil
}

func walk(t *testing.T, repo *libraryRepo, size int32) []string {
	t.Helper()
	s := NewServer(usecase.NewCatalog(repo, nil), nil)
	var got []string
	token := ""
	for range 100 {
		resp, err := s.ListVideoFeatures(t.Context(), connect.NewRequest(
			&catalogv1.ListVideoFeaturesRequest{PageSize: size, PageToken: token}))
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range resp.Msg.GetVideos() {
			got = append(got, v.GetVideoId())
		}
		if token = resp.Msg.GetNextPageToken(); token == "" {
			return got
		}
	}
	t.Fatal("the walk never ended")
	return nil
}

func library(n int) []string {
	ids := make([]string, n)
	for i := range ids {
		ids[i] = fmt.Sprintf("v%04d", i)
	}
	return ids
}

func TestAWalkReadsEveryVideoOnce(t *testing.T) {
	for _, n := range []int{0, 1, 4, 5, 6, 10, 23} {
		if got := walk(t, &libraryRepo{ids: library(n)}, 5); !slices.Equal(got, library(n)) {
			t.Errorf("%d videos: walked %v", n, got)
		}
	}
}

// By offset, a video deleted from a page already read moved every later one
// up a place, and the walk skipped the first of the next page.
func TestAVideoDeletedMidWalkHidesNoOther(t *testing.T) {
	repo := &libraryRepo{ids: library(12), between: func(r *libraryRepo) { r.ids = r.ids[1:] }}
	if got := walk(t, repo, 5); !slices.Equal(got, library(12)) {
		t.Fatalf("walked %v", got)
	}
}

// A page size over the cap still walks on: the page is full at the cap.
func TestAnOversizedPageStillWalksOn(t *testing.T) {
	if got := walk(t, &libraryRepo{ids: library(2300)}, 5000); len(got) != 2300 {
		t.Fatalf("walked %d of 2300", len(got))
	}
}
