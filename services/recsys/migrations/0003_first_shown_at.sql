-- When a video was first put in front of this viewer.
--
-- shown_at moves on every showing, so a video watched on Monday and offered
-- again on Tuesday reads as offered after it was watched. Whether Home ever
-- led anybody to a video could not be answered from this table.
--
-- Existing rows stay NULL: their first showing is not known, and copying
-- shown_at would write down the very mistake this column exists to avoid.

SET search_path = recsys;

ALTER TABLE impressions
  ADD COLUMN IF NOT EXISTS first_shown_at timestamptz;
