CREATE TABLE browser_visits (
    visited_at datetime NOT NULL,
    url_hash text NOT NULL,
    device_id text NOT NULL DEFAULT '',
    browser text NOT NULL DEFAULT '',
    profile text NOT NULL DEFAULT '',
    url text NOT NULL,
    title text NOT NULL DEFAULT '',
    domain text NOT NULL DEFAULT '',
    duration_seconds integer NOT NULL DEFAULT 0,
    transition text NOT NULL DEFAULT '',
    origin text NOT NULL CHECK (origin IN ('local', 'synced')),
    origin_device text NOT NULL DEFAULT '',
    created_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (visited_at, url_hash)
);

CREATE TABLE browser_history_cursors (
    device_id text NOT NULL,
    browser text NOT NULL,
    profile text NOT NULL,
    visit_time integer NOT NULL DEFAULT 0,
    visit_id integer NOT NULL DEFAULT 0,
    updated_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (device_id, browser, profile)
);
