package domain

import "context"

// The agent's search by meaning: every video's title, and every downloaded
// caption cut into passages, kept as vectors next to the rows they came from.

// EmbedKind says which side of a search a text is on: some models are trained
// with the two marked differently.
type EmbedKind string

const (
	EmbedQuery   EmbedKind = "query"
	EmbedPassage EmbedKind = "passage"
)

// Embedder turns texts into unit vectors (the embedding service).
type Embedder interface {
	Embed(ctx context.Context, texts []string, kind EmbedKind) ([][]float32, error)
	// Model names the vectors: a vector from another model is embedded again.
	Model(ctx context.Context) (string, error)
}

// VideoText is what a video's vector is made from.
type VideoText struct {
	ID   string
	Text string
}

// TranscriptTrack is one caption file to cut and embed.
type TranscriptTrack struct {
	VideoID  string
	Language string
	Path     string
	// Missing: the file was not on disk when it was read; the track is
	// tried again a day later rather than kept empty for good.
	Missing bool
}

// TranscriptChunk is a passage of a transcript and the second it starts at.
type TranscriptChunk struct {
	StartSeconds int
	Text         string
}

// TranscriptHit is a passage near a question, with the video it is from.
type TranscriptHit struct {
	Video        Video
	StartSeconds int
	Text         string
	Language     string
	Score        float32
}

// SemanticStore keeps the vectors.
type SemanticStore interface {
	// VideosToEmbed lists videos with no vector from model; with changed,
	// once none is missing, also those whose text was edited since their
	// vector was made, which reads every row.
	VideosToEmbed(ctx context.Context, model string, limit int, changed bool) ([]VideoText, error)
	SaveVideoVectors(ctx context.Context, model string, texts []VideoText, vectors [][]float32) error
	// TracksToEmbed lists caption tracks not yet cut and embedded with model,
	// one per video.
	TracksToEmbed(ctx context.Context, model string, limit int) ([]TranscriptTrack, error)
	// SaveTranscript replaces a video's passages; no chunks marks the track
	// done, so a file with no speech is not read again.
	SaveTranscript(ctx context.Context, model string, track TranscriptTrack, chunks []TranscriptChunk, vectors [][]float32) error
	// HybridSearchVideos fuses the full-text match with the nearest vectors;
	// a nil vector is words alone.
	HybridSearchVideos(ctx context.Context, query string, vector []float32, userID string, limit int) ([]Video, error)
	SearchTranscripts(ctx context.Context, vector []float32, userID string, limit int) ([]TranscriptHit, error)
}
