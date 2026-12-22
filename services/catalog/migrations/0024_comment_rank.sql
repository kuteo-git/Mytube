-- A YouTube comment's place in the order it was read, YouTube's top order.
-- Comments are now read a page at a time, and each later page from YouTube
-- is appended after the ones already held, so a page read by offset never
-- shifts under the reader. NULL for a household's own comment, and for the
-- comments imported whole before paging, which are sorted by likes as before.
ALTER TABLE catalog.comments ADD COLUMN IF NOT EXISTS upstream_rank integer;
