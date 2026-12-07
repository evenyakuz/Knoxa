# Knoxa

Knoxa is a self-hosted webhook delivery service in development. This foundation starts an HTTP API and an idle worker; event ingestion and webhook delivery are **not implemented yet**. See [the roadmap](ROADMAP.md) and [API design](docs/api.md).

## Run locally

Requires Docker and Docker Compose. From the repository root:

```sh
docker compose up --build -d
curl -i http://localhost:8080/healthz
docker compose logs api worker
docker compose down
```

Compose starts PostgreSQL, runs migrations, then starts the API and worker. The health endpoint is process liveness, not a database readiness check. The database volume persists when stopped; `docker compose down -v` deletes it. Compose credentials are for local development only and the API is bound to localhost.

To run Go processes directly, make PostgreSQL reachable and export values from `.env.example` (adjust the URL as needed). The example URL assumes PostgreSQL is exposed on the host; Compose intentionally does not publish its database port. Run `go run ./cmd/migrate up`, `go run ./cmd/api`, and `go run ./cmd/worker` from the repository root. Roll back the latest migration with `go run ./cmd/migrate down`. Migration commands require access to the `migrations` directory.

## Checks

```sh
go test ./...
go vet ./...
go build ./cmd/...
```

Set `DATABASE_URL` for each process. `HTTP_ADDR` defaults to `:8080`; `SHUTDOWN_TIMEOUT` defaults to `10s`. The service checks database connectivity at startup. No application API authentication or delivery processing is available yet; do not expose this development foundation publicly.
