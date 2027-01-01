-- When each channel was last asked for its newest clips, whatever it answered.
-- Kept so that a restart does not ask TikTok for hundreds of them again. Run as
-- clips_svc, before the service that reads it starts.

CREATE TABLE channel_reads (
  handle  text PRIMARY KEY,
  at      timestamptz NOT NULL
);
