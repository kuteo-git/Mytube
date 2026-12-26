package usecase

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/lucnguyen/local-youtube/services/catalog/internal/domain"
)

type fakeEmbedder struct {
	down  bool
	calls [][]string
}

func (f *fakeEmbedder) Embed(_ context.Context, texts []string, _ domain.EmbedKind) ([][]float32, error) {
	if f.down {
		return nil, errors.New("connection refused")
	}
	f.calls = append(f.calls, texts)
	out := make([][]float32, len(texts))
	for i := range texts {
		out[i] = []float32{float32(i), 1}
	}
	return out, nil
}

func (f *fakeEmbedder) Model(context.Context) (string, error) { return "m", nil }

type fakeSemanticStore struct {
	videos      []domain.VideoText
	tracks      []domain.TranscriptTrack
	saved       []string
	transcripts map[string][]domain.TranscriptChunk
	searched    []float32
	// changed is every VideosToEmbed's ask for edited texts too.
	changed []bool
	missing []string
}

func (f *fakeSemanticStore) VideosToEmbed(_ context.Context, _ string, _ int, changed bool) ([]domain.VideoText, error) {
	f.changed = append(f.changed, changed)
	return f.videos, nil
}

func (f *fakeSemanticStore) SaveVideoVectors(_ context.Context, _ string, texts []domain.VideoText, _ [][]float32) error {
	for _, t := range texts {
		f.saved = append(f.saved, t.ID)
	}
	f.videos = nil
	return nil
}

func (f *fakeSemanticStore) TracksToEmbed(context.Context, string, int) ([]domain.TranscriptTrack, error) {
	return f.tracks, nil
}

func (f *fakeSemanticStore) SaveTranscript(_ context.Context, _ string, t domain.TranscriptTrack, chunks []domain.TranscriptChunk, _ [][]float32) error {
	if f.transcripts == nil {
		f.transcripts = map[string][]domain.TranscriptChunk{}
	}
	f.transcripts[t.VideoID] = chunks
	if t.Missing {
		f.missing = append(f.missing, t.VideoID)
	}
	f.tracks = nil
	return nil
}

func (f *fakeSemanticStore) HybridSearchVideos(_ context.Context, _ string, vector []float32, _ string, _ int) ([]domain.Video, error) {
	f.searched = vector
	return []domain.Video{{ID: "v1"}}, nil
}

func (f *fakeSemanticStore) SearchTranscripts(context.Context, []float32, string, int) ([]domain.TranscriptHit, error) {
	return nil, nil
}

func quietLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func TestTitlesAreEmbeddedBeforeCaptions(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.vtt"), []byte(rollingVTT), 0o644); err != nil {
		t.Fatal(err)
	}
	store := &fakeSemanticStore{
		videos: []domain.VideoText{{ID: "v1", Text: "Bolero | Quang Lê"}},
		tracks: []domain.TranscriptTrack{{VideoID: "a", Language: "en", Path: "a.vtt"}, {VideoID: "gone", Language: "vi", Path: "gone.vtt"}},
	}
	s := NewSemantic(store, &fakeEmbedder{}, root, quietLogger())

	if n, err := s.IndexOnce(context.Background()); err != nil || n != 1 || len(store.transcripts) != 0 {
		t.Fatalf("first pass did %d (err %v), transcripts %v: want the title alone", n, err, store.transcripts)
	}
	if n, err := s.IndexOnce(context.Background()); err != nil || n != 2 {
		t.Fatalf("second pass did %d (err %v), want both tracks", n, err)
	}
	if got := store.transcripts["a"]; len(got) != 1 || got[0].Text != "so today we are going to cook pho with beef" {
		t.Fatalf("transcript = %+v", got)
	}
	if got, ok := store.transcripts["gone"]; !ok || len(got) != 0 || len(store.missing) != 1 || store.missing[0] != "gone" {
		t.Fatalf("a missing file is marked missing, to be tried again: got %v (kept %v, missing %v)", got, ok, store.missing)
	}
	if n, _ := s.IndexOnce(context.Background()); n != 0 {
		t.Fatalf("nothing left, but did %d", n)
	}
}

func TestASearchWithTheEmbedderAwayIsWordsAlone(t *testing.T) {
	store := &fakeSemanticStore{}
	s := NewSemantic(store, &fakeEmbedder{down: true}, "", quietLogger())
	videos, semantic, err := s.HybridSearchVideos(context.Background(), "nhạc ru ngủ", "u", 10)
	if err != nil || semantic || len(videos) != 1 || store.searched != nil {
		t.Fatalf("videos %v semantic %v err %v vector %v: want words alone", videos, semantic, err, store.searched)
	}
	if _, err := s.SearchTranscripts(context.Background(), "q", "u", 5); !errors.Is(err, domain.ErrUnavailable) {
		t.Fatalf("transcripts without vectors: err %v, want unavailable", err)
	}
}

// Once every title had a vector, each pass hashed all 130,000 titles to
// find an edited one: about a second of the database, every four tracks.
func TestEditedTitlesAreLookedForAtMostHourly(t *testing.T) {
	store := &fakeSemanticStore{}
	s := NewSemantic(store, &fakeEmbedder{}, t.TempDir(), quietLogger())
	now := time.Date(2026, 12, 20, 15, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	s.IndexOnce(context.Background())
	s.IndexOnce(context.Background())
	now = now.Add(time.Hour + time.Minute)
	s.IndexOnce(context.Background())
	if want := []bool{true, false, true}; !slices.Equal(store.changed, want) {
		t.Fatalf("asked for edited titles %v, want %v", store.changed, want)
	}
}

// stuckEmbedder never answers: the service loading its model, or away.
type stuckEmbedder struct{ domain.Embedder }

func (stuckEmbedder) Embed(ctx context.Context, _ []string, _ domain.EmbedKind) ([][]float32, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestAStuckEmbeddingServiceHardlyDelaysASearch(t *testing.T) {
	store := &fakeSemanticStore{}
	s := NewSemantic(store, stuckEmbedder{}, "", slog.New(slog.DiscardHandler))
	started := time.Now()
	_, semantic, err := s.HybridSearchVideos(t.Context(), "nhạc ru ngủ", "u", 10)
	if err != nil || semantic {
		t.Fatalf("semantic %v, err %v: words alone must answer", semantic, err)
	}
	if took := time.Since(started); took > 2*time.Second {
		t.Fatalf("the search waited %v for a vector it never got", took)
	}
}
