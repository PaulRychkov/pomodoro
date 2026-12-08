ALTER TABLE plan_slots DROP COLUMN session_id;
DROP INDEX IF EXISTS sessions_single_running_idx;
CREATE UNIQUE INDEX sessions_single_active_idx ON sessions ((true)) WHERE ended_at IS NULL;
