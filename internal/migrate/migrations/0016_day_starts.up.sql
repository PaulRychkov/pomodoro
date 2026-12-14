CREATE TABLE day_starts (
    date text PRIMARY KEY,
    starts_at timestamptz NOT NULL,
    source text NOT NULL DEFAULT '',
    updated_at timestamptz NOT NULL DEFAULT now(),
    received_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE TRIGGER day_starts_received BEFORE INSERT OR UPDATE ON day_starts FOR EACH ROW EXECUTE FUNCTION mark_received();
