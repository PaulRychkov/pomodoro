CREATE TABLE day_starts (
    date text PRIMARY KEY,
    starts_at datetime NOT NULL,
    source text NOT NULL DEFAULT '',
    updated_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP
);
