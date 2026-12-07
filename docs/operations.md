# Operations and release checklist

This is a self-hosted, single-tenant reference deployment. It is not approval for production. An operator must assign an owner/on-call, choose a hosting environment and budget, authorize data flows, set real traffic limits, and agree SLO, RPO and RTO before release. Compose and demo credentials are for local testing only.

## Starting assumptions to validate

For discussion only: target 99.9% monthly API availability, p95 acceptance latency below 250 ms, and 95% of deliverable jobs attempted within 60 seconds under the agreed peak. Exclude receiver downtime only if the service agreement explicitly says so. Define error budgets, sample windows, measurement location and expected peak/fan-out before adopting these. No production capacity or SLO is asserted by local tests.

Terminate TLS at a managed ingress; restrict API access to trusted clients, use an independently generated API key (at least 32 bytes), and protect PostgreSQL, backups, logs and the API key with your platform's secret and access controls. Enable TLS and authentication on database connections across untrusted networks. Rotate deployment credentials through the secret manager and restart all API instances together; the current single key has no overlap, so rotation causes a cutover. Signing secrets are encrypted using a separately supplied master key; endpoint keys can be rotated with a 24-hour overlap. The shared API credential does not identify individual users. Mutation logs are sanitized but are not a durable or tamper-resistant audit trail. Do not expose the demo receiver or enable `ALLOW_PRIVATE_DESTINATIONS` in production.

## Monitoring

An optional local Prometheus configuration and rules are provided; they are examples, not production alert routing. Create a key file readable by the Prometheus container (never commit it), then set `API_KEY` to the same value and run:

```sh
export KNOXA_MONITORING_KEY_FILE=/absolute/path/to/key-file
export API_KEY="$(cat "$KNOXA_MONITORING_KEY_FILE")"
docker compose -f compose.yaml -f compose.monitoring.yaml up --build -d
```

Prometheus is bound to `127.0.0.1:9090`. Useful graph queries: `knoxa_deliveries`, `knoxa_oldest_due_seconds`, `knoxa_failed_attempts` and `knoxa_average_attempt_duration_ms`. These are database-derived **gauges**: retention can lower them, so they are not durable counters. The oldest-due metric excludes future retries. Example rules cover scrape failure, old due jobs and terminal failures. Connect Alertmanager and a real notification channel, set thresholds from your SLO, add external black-box checks and dashboards, and test delivery of alerts before treating monitoring as operational. The aggregates do not provide request latency percentiles.

## Retention

The default proposed retention is 30 days, subject to owner approval and legal/data requirements. There is no automatic deletion. Preview one bounded batch first:

```sh
docker compose run --rm migrate retention --days 30 --limit 100
# After reviewing the result and verifying backups:
docker compose run --rm migrate retention --days 30 --limit 100 --execute
```

A run deletes at most the batch size (maximum 1000), with related deliveries and attempts in one transaction. It keeps active/in-progress deliveries, unexpired idempotency keys, and events with recent attempts; it locks delivery rows against concurrent manual retry. Repeated scheduled batches require explicit operator configuration and monitoring. Deletion is irreversible without a backup. This does not delete endpoint secrets or provide selective erasure.

## Backup and recovery

Use an encrypted, access-controlled backup destination with off-host copies and a tested retention policy. The following illustrates a logical backup; provide credentials through the environment/secret manager, not shell history:

```sh
pg_dump -Fc -d "$DATABASE_URL" > knoxa.dump
# Restore to a new, empty isolated database, never over the live database:
pg_restore --exit-on-error --no-owner -d "$RESTORE_DATABASE_URL" knoxa.dump
```

Verify schema version, event/delivery/attempt counts and representative records; run API and worker smoke tests against the isolated restore with outbound delivery blocked. Measure actual backup age and recovery time against agreed RPO/RTO. A one-time local restore is not a continuous backup schedule or a tested disaster recovery plan. Migrations that drop data are not safely reversible merely because a down migration exists: take and verify a backup before upgrade, rehearse rollback, and restore if necessary.

## Incident response

- API unavailable: check ingress, `/healthz`, database connectivity, logs and deployment health. Use `/readyz` for database readiness; `/healthz` is process liveness only.
- Growing due backlog: inspect oldest age, worker status, PostgreSQL connections and locks, destination status and network egress. Scaling workers increases database and receiver load; benchmark first.
- Failed deliveries: inspect sanitized attempt history and receiver response; resolve the cause before manually retrying. Receivers must deduplicate stable delivery IDs.
- Database or worker outage: restore connectivity; expired leases become eligible for retry. A delivery may have reached its receiver before state was persisted, so duplicate requests are expected.
- Suspected credential leak: restrict ingress, rotate the shared API key, investigate access and rotate affected endpoint signing secrets and update receivers before the overlap expires. The service lacks individual client identity and tamper-resistant audit storage.

Record timeline, impact, decisions and corrective actions. Never log request bodies, secrets or full database URLs during investigation.

## Security review status

A local `govulncheck` run with Go 1.26.11 after updating pgx and `golang.org/x/text` reported no known reachable vulnerabilities at the time of the run. CI repeats this check and Dependabot proposes updates. This is not a penetration test or a guarantee about containers and configuration. Existing tests cover authentication, signatures, known private-address classes, idempotency and stale lease handling; additional adversarial review, DNS rebinding testing, secret-management integration, rate limiting, audit events and independent assessment remain before production. Postman consumer/context discovery was unavailable because the CLI session was not authenticated; compatibility with unknown external consumers is unverified. V1 signatures remain available for compatibility and must not be used to authenticate delivery IDs.
