# Knoxa

Knoxa is a self-hosted Go service for asynchronous webhook delivery. It persists events and per-endpoint jobs in PostgreSQL, signs requests, retries transient failures and exposes delivery history. It is a portfolio project, not a production deployment.

```text
client -> HTTP API -> PostgreSQL queue -> worker -> webhook receiver
                         |                  |
                    delivery history <- attempts
```

## Run the demo

Requires Docker Compose and Python 3. From the repository root:

```sh
ALLOW_PRIVATE_DESTINATIONS=true docker compose --profile demo up --build -d
python3 scripts/smoke.py
```

The script registers a successful and a failing demo receiver, submits an event, checks idempotency and waits for a retry. Each run creates new records. The private-destination switch is **only for isolated local testing**: it permits HTTP and private network targets. Compose binds the API to localhost and uses a public development key; replace `API_KEY` before any other use. Stop with `docker compose --profile demo down`; add `-v` only when you intend to delete the database volume.

For a manual example:

```sh
export API_KEY=local-development-key-change-me-123456
curl -s -X POST http://localhost:8080/api/v1/endpoints \
  -H "Authorization: Bearer $API_KEY" -H 'Content-Type: application/json' \
  -d '{"url":"http://demo:8081/webhook"}'
curl -s -X POST http://localhost:8080/api/v1/events \
  -H "Authorization: Bearer $API_KEY" -H 'Content-Type: application/json' \
  -H 'Idempotency-Key: example-1' -d '{"type":"demo.created","data":{"hello":"world"}}'
curl -s http://localhost:8080/api/v1/deliveries -H "Authorization: Bearer $API_KEY"
curl -s http://localhost:8080/api/v1/metrics -H "Authorization: Bearer $API_KEY"
```

The demo receiver accepts `?mode=fail` for 503 and `?mode=slow` for a timeout. Examine a delivery using `/api/v1/deliveries/{id}`. See [API and signature details](docs/api.md).

## Development and checks

```sh
go test ./...
go test -race ./...
go vet ./...
go build ./cmd/...
```

PostgreSQL integration tests run when `TEST_DATABASE_URL` points to a database where the test user can create schemas; otherwise they skip. CI provisions PostgreSQL and runs them. Compose runs migrations before API and worker; `docker compose run --rm migrate migrate down` rolls back the latest migration and can delete data. `go run ./cmd/migrate up` requires `DATABASE_URL` and access to the migrations directory.

## Design and limitations

Knoxa uses PostgreSQL transactions and leases rather than an external broker. Delivery is at least once, not ordered; consumers must deduplicate. A 15-second request timeout is shorter than the 60-second lease. The API is single-tenant with one shared credential. Endpoint updates, pagination and automatic data retention are not implemented, signing secrets are encrypted with an externally supplied master key, and aggregate metrics are not a monitoring system. See [roadmap](ROADMAP.md) for further production work.

## Operations and benchmark

See [operations](docs/operations.md) for readiness, example monitoring, backup and recovery, retention and remaining production requirements. The [local load report](docs/benchmark.md) includes the tested workload and its limits. Webhook consumers should verify the V2 signature described in the [API documentation](docs/api.md).

**Upgrading an existing database:** stop API and worker, back up the database, configure a unique `KNOXA_MASTER_KEY`, and run the offline secret migration before starting the new version. See [security and migration](docs/security-design.md). The reference [hosting configuration](compose.hosting.yaml) requires external PostgreSQL with verified TLS and a separate HTTPS reverse proxy. See [hosting options](docs/hosting.md).

## Contributing and license

Contributions are welcome; see [CONTRIBUTING.md](CONTRIBUTING.md) for setup and pull request guidance. Knoxa is available under the [MIT License](LICENSE).
