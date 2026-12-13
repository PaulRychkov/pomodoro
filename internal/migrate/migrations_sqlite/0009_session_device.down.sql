UPDATE sessions SET paused_at = CURRENT_TIMESTAMP WHERE device <> '' AND ended_at IS NULL AND paused_at IS NULL;
DROP INDEX IF EXISTS sessions_single_running_idx;
CREATE UNIQUE INDEX sessions_single_running_idx ON sessions ((id IS NOT NULL)) WHERE ended_at IS NULL AND paused_at IS NULL;
ALTER TABLE sessions DROP COLUMN device;
