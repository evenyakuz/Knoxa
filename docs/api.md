# API contract (design draft)

Only `GET /healthz` is implemented in the foundation. The resources below are proposed for the next milestone and may change before implementation.

## Operating assumptions

Knoxa initially runs self-hosted and single-tenant. Resources belong to that deployment; a deployment-wide API credential will be required for resource operations before real data is used. Authentication is not yet implemented. Use TLS or a trusted network at the deployment boundary. Limit request bodies to 1 MiB by default. IDs are opaque UUIDs, timestamps RFC 3339 UTC.

Resource endpoints use `/api/v1` and JSON. Errors have the shape `{"error":{"code":"invalid_request","message":"..."}}`. Use 400 for malformed input, 401 for invalid credentials, 404 for absent resources, 409 for conflicting idempotency keys, 413 for oversized requests, 429 for rate limits, and 500 for unexpected failures. Never expose secrets or internal errors.

## Proposed resources

- `POST /api/v1/endpoints`: accepts `url` and returns `201` with `id`, `url`, `enabled`, `created_at` and a generated `signing_secret` once. HTTPS and destination validation are required. `GET /api/v1/endpoints` lists endpoints without secrets; `PATCH /api/v1/endpoints/{id}` updates URL or enabled state.
- `POST /api/v1/events`: accepts `{ "type": "order.created", "data": {} }` and a required `Idempotency-Key` header. The key is scoped to the deployment and retained for 24 hours. An identical request within that window returns the original event and status; reuse with a different payload returns 409. Returns `202` with event ID after event and jobs are committed. Events fan out to all enabled endpoints at acceptance time; an event with no eligible endpoints is still accepted.
- `GET /api/v1/deliveries` lists deliveries; optional `event_id` and `endpoint_id` filters narrow results. `GET /api/v1/deliveries/{id}` returns status, next attempt time and attempt history. `POST /api/v1/deliveries/{id}/retry` schedules a retry only for a terminally failed delivery, otherwise returns 409.
- Lists use opaque cursor pagination (`limit`, default 20, maximum 100; `cursor`) and return `{ "items": [], "next_cursor": null }`.

Delivery statuses are `pending`, `in_progress`, `succeeded` and `failed`. A delivery may happen more than once; receivers deduplicate using the stable delivery ID. Ordering is not guaranteed. Request signatures, retry policy and exact response schemas will be finalized before implementation.

Deleting or disabling an endpoint stops future scheduling and cancels queued deliveries. History is retained for 30 days; historical records must not retain signing secrets. Deletion and cleanup are not implemented yet.

## Implemented health endpoint

`GET /healthz` returns `200` and `{"status":"ok"}` when the HTTP process is running. It is a liveness check, not a database readiness check. `HEAD` is also supported by Go’s HTTP router; other methods receive 405.
