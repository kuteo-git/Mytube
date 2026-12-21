-- A video looked up by its YouTube address. Ingest asks this once for every
-- row of a channel's uploads, a search result and a playlist ("in the library
-- already?"), and with no index each lookup read the whole table: 25 ms a
-- row, most of a channel page's 600 ms. CONCURRENTLY so the live table keeps
-- taking writes while it builds: apply outside a transaction (psql -f does).
CREATE INDEX CONCURRENTLY IF NOT EXISTS videos_source_url_idx ON videos (source_url);
