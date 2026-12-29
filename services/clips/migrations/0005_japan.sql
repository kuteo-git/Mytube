-- Japanese clips. Run as clips_svc.

ALTER TABLE clips DROP CONSTRAINT clips_region_check, ADD CONSTRAINT clips_region_check CHECK (region IN ('vn', 'us', 'kr', 'jp'));
ALTER TABLE sweeps DROP CONSTRAINT sweeps_region_check, ADD CONSTRAINT sweeps_region_check CHECK (region IN ('vn', 'us', 'kr', 'jp'));
