ALTER TABLE sessions ADD COLUMN received_at timestamptz;
UPDATE sessions SET received_at = updated_at;
ALTER TABLE sessions ALTER COLUMN received_at SET DEFAULT clock_timestamp(), ALTER COLUMN received_at SET NOT NULL;

ALTER TABLE settings ADD COLUMN received_at timestamptz;
UPDATE settings SET received_at = updated_at;
ALTER TABLE settings ALTER COLUMN received_at SET DEFAULT clock_timestamp(), ALTER COLUMN received_at SET NOT NULL;

ALTER TABLE presets ADD COLUMN received_at timestamptz;
UPDATE presets SET received_at = updated_at;
ALTER TABLE presets ALTER COLUMN received_at SET DEFAULT clock_timestamp(), ALTER COLUMN received_at SET NOT NULL;

ALTER TABLE preset_schedule ADD COLUMN received_at timestamptz;
UPDATE preset_schedule SET received_at = updated_at;
ALTER TABLE preset_schedule ALTER COLUMN received_at SET DEFAULT clock_timestamp(), ALTER COLUMN received_at SET NOT NULL;

ALTER TABLE sync_tombstones ADD COLUMN received_at timestamptz;
UPDATE sync_tombstones SET received_at = deleted_at;
ALTER TABLE sync_tombstones ALTER COLUMN received_at SET DEFAULT clock_timestamp(), ALTER COLUMN received_at SET NOT NULL;

ALTER TABLE activity_segments ADD COLUMN received_at timestamptz;
UPDATE activity_segments SET received_at = updated_at;
ALTER TABLE activity_segments ALTER COLUMN received_at SET DEFAULT clock_timestamp(), ALTER COLUMN received_at SET NOT NULL;

CREATE FUNCTION mark_received() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.received_at := clock_timestamp();
    RETURN NEW;
END
$$;

CREATE TRIGGER sessions_received BEFORE INSERT OR UPDATE ON sessions FOR EACH ROW EXECUTE FUNCTION mark_received();
CREATE TRIGGER settings_received BEFORE INSERT OR UPDATE ON settings FOR EACH ROW EXECUTE FUNCTION mark_received();
CREATE TRIGGER presets_received BEFORE INSERT OR UPDATE ON presets FOR EACH ROW EXECUTE FUNCTION mark_received();
CREATE TRIGGER preset_schedule_received BEFORE INSERT OR UPDATE ON preset_schedule FOR EACH ROW EXECUTE FUNCTION mark_received();
CREATE TRIGGER sync_tombstones_received BEFORE INSERT OR UPDATE ON sync_tombstones FOR EACH ROW EXECUTE FUNCTION mark_received();
CREATE TRIGGER activity_segments_received BEFORE INSERT OR UPDATE ON activity_segments FOR EACH ROW EXECUTE FUNCTION mark_received();

CREATE INDEX sessions_received_idx ON sessions (received_at);
CREATE INDEX activity_segments_received_idx ON activity_segments (received_at);
