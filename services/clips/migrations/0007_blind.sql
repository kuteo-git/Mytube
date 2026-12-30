-- Clips of three feeds dealt to one profile without a word of which is whose,
-- to tell which is watched longest: turn by turn, one of each. A clip of
-- TikTok's own feed is nobody else's. Emptied when the answer is read. Run as
-- clips_svc, before the service that reads it starts.

CREATE TABLE blind (
  user_id  text NOT NULL,
  clip_id  text NOT NULL REFERENCES clips (id),
  at       integer NOT NULL,
  source   text NOT NULL CHECK (source IN ('tiktok', 'today', 'new')),
  PRIMARY KEY (user_id, clip_id)
);
CREATE INDEX blind_clip ON blind (clip_id);
