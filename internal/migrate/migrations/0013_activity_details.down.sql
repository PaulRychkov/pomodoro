UPDATE activity_segments SET kind = 'useful' WHERE kind = 'unplanned';
ALTER TABLE activity_segments DROP CONSTRAINT IF EXISTS activity_segments_kind_check;
ALTER TABLE activity_segments ADD CONSTRAINT activity_segments_kind_check CHECK (kind IN ('useful', 'rest', 'idle', 'remote', 'unknown'));
ALTER TABLE activity_segments DROP COLUMN detail;
ALTER TABLE activity_segments DROP COLUMN topic;
