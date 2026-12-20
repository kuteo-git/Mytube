package postgres

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/lucnguyen/local-youtube/services/catalog/internal/domain"
)

// The vectors are pgvector's (the extension lives in this schema, created by
// db/bootstrap.sql). pgx has no codec for the type here, so they travel as
// pgvector's text form, "[0.1,0.2,...]", and are cast in SQL.

// videoEmbedText is what a video's vector is made from: its title, its
// channel and the start of its description. In SQL so that a changed title is
// found by comparing hashes, without reading every row out.
const videoEmbedText = `v.title || ' | ' || c.name || ' | ' ||
	left(regexp_replace(v.description, '\s+', ' ', 'g'), 300)`

// Each list in the fusion is cut here before it is fused.
const fusionDepth = 100

// rrfK is reciprocal rank fusion's constant: a row's share is 1/(k + rank).
const rrfK = 60

func vectorText(v []float32) string {
	var b strings.Builder
	b.Grow(len(v) * 10)
	b.WriteByte('[')
	for i, x := range v {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatFloat(float64(x), 'f', -1, 32))
	}
	b.WriteByte(']')
	return b.String()
}

func (r *Repository) VideosToEmbed(ctx context.Context, model string, limit int, changed bool) ([]domain.VideoText, error) {
	// Videos with no vector first, found through the primary key; only once
	// there are none is every row's text hashed to find one that changed,
	// which reads the whole library (about a second) and runs once a rest.
	missing, err := r.videoTexts(ctx, `
		SELECT v.id, `+videoEmbedText+`
		FROM videos v
		JOIN channels c ON c.id = v.channel_id
		WHERE v.kind = 'youtube'
		  AND NOT EXISTS (SELECT 1 FROM video_vectors vv WHERE vv.video_id = v.id)
		LIMIT $1`, limit)
	if err != nil || len(missing) > 0 || !changed {
		return missing, err
	}
	return r.videoTexts(ctx, `
		SELECT id, text FROM (
			SELECT v.id, `+videoEmbedText+` AS text, vv.model, vv.text_hash
			FROM videos v
			JOIN channels c ON c.id = v.channel_id
			JOIN video_vectors vv ON vv.video_id = v.id
			WHERE v.kind = 'youtube'
		) t
		WHERE model <> $2 OR text_hash <> md5(text)
		LIMIT $1`, limit, model)
}

func (r *Repository) videoTexts(ctx context.Context, sql string, args ...any) ([]domain.VideoText, error) {
	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.VideoText, error) {
		var v domain.VideoText
		err := row.Scan(&v.ID, &v.Text)
		return v, err
	})
}

func (r *Repository) SaveVideoVectors(ctx context.Context, model string, texts []domain.VideoText, vectors [][]float32) error {
	ids := make([]string, len(texts))
	bodies := make([]string, len(texts))
	vs := make([]string, len(texts))
	for i, t := range texts {
		ids[i] = t.ID
		bodies[i] = t.Text
		vs[i] = vectorText(vectors[i])
	}
	_, err := r.pool.Exec(ctx, `
		INSERT INTO video_vectors (video_id, model, text_hash, embedding)
		SELECT t.id, $1, md5(t.text), t.vec::vector
		FROM unnest($2::text[], $3::text[], $4::text[]) AS t(id, text, vec)
		JOIN videos v ON v.id = t.id
		ON CONFLICT (video_id) DO UPDATE
		SET model = EXCLUDED.model, text_hash = EXCLUDED.text_hash,
		    embedding = EXCLUDED.embedding, embedded_at = now()`,
		model, ids, bodies, vs)
	return err
}

func (r *Repository) TracksToEmbed(ctx context.Context, model string, limit int) ([]domain.TranscriptTrack, error) {
	// One track a video: what a person wrote before what a machine heard, then
	// Vietnamese, then English. The machine's translations ("vi-mt") repeat a
	// track the video already has.
	rows, err := r.pool.Query(ctx, `
		SELECT video_id, language, path FROM (
			SELECT DISTINCT ON (s.video_id) s.video_id, s.language, s.path
			FROM subtitles s
			WHERE s.language NOT LIKE '%mt%'
			ORDER BY s.video_id, s.generated, s.language = 'vi' DESC, s.language = 'en' DESC, s.language
		) best
		WHERE NOT EXISTS (
			SELECT 1 FROM transcript_tracks tt
			WHERE tt.video_id = best.video_id AND tt.language = best.language AND tt.model = $1
			  AND tt.path = best.path
			  AND (tt.chunk_count >= 0 OR tt.embedded_at > now() - interval '1 day'))
		LIMIT $2`, model, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.TranscriptTrack, error) {
		var t domain.TranscriptTrack
		err := row.Scan(&t.VideoID, &t.Language, &t.Path)
		return t, err
	})
}

func (r *Repository) SaveTranscript(ctx context.Context, model string, track domain.TranscriptTrack, chunks []domain.TranscriptChunk, vectors [][]float32) error {
	starts := make([]int32, len(chunks))
	texts := make([]string, len(chunks))
	vs := make([]string, len(chunks))
	for i, c := range chunks {
		starts[i] = int32(c.StartSeconds)
		texts[i] = c.Text
		vs[i] = vectorText(vectors[i])
	}
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM transcript_chunks WHERE video_id = $1`, track.VideoID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM transcript_tracks WHERE video_id = $1`, track.VideoID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO transcript_chunks (video_id, language, start_seconds, text, embedding)
			SELECT $1, $2, s, t, v::vector
			FROM unnest($3::int[], $4::text[], $5::text[]) AS u(s, t, v)`,
			track.VideoID, track.Language, starts, texts, vs); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO transcript_tracks (video_id, language, path, model, chunk_count)
			SELECT $1, $2, $3, $4, $5 WHERE EXISTS (SELECT 1 FROM videos WHERE id = $1)`,
			track.VideoID, track.Language, track.Path, model, chunkCount(track, chunks))
		return err
	})
}

func (r *Repository) HybridSearchVideos(ctx context.Context, query string, vector []float32, userID string, limit int) ([]domain.Video, error) {
	// Reciprocal rank fusion: each list ranks on its own scale, so only the
	// ranks are fused. Words find the exact name; meaning finds "a song to
	// fall asleep to" in a title that says "lullaby".
	meaning := `SELECT NULL::text AS id, NULL::bigint AS r WHERE false`
	args := []any{userID, query, limit}
	if vector != nil {
		meaning = `SELECT video_id, row_number() OVER (ORDER BY embedding <=> $4::vector)
			FROM (SELECT video_id, embedding FROM video_vectors
			      ORDER BY embedding <=> $4::vector LIMIT ` + strconv.Itoa(fusionDepth) + `) nearest`
		args = append(args, vectorText(vector))
	}
	return r.queryVideos(ctx, `
		WITH words AS (
			SELECT id, row_number() OVER (ORDER BY rank DESC) AS r FROM (
				SELECT v.id, ts_rank(v.search_tsv, websearch_to_tsquery('simple', catalog.immutable_unaccent($2))) AS rank
				FROM videos v
				WHERE v.kind = 'youtube'
				  AND v.search_tsv @@ websearch_to_tsquery('simple', catalog.immutable_unaccent($2))
				ORDER BY rank DESC
				LIMIT `+strconv.Itoa(fusionDepth)+`
			) ranked
		),
		meaning (id, r) AS (`+meaning+`),
		fused AS (
			SELECT id, sum(1.0 / (`+strconv.Itoa(rrfK)+` + r)) AS score
			FROM (SELECT id, r FROM words UNION ALL SELECT id, r FROM meaning) both_lists
			GROUP BY id
			ORDER BY score DESC
			LIMIT $3
		)
		`+videoSelect+`
		JOIN fused f ON f.id = v.id
		ORDER BY f.score DESC`, args...)
}

func (r *Repository) SearchTranscripts(ctx context.Context, vector []float32, userID string, limit int) ([]domain.TranscriptHit, error) {
	// The nearest passages, then the best passage of each video: ten passages
	// of one talk are one answer.
	rows, err := r.pool.Query(ctx, `
		SELECT DISTINCT ON (video_id) video_id, start_seconds, text, language, distance
		FROM (
			SELECT video_id, start_seconds, text, language, embedding <=> $1::vector AS distance
			FROM transcript_chunks
			ORDER BY embedding <=> $1::vector
			LIMIT $2
		) nearest
		ORDER BY video_id, distance`, vectorText(vector), limit*5)
	if err != nil {
		return nil, err
	}
	type passage struct {
		id, text, language string
		start              int32
		distance           float64
	}
	passages, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (passage, error) {
		var p passage
		err := row.Scan(&p.id, &p.start, &p.text, &p.language, &p.distance)
		return p, err
	})
	if err != nil {
		return nil, err
	}
	// Nearest first, cut to the limit.
	slices.SortFunc(passages, func(a, b passage) int { return cmp.Compare(a.distance, b.distance) })
	if len(passages) > limit {
		passages = passages[:limit]
	}
	ids := make([]string, len(passages))
	for i, p := range passages {
		ids[i] = p.id
	}
	videos, err := r.BatchGetVideos(ctx, ids, userID)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]domain.Video, len(videos))
	for _, v := range videos {
		byID[v.ID] = v
	}
	out := make([]domain.TranscriptHit, 0, len(passages))
	for _, p := range passages {
		v, ok := byID[p.id]
		if !ok {
			continue
		}
		out = append(out, domain.TranscriptHit{
			Video: v, StartSeconds: int(p.start), Text: p.text, Language: p.language,
			Score: float32(1 - p.distance),
		})
	}
	return out, nil
}

// chunkCount is what transcript_tracks keeps: -1 for a file that was
// missing, so it is read again a day later.
func chunkCount(track domain.TranscriptTrack, chunks []domain.TranscriptChunk) int {
	if track.Missing {
		return -1
	}
	return len(chunks)
}
