# Knoxa HTTP API v1

Knoxa is a single-tenant service. Every `/api/v1` request requires `Authorization: Bearer <API_KEY>`; `GET /healthz` is unauthenticated process liveness. `GET /readyz` is unauthenticated readiness and checks PostgreSQL with a two-second timeout; it returns 200 when reachable and 503 otherwise. API keys must contain at least 32 bytes. Use TLS or a trusted network in front of the service. JSON requests are limited to 1 MiB. Errors use `{"error":{"code":"...","message":"..."}}`.

## Endpoints

- `POST /api/v1/endpoints` with `{"url":"https://example.com/webhook"}` returns `201` with `id`, `url`, `enabled`, `created_at`, and `signing_secret`. The secret is returned only at creation. Store it securely.
- `POST /api/v1/endpoints/{id}/rotate-secret` returns `201` with a new `signing_secret` and `previous_valid_until`; only one rotation can be active at a time (409). The prior key remains valid for 24 hours.
- `GET /api/v1/endpoints` returns `{"items":[...]}` without secrets.
- `POST /api/v1/events` with required `Idempotency-Key` (1–255 characters) and `{"type":"order.created","data":{}}` returns `202` with `{"id":"..."}`. It snapshots all enabled endpoints and atomically persists the event and jobs. Zero endpoints is allowed. The same key and identical **request bytes** within 24 hours return the same ID; different bytes return `409`. After 24 hours the key can create a new event.
- `GET /api/v1/deliveries` returns `{"items":[...]}` with IDs, status, attempt count and timestamps. `GET /api/v1/deliveries/{id}` returns `{"delivery":{...},"attempts":[...]}`. `POST /api/v1/deliveries/{id}/retry` returns `202` for a failed delivery; missing or non-failed deliveries return `409`. Manual retry starts a new five-attempt cycle while retaining history.
- `GET /api/v1/metrics/prometheus` returns the same aggregates as Prometheus gauges. `oldest_pending_seconds` is the age of the oldest due job, excluding retries scheduled in the future.
- `GET /api/v1/metrics` returns queue status counts, recorded attempts, failed attempts, retries and average attempt duration in milliseconds. These are current database aggregates, not a time-series system.

Lists currently return at most 100 records; pagination, filters and endpoint editing/deletion are not implemented. Event data is stored in PostgreSQL; signing secrets use AES-256-GCM and a separately supplied master key. Protect the database, backups and key. No per-user access control is implemented.

## Delivery semantics

A worker claims one due job at a time using a 60-second lease. On crash the job becomes eligible after the lease expires; stale workers cannot commit results. A request may have succeeded before a crash, so delivery is **at least once** and receivers must deduplicate with `X-Knoxa-Delivery-ID`. Ordering is not guaranteed. Non-2xx is failure; network errors, 408, 429 and 5xx are retried up to five times per cycle, with exponential delay plus jitter. Other HTTP statuses are terminal. Redirects are not followed. Each attempt has a 15-second deadline. Errors are sanitized and response bodies are not stored.

Requests include `X-Knoxa-Event-ID`, `X-Knoxa-Delivery-ID`, `X-Knoxa-Timestamp` (Unix seconds), and `X-Knoxa-Signature` (`sha256=` followed by lowercase hex HMAC-SHA256). The HMAC key is the literal UTF-8 signing secret returned at registration; the signed bytes are `timestamp + "." + exact request body bytes`. For new integrations, verify `X-Knoxa-Signature-V2` (also `sha256=` plus lowercase hex): its HMAC input is UTF-8 `v2.<timestamp>.<event-id>.<delivery-id>.` followed by the exact body bytes. The original signature remains for compatibility but does not authenticate either ID and therefore cannot protect ID-based deduplication from tampering. Verify V2 using a constant-time comparison, reject timestamps outside your accepted clock-skew window, and persist authenticated delivery IDs to reject replay. The JSON body contains `id`, `type` and `data`.

By default only HTTPS is permitted. DNS results are checked and the validated address is used for the connection; private, loopback, link-local and other restricted addresses are blocked and proxies/redirects disabled. `ALLOW_PRIVATE_DESTINATIONS=true` disables these restrictions and permits HTTP for isolated local demos only; never enable it for untrusted users or production.

During rotation, `X-Knoxa-Signature-V2` uses the new secret and `X-Knoxa-Signature-Previous-V2` uses the old secret until the documented expiry. The legacy `X-Knoxa-Signature` uses the old key during the overlap and the new key afterwards. Receivers must check V2 against their active keys using constant-time comparison, and migrate before expiry. Rotate only when your receiver supports the new secret. A second rotation during the overlap returns 409.
