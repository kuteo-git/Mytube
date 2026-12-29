-- The captions kept beside a clip, by the language it speaks. Run as clips_svc.

ALTER TABLE clips ADD COLUMN caption_language text NOT NULL DEFAULT '';
