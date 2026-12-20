-- Vectors for the agent's search by meaning (pgvector; db/bootstrap.sql
-- creates the extension in this schema, which needs a superuser).
--
-- 768 numbers: intfloat/multilingual-e5-base, chosen by a bake-off on this
-- library (2026-12-20): a Vietnamese question found the video it described
-- in the top 10 21 times in 30, against 13 for e5-small, and an English
-- passage from a Vietnamese question 10 times in 15 against 5. A different
-- model is a new migration: the rows say which model made them, and the
-- indexer embeds again whatever another model made.

-- One vector a video, from its title, channel and the start of its
-- description; text_hash finds a title changed since.
CREATE TABLE IF NOT EXISTS video_vectors (
  video_id    text PRIMARY KEY REFERENCES videos (id) ON DELETE CASCADE,
  model       text NOT NULL,
  text_hash   text NOT NULL,
  embedding   vector(768) NOT NULL,
  embedded_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS video_vectors_hnsw
  ON video_vectors USING hnsw (embedding vector_cosine_ops);

-- Which caption track of a video has been cut and embedded, by which model;
-- chunk_count 0 is a track with no speech (or no file), marked so it is not
-- read again.
CREATE TABLE IF NOT EXISTS transcript_tracks (
  video_id    text NOT NULL REFERENCES videos (id) ON DELETE CASCADE,
  language    text NOT NULL,
  path        text NOT NULL,
  model       text NOT NULL,
  chunk_count integer NOT NULL,
  embedded_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (video_id, language)
);

-- About a minute of speech a row, with the second it starts at.
CREATE TABLE IF NOT EXISTS transcript_chunks (
  id            bigserial PRIMARY KEY,
  video_id      text NOT NULL REFERENCES videos (id) ON DELETE CASCADE,
  language      text NOT NULL,
  start_seconds integer NOT NULL,
  text          text NOT NULL,
  embedding     vector(768) NOT NULL
);

CREATE INDEX IF NOT EXISTS transcript_chunks_video_idx ON transcript_chunks (video_id);
CREATE INDEX IF NOT EXISTS transcript_chunks_hnsw
  ON transcript_chunks USING hnsw (embedding vector_cosine_ops);
