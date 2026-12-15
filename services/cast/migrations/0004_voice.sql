-- The TTS voice narration is read in on the speaker: the voice of the phone
-- that started the cast, '' for the household's default. `loaded_voice` is the
-- voice of the narrated sound the speaker was handed, so a change of voice
-- keeps the old one playing until the new one is ready.

SET search_path = "cast";

ALTER TABLE sessions
  ADD COLUMN IF NOT EXISTS voice        text NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS loaded_voice text NOT NULL DEFAULT '';
