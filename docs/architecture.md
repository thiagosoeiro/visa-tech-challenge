# Architecture

Three views of the service: how the packages depend on each other, how `POST /transactions` behaves with an `Idempotency-Key` and keeps the balance, and the database schema. Names in the diagrams are the Go identifiers and SQL names used in the code. The words come from [GLOSSARY.md](../GLOSSARY.md).

## Components

`cmd/api` only wires things together: it reads the config, opens the database, runs the migrations, builds the repositories, the service and the router, and serves with graceful shutdown. A request goes through the gin transport (`internal/httpapi`) into the use cases (`internal/ledger.Service`), which reach PostgreSQL only through the ports `ledger` declares itself: `AccountRepository` and `TransactionRepository`. The bun adapters in `internal/postgres` implement those ports, so the domain imports only the standard library and every dependency points inward ([ADR-0002](adr/0002-go-service-stack-and-package-layout.md)). The transport, in turn, depends on its own small `httpapi.Ledger` interface, which `*ledger.Service` satisfies.

```mermaid
flowchart LR
    client([HTTP client])

    subgraph cmd_api["cmd/api"]
        main["main<br/>config, migrations, wiring, graceful shutdown"]
    end

    subgraph httpapi["internal/httpapi (gin)"]
        router["NewRouter / handler<br/>decode JSON, Idempotency-Key, problem details"]
        ledgerPort{{"Ledger interface"}}
    end

    subgraph ledger["internal/ledger (standard library only)"]
        service["Service<br/>CreateAccount, GetAccount, CreateTransaction"]
        domain["Account, DocumentNumber, Amount,<br/>OperationType, Transaction, IdempotencyKey"]
        repoPorts{{"AccountRepository<br/>TransactionRepository"}}
    end

    subgraph postgres["internal/postgres (bun)"]
        adapters["AccountRepository<br/>TransactionRepository"]
        migrations["Migrate<br/>embedded SQL migrations"]
    end

    db[(PostgreSQL)]

    client -->|JSON over HTTP| router
    router --> ledgerPort
    service -. implements .-> ledgerPort
    service --> domain
    service --> repoPorts
    adapters -. implements .-> repoPorts
    adapters --> db
    migrations --> db

    main -. wires .-> router
    main -. wires .-> service
    main -. wires .-> adapters
```

Solid arrows are calls; dotted arrows are "implements" and the wiring done once at start-up. Validation happens twice on purpose: the transport rejects malformed input (bad JSON, a non-numeric amount, a repeated header), and the domain constructors (`ParseDocumentNumber`, `ParseAmount`, `ParseIdempotencyKey`, `NewTransaction`) refuse to build an invalid value. Domain errors are turned into HTTP statuses in one table in `internal/httpapi` ([ADR-0006](adr/0006-http-error-contract-and-status-codes.md)).

## `POST /transactions` with an idempotency key

The handler parses the optional `Idempotency-Key` header and the body, and calls `Service.CreateTransaction`. The service parses the amount, builds the `Transaction` (the operation type gives the amount its sign) and, when there is a key, computes its `Fingerprint`: the SHA-256 of account id, operation type id and amount. `TransactionRepository.Create` then opens one database transaction: it locks the account row (`SELECT ... FOR NO KEY UPDATE`) and writes the row, key and fingerprint with `INSERT ... ON CONFLICT (idempotency_key) DO NOTHING RETURNING id`. When no id comes back, the key was already stored, so the repository reads that row by key and returns it as a replay together with the stored fingerprint, leaving the balance as it is. Otherwise `Account.Apply` adds the amount to the locked balance, refusing a debit operation above it (`ErrInsufficientBalance`, which rolls the insert back), and the new balance is written ([ADR-0007](adr/0007-account-balance-stored-and-checked-under-a-row-lock.md)). The service compares the two fingerprints: equal means a replay, different means the key was reused for another request ([ADR-0005](adr/0005-idempotency-with-a-unique-key-column-and-on-conflict.md)).

The four cases:

- **First request:** the insert returns an id, the balance takes the amount, and the client gets `201 Created` with the new transaction. A debit operation above the balance gets `422 Unprocessable Entity` instead, and nothing is stored.
- **Replay:** same key, same content. The insert does nothing, and the client gets `201 Created` with the original transaction and `Idempotent-Replayed: true`. Nothing new is stored.
- **Concurrent duplicate:** two requests with the same key arrive together. The second waits on the account lock until the first commits; its insert then does nothing and it follows the replay path, so exactly one row exists, the balance moves once and both clients see the same transaction. If the first request fails and rolls back instead, the waiting one goes ahead and stores its own row.
- **Mismatch:** same key, different content. The stored fingerprint differs, the service returns `ErrIdempotencyKeyReused`, and the client gets `422 Unprocessable Entity`. Nothing is stored.

```mermaid
sequenceDiagram
    autonumber
    actor C as Client
    participant H as httpapi handler
    participant S as ledger.Service
    participant R as postgres.TransactionRepository
    participant DB as PostgreSQL

    C->>H: POST /transactions + Idempotency-Key k
    H->>H: parseIdempotencyKey, decodeJSON
    H->>S: CreateTransaction(cmd, k)
    S->>S: ParseAmount, NewTransaction, tx.Fingerprint() = f
    S->>R: Create(tx, k, f)
    R->>DB: BEGIN; SELECT ... FROM accounts FOR NO KEY UPDATE
    R->>DB: INSERT ... ON CONFLICT (idempotency_key) DO NOTHING RETURNING id

    alt First request (k not stored yet)
        DB-->>R: id
        R->>R: account.Apply(amount)
        R->>DB: UPDATE accounts SET balance; COMMIT
        R-->>S: stored tx, replayed=false
        S-->>H: CreateTransactionResult{Replayed: false}
        H-->>C: 201 Created + Location
    else Replay (k stored with fingerprint f)
        DB-->>R: no row
        R->>DB: SELECT ... WHERE idempotency_key = k
        DB-->>R: stored row + request_fingerprint f
        R-->>S: stored tx, replayed=true, f
        S->>S: storedFingerprint == f
        S-->>H: CreateTransactionResult{Replayed: true}
        H-->>C: 201 Created + Idempotent-Replayed: true (original transaction)
    else Mismatch (k stored with another fingerprint g)
        DB-->>R: no row
        R->>DB: SELECT ... WHERE idempotency_key = k
        DB-->>R: stored row + request_fingerprint g
        R-->>S: stored tx, replayed=true, g
        S->>S: g != f
        S-->>H: ErrIdempotencyKeyReused
        H-->>C: 422 Unprocessable Entity (problem details)
    end
```

The concurrent duplicate, at the database level. Request B blocks on the account lock while request A's database transaction is still open:

```mermaid
sequenceDiagram
    participant A as Request A
    participant B as Request B
    participant DB as PostgreSQL

    par Same key k, same account, at the same moment
        A->>DB: SELECT ... FROM accounts FOR NO KEY UPDATE
    and
        B->>DB: SELECT ... FROM accounts FOR NO KEY UPDATE
    end
    Note over B,DB: B waits on the account lock until A commits or rolls back
    A->>DB: INSERT ... (k, f) ON CONFLICT DO NOTHING
    A->>DB: UPDATE accounts SET balance; COMMIT
    A-->>A: 201 Created
    DB-->>B: account row, with A's balance
    B->>DB: INSERT ... (k, f) ON CONFLICT DO NOTHING
    DB-->>B: no row (conflict, nothing inserted)
    B->>DB: SELECT ... WHERE idempotency_key = k
    DB-->>B: the row A stored
    B-->>B: 201 Created + Idempotent-Replayed: true
```

Each request is one database transaction under the default `READ COMMITTED` isolation, with no in-progress state. The account is locked before the insert because the `transactions` foreign key takes `FOR KEY SHARE` on it, and locking after the insert would deadlock two requests on one account. Each statement sees what committed before it started, so B reads A's balance and A's row. The same key sent for two different accounts takes two different locks, and the unique index settles it as [ADR-0005](adr/0005-idempotency-with-a-unique-key-column-and-on-conflict.md) describes. Requests without a key skip the `ON CONFLICT` clause and the fingerprint, and still take the account lock.

## Database schema

Three tables, created by `internal/postgres/migrations/0001_create_schema.tx.up.sql`, with the balance added by `0002_add_account_balance.tx.up.sql`:

- `accounts`: one row per cardholder, with a unique document number and a balance in cents that a check keeps at zero or above ([ADR-0007](adr/0007-account-balance-stored-and-checked-under-a-row-lock.md)).
- `operation_types`: seeded with the four types. The Go code (`ledger.OperationTypes`) is the source of truth; the table only gives `transactions` referential integrity, and a test proves both agree ([ADR-0004](adr/0004-operation-types-code-is-the-source-of-truth.md)).
- `transactions`: amounts are signed `bigint` cents, never zero ([ADR-0003](adr/0003-money-as-int64-cents-parsed-from-decimal-text.md)). `idempotency_key` is nullable and unique; `request_fingerprint` is stored with it, and a check constraint (`transactions_idempotency_pair_check`) makes both null or both set. `account_id` has an index for lookups by account.

```mermaid
erDiagram
    accounts ||--o{ transactions : "has"
    operation_types ||--o{ transactions : "classifies"

    accounts {
        bigserial id PK
        varchar document_number UK "varchar(14), NOT NULL"
        timestamptz created_at "NOT NULL, DEFAULT now()"
        bigint balance "cents, NOT NULL, DEFAULT 0, CHECK never negative"
    }

    operation_types {
        smallint id PK "1 to 4, seeded"
        text description "NOT NULL"
    }

    transactions {
        bigserial id PK
        bigint account_id FK "NOT NULL, indexed"
        smallint operation_type_id FK "NOT NULL"
        bigint amount "signed cents, CHECK never zero"
        timestamptz event_date "NOT NULL"
        varchar idempotency_key UK "varchar(255), nullable"
        char request_fingerprint "char(64) hex SHA-256, set together with the key"
    }
```
