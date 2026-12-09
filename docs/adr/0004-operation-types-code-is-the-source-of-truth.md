# 0004. Operation types: code is the source of truth, table for integrity

- **Status:** Accepted
- **Date:** 2026-12-09

## Context

A transaction has one of four operation types (normal purchase, purchase with installments, withdrawal, credit voucher). The type decides the sign of the recorded amount, so the service needs each type's id, description and sign on every write. The set is fixed by the challenge and changes only with a code change: a new type means a new sign rule, which is code anyway.

The database must still refuse a transaction with an unknown `operation_type_id`, whatever writes to it, and a reader of the schema should see what the ids mean.

## Considered options

1. **Table only.** `operation_types` holds ids, descriptions and the sign; the service reads it at startup or per request. One home for the data, but the sign rule moves out of the domain, every unit test needs the table, and a bad row silently changes behaviour.
2. **Code only.** `ledger` holds the types; the column is a bare `smallint` with a `CHECK (operation_type_id BETWEEN 1 AND 4)`. No duplication, but the schema says nothing about what the ids mean, and the check must be edited in step with the code.
3. **Code as the source of truth, table for integrity.** `ledger.OperationTypes()` holds ids, descriptions and signs; migration `0001` seeds an `operation_types` table with the same ids and descriptions, and `transactions.operation_type_id` references it. An integration test fails if the two drift apart.

## Decision

Option 3. The domain keeps the rule (sign) next to the data it depends on and stays testable without a database, while the foreign key gives the database its own integrity guarantee and a self-describing schema. The duplication is small (four rows), deliberate, and guarded by `TestOperationTypesTableMatchesTheDomain`.

## Consequences

- Adding or renaming an operation type takes two changes: the entry in `internal/ledger/operation_type.go` and a new migration that inserts or updates the row. The drift test fails until both are done.
- The sign is never stored in the table; nothing reads `operation_types` at runtime.
- Validation of an unknown type happens in the domain first (`ledger.ParseOperationType`); the foreign key is the last line of defence.

## When to revisit

Operation types becoming configurable at runtime (per issuer, per product, created by an admin), which would make the table the source of truth and move the sign into it.
