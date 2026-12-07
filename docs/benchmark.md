# Local load baseline

This is a single local experiment, not a production capacity claim or SLO validation. It used the pre-hardening implementation (Go 1.24 container, pgx 5.7.6) on a Mac `Mac16,1` with 10 logical CPUs, Docker Compose, PostgreSQL 16, one API, one worker and one immediate-success demo receiver on the same host. No latency or faults were introduced. Client, database, receiver and load generator competed for the same resources.

Postman CLI 1.80.0 local runner, fixed 5 virtual users for 60 seconds, submitted a small event with a distinct idempotency key each iteration. The saved [collection](../postman/collections/knoxa-load) uses only a public demo key. Command:

```sh
postman performance run postman/collections/knoxa-load --runner local --load-profile fixed --peak-vu 5 --duration 1 --pass-if 'less_than(error_rate, 1)' --output ndjson
```

Result: 32,036 requests, 533.93 requests/s average, response p95 3 ms, p99 5 ms, zero reported request/transport/script errors and zero failed assertions. After the run 32,039 deliveries (including setup traffic) were succeeded and none remained pending. API acceptance latency is not end-to-end delivery latency. Numbers include a local load generator and must not be extrapolated to remote receivers, payload sizes, concurrency or hosts.

After the run, `EXPLAIN (ANALYZE, BUFFERS)` on the claim selection with an empty due queue used `deliveries_due_idx`, returned no rows in 0.086 ms and hit 10 shared buffers. A snapshot of `pg_locks` showed no waiting locks. Neither observation proves behavior under a large pending queue or concurrent contention.

Decision: retain the PostgreSQL queue and one worker as the default until measurements with representative fan-out, realistic receiver latency, retry storms, growing tables and sustained traffic justify scaling or an external broker. The code supports multiple worker processes with row locks and leases, but this experiment did not compare worker counts. Repeat the test against the current version and deployment target before using it for planning. No threshold was agreed for real users.

On the isolated local dataset, a custom-format `pg_dump` was restored into a separate empty PostgreSQL database; the restore contained 32,039 events, 32,039 deliveries and 32,039 attempts. The latest migration was rolled down and up on the disposable restored database; its down migration destroys delivery data, so this is not a data-preserving rollback. Separately, a queued event was delivered after restarting the worker and PostgreSQL. Readiness returned 503 while the database was stopped and recovered after restart. These are brief local checks, not a long-running resilience test or a measured RPO/RTO.
