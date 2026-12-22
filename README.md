# TraceForge

**Distributed Request Intelligence & Observability Platform**

TraceForge is a lightweight observability MVP for collecting and exploring traces across backend services. It stores individual spans, groups them into request traces, highlights failures, and exposes service-level metrics through a web dashboard.

## Features

- HTTP span ingestion with payload validation.
- Trace aggregation by trace ID and end-to-end duration calculation.
- Trace explorer with service operations, timings, and error details.
- Automatic service discovery from ingested spans.
- Summary metrics: traces, spans, errors, and average span latency.
- Demo trace generator with success and failure scenarios.
- PostgreSQL persistence with indexes for trace, time, and service lookups.
- Docker Compose setup and GitHub Actions CI.

## Architecture

```mermaid
flowchart LR
  A[Services / Demo Generator] -->|HTTP spans| B[TraceForge Collector]
  B --> C[Validation]
  C --> D[(PostgreSQL)]
  D --> E[Trace and Metrics API]
  E --> F[Web Dashboard]
```

A trace represents one end-to-end request. A span represents one operation performed by a service. Child spans reference their parent with `parent_span_id`.

## Run locally with Docker

Requirements: Docker Engine and Docker Compose plugin.

```bash
git clone https://github.com/krishnagupta-007/traceforge.git
cd traceforge
docker compose up --build
```

Open http://localhost:8080 and click **Generate demo trace**. To create a failed payment span:

```bash
curl -X POST 'http://localhost:8080/api/demo/trace?fail=true'
```

## API

| Method | Endpoint | Description |
|---|---|---|
| GET | `/api/health` | Health check |
| POST | `/api/v1/spans` | Ingest one span |
| GET | `/api/v1/traces` | List recent traces |
| GET | `/api/v1/traces/{traceID}` | Fetch trace and spans |
| GET | `/api/v1/summary` | Dashboard metrics and services |
| POST | `/api/demo/trace` | Generate a successful demo trace |

Example span:

```bash
curl -X POST http://localhost:8080/api/v1/spans \
  -H 'Content-Type: application/json' \
  -d '{
    "trace_id":"checkout-001",
    "span_id":"orders-001",
    "service":"order-service",
    "operation":"POST /orders",
    "status":"ok",
    "start_time":"2026-12-22T10:00:00Z",
    "duration_ms":42
  }'
```

## Development

Requires Go 1.23+ and PostgreSQL 16+.

```bash
export DATABASE_URL='postgres://traceforge:traceforge@localhost:5432/traceforge?sslmode=disable'
go run ./cmd/traceforge
go test ./...
go vet ./...
```

The app applies `migrations/001_init.sql` at startup.

## Configuration

| Variable | Default | Purpose |
|---|---|---|
| `PORT` | `8080` | HTTP port |
| `DATABASE_URL` | Local PostgreSQL URL | Database connection |

## Project structure

```text
cmd/traceforge/       Application entry point
internal/httpapi/     HTTP handlers, validation, and API tests
internal/model/       Trace and span models
internal/store/       PostgreSQL repository
migrations/           Database schema
web/                  Dashboard assets
.github/workflows/    Continuous integration
```

## MVP boundaries

The demo generator creates sample service spans inside the collector process; it is not a production microservices deployment. The current version accepts one span per request and does not yet include authentication, retention policies, sampling, streaming updates, or OpenTelemetry OTLP support. These are deliberate follow-up milestones.

## Roadmap

- [ ] OpenTelemetry OTLP receiver
- [ ] Batch span ingestion
- [ ] Service dependency graph
- [ ] Trace search and filtering
- [ ] p50 / p95 / p99 latency metrics
- [ ] Authentication and API keys
- [ ] Retention and sampling policies

## License

MIT. See [LICENSE](LICENSE).
