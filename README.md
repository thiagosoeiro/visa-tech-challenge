# Cardholder transactions API

A small Go HTTP service that keeps cardholder **accounts** and the **transactions** made on them. Each transaction has an operation type (normal purchase, purchase with installments, withdrawal or credit voucher), and the service records it with the right sign: purchases and withdrawals are negative, credit vouchers are positive. Data lives in PostgreSQL, and everything runs in Docker.

Domain words used below (account, document number, operation type, amount, event date, idempotency key, replay) are defined in [GLOSSARY.md](GLOSSARY.md).

## Quick start

Requirements: **Docker** with the compose plugin. Go 1.27 is only needed to run the tests and tools outside Docker.

```sh
git clone https://github.com/thiagosoeiro/visa-tech-challenge.git
cd visa-tech-challenge
./run
```

`./run` builds the image, starts PostgreSQL and the API in the foreground and serves on `http://localhost:8080`. The API applies the database migrations on start. Ctrl+C stops it; `./run down` removes the containers and network. Data is kept in the `db-data` volume between runs; `docker compose down --volumes` wipes it. A volume from before the account balance existed, holding an account whose transactions sum below zero, fails migration 0002 on start (see [ADR-0007](docs/adr/0007-account-balance-stored-and-checked-under-a-row-lock.md)): wipe it the same way.

| Variable | Default | Meaning |
|----------|---------|---------|
| `DATABASE_URL` | none, required (set by `docker-compose.yml`) | PostgreSQL connection string |
| `HTTP_ADDR` | `:8080` | Address the API listens on |

## API reference

The machine-readable description is [api/openapi.yaml](api/openapi.yaml) (OpenAPI 3.1, checked with `make openapi-lint`).

Requests and responses are JSON. Every example below was run against the stack started by `./run` on an empty database; `Date` and `Content-Length` headers are left out, and `event_date` will show your own clock.

### `POST /accounts` — create an account

`document_number` is required: a string of 11 or 14 digits, unique across accounts.

```sh
curl -i -X POST localhost:8080/accounts \
  -H 'Content-Type: application/json' \
  -d '{"document_number": "12345678900"}'
```

```http
HTTP/1.1 201 Created
Content-Type: application/json; charset=utf-8
Location: /accounts/1

{"account_id":1,"document_number":"12345678900","balance":0.00}
```

The same document number again:

```http
HTTP/1.1 409 Conflict
Content-Type: application/problem+json

{"type":"about:blank","title":"Conflict","status":409,"detail":"create account: document number already taken"}
```

### `GET /accounts/:accountId` — get an account and its balance

The balance is the sum of every amount recorded on the account (2 decimal places, never negative). After the transactions in the next section, a credit of 123.45, a purchase of 50.00 and a withdrawal of 20.00:

```sh
curl -i localhost:8080/accounts/1
```

```http
HTTP/1.1 200 OK
Content-Type: application/json; charset=utf-8

{"account_id":1,"document_number":"12345678900","balance":53.45}
```

An account that does not exist (`curl -i localhost:8080/accounts/999`):

```http
HTTP/1.1 404 Not Found
Content-Type: application/problem+json

{"type":"about:blank","title":"Not Found","status":404,"detail":"find account 999: account not found"}
```

A path id that is not a positive integer (`curl -i localhost:8080/accounts/abc`):

```http
HTTP/1.1 400 Bad Request
Content-Type: application/problem+json

{"type":"about:blank","title":"Bad Request","status":400,"detail":"invalid account id: must be a positive integer"}
```

### `POST /transactions` — create a transaction

| Field | Rule |
|-------|------|
| `account_id` | id of an existing account |
| `operation_type_id` | `1` normal purchase, `2` purchase with installments, `3` withdrawal, `4` credit voucher |
| `amount` | a **positive** JSON number with at most 2 decimal places; the server applies the sign |

The response carries the signed amount (always 2 decimal places) and the `event_date` the server set, in UTC. The amount is added to the account's balance, which never goes below zero, so an account needs credit before its first debit operation. A credit voucher keeps the amount positive:

```sh
curl -i -X POST localhost:8080/transactions \
  -H 'Content-Type: application/json' \
  -d '{"account_id": 1, "operation_type_id": 4, "amount": 123.45}'
```

```http
HTTP/1.1 201 Created
Content-Type: application/json; charset=utf-8
Location: /transactions/1

{"transaction_id":1,"account_id":1,"operation_type_id":4,"amount":123.45,"event_date":"2026-12-09T05:39:40.324932Z"}
```

A normal purchase is stored negative:

```sh
curl -i -X POST localhost:8080/transactions \
  -H 'Content-Type: application/json' \
  -d '{"account_id": 1, "operation_type_id": 1, "amount": 50.00}'
```

```http
HTTP/1.1 201 Created
Content-Type: application/json; charset=utf-8
Location: /transactions/2

{"transaction_id":2,"account_id":1,"operation_type_id":1,"amount":-50.00,"event_date":"2026-12-09T05:39:40.378204Z"}
```

### The `Idempotency-Key` header

`POST /transactions` accepts an optional `Idempotency-Key` header (1 to 255 visible ASCII characters) so a client can retry safely after a timeout. Without the header, every request creates a new transaction.

- **First request** with a key: the transaction is created as usual.
- **Same key, same content** (account, operation type and amount): `201` with the **original** transaction and `Idempotent-Replayed: true`. Nothing new is stored. Concurrent duplicates also end with one row.
- **Same key, different content**: `422`.
- A request that fails stores nothing, so the key can be used again.
- Keys never expire and are global, since the service has no caller identity (see deferred improvements).

```sh
curl -i -X POST localhost:8080/transactions \
  -H 'Content-Type: application/json' \
  -H 'Idempotency-Key: 4f8a1c2e-order-42' \
  -d '{"account_id": 1, "operation_type_id": 3, "amount": 20}'
```

```http
HTTP/1.1 201 Created
Content-Type: application/json; charset=utf-8
Location: /transactions/3

{"transaction_id":3,"account_id":1,"operation_type_id":3,"amount":-20.00,"event_date":"2026-12-09T05:39:40.428387Z"}
```

The same command again is a replay:

```http
HTTP/1.1 201 Created
Content-Type: application/json; charset=utf-8
Idempotent-Replayed: true
Location: /transactions/3

{"transaction_id":3,"account_id":1,"operation_type_id":3,"amount":-20.00,"event_date":"2026-12-09T05:39:40.428387Z"}
```

The same key with `"amount": 25`:

```http
HTTP/1.1 422 Unprocessable Entity
Content-Type: application/problem+json

{"type":"about:blank","title":"Unprocessable Entity","status":422,"detail":"idempotency key already used for a different request"}
```

A debit operation larger than the balance stores nothing:

```sh
curl -i -X POST localhost:8080/transactions \
  -H 'Content-Type: application/json' \
  -d '{"account_id": 1, "operation_type_id": 3, "amount": 1000}'
```

```http
HTTP/1.1 422 Unprocessable Entity
Content-Type: application/problem+json

{"type":"about:blank","title":"Unprocessable Entity","status":422,"detail":"create transaction: insufficient balance"}
```

### Errors

Every error is an [RFC 9457](https://www.rfc-editor.org/rfc/rfc9457) problem details object with `Content-Type: application/problem+json`. `type` is always `about:blank`, `title` is the HTTP status text, and `detail` says what went wrong. The full contract is in [ADR-0006](docs/adr/0006-http-error-contract-and-status-codes.md).

| Status | When | Example `detail` |
|--------|------|------------------|
| `400` | Malformed JSON, a body that is not a JSON object, unknown field, more than one JSON value, or a path id that is not a positive integer | `malformed request body: json: unknown field "document"` |
| `404` | `GET` of an account that does not exist, or an unknown route | `find account 999: account not found` |
| `409` | Document number already taken | `create account: document number already taken` |
| `413` | Body larger than 1 MiB | `request body exceeds 1048576 bytes` |
| `422` | Invalid document number, amount, operation type, account (on `POST /transactions`) or idempotency key, a key reused with different content, or a debit operation above the balance | `invalid amount: must have at most 2 decimal places` |
| `500` | Anything unexpected; the cause is logged, never returned | `an unexpected error occurred` |

## Design summary

- **Layout.** `cmd/api` only wires things together (config, migrations, graceful shutdown). `internal/ledger` holds the domain and the use cases, imports only the standard library and declares the ports it needs. `internal/httpapi` is the gin transport, and `internal/postgres` holds the bun repositories and embedded migrations. Dependencies point inward. See [ADR-0002](docs/adr/0002-go-service-stack-and-package-layout.md).
- **Money in cents.** Amounts are `int64` cents in the domain. The JSON number is read as text (`json.Number`) and parsed exactly, never through a float, and formatted back the same way. See [ADR-0003](docs/adr/0003-money-as-int64-cents-parsed-from-decimal-text.md).
- **Sign rule.** The client always sends a positive amount; the operation type decides the sign. The Go code is the source of truth for operation types, and a seeded `operation_types` table keeps referential integrity, with a test proving both agree. See [ADR-0004](docs/adr/0004-operation-types-code-is-the-source-of-truth.md).
- **Idempotency.** A unique, nullable `idempotency_key` column on `transactions` plus a SHA-256 request fingerprint, written in the same insert. `INSERT ... ON CONFLICT DO NOTHING` settles concurrent duplicates, with no extra table. See [ADR-0005](docs/adr/0005-idempotency-with-a-unique-key-column-and-on-conflict.md).
- **Balance.** Stored on `accounts` and changed in the same database transaction as the insert, under a lock on the account row; `Account.Apply` in the domain refuses a debit operation above it, and a check constraint backs it up. A replay leaves it untouched. See [ADR-0007](docs/adr/0007-account-balance-stored-and-checked-under-a-row-lock.md).
- **Errors.** One table in `internal/httpapi` maps domain errors to statuses. See [ADR-0006](docs/adr/0006-http-error-contract-and-status-codes.md).

Diagrams of the components, the idempotent `POST /transactions` flow and the database schema are in [docs/architecture.md](docs/architecture.md). All decisions are indexed in [docs/adr](docs/adr/README.md).

## Assumptions

The challenge statement leaves some points open. These are the choices made, in plain words:

- **The server sets the event date**, at creation, in UTC. Clients don't send it.
- **The balance never goes below zero.** A debit operation larger than the balance is `422` and stores nothing; there are no credit limits yet.
- **Amounts are sent positive.** Zero, negative, more than 2 decimal places (even `10.500`), exponent notation (`1e2`) or a string (`"10.00"`) is rejected with `422`.
- **Document numbers** are required, digits only, 11 or 14 long (an individual or a company), and unique; a duplicate is `409`.
- **The idempotency fingerprint** covers the command (account, operation type, amount in cents), not the raw body, so whitespace or key order don't make a request different.
- **Unknown JSON fields are rejected** with `400`, to catch client typos.
- **Request bodies are limited to 1 MiB**; larger ones get `413`.
- **Account ids** are database sequence numbers; a path id that is not a positive integer is `400`.
- **Coverage** is measured over `internal/...`; `cmd/api` holds only wiring and is exercised by the end-to-end test.

## Development

Run `make help` to list the targets:

| Target | What it does |
|--------|--------------|
| `make up` / `make down` | Same as `./run` / `./run down` |
| `make build` | Build the binary into `bin/` |
| `make fmt` | Format the code (gofmt and goimports through golangci-lint) |
| `make test` | Unit and integration tests with a coverage profile; integration tests start PostgreSQL with testcontainers, so Docker must be running |
| `make cover-check` | Fail if coverage of `internal/...` is below 90% |
| `make lint` | golangci-lint with the repo's [.golangci.yml](.golangci.yml) |
| `make check` | Every gate: `fmt-check`, `vet`, `lint`, `test`, `cover-check` |
| `make e2e` | Start a throwaway stack (project `ledger-e2e`), run the end-to-end suite in `e2e/` against it and tear it down; stop the `./run` stack first, since both use port 8080 |
| `make openapi-lint` | Lint [api/openapi.yaml](api/openapi.yaml) with a pinned Redocly CLI image (needs Docker) |

Local tools: Go 1.27 and golangci-lint 2.15. CI ([.github/workflows/ci.yml](.github/workflows/ci.yml)) runs the same targets, adds the race detector to `make test`, and runs `make e2e` in a separate job.

## Deferred improvements

Left out on purpose to keep the service proportional to the challenge. Each line says why it waits and what would come next.

- **Idempotency key expiry (TTL).** Keys are kept forever, which is fine at this volume; next is a scheduled job that sets old `idempotency_key` and `request_fingerprint` values to NULL together.
- **Caller-scoped idempotency keys.** Without authentication there is no caller to scope by; once auth exists the unique constraint becomes `(caller_id, idempotency_key)`.
- **Authentication and authorization.** Not asked for; next is a token at the edge (middleware in `httpapi`) and account ownership checks in the use cases.
- **Reading and listing transactions.** The `Location` header already points at `/transactions/:id`, but only creation was required; next are `GET /transactions/:id` and a cursor-paginated list per account.
- **Credit limits.** The balance floor is zero for every account; next is a per-account limit that `Account.Apply` reads instead of zero (ADR-0007).
- **Observability.** Only structured request logs today; next are a health/readiness endpoint, Prometheus metrics and OpenTelemetry tracing.
- **Rate limiting.** No public exposure yet; next is a per-client limit at a gateway or as gin middleware.
- **API versioning.** One client and one version; next is a `/v1` prefix before the first breaking change.
- **Configurable timeouts and pool size.** HTTP timeouts and the database pool are fixed constants sized for this service; they become environment variables when a deployment needs to tune them.
- **Detached `./run`.** `./run` stays in the foreground so logs are visible; a `./run up -d` mode would help scripted use (`make e2e` manages its own detached stack).
- **Shell script linting.** `run` and `scripts/*.sh` were checked with shellcheck by hand; next is a Makefile target that runs a pinned shellcheck image, called from CI.
