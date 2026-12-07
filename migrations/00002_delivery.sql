-- +goose Up
CREATE TABLE endpoints (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), url text NOT NULL,
 secret text NOT NULL, enabled boolean NOT NULL DEFAULT true,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE events (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), type text NOT NULL,
 data jsonb NOT NULL, created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE idempotency_keys (
 key text PRIMARY KEY, request_hash bytea NOT NULL, event_id uuid NOT NULL REFERENCES events(id),
 expires_at timestamptz NOT NULL
);
CREATE TABLE deliveries (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), event_id uuid NOT NULL REFERENCES events(id),
 endpoint_id uuid NOT NULL REFERENCES endpoints(id), status text NOT NULL DEFAULT 'pending'
 CHECK (status IN ('pending', 'in_progress', 'succeeded', 'failed')),
 attempts integer NOT NULL DEFAULT 0, retry_from integer NOT NULL DEFAULT 0, next_attempt_at timestamptz NOT NULL DEFAULT now(),
 lease_until timestamptz, lease_token uuid, created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(event_id, endpoint_id)
);
CREATE INDEX deliveries_due_idx ON deliveries(next_attempt_at) WHERE status IN ('pending', 'in_progress');
CREATE INDEX deliveries_event_idx ON deliveries(event_id);
CREATE TABLE delivery_attempts (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, delivery_id uuid NOT NULL REFERENCES deliveries(id),
 attempt integer NOT NULL, status_code integer, error text, duration_ms bigint NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(), UNIQUE(delivery_id, attempt)
);
-- +goose Down
DROP TABLE delivery_attempts, deliveries, idempotency_keys, events, endpoints;
