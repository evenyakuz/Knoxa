# Contributing to Knoxa

Issues and pull requests are welcome. For a substantial change, open an issue first to discuss the behavior and scope. Check the [roadmap](ROADMAP.md) and [API contract](docs/api.md) for context.

## Local development

You need Go 1.26.11 or newer, Docker Compose and Python 3 for the smoke test. Clone the repository and run the isolated demo:

```sh
ALLOW_PRIVATE_DESTINATIONS=true docker compose --profile demo up --build -d
python3 scripts/smoke.py
docker compose --profile demo down
```

The private-destination switch and example credentials are for local testing only. The database volume remains after `down`; `down -v` deletes it. See the [README](README.md) for details and the [security design](docs/security-design.md) before working with real data or an existing database.

Run the checks before opening a PR:

```sh
gofmt -w cmd internal
go vet ./...
go test -race ./...
go build ./cmd/...
```

PostgreSQL integration tests require `TEST_DATABASE_URL` for a disposable database where the test user may create schemas; otherwise they skip. CI provisions PostgreSQL and runs them. Never point tests at a database containing data you care about.

## Pull requests

1. Create a feature branch and keep changes focused.
2. Add or update tests when behavior changes and update relevant documentation.
3. Describe the problem, the change and the checks you ran in the PR.
4. Do not commit credentials, keys, private event payloads or database dumps.

For suspected security issues, avoid publishing exploit details or secrets in a public issue; contact the maintainer privately where possible. See [security design](docs/security-design.md) for the current threat model and limitations.
