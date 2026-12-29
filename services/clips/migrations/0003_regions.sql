-- Korean clips, and the countries each profile chose. Run as clips_svc.

ALTER TABLE clips DROP CONSTRAINT clips_region_check, ADD CONSTRAINT clips_region_check CHECK (region IN ('vn', 'us', 'kr'));
ALTER TABLE sweeps DROP CONSTRAINT sweeps_region_check, ADD CONSTRAINT sweeps_region_check CHECK (region IN ('vn', 'us', 'kr'));

ALTER TABLE tastes ADD COLUMN regions text[] NOT NULL DEFAULT '{vn,us}' CHECK (cardinality(regions) > 0);
