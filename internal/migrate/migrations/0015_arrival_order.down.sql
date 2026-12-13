DROP TRIGGER IF EXISTS activity_segments_received ON activity_segments;
DROP TRIGGER IF EXISTS sync_tombstones_received ON sync_tombstones;
DROP TRIGGER IF EXISTS preset_schedule_received ON preset_schedule;
DROP TRIGGER IF EXISTS presets_received ON presets;
DROP TRIGGER IF EXISTS settings_received ON settings;
DROP TRIGGER IF EXISTS sessions_received ON sessions;
DROP FUNCTION IF EXISTS mark_received();

ALTER TABLE activity_segments DROP COLUMN received_at;
ALTER TABLE sync_tombstones DROP COLUMN received_at;
ALTER TABLE preset_schedule DROP COLUMN received_at;
ALTER TABLE presets DROP COLUMN received_at;
ALTER TABLE settings DROP COLUMN received_at;
ALTER TABLE sessions DROP COLUMN received_at;
