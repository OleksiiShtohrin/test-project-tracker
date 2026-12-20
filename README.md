# Office presence tracker
HTTP service and CLI client in Go for tracking workers currently present in the office. Users register on entry, query active registrations, update their profile data, and unregister on exit. All state is persisted in SQLite and preserved across server restarts.

The HTTP/JSON contract is defined in [`api/openapi.yaml`](api/openapi.yaml).


## Architecture

The client communicates exclusively with the server over HTTP/JSON. The server isolates HTTP transport, business logic, and SQLite persistence behind the `domain.UserRepository` interface.

```text
CLI Client (cmd/client)
   └── pkg/apiclient (self-contained HTTP/JSON client, no internal/ imports)
          │
          ▼ HTTP/JSON (api/openapi.yaml)
HTTP Server (cmd/server)
   ├── internal/config      (KEY=VALUE config loader & fail-fast validation)
   ├── internal/httpserver  (Go 1.22+ ServeMux, middleware: RequestID, Logging, Timeout, Recover)
   ├── internal/service     (business rules, OpenAPI validation, UUID generation)
   ├── internal/domain      (models, UserRepository interface, domain errors)
   └── internal/repository  (SQLite implementation with parameterized SQL & atomic transactions)
          │
          ▼
SQLite Database (migrations/001_create_users.sql embedded via //go:embed)
```


## Project structure

```text
.
├── api/
│   └── openapi.yaml          # OpenAPI 3.0.3 API contract
├── cmd/
│   ├── client/main.go        # CLI client entrypoint
│   └── server/main.go        # HTTP server entrypoint with graceful shutdown
├── examples/
│   └── user.json             # Sample JSON payload for register/replace
├── internal/
│   ├── config/               # Config file loader and validation
│   ├── domain/               # User models, UserRepository interface, domain errors
│   ├── httpserver/           # HTTP handlers, middleware, Error schema & HTTP tests
│   ├── repository/           # SQLite repository & persistence integration tests
│   └── service/              # Business logic, OpenAPI validation & mock-repo unit tests
├── migrations/
│   ├── 001_create_users.sql  # Initial SQLite schema
│   └── embed.go              # Embedded SQL migration via go:embed
├── pkg/
│   └── apiclient/            # Reusable HTTP/JSON client package
├── .env.example              # Example server configuration file
├── Makefile                  # Build, run, test, and vet targets
├── go.mod
└── go.sum
```


## Prerequisites and build
- Go 1.22+ (developed and verified with Go 1.27)
- No C compiler (CGO) is required - persistence uses the pure-Go `modernc.org/sqlite` driver.

Using `make`:

```bash
make build
```

This compiles both binaries into `bin/`:
- `bin/server`
- `bin/client`

Or directly with Go:

```bash
go build -o bin/server ./cmd/server
go build -o bin/client ./cmd/client
```

To clean build artifacts or rebuild from scratch:

```bash
make clean
make re
```


## Configuration

The server reads runtime settings from a `KEY=VALUE` configuration file passed via the `--config` flag (default: `.env.example`). Unknown keys, malformed lines, unsupported drivers, invalid ports, invalid durations, or invalid log levels fail fast on startup.

| Variable | Default | Allowed Values / Format | Description |
| :--- | :--- | :--- | :--- |
| `SERVER_PORT` | `8080` | Integer `1..65535` | TCP port for the HTTP server |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` | Minimum structured log level (`slog` JSON) |
| `REQUEST_TIMEOUT` | `5s` | Positive Go duration (e.g. `5s`, `500ms`) | Per-request context timeout |
| `DATABASE_DRIVER` | `sqlite` | `sqlite` | Persistence driver |
| `DATABASE_URL` | `./data/users.db` | Non-empty path or SQLite DSN | Database file path or connection string |

Example configuration (`.env.example`):

```dotenv
SERVER_PORT=8080
LOG_LEVEL=info
REQUEST_TIMEOUT=5s
DATABASE_DRIVER=sqlite
DATABASE_URL=./data/users.db
```

> **Security:** Local `.env` files, SQLite database files (`*.db`, `*.db-wal`, `*.db-shm`), and temporary binaries are excluded via `.gitignore`. Connection strings (`DATABASE_URL`), credentials, and request bodies are never logged.


## Database and migrations

Persistence is backed by SQLite using the pure-Go driver [`modernc.org/sqlite`](https://pkg.go.dev/modernc.org/sqlite).

On startup, `NewSQLiteUserRepository`:
1. Creates the parent directory of `DATABASE_URL` if it does not exist.
2. Limits the connection pool to a single open connection (`SetMaxOpenConns(1)`) so SQLite PRAGMAs apply consistently and write contention is avoided.
3. Enables WAL mode (`PRAGMA journal_mode = WAL;`) and configures `PRAGMA busy_timeout = 5000;`.
4. Executes the embedded SQL migration [`migrations/001_create_users.sql`](migrations/001_create_users.sql) (`CREATE TABLE IF NOT EXISTS users ...`), making restarts safe and idempotent.

Schema summary (`users`):
- `id TEXT PRIMARY KEY` (server-generated UUID v4)
- `username TEXT NOT NULL UNIQUE`
- `email TEXT NOT NULL UNIQUE`
- `display_name TEXT NOT NULL`
- `registered_at TIMESTAMP NOT NULL` (UTC)
- `updated_at TIMESTAMP NOT NULL` (UTC)

Write operations (`Create`, `Replace`, `Patch`, `Delete`) and paginated reads (`List` with `COUNT(*)`) execute inside transactions with parameterized SQL queries.


## Running the server

With `make`:

```bash
make run-server
```

Or with a custom config file:

```bash
go run ./cmd/server --config .env.example
# or using the compiled binary:
./bin/server --config .env
```

The server handles `SIGINT` and `SIGTERM` for graceful HTTP shutdown (5-second deadline) and cleanly closes the SQLite database on exit.


## Running the CLI client flow

Common flags supported by all client subcommands:
- `--base-url` (default `http://127.0.0.1:8080`)
- `--server-port` (optional port override for `--base-url`)
- `--timeout` (default `10s`)

### 1. Check service health

```bash
go run ./cmd/client health
```

### 2. Register a user

```bash
go run ./cmd/client register --file examples/user.json
```

Save the returned `id` for subsequent commands:

```bash
export USER_ID="<returned-uuid>"
```

### 3. List registered users (with pagination)

```bash
go run ./cmd/client users
go run ./cmd/client users --limit 10 --offset 0
```

### 4. Inspect metadata (`HEAD` and `OPTIONS`)

```bash
go run ./cmd/client head
go run ./cmd/client options
```

Or with `curl` to verify empty body and response headers directly:

```bash
curl -i --head http://127.0.0.1:8080/users
```

### 5. Get a single user

```bash
go run ./cmd/client get --user-id "$USER_ID"
```

### 6. Partially update (`PATCH`) and fully replace (`PUT`)

```bash
go run ./cmd/client update --user-id "$USER_ID" --display-name "Ana G."
go run ./cmd/client replace --user-id "$USER_ID" --file examples/user.json
```

### 7. Verify persistence across server restarts

1. Stop the running server (`Ctrl+C`).
2. Start the server again with the same configuration (`make run-server`).
3. Confirm the user is still present:

```bash
go run ./cmd/client users
go run ./cmd/client get --user-id "$USER_ID"
```

### 8. Unregister the user

```bash
go run ./cmd/client unregister --user-id "$USER_ID"
go run ./cmd/client get --user-id "$USER_ID"   # returns HTTP 404 (USER_NOT_FOUND)
```

### 9. Verifying database outage handling (`503 Service Unavailable`)

Database unavailability is verified automatically in `TestHTTPErrorCasesAndDBOutage503`, which closes the SQLite repository while the HTTP handler is running and asserts `503 Service Unavailable` responses (following the OpenAPI `Error` schema) on both `GET /health` and `GET /users`.


## HTTP API summary

| Method & Path | Description | Success Status |
| :--- | :--- | :--- |
| `GET /health` | Service and database health check | `200 OK` (`503` if DB is unavailable) |
| `POST /registrations` | Register a user (`Location: /users/{id}`) | `201 Created` |
| `GET /users` | List registered users (`limit`, `offset`) | `200 OK` |
| `HEAD /users` | Total registered count via `X-Total-Count` (no body) | `200 OK` |
| `OPTIONS /users` | Allowed methods via `Allow: GET, HEAD, OPTIONS` | `204 No Content` |
| `GET /users/{userId}` | Fetch a registered user by UUID | `200 OK` |
| `PUT /users/{userId}` | Replace all mutable user fields | `200 OK` |
| `PATCH /users/{userId}` | Partially update user fields (`application/merge-patch+json` or `application/json`) | `200 OK` |
| `DELETE /users/{userId}` | Unregister a user persistently | `204 No Content` |

Error responses strictly follow the OpenAPI `Error` schema (`code`, `message`, `requestId` UUID, `details` array) and map failures to `400`, `404`, `409`, `415`, `422`, `500`, and `503`.


## Testing and verification

Run all unit and integration tests:

```bash
make test
```

Run with the Go race detector and static analysis:

```bash
go test -v -race ./...
make vet
```
```bash
# or using:
go test -count=1 -v ./...
make vet
```

Test coverage across packages:
- **Config (`internal/config`):** valid config parsing, comments/defaults, invalid port/timeout/log level, unknown keys, missing files.
- **Persistence (`internal/repository`):** SQLite CRUD, uniqueness conflicts (`username` and `email`) on `Create`/`Replace`/`Patch`, pagination and `Count`, persistence across database reopen, and unavailable DB translation.
- **Service (`internal/service`):** UUID generation, field validation (`username`, `email`, `displayName`), empty `PATCH` rejection, `Replace` preserving `registeredAt`, `List`/`Count`/`Delete`/`Health`.
- **HTTP (`internal/httpserver`):** full HTTP lifecycle (`GET`, `POST`, `PUT`, `PATCH`, `DELETE`, `HEAD`, `OPTIONS`), `Location` and `X-Total-Count` headers, strict JSON/media-type checks (`400`, `415`, `422`), `409` conflicts on `POST`/`PUT`/`PATCH`, pagination response verification, panic recovery (`500`), simulated DB outage (`503`), and persistence across HTTP server restarts.
- **API Client (`pkg/apiclient`):** URL validation, all client operations, `application/merge-patch+json` content type on `PATCH`, query parameter forwarding, and structured `APIError` formatting with field details.


## Design decisions and limitations

### Decisions
- **Minimal dependencies:** Built on Go's standard library (`net/http` method-and-path routing, `log/slog`, `database/sql`, `embed`), using only `github.com/google/uuid` and `modernc.org/sqlite`.
- **Pure-Go SQLite with WAL:** Avoids CGO build friction across environments while keeping ACID transactions, crash safety, and predictable single-writer behavior (`SetMaxOpenConns(1)`).
- **Strict input validation:** Enforces media types, single JSON object payloads, `DisallowUnknownFields`, rejection of explicit `null` values on `PATCH`, and field-level `422` validation details.
- **Hand-written DTOs and client:** Request/response types and `pkg/apiclient` are maintained directly without external OpenAPI code-generation tooling to keep the project compact and easy to inspect.
- **Logging & secret hygiene:** Server logs omit `DATABASE_URL`, request bodies, and sensitive headers. Local `.env` files, compiled binaries, and SQLite database files are excluded via `.gitignore`.

### Limitations
- **No authentication / authorization:** JWT authentication is not enabled. As a result, `401 Unauthorized` and per-user ownership enforcement (`403 Forbidden`) are inactive, and any caller with network access to the server can view, modify, or unregister a user by UUID.
- **Pagination only on `GET /users`:** Only `limit` (`1..100`, default `20`) and `offset` (`>= 0`, default `0`) query parameters are supported, matching the parameters declared in `api/openapi.yaml`.
- **Single-node storage:** SQLite is suited for local or single-instance deployments rather than multi-replica horizontal scaling.