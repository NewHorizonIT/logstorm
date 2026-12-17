# LogStorm

<!-- Replace with actual logo when available -->
<!-- <img src="assets/logo.png" alt="LogStorm" width="96" /> -->

**Developer-first observability platform for log management.**

LogStorm helps developers collect, search, and monitor application logs in real time. Ingest structured logs through a REST API or Go SDK, explore historical events, and monitor live activity through a unified dashboard.

![Go](https://img.shields.io/badge/Go-1.24+-00ADD8?logo=go&logoColor=white) ![Node.js](https://img.shields.io/badge/Node.js-22+-339933?logo=node.js&logoColor=white) ![License](https://img.shields.io/badge/License-MIT-yellow.svg) ![Next.js](https://img.shields.io/badge/-Next.js%2016-black?logo=next.js&logoColor=white) ![PostgreSQL](https://img.shields.io/badge/-PostgreSQL%2016-4169E1?logo=postgresql&logoColor=white) ![ClickHouse](https://img.shields.io/badge/-ClickHouse%2024.8-FFCC01?logo=clickhouse&logoColor=black) ![Redpanda](https://img.shields.io/badge/-Redpanda-E50695?logo=apachekafka&logoColor=white) ![Docker](https://img.shields.io/badge/-Docker%20Compose%20v2-2496ED?logo=docker&logoColor=white)

🚀 [Quick Start](#quick-start) · 📦 [Go SDK](packages/sdk-go/README.md) · 📖 [API Reference](docs/api-reference.md) · 🧪 [Load Tests](k6/README.md)

## Screenshots

**Log Search**
![Log Search](docs/screenshots/log-search.png)

**Live Tail**
![Live Tail](docs/screenshots/live-tail.png)

**Dashboard**
![Dashboard](docs/screenshots/dashboard.png)

## Key Features

| Feature           | Description                                                             |
| ----------------- | ----------------------------------------------------------------------- |
| **Log Ingestion** | Single-event and batch ingest via REST API or Go SDK                    |
| **Log Search**    | Filter by level, service, time range, and full-text search              |
| **Live Tail**     | Real-time log stream over SSE                                           |
| **Dashboard**     | Log volume, error counts, and recent activity per project               |
| **Projects**      | Organize logs by application or team                                    |
| **API Keys**      | Create and revoke per-project API keys                                  |
| **Auth**          | JWT-based authentication with refresh tokens and IP-based rate limiting |

## Tech Stack

| Layer         | Technology                                              |
| ------------- | ------------------------------------------------------- |
| API           | Go 1.26, Gin, Uber fx                                   |
| Frontend      | Next.js 16, React 19, Tailwind CSS v4, shadcn/ui        |
| Log Storage   | ClickHouse 24.8                                         |
| User Data     | PostgreSQL 16                                           |
| Message Queue | Redpanda (Kafka-compatible)                             |
| SDK           | Go (`github.com/NewHorizonIT/logstorm/packages/sdk-go`) |

## Architecture

```mermaid
flowchart LR
    subgraph Clients
        SDK["Go SDK"]
        Browser["Browser"]
    end

    subgraph Infrastructure
        RP["Redpanda"]
        PG["PostgreSQL"]
        CH["ClickHouse"]
    end

    SDK -->|"POST /logs/batch"| API["Go API"]
    RP --> CH

    Browser -->|"GET /search"| API
    Browser -->|"GET /livetail (SSE)"| API
    Browser -->|"GET /dashboard"| API

    API --> RP
    API --> PG
    API --> CH
```

## Environment Variables

Copy `.env.example` to `.env` and fill in the values before running `make up`.

| Variable                 | Description                                                                      |
| ------------------------ | -------------------------------------------------------------------------------- |
| `POSTGRES_USER`          | PostgreSQL username                                                              |
| `POSTGRES_PASSWORD`      | PostgreSQL password                                                              |
| `POSTGRES_DB`            | PostgreSQL database name                                                         |
| `POSTGRES_PORT`          | PostgreSQL host port (e.g. `5432`)                                               |
| `ADMINER_PORT`           | Adminer web UI port (e.g. `8081`)                                                |
| `CLICKHOUSE_DB`          | ClickHouse database name                                                         |
| `CLICKHOUSE_USER`        | ClickHouse username                                                              |
| `CLICKHOUSE_PASSWORD`    | ClickHouse password                                                              |
| `CLICKHOUSE_HTTP_PORT`   | ClickHouse HTTP port (e.g. `8123`)                                               |
| `CLICKHOUSE_NATIVE_PORT` | ClickHouse native port (e.g. `9000`)                                             |
| `CH_DB_URL`              | ClickHouse DSN used by the API (e.g. `clickhouse://user:pass@localhost:9000/db`) |
| `REDPANDA_BROKERS`       | Kafka-compatible broker address (e.g. `localhost:9092`)                          |
| `DB_URL`                 | PostgreSQL DSN used by `make migrate-*`                                          |
| `AUTH_JWT_SECRET`        | JWT signing secret, at least 32 characters (required)                            |
| `STAGING_*`              | Separate secrets for `make staging-up` (see `.env.example`)                      |

Secrets are never stored in the committed `app/api/configs/*.yaml` files; the API reads them from
`DATABASE_PASSWORD`, `CLICKHOUSE_PASSWORD` and `AUTH_JWT_SECRET` and refuses to start if a required one
is missing. In `staging`/`production` it also rejects known placeholder values.

> Changing `POSTGRES_PASSWORD` after the first `make up` does not change the password stored in the
> database volume: run `ALTER USER` or `docker compose down -v` (deletes data).

## Quick Start

**Prerequisites:** Go >= 1.24, Node.js >= 22, Docker + Docker Compose v2

```bash
git clone git@github.com:NewHorizonIT/logstorm.git
cd logstorm
cp .env.example .env   # fill in values
```

**Option A — Docker (recommended)**

```bash
docker compose up --build
```

**Option B — Local**

```bash
make up                    # start infrastructure
make run                   # start API
cd app/web && npm install  # install frontend dependencies (first time only)
make run-fe                # start frontend (separate terminal)
```

API: `http://localhost:8080/api/v1` · Web UI: `http://localhost:3000`

## Development

### Infrastructure

```bash
make up        # Start Docker services
make down      # Stop Docker services
make restart   # Restart Docker services
```

### API

```bash
make build     # Build binary
make run       # Build and run
make test      # Run all tests
make lint      # Run golangci-lint
```

### Frontend

```bash
npm run dev            # Start dev server
npm run lint           # ESLint
npm run typecheck:web  # TypeScript check
npm run format         # Prettier
```

### Database Migrations

```bash
make migrate-up                   # Apply all migrations
make migrate-down                 # Roll back one step
make migrate-create name=<name>   # Create new migration files
```

## Project Structure

```
app/api/          Go REST API (Gin, PostgreSQL + ClickHouse)
app/web/          Next.js frontend
packages/sdk-go/  Go SDK for log ingestion
docs/             Architecture decisions, product requirements, load test reports
deploy/           Docker init scripts
k6/               Load test scripts
```

## License

[MIT](./LICENSE)
