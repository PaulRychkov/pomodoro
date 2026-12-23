DROP INDEX IF EXISTS events_outbox_forwarded_idx;
DROP SEQUENCE IF EXISTS events_relay_seq;
ALTER TABLE events_outbox DROP COLUMN relay_seq;
