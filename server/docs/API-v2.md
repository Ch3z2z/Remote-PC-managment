# New API endpoints and browser authentication

All paths under `/api/v1` unless specified. See `API.md` for baseline JWT, registration, heartbeat, jobs lease protocol. The older `API.md` examples refer to v1 prototype and may contain previous defaults. `.env.example` and README are authoritative for deployment. Current JWT expiry is configurable (`JWT_MINUTES`).

Browser: POST `/auth/login` with JSON username/password, header `X-RMM-Browser: 1`, same Origin as PUBLIC_URL. Response sets `rmm_session` HttpOnly cookie. GETs accept cookie; mutation requests require same Origin and header. Programmatic clients may omit browser header and receive access_token; use `Authorization: Bearer ...`. EventSource `/events` supports same-origin cookie or a fetch-based SSE client with bearer. Cookie is revoked and cleared on logout. `/auth/me` returns id, username, role.

Agent binaries are available to administrators at `/api/v1/agent-downloads/windows-amd64` and `/api/v1/agent-downloads/linux-amd64` in the Docker deployment. With [agent mTLS](AGENT-MTLS.md) enabled, enrollment requires `certificate_request` (PEM CSR) and returns `client_certificate` (PEM). To renew, an authenticated agent sends a new CSR to `POST /api/v2/agent/certificate` over mTLS. Read the public agent CA at `/agent-ca.crt`.

`POST /api/v1/agent-bundles/{target}` returns a ZIP containing the binary, `station-agent.json` and launch instructions. Valid targets are `windows-amd64` and `linux-amd64`. This administrator endpoint creates a new single-use enrollment token valid for 10 minutes. Same-origin browser requests use the session cookie and `X-RMM-Browser: 1`. Treat the archive as a credential until the first registration or token expiry.

| Method | Path | Minimum role | Description |
|---|---|---|---|
| GET | /overview | viewer | counts |
| GET | /groups/{id}/members | viewer | active member IDs |
| PATCH | /groups/{id} | admin | `{ "name": "New name" }` |
| DELETE | /groups/{id} | admin | delete group only |
| GET | /templates | viewer | saved diagnostic operation templates |
| POST | /templates | operator | `{ "name": "Daily check", "kind": "health_check" }` |
| DELETE | /templates/{id} | operator | delete template |
| GET | /alerts | viewer | last 200 alert records |
| POST | /alerts/{id}/ack | operator | acknowledge alert |
| GET | /agents/{id}/inventory | viewer | latest successful inventory result or null |
| GET | /users | admin | IDs, usernames, roles, active flags |
| POST | /users | admin | `{ "username": "alice", "password": "long password", "role": "operator" }` |
| DELETE | /users/{id} | admin | disable account, cannot disable self |
| GET | /audit | admin | last 200 audit entries |

New event types: template.created/deleted, alert.acknowledged, group.changed/deleted. Event stream is non-durable; fetch REST on reconnect. Updates to a job target require the agent's own ID and a valid lease. Agent v2 supports three fixed diagnostics. API errors use HTTP status, some return plain text (rate limiting, forbidden); frontend handles both. Maximum payload 256 KiB; result 64 KiB.
