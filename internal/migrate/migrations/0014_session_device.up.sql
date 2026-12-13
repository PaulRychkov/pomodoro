ALTER TABLE sessions ADD COLUMN device text NOT NULL DEFAULT '';
DROP INDEX IF EXISTS sessions_single_running_idx;
CREATE UNIQUE INDEX sessions_single_running_idx ON sessions (device) WHERE ended_at IS NULL AND paused_at IS NULL;
