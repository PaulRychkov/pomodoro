ALTER TABLE events_outbox ADD COLUMN relay_seq bigint;
CREATE SEQUENCE events_relay_seq;
CREATE INDEX events_outbox_forwarded_idx ON events_outbox (relay_seq) WHERE published_at IS NULL AND relay_seq IS NOT NULL;
