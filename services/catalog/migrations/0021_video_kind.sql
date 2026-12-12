-- What a row is: a YouTube video, or a film from the household's Plex library.
--
-- A film is a row here so that everything keyed by a video id works for it
-- unchanged: watch progress, History, Saved, playlists and narration. It is
-- also never a YouTube video, so every query that feeds ranking, search,
-- the Shorts checker or the eviction sweep reads only kind = 'youtube'.
-- Plex owns a film's metadata; the gateway reads it from there.
ALTER TABLE videos ADD COLUMN IF NOT EXISTS kind text NOT NULL DEFAULT 'youtube';

ALTER TABLE videos DROP CONSTRAINT IF EXISTS videos_kind_check;
ALTER TABLE videos ADD CONSTRAINT videos_kind_check
  CHECK (kind IN ('youtube', 'movie', 'episode'));

CREATE INDEX IF NOT EXISTS videos_film_idx ON videos (kind) WHERE kind <> 'youtube';
