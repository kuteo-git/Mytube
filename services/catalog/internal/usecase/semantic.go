package usecase

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/lucnguyen/local-youtube/services/catalog/internal/domain"
)

const (
	// Rows per pass of the indexer: one embedding request each.
	videoEmbedBatch = 64
	// Passages per embedding request: about 0.8 s of the service, which
	// encodes one request at a time, so a person's query never waits long
	// behind the indexer.
	chunkEmbedBatch = 16
	// The indexer's rest between two requests, a gap a query takes.
	embedBreath = 200 * time.Millisecond
	// How often every title is hashed to find one that was edited.
	changedScanEvery = time.Hour
	// Tracks per pass: a track is a few dozen passages.
	trackEmbedBatch = 4
	// How long the indexer rests once everything has a vector.
	indexerIdle = 5 * time.Minute
	// How long it rests after the embedding service did not answer.
	indexerBackoff = time.Minute
	// A question's own vector: past this the search is words alone. Twice the
	// longest wait measured behind the indexer (0.72 s); a model still loading
	// takes 17 s, which no question waits for.
	queryEmbedTimeout = 1500 * time.Millisecond
	maxSemanticLimit  = 100
)

// Semantic searches by meaning, and keeps the vectors it searches up to date.
type Semantic struct {
	store     domain.SemanticStore
	embedder  domain.Embedder
	mediaRoot string
	logger    *slog.Logger
	// pause is how the indexer rests; replaced in tests.
	pause func(ctx context.Context, d time.Duration) bool
	now   func() time.Time
	// changedScanAt is when edited titles were last looked for.
	changedScanAt time.Time
}

func NewSemantic(store domain.SemanticStore, embedder domain.Embedder, mediaRoot string, logger *slog.Logger) *Semantic {
	return &Semantic{store: store, embedder: embedder, mediaRoot: mediaRoot, logger: logger, pause: sleep, now: time.Now}
}

func sleep(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

func clampSemantic(limit int32) int {
	if limit <= 0 {
		return defaultPageSize
	}
	return min(int(limit), maxSemanticLimit)
}

// queryVector is the question's vector, or nil when the embedding service is
// slow or away: a search must answer either way.
func (s *Semantic) queryVector(ctx context.Context, query string) []float32 {
	ctx, cancel := context.WithTimeout(ctx, queryEmbedTimeout)
	defer cancel()
	vectors, err := s.embedder.Embed(ctx, []string{query}, domain.EmbedQuery)
	if err != nil || len(vectors) != 1 {
		s.logger.Warn("query not embedded", "error", err)
		return nil
	}
	return vectors[0]
}

// HybridSearchVideos answers with words and meaning fused; semantic says
// whether meaning took part.
func (s *Semantic) HybridSearchVideos(ctx context.Context, query, userID string, limit int32) ([]domain.Video, bool, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, false, nil
	}
	vector := s.queryVector(ctx, query)
	videos, err := s.store.HybridSearchVideos(ctx, query, vector, userID, clampSemantic(limit))
	return videos, vector != nil, err
}

// SearchTranscripts finds the passages nearest a question.
func (s *Semantic) SearchTranscripts(ctx context.Context, query, userID string, limit int32) ([]domain.TranscriptHit, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil
	}
	vector := s.queryVector(ctx, query)
	if vector == nil {
		return nil, fmt.Errorf("%w: the embedding service did not answer", domain.ErrUnavailable)
	}
	return s.store.SearchTranscripts(ctx, vector, userID, clampSemantic(limit))
}

// RunIndexer embeds what has no vector yet, titles first, then captions, and
// rests once all are done. Only new or changed rows are read, so a caption
// downloaded today is searchable within a pass.
func (s *Semantic) RunIndexer(ctx context.Context) {
	for ctx.Err() == nil {
		did, err := s.IndexOnce(ctx)
		switch {
		case err != nil:
			s.logger.Warn("semantic index", "error", err)
			if !s.pause(ctx, indexerBackoff) {
				return
			}
		case did == 0:
			if !s.pause(ctx, indexerIdle) {
				return
			}
		}
	}
}

// IndexOnce embeds one batch of titles, or when none is left one batch of
// tracks, and says how many it did.
func (s *Semantic) IndexOnce(ctx context.Context) (int, error) {
	model, err := s.embedder.Model(ctx)
	if err != nil {
		return 0, err
	}
	changed := s.now().Sub(s.changedScanAt) >= changedScanEvery
	if changed {
		s.changedScanAt = s.now()
	}
	texts, err := s.store.VideosToEmbed(ctx, model, videoEmbedBatch, changed)
	if err != nil {
		return 0, err
	}
	if len(texts) > 0 {
		vectors, err := s.embed(ctx, textsOf(texts))
		if err != nil {
			return 0, err
		}
		return len(texts), s.store.SaveVideoVectors(ctx, model, texts, vectors)
	}
	tracks, err := s.store.TracksToEmbed(ctx, model, trackEmbedBatch)
	if err != nil {
		return 0, err
	}
	for _, track := range tracks {
		if err := s.indexTrack(ctx, model, track); err != nil {
			return 0, err
		}
	}
	return len(tracks), nil
}

func (s *Semantic) indexTrack(ctx context.Context, model string, track domain.TranscriptTrack) error {
	f, err := os.Open(filepath.Join(s.mediaRoot, track.Path))
	if err != nil {
		// Gone from disk (evicted, or not written yet): marked missing.
		s.logger.Info("caption file missing", "video", track.VideoID, "path", track.Path)
		track.Missing = true
		return s.store.SaveTranscript(ctx, model, track, nil, nil)
	}
	chunks := Chunks(CaptionLines(f), ChunkWords, ChunkOverlap)
	_ = f.Close()
	texts := make([]string, len(chunks))
	for i, c := range chunks {
		texts[i] = c.Text
	}
	vectors, err := s.embed(ctx, texts)
	if err != nil {
		return err
	}
	return s.store.SaveTranscript(ctx, model, track, chunks, vectors)
}

func (s *Semantic) embed(ctx context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, 0, len(texts))
	for i := 0; i < len(texts); i += chunkEmbedBatch {
		if i > 0 && !s.pause(ctx, embedBreath) {
			return nil, ctx.Err()
		}
		part := texts[i:min(i+chunkEmbedBatch, len(texts))]
		vectors, err := s.embedder.Embed(ctx, part, domain.EmbedPassage)
		if err != nil {
			return nil, err
		}
		if len(vectors) != len(part) {
			return nil, fmt.Errorf("embedding service answered %d vectors for %d texts", len(vectors), len(part))
		}
		out = append(out, vectors...)
	}
	return out, nil
}

func textsOf(videos []domain.VideoText) []string {
	out := make([]string, len(videos))
	for i, v := range videos {
		out[i] = v.Text
	}
	return out
}
