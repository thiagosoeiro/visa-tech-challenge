# Engineering Guidelines

This repository holds a small Go HTTP service for cardholder accounts and their transactions, backed by PostgreSQL and run with Docker. These guidelines apply to every implementation, refactor, review or suggestion, whether it comes from a person or a tool.

References: overview and commands in `README.md`, domain vocabulary in `GLOSSARY.md`, decisions in `docs/adr/`.

## 1. Language and conventions
- Code, tests, comments, commit messages and documentation are written in **English**.
- Commits follow **Conventional Commits** (`feat:`, `fix:`, `test:`, `docs:`, `build:`, `ci:`, `chore:`, `refactor:`), with an optional scope (`feat(ledger): ...`). Subjects are lowercase and imperative.
- Every change lands through its own branch and pull request; `main` only moves through reviewed, green PRs.
- **Match existing conventions:** follow the patterns, naming, error handling and logging already in the codebase. Use the words from `GLOSSARY.md` in code and docs.

## 2. Architecture
- Layout: `cmd/api` (wiring only), `internal/ledger` (domain and use cases; defines the ports it needs), `internal/httpapi` (gin transport), `internal/postgres` (bun repositories and migrations). Dependencies point inward: `ledger` imports only the standard library.
- Interfaces are small and declared on the consumer side (Go idiom, ISP).
- Add a layer, pattern or abstraction only when a requirement needs it. The domain is small, and its structure stays proportional.
- Explain the reasoning behind a technical decision before the code. Decisions that are hard to reverse, surprising without context and the result of a real trade-off get an ADR in `docs/adr/` (template in `docs/adr/template.md`). Smaller trade-offs get a short `// Trade-off:` comment where they apply.

## 3. Money and data rules
- **Money is never a float.** Amounts are `int64` minor units (cents) in the domain. Decimal input is parsed exactly from its text form and formatted back the same way.
- Validate at the trust boundary (HTTP input), and keep invariants inside domain constructors so an invalid value cannot be built.

## 4. Code quality
- **TDD:** write the failing test first. Every business rule has a readable, table-driven unit test.
- **Clean Code, SOLID, DRY:** intention-revealing names, short cohesive functions, one home for each rule or meaningful literal. DRY is about knowledge, not similar-looking text.
- **Errors:** typed or sentinel errors checked with `errors.Is`/`errors.As`, wrapped with context (`fmt.Errorf("...: %w", err)`). No ambiguous `nil, nil`, no panics for control flow.
- **Production-ready by default** wherever the problem involves it: edge cases, concurrency, transactions, idempotency, timeouts and graceful shutdown.
- **Dependencies:** the standard library first. When a dependency is indispensable, use only mature, widely adopted ones. The chosen stack is gin (HTTP), bun with PostgreSQL (persistence) and testcontainers-go (integration tests). Don't add a dependency to save a few lines.

## 5. Testing and quality gates
- Unit tests for the domain and the transport; integration tests with testcontainers-go for anything touching PostgreSQL (persistence, constraints, transactions, concurrency).
- Coverage of `internal/...` stays **at or above 90%**. A test is never written only to raise the number.
- `make check` (format check, vet, lint, tests with coverage gate) must pass before a commit is pushed. CI runs the same checks plus the race detector.
- The linter and formatter configuration in the repo is the source of truth; don't silence a finding without a one-line reason.

## 6. Environment and execution
- The application and its dependencies run in Docker (`Dockerfile`, `docker-compose.yml`). `./run` brings the whole environment up with one command.
- Everything a developer needs to build, test and drive the service is a `Makefile` target or a plain script, documented in the `README.md`.

## 7. Simplicity filter (KISS and YAGNI)
Before writing code, answer in order and take the first option that fully works:
1. Does it need to exist? Skip unrequested features, options and flexibility, and list what was left out in the README.
2. Does it already exist in the codebase? Reuse it the way the surrounding code does.
3. Does the standard library or the platform solve it?
4. Is there an installed dependency that does it?
5. Does it fit in one clear line?
6. Otherwise, write the minimum clean, complete code that meets the requirement, still following sections 4 and 5.

## 8. While you work
- **Solve the core problem first:** answer what the requirement asks before anything else.
- **State assumptions explicitly:** when data or requirements are incomplete, record the assumption, where it applies and how it could be validated later (ADR or README).
- **Leave time for polish:** test edge cases and keep the README accurate about how to run and read the work.
- **Document deferred work:** anything cut or not implemented goes in the README's deferred improvements, one line of reasoning each and what would come next.
