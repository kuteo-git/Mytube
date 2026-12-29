-- What a profile watches on Mytube, kept beside its taste in clips, and
-- Vietnam alone until it chooses. Run as clips_svc, right before the service
-- that reads it starts.

ALTER TABLE tastes ADD COLUMN lean jsonb, ADD COLUMN lean_at timestamptz, ALTER COLUMN regions SET DEFAULT '{vn}';

-- Those who have watched nothing have the old default, not a choice.
UPDATE tastes t SET regions = '{vn}' WHERE regions = '{vn,us}' AND NOT EXISTS (SELECT FROM views v WHERE v.user_id = t.user_id);

-- Offered by the old rules, and not to be counted with what the new ones chose.
UPDATE offers SET odds_feeling = NULL, odds_seconds = NULL;
