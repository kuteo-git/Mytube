-- How likely each of the two ways of reading a taste was to choose a clip, for
-- telling which reads it better. Kept with the view too: an offer goes after a
-- day. NULL is a clip chosen before there were two. Run as clips_svc.

ALTER TABLE offers ADD COLUMN odds_feeling double precision, ADD COLUMN odds_seconds double precision;
ALTER TABLE views  ADD COLUMN odds_feeling double precision, ADD COLUMN odds_seconds double precision;
