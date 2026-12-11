CREATE TABLE activity_segments_next (
    id text PRIMARY KEY,
    started_at datetime NOT NULL,
    ended_at datetime NOT NULL,
    kind text NOT NULL CHECK (kind IN ('useful', 'unplanned', 'rest', 'idle', 'remote', 'unknown')),
    category text NOT NULL DEFAULT '',
    activity text NOT NULL DEFAULT '',
    task_external_id text NULL,
    app text NOT NULL DEFAULT '',
    title text NOT NULL DEFAULT '',
    summary text NOT NULL DEFAULT '',
    detector text NOT NULL DEFAULT '',
    session_id text NULL,
    paused_session boolean NOT NULL DEFAULT 0,
    source text NOT NULL DEFAULT 'laptop',
    topic text NOT NULL DEFAULT '',
    detail text NOT NULL DEFAULT '',
    created_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CHECK (ended_at >= started_at)
);

INSERT INTO activity_segments_next (id, started_at, ended_at, kind, category, activity, task_external_id, app, title, summary, detector, session_id, paused_session, source, created_at, updated_at) SELECT id, started_at, ended_at, kind, category, activity, task_external_id, app, title, summary, detector, session_id, paused_session, source, created_at, updated_at FROM activity_segments;

DROP TABLE activity_segments;

ALTER TABLE activity_segments_next RENAME TO activity_segments;

CREATE INDEX activity_segments_started_at_idx ON activity_segments (started_at);
