ALTER TABLE activity_segments ADD COLUMN topic text NOT NULL DEFAULT '';
ALTER TABLE activity_segments ADD COLUMN detail text NOT NULL DEFAULT '';
ALTER TABLE activity_segments DROP CONSTRAINT IF EXISTS activity_segments_kind_check;
ALTER TABLE activity_segments ADD CONSTRAINT activity_segments_kind_check CHECK (kind IN ('useful', 'unplanned', 'rest', 'idle', 'remote', 'unknown'));
