# api (Go)

The Go HTTP API and the Asynq workers. Owner: builder B.

- `cmd/api`: HTTP server (chi). Routes follow `../contracts/openapi/api.yaml`.
- `cmd/worker`: Asynq worker that runs the pipeline steps.
- `internal/config`: settings from env vars (safe defaults, fake LLM by default).
- `internal/httpapi`: router, `/healthz`, `/readyz`, RFC 9457 errors.
- `internal/jobstate`: job and step state machine. A test checks it against `../contracts/job-states.json`.
- `internal/db`: pgx pool + golang-migrate. `internal/db/queries/*.sql` -> `sqlc generate` -> `internal/db/sqlc`.
- `migrations/`: plain SQL, golang-migrate names (`000001_init.up.sql`). Embedded in the binary and applied on start.

## Commands

```bash
go test ./...          # unit tests, no Docker needed
sqlc generate          # after you change a query or a migration
go run ./cmd/api       # needs Postgres + Redis: docker compose up -d postgres redis
```

ffmpeg: code must check `exec.LookPath("ffmpeg")` and return a clear error. Tests that need it must call `t.Skip("ffmpeg not installed")`.
