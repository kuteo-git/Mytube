-- Is Home worth what it puts in front of somebody? Reads, and writes nothing.
--
--   psql -d localyoutube -v user=<profile id> -v days=14 -f scripts/feed-quality.sql
--
-- "Ignored" channels are chosen from the 60 days before the period being
-- judged, by the ranker's own rule (services/recsys/internal/usecase/standing.go),
-- so the answer is about cards the choice had not seen.
--
-- An impression keeps only its last showing, so a period further back than the
-- last one reads low. Compare the same number of days, each ending when it is
-- run, and keep what it printed.

SET default_transaction_read_only = on;

WITH shown AS (
  SELECT i.video_id, v.channel_id, i.shown_at
  FROM recsys.impressions i
  JOIN catalog.videos v ON v.id = i.video_id AND v.kind = 'youtube'
  WHERE i.user_id = :'user'
),
watched AS (
  SELECT s.video_id, v.channel_id, max(s.watched_fraction) AS fraction,
         min(s.occurred_at) AS first_at, max(s.occurred_at) AS last_at
  FROM recsys.signals s
  JOIN catalog.videos v ON v.id = s.video_id AND v.kind = 'youtube'
  WHERE s.user_id = :'user' AND s.type = 'WATCH'
  GROUP BY 1, 2
),
period AS (SELECT now() - make_interval(days => :days) AS since),
ignored AS (
  SELECT s.channel_id
  FROM shown s CROSS JOIN period p
  LEFT JOIN watched w ON w.video_id = s.video_id AND w.fraction >= 0.3 AND w.first_at < p.since
  WHERE s.shown_at BETWEEN p.since - interval '60 days' AND p.since
  GROUP BY 1
  HAVING count(*) >= 10
     AND least(1, count(*) / 40.0) * greatest(0, 1 - count(w.video_id)::numeric / count(*) / 0.05) > 1 / 3.0
),
cards AS (SELECT s.* FROM shown s, period p WHERE s.shown_at > p.since),
really AS (SELECT w.* FROM watched w, period p WHERE w.fraction >= 0.5 AND w.last_at > p.since)
SELECT
  (SELECT count(*) FROM cards) AS cards,
  (SELECT count(DISTINCT channel_id) FROM cards) AS channels,
  (SELECT round(100.0 * count(*) FILTER (WHERE channel_id IN (SELECT channel_id FROM ignored)) / nullif(count(*), 0), 1) FROM cards) AS pct_cards_from_ignored,
  (SELECT count(*) FROM really) AS really_watched,
  (SELECT round(100.0 * count(*) FILTER (WHERE channel_id IN (SELECT channel_id FROM ignored)) / nullif(count(*), 0), 1) FROM really) AS pct_watched_from_ignored,
  (SELECT count(*) FROM cards c JOIN really r USING (video_id)) AS cards_really_watched,
  (SELECT round(1000.0 * count(r.video_id) / nullif(count(*), 0), 1) FROM cards c LEFT JOIN really r USING (video_id)) AS really_watched_per_1000_cards;

-- Did Home lead to it? Only for videos first shown since the column was added
-- (migration 0003); before that, whether the showing came first is unknown.
SELECT count(*) FILTER (WHERE i.first_shown_at < w.first_at) AS shown_before_watched,
       count(*) FILTER (WHERE i.first_shown_at >= w.first_at) AS shown_only_after,
       count(*) FILTER (WHERE i.video_id IS NOT NULL AND i.first_shown_at IS NULL) AS unknown,
       count(*) FILTER (WHERE i.video_id IS NULL) AS never_shown
FROM (
  SELECT s.video_id, min(s.occurred_at) AS first_at
  FROM recsys.signals s
  JOIN catalog.videos v ON v.id = s.video_id AND v.kind = 'youtube'
  WHERE s.user_id = :'user' AND s.type = 'WATCH'
  GROUP BY 1
  HAVING max(s.watched_fraction) >= 0.5 AND min(s.occurred_at) > now() - make_interval(days => :days)
) w
LEFT JOIN recsys.impressions i ON i.user_id = :'user' AND i.video_id = w.video_id;
