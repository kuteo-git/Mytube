package rpc

import (
	"context"
	"testing"

	"connectrpc.com/connect"

	clipsv1 "github.com/lucnguyen/local-youtube/gen/go/clips/v1"
	"github.com/lucnguyen/local-youtube/services/clips/internal/domain"
	"github.com/lucnguyen/local-youtube/services/clips/internal/usecase"
)

func TestEveryRegionIsNamedOnTheWire(t *testing.T) {
	for _, r := range domain.Regions {
		if regions[r] == clipsv1.Region_REGION_UNSPECIFIED {
			t.Errorf("%s has no name", r)
		}
	}
}

func TestNoRegionAtAllIsRefused(t *testing.T) {
	s := NewServer(usecase.NewClips(nil, nil, nil, nil), nil)
	for _, chosen := range [][]clipsv1.Region{nil, {clipsv1.Region_REGION_UNSPECIFIED}} {
		_, err := s.ChooseRegions(context.Background(), connect.NewRequest(&clipsv1.ChooseRegionsRequest{UserId: "u", Regions: chosen}))
		if connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("%v gave %v", chosen, err)
		}
	}
}
