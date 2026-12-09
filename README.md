# Lambda Server

A Mini-Lambda serverless function service written in Go that integrates with NATS-based IAM system.

## Features

- Deploy and manage serverless functions
- Support for JavaScript (Goja) and Docker runtimes
- IAM authentication via NATS
- Function invocation with timeout and memory controls
- Event publishing for audit and monitoring
- PostgreSQL persistence

## Architecture

Following clean architecture principles:

```
internal/
├── domain/              # Business entities and interfaces
├── application/         # Use cases (FunctionService, InvocationService)
├── infrastructure/      # External adapters
│   ├── database/       # PostgreSQL
│   ├── event/          # NATS publisher
│   ├── repository/     # Data access
│   ├── runtime/        # JavaScript & Docker executors
│   └── storage/        # Code storage
├── middleware/         # Auth & logging
└── transport/http/     # Gin handlers & routes
```

## Prerequisites

- Go 1.23+
- PostgreSQL 14+
- NATS Server (for IAM integration)
- Docker (optional, for docker runtime)

## Setup

1. Copy environment file:
```bash
cp .env.example .env
```

2. Configure your database and NATS in `.env`

3. Install dependencies:
```bash
go mod download
```

4. Run migrations (automatic on startup) or create database:
```bash
createdb lambda_db
```

5. Start the server:
```bash
go run main.go
```

## API Endpoints

All endpoints require `x-api-key` header with format `accessKeyId:secretAccessKey`

### Create Function
```http
POST /api/v1/lambda/functions
Content-Type: application/json

{
  "name": "my-function",
  "runtime": "javascript",
  "code": "const result = event.x + event.y; result;"
}
```

### List Functions
```http
GET /api/v1/lambda/functions
```

### Invoke Function
```http
POST /api/v1/lambda/functions/:name/invoke
Content-Type: application/json

{
  "payload": {
    "x": 10,
    "y": 20
  }
}
```

### Runtime usage metrics

The Lambda runtime reports its metrics in the status payload to:

```http
POST /api/v1/lambda/vm/metrics-ingest/:functionID
X-Api-Key: <INVOKE_API_KEY>
Content-Type: application/json
```

Example status request:

```json
{
  "run_id": "invocation-id",
  "step": "invoke",
  "status": "success",
  "duration_seconds": 0.125,
  "metrics": {
    "schema_version": 1,
    "runtime_version": "lambda-runtime/1",
    "invocation_id": "invocation-id",
    "function_id": "function-id",
    "outcome": "success",
    "configured_mem_mib": 512,
    "exec_ms": 120.5,
    "init_ms": 8.2,
    "cpu_ms": 4.1,
    "peak_mem_mib": 34,
    "response_bytes": 64,
    "isolation": "full"
  }
}
```

Runtime metrics must use schema version `1`, identify the function in the URL,
report `isolation: "full"`, and use outcome `success`, `error`, `timeout`, or
`oom`. The service drops missing/unsupported metrics, function-ID mismatches,
degraded isolation, init/unknown outcomes, and invalid execution durations.
The owner, function version, configured memory, and timeout come from the
Lambda function record; runtime-reported memory is used only for mismatch
warnings.

The service rounds billable milliseconds up to a whole millisecond and bills a
minimum of 1 ms. The billable duration is capped by the function timeout plus
100 ms. Since this status endpoint receives `duration_seconds` from the runtime
rather than measuring the `/invoke` request itself, it uses that value as the
round-trip proxy (and never below `exec_ms`). This is a temporary simplification,
not the control plane's monotonic `/invoke` round-trip measurement.

Accepted metrics are wrapped as `{ "code": 200, "message": "...", "data": ... }`
and stored idempotently in the Postgres outbox using `event_id` (the runtime's
`invocation_id`). A background relay publishes to
`<NATS_PREFIX>.billing.lambda.metrics` through JetStream and marks an outbox row
delivered only after its publish acknowledgment. The event contains raw
`billed_ms`, configured memory, outcome, and informational runtime measurements;
it contains no function payload or result. No pricing, invoices, quotas, or
enforcement are performed by this service.

The envelope data contains `event_id`, `owner_id`, `function_id`,
`function_version`, `invoked_at`, `outcome`, `configured_mem_mib`, `billed_ms`,
`runtime_exec_ms`, `round_trip_ms`, optional `init_ms`, `cpu_ms`, and
`peak_mem_mib`, plus `response_bytes` and `runtime_version`. Billing time is
`ceil(min(exec_ms, round_trip_ms, timeout_ms + 100))`, with a 1 ms minimum.
Optional measurements that are negative or non-finite are omitted. Prometheus
exports `lambda_invocations_total{outcome}`, `lambda_billed_ms_total`,
`lambda_exec_duration_seconds`, `lambda_roundtrip_overhead_seconds`,
`lambda_metrics_dropped_total{reason}`, and
`lambda_billing_publish_failures_total`.

### Delete Function
```http
DELETE /api/v1/lambda/functions/:name
```

## Runtimes

### JavaScript (Goja)
- Runs JavaScript code in an embedded VM
- Timeout and memory controls
- Access to `event` variable with payload

Example:
```javascript
const result = event.x + event.y;
console.log("Sum:", result);
result;
```

### Docker
- Runs code in Node.js Alpine container
- Isolated execution environment
- Automatic cleanup

## IAM Integration

The server validates API keys via NATS on the `iam.auth.validate` subject. Ensure your IAM service is running and listening on this subject.

## Event Publishing

On every function invocation, an event is published to `lambda.events.invoked` with:
- invocationId
- functionId
- functionName
- status (SUCCESS/FAILED/TIMEOUT)
- durationMs
- error (if any)

## Configuration

| Variable | Default | Description |
|----------|---------|-------------|
| PORT | 8088 | Server port |
| DB_HOST | localhost | PostgreSQL host |
| DB_PORT | 5432 | PostgreSQL port |
| DB_NAME | lambda_db | Database name |
| NATS_URL | nats://localhost:4222 | NATS server URL |
| CODE_STORAGE_PATH | ./lambda-code | Code storage directory |
