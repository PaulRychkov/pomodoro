DROP INDEX IF EXISTS sessions_single_active_idx;
CREATE UNIQUE INDEX sessions_single_running_idx ON sessions ((id IS NOT NULL)) WHERE ended_at IS NULL AND paused_at IS NULL;
ALTER TABLE plan_slots ADD COLUMN session_id text;
