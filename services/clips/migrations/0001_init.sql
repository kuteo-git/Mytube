-- Short TikTok videos, and what each profile did with them. Run as clips_svc.

CREATE TABLE clips (
  id           text PRIMARY KEY,
  handle       text NOT NULL,
  channel_name text NOT NULL DEFAULT '',
  caption      text NOT NULL DEFAULT '',
  genre        text NOT NULL,
  region       text NOT NULL CHECK (region IN ('vn', 'us')),
  width        integer NOT NULL DEFAULT 0,
  height       integer NOT NULL DEFAULT 0,
  duration_s   double precision NOT NULL DEFAULT 0,
  plays        bigint NOT NULL DEFAULT 0,
  likes        bigint NOT NULL DEFAULT 0,
  shares       bigint NOT NULL DEFAULT 0,
  saves        bigint NOT NULL DEFAULT 0,
  published_at timestamptz,
  found_at     timestamptz NOT NULL DEFAULT now(),
  -- On disk since. NULL is not on disk: never fetched, or evicted.
  ready_at     timestamptz,
  bytes        bigint NOT NULL DEFAULT 0,
  -- Fetches refused in a row. Three, and it is not tried again.
  refusals     smallint NOT NULL DEFAULT 0
);
CREATE INDEX clips_ready ON clips (ready_at) WHERE ready_at IS NOT NULL;
CREATE INDEX clips_found ON clips (found_at);

CREATE TABLE views (
  user_id    text NOT NULL,
  clip_id    text NOT NULL REFERENCES clips (id),
  watched_s  double precision NOT NULL DEFAULT 0,
  loops      integer NOT NULL DEFAULT 0,
  first_at   timestamptz NOT NULL DEFAULT now(),
  last_at    timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id, clip_id)
);

CREATE INDEX views_clip ON views (clip_id);

-- Handed to a profile's phone, whose queue may still hold it unseen.
CREATE TABLE offers (
  user_id  text NOT NULL,
  clip_id  text NOT NULL REFERENCES clips (id) ON DELETE CASCADE,
  at       timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id, clip_id)
);
CREATE INDEX offers_clip ON offers (clip_id);

CREATE TABLE reactions (
  user_id  text NOT NULL,
  clip_id  text NOT NULL REFERENCES clips (id),
  liked    boolean NOT NULL,
  at       timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id, clip_id)
);

CREATE TABLE saved (
  user_id  text NOT NULL,
  clip_id  text NOT NULL REFERENCES clips (id),
  at       timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id, clip_id)
);

CREATE TABLE follows (
  user_id  text NOT NULL,
  handle   text NOT NULL,
  name     text NOT NULL DEFAULT '',
  at       timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id, handle)
);

CREATE TABLE tastes (
  user_id    text PRIMARY KEY,
  genres     text[] NOT NULL DEFAULT '{}',
  -- Chosen on the Genres page, rather than guessed from Mytube's history.
  chosen     boolean NOT NULL DEFAULT false,
  opened_at  timestamptz NOT NULL DEFAULT now()
);

-- Each look at a region's listings: when the next is due, and what went
-- through the household's metered proxy for it.
CREATE TABLE sweeps (
  region       text NOT NULL CHECK (region IN ('vn', 'us')),
  at           timestamptz NOT NULL DEFAULT now(),
  proxy_bytes  bigint NOT NULL DEFAULT 0
);
CREATE INDEX sweeps_at ON sweeps (at);
