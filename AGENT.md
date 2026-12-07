# Project Context: Knoxa

## 1. Overview

**Knoxa** is a self-hosted webhook delivery service written in Go. Clients register webhook endpoints and submit events through an HTTP API. Knoxa persists delivery jobs, delivers events asynchronously, records each attempt, and retries transient failures. Operators can inspect delivery history and retry failed deliveries.

The project is intended to demonstrate practical middle-level backend engineering: clear API design, concurrency, reliable processing, database consistency, testing, observability, and operational trade-offs.

## 2. Scope and principles

- Start with a modular monolith and PostgreSQL-backed queue; introduce a separate broker only when measured needs justify it.
- Delivery is **at least once**, not exactly once. A receiver must deduplicate using the stable delivery ID, because a request can succeed even if Knoxa fails before recording the result.
- Store events and delivery jobs durably before acknowledging accepted work. Preserve attempt history and expose actionable delivery state.
- Keep dependencies minimal and Go code idiomatic. Use structured logging (`log/slog`), context propagation, bounded timeouts, graceful shutdown, and wrapped errors.
- Treat registered endpoint URLs and response data as untrusted. Do not log secrets or request bodies by default.
- Build a complete, reproducible portfolio project first; production claims require the checks in the roadmap.

## 3. Initial stack

- Go 1.26.11+, standard `net/http` or chi.
- PostgreSQL 16+, `pgx/v5` and raw SQL migrations.
- Docker and Docker Compose for local execution.
- Standard library HTTP client, cryptographic primitives and logging where practical.
- No Redis or external message broker required for the initial version.

## 4. Suggested layout

```text
cmd/
  api/                 # HTTP API and dependency wiring
  worker/              # Delivery worker entry point (may share a binary initially)
internal/
  config/              # Validated environment configuration
  domain/              # Events, endpoints, deliveries and domain rules
  repository/postgres/ # Transactions, job claims and attempt history
  service/             # Event submission and delivery logic
  transport/http/      # Handlers, middleware and validation
  delivery/            # HTTP delivery, signing, URL policy and retry scheduling
migrations/            # SQL migrations
```

Keep interfaces on the consumer side; adapt this layout as implementation requires rather than creating empty abstractions.

## 5. Core behavior

The current implementation covers endpoint creation/listing, event submission, delivery history and manual retry. Endpoint updating, disabling, deletion, pagination and retention cleanup remain future work; see README for current limitations.

1. Register, list, update and disable webhook endpoints. Store signing secrets securely; never return them in ordinary list responses.
2. Accept an event and persist the event plus delivery jobs for eligible endpoints atomically. Define an API idempotency key and its scope so client retries do not create unintended duplicate events.
3. Workers claim due jobs concurrently using a transaction and a bounded lease, perform network I/O outside the transaction, and record the result. Expired claims must be recoverable after a crash. Prevent a stale worker from overwriting a newer claim.
4. Include stable event and delivery IDs, a timestamp and an HMAC signature in delivery headers. Document the signed bytes, algorithm, verification and replay policy.
5. Treat 2xx as success; define retryable statuses and transport failures, bounded exponential backoff with jitter, maximum attempts and terminal failure. A receiver can observe duplicate deliveries. Ordering is not guaranteed unless explicitly implemented and documented.
6. Provide delivery status, attempt history and a controlled manual retry. Record timestamps, status, duration and bounded, sanitized failure details; do not persist arbitrary sensitive responses by default.
7. Reject unsafe destinations, including loopback, private, link-local and metadata addresses. Validate resolved addresses and the actual connection, and either disable redirects or validate each redirect; protect against DNS rebinding. Provide a deliberate local-development solution that cannot silently weaken production defaults.

## 6. API and data model

Define and document the versioned API contract before implementation. Expected resources: endpoints, events, deliveries and attempts. Include authentication, authorization, validation, pagination, rate and payload limits, idempotency and error responses. Do not promise public API stability before the contract is agreed.

Model endpoint ownership, events, per-endpoint deliveries, claim lease/token, retry schedule and immutable attempt records in PostgreSQL. Index due-job selection and relevant history queries. Use migrations and database constraints to protect invariants. Choose retention and deletion behavior explicitly.

## 7. Engineering and testing

- All secrets, database connection settings, timeouts, retry limits, concurrency and other tunables come from validated environment configuration. Never commit secrets.
- Test retry classification and scheduling, signing and verification, URL restrictions, API validation and idempotency. Use integration tests for concurrent claims, expired leases, stale workers and transaction rollback against PostgreSQL.
- Use controlled local HTTP receivers to test successful, slow and failing deliveries. CI should run formatting, static checks, tests and build.
- Provide Docker Compose, `.env.example`, a runnable demo, architecture and trade-offs, example requests and documented failure semantics in the README.
- Follow [ROADMAP.md](ROADMAP.md) for milestones and production readiness. Do not treat the portfolio demo as production-ready without completing the relevant checks.
