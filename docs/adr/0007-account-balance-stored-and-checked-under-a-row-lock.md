# 0007. Account balance stored and checked under a row lock

- **Status:** Accepted
- **Date:** 2026-12-16

## Context

Clients need an account's balance, and the balance must never go below zero: a debit operation larger than the balance is refused. Requests for the same account can arrive at the same moment, on different instances of the service, so the check and the write have to hold under concurrency, and a refused request must store nothing (its idempotency key stays free, as [ADR-0005](0005-idempotency-with-a-unique-key-column-and-on-conflict.md) promises).

Accounts created before this change already hold transactions, and nothing stopped them from summing below zero.

## Considered options

1. **Compute the balance on read** with `SUM(amount)` over the account's transactions (indexed by `account_id`). No new column and nothing to keep in step, but the read grows with the account's history, and refusing a debit still needs a lock on the account, because two debits that each fit could both pass a sum read before either commits.
2. **Stored column, single conditional `UPDATE`**: `UPDATE accounts SET balance = balance + $1 WHERE id = $2 AND balance + $1 >= 0`. Atomic and short, but the rule lives in SQL, out of reach of the domain's unit tests, and the update has to run after the insert, so the ordering with the idempotency replay check gets subtle.
3. **Stored column, row lock and the rule in the domain.** `accounts.balance` with `CHECK (balance >= 0)`. `TransactionRepository.Create` runs in one database transaction: `SELECT ... FOR NO KEY UPDATE` on the account, then the `INSERT ... ON CONFLICT` of ADR-0005, then `ledger.Account.Apply` decides, then `UPDATE accounts SET balance`.
4. **A unit of work in the service**, a `Transactor` port with the database transaction carried in the context, so `Service.CreateTransaction` loads, decides and saves through separate repository methods. The same behaviour as option 3, at the cost of a transactional abstraction in `ledger` for one use case.

## Decision

Option 3. The rule (`Account.Apply`: no balance below zero, no balance beyond int64) stays in the domain with table-driven tests, and the database check is the safety net. The lock and the write stay together in the adapter, so the port only gains two errors in its contract.

The order inside the database transaction matters:

- **Lock the account first.** The `transactions` foreign key takes `FOR KEY SHARE` on the account row on insert, which conflicts with `FOR UPDATE`; inserting first and locking second deadlocks two concurrent requests on one account. `FOR NO KEY UPDATE` is the weakest lock that serialises balance writers, since the key never changes.
- **Replay before the balance check.** A retried debit must get its original transaction back, even if the balance has since fallen below its amount. A replay leaves the balance untouched.
- **Refuse by rolling back.** A refused debit rolls back the insert, so nothing is stored and its key can be used again.

Migration 0002 adds the column, backfills it from the transactions already recorded and adds the check last. An account whose transactions sum below zero fails the migration instead of starting with a balance it never had. Migrations are recorded as applied only once they succeed, so a failed one runs again on the next start.

## Consequences

- Requests on one account queue on its row lock: throughput per account is one transaction at a time. Different accounts do not wait for each other.
- ADR-0005's "no lock and a single write per request" no longer holds: each new transaction is a lock, an insert and an update in one database transaction. Its idempotency mechanism is unchanged, and the unique key still settles the same key sent for two different accounts, which the account lock does not serialise.
- The same key reused on an unknown account now answers "account not found" instead of "key reused"; both are `422`.
- A database that already holds an account below zero must be fixed or reset (`docker compose down --volumes`) before 0002 applies.
- `balance` and the sum of the account's amounts must agree; the concurrency test checks it after racing debits.

## When to revisit

Credit limits (a balance allowed below zero up to a limit), which would move the floor from zero to a per-account value; or contention on hot accounts high enough that one writer at a time per account becomes the bottleneck, which would call for batching or an append-only ledger with periodic snapshots.
