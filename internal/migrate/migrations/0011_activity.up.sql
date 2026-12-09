ALTER TABLE settings ADD COLUMN activity jsonb NOT NULL DEFAULT '{}'::jsonb;

CREATE TABLE activity_segments (
    id uuid PRIMARY KEY,
    started_at timestamptz NOT NULL,
    ended_at timestamptz NOT NULL,
    kind text NOT NULL CHECK (kind IN ('useful', 'rest', 'idle', 'remote', 'unknown')),
    category text NOT NULL DEFAULT '',
    activity text NOT NULL DEFAULT '',
    task_external_id text NULL,
    app text NOT NULL DEFAULT '',
    title text NOT NULL DEFAULT '',
    summary text NOT NULL DEFAULT '',
    detector text NOT NULL DEFAULT '',
    session_id uuid NULL,
    paused_session boolean NOT NULL DEFAULT false,
    source text NOT NULL DEFAULT 'laptop',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (ended_at >= started_at)
);

CREATE INDEX activity_segments_started_at_idx ON activity_segments (started_at);
