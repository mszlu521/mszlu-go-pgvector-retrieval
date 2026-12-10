# pgvector-support-lab

This is the reference implementation for the course's final source comparison. Follow the lessons to create and change your own project first.

## Versions and local services

- Go 1.25.7 (the module declares Go 1.23 compatibility)
- PostgreSQL 17.11, pgvector 0.8.6 using the pinned image digest in `compose.yaml`
- Ollama `bge-m3:latest`, 1024 dimensions (`OLLAMA_URL` defaults to `http://127.0.0.1:11434`)
- pgx/v5 5.7.2 and pgvector-go 0.3.0

The compose project binds only `127.0.0.1:15434`. Its password and data volume are for this isolated course lab. Do not point the lesson commands at another PostgreSQL instance.

## Initialize

Start the dedicated container with `docker compose up -d`, create `pgvector_support_lab`, and apply `migrations/001_documents.sql` with `psql -v ON_ERROR_STOP=1`. Set `DATABASE_URL` to the loopback connection for that database. Then run `ollama pull bge-m3`, `go mod tidy`, and `go test ./...`.

PowerShell 7.4 or newer:

```powershell
docker compose exec postgres createdb -U lab_admin pgvector_support_lab
Get-Content .\migrations\001_documents.sql | docker compose exec -T postgres psql -U lab_admin -d pgvector_support_lab -v ON_ERROR_STOP=1
$env:DATABASE_URL = 'postgres://lab_admin:local-lab-only-change-me@127.0.0.1:15434/pgvector_support_lab?sslmode=disable'
go run . -command import -data data/support.json
```

macOS/Linux:

```sh
docker compose exec postgres createdb -U lab_admin pgvector_support_lab
docker compose exec -T postgres psql -U lab_admin -d pgvector_support_lab -v ON_ERROR_STOP=1 < migrations/001_documents.sql
export DATABASE_URL='postgres://lab_admin:local-lab-only-change-me@127.0.0.1:15434/pgvector_support_lab?sslmode=disable'
go run . -command import -data data/support.json
```

For a binary backup, redirect `pg_dump -Fc` to a file in PowerShell 7.4+ or a POSIX shell. Copy it into the database container with `docker compose cp`, then run `docker compose exec postgres pg_restore ... /tmp/filename`; this avoids text conversion and shell-specific binary input redirection.

Commands available after importing: `init`, `search`, `evaluate`, `indexes`, and `withdraw`. Search requires an explicit principal. Data under `data/` is synthetic course material.

Stopping Compose leaves the dedicated volume intact: `docker compose down`. Re-run `docker compose up -d` to continue. Never use `down -v` unless you intend to erase this lab database.
