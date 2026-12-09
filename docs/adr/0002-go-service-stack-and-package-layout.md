# 0002. Go service stack and package layout

- **Status:** Accepted
- **Date:** 2026-12-09

## Context

The service exposes three endpoints: create an account, read an account, and create a transaction whose amount sign comes from its operation type. Data lives in PostgreSQL, and the whole environment runs in Docker. The domain is small, but it handles money, enforces uniqueness (document number, idempotency key) and must behave correctly under concurrent requests, so persistence rules need to be proven against a real database.

Two choices follow from that and are expensive to change later: which libraries sit at the HTTP and persistence edges, and how the code is split into packages. The guidelines favour the standard library first and allow only mature, widely adopted dependencies when one is indispensable.

## Considered options

### HTTP transport

1. **`net/http` only** (Go 1.22+ `ServeMux` with method and path patterns). No dependency and fully sufficient for routing three endpoints. But request binding, a consistent error-to-response pipeline and middleware chaining all have to be hand-written and tested.
2. **gin**. The most widely used Go web framework, stable API, fast router, built-in recovery middleware and a test-friendly `httptest` story. Costs one dependency and its own `*gin.Context` type in handler signatures.
3. **chi / echo**. Comparable maturity; chi stays closest to `net/http`. No decisive advantage over gin here, and a smaller community than gin.

### Persistence

1. **`database/sql` + pgx, hand-written SQL**. Maximum control, minimal abstraction. Row scanning and query building become repetitive boilerplate for every repository method.
2. **sqlc + pgx**. SQL is written by hand and type-safe Go is generated from it; excellent for large query surfaces. Adds a code generation step to the build and CI, and generated code to review, for a handful of queries.
3. **bun + PostgreSQL (pgdriver)**. A lightweight SQL-first query builder over `database/sql`: struct mapping, `ON CONFLICT` support, transactions and a migration runner in one mature library. Less control than raw SQL for exotic queries, and one more API to learn.
4. **GORM**. Popular full ORM, but its implicit behaviour (hooks, auto-migrations, silent zero-value handling) works against explicit, reviewable SQL.

### Integration tests

1. **Mocked repositories only**. Fast, but cannot prove constraints, transactions or concurrency behaviour, which is exactly where the risk is.
2. **A shared database from docker-compose**. Real PostgreSQL, but tests depend on external state and ordering.
3. **testcontainers-go**. Each test package starts a disposable PostgreSQL container from Go; tests are hermetic and run the same locally and in CI. Requires Docker wherever the tests run.

### Package layout

1. **Layered packages** (`handlers`, `services`, `repositories`, `models`). Familiar, but splits one concept across many packages and tends to create import cycles or an anaemic `models` package.
2. **Full Clean Architecture** (entities, use cases, interface adapters, frameworks as separate layers, with request/response models per boundary). Strong isolation, but for three endpoints it multiplies files, mapping code and indirection far beyond what the domain needs.
3. **One domain package plus one package per adapter**: `cmd/api`, `internal/ledger`, `internal/httpapi`, `internal/postgres`.

## Decision

- **HTTP:** gin. Binding, recovery and middleware are solved by a dependency every Go reviewer knows, and handlers stay short. Gin types never leave `internal/httpapi`.
- **Persistence:** bun with PostgreSQL. It keeps SQL explicit (including `INSERT ... ON CONFLICT`) without a code generation step, and ships the migration runner, so no extra migration tool is needed.
- **Integration tests:** testcontainers-go against a real PostgreSQL, for every behaviour that touches the database.
- **Layout** (one Go module):

| Package | Responsibility | May import |
|---------|----------------|------------|
| `cmd/api` | Wiring only: configuration, database connection, migrations, HTTP server, graceful shutdown | everything below |
| `internal/ledger` | Domain types, invariants and use cases; declares the ports (repository interfaces) it needs | standard library only |
| `internal/httpapi` | gin transport: routing, input validation, mapping domain errors to HTTP responses | `ledger`, gin |
| `internal/postgres` | bun repositories implementing the `ledger` ports, and migrations | `ledger`, bun |

Ports live in `ledger` because the consumer owns the interface (Go idiom, interface segregation): the use cases state the small set of methods they need, and `postgres` satisfies them implicitly. Dependencies therefore point inward, the domain compiles and is unit-tested without gin, bun or a database, and swapping an adapter never touches `ledger`.

This gives the core benefit of Clean Architecture (an isolated, framework-free domain) with one package per concern instead of a layer per concept.

## Consequences

- Three direct third-party dependencies (gin, bun, testcontainers-go) plus their PostgreSQL drivers; each must justify any further addition.
- `internal/ledger` importing anything outside the standard library is a review failure.
- Domain errors are sentinel or typed errors in `ledger`; `httpapi` maps them to status codes, so HTTP concerns never leak into the domain.
- Running the integration tests requires Docker, locally and in CI.
- Handler signatures depend on `*gin.Context`; moving to another router means rewriting `internal/httpapi`, but nothing else.

## When to revisit

- The query surface grows to dozens of hand-tuned queries: reconsider sqlc + pgx.
- The service gains several bounded contexts or many more use cases: split `ledger` into one package per context, or introduce more explicit application-layer boundaries.
- gin or bun stops being maintained, or `net/http` alone covers what gin provides here.
