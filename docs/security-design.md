# Security design and deployment boundaries

Knoxa is a single-tenant webhook delivery service. Authenticated API clients can create endpoints and events, so API credentials authorize outbound traffic and access to delivery history. Database and backup readers must not be able to recover webhook signing secrets without the separately stored encryption key. A compromised API/worker host or encryption key can still expose secrets. This work does not claim immunity to attacks; independent review and deployment-specific controls are required.

## Security contract for this branch

- Secrets are encrypted at rest using AES-256-GCM with a random nonce; each ciphertext is bound to the endpoint ID. A base64-encoded 32-byte master key must be supplied separately from PostgreSQL, to both API and worker. Missing or invalid keys must fail closed.
- Existing plaintext secrets require a deliberately invoked offline migration. Stop API and workers before running it, verify a database backup, and restart both with the same key. No automatic downgrade or silent plaintext fallback is allowed.
- The API key is a single shared deployment credential, not tenant isolation. Production must reject the example development key and the private-destination bypass.
- SQL data uses parameterized queries. Outbound delivery must reject unsafe destinations after DNS resolution, connect directly to a checked IP, and refuse redirects and proxies. Tests should exercise mixed DNS answers and redirects; private-network access is for explicit local testing only.
- Public HTTP traffic requires TLS at an ingress, bounded request sizes, headers and timeouts. A configurable per-process rate limiter bounds all requests but does not replace distributed per-client ingress controls. Neither a reverse proxy nor a WAF substitutes for application validation. Rate limits and backup/secret-management controls depend on deployment topology.
- Per-client credentials and authorization, durable audit, real alert routing, independent penetration testing and target-infrastructure recovery tests remain explicit release gates until implemented and verified.

## Existing database upgrade

1. Stop all API and worker instances and verify a restorable backup. Store the new randomly generated 32-byte master key outside PostgreSQL and back it up separately. Losing it makes encrypted secrets unrecoverable. Do not use the example development key.
2. Apply SQL migrations first, with the application stopped. Configure `DATABASE_URL` (or `DATABASE_URL_FILE`) and `KNOXA_MASTER_KEY` (or `KNOXA_MASTER_KEY_FILE`) for the migration command. Run `encrypt-secrets` for a dry run, then `encrypt-secrets --execute`. The command takes an exclusive table lock and verifies existing encrypted records with the supplied key; it rolls back on error.
3. Start API and worker with the same key. Both check existing secrets at startup and refuse to serve if they cannot decrypt them. Confirm readiness and a test delivery. The dry run and execution must be scheduled for a maintenance window: they lock the endpoints table.

Webhook secret rotation is available at `POST /api/v1/endpoints/{id}/rotate-secret` with a 24-hour overlap; the master encryption key itself currently has no automated rotation mechanism. Never change it in place without re-encrypting all secrets and separately testing recovery. Compromise of the master key, application host or API credential requires incident response and key replacement.
