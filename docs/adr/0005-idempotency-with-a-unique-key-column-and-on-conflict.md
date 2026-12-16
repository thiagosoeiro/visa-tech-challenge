# 0005. Idempotency with a unique key column and ON CONFLICT

- **Status:** Accepted, amended by [0007](0007-account-balance-stored-and-checked-under-a-row-lock.md)
- **Date:** 2026-12-09

> **Amended by ADR-0007 (2026-12-16).** Each new transaction now also locks its account row and updates its balance in the same database transaction, so the "single write per request" and "no lock" statements below no longer hold. The unique key and `ON CONFLICT` still decide replays exactly as described.

## Context

A client may send an `Idempotency-Key` with a transaction request, so a retry after a timeout or a dropped connection does not record the purchase twice. The same key with the same content must return the original transaction; the same key with different content must be refused. Retries can arrive at the same moment, on different instances of the service, so the guarantee has to hold under concurrency and not only in sequence.

The service has a single PostgreSQL database and a single write per request (one transaction row). There is no authentication, so there is no caller identity to scope keys by.

## Considered options

1. **Separate idempotency table storing responses.** A `idempotency_keys` row (key, fingerprint, status, response body) written before the work and completed after it, as in the Stripe-style design. Works for any endpoint and for multi-step side effects, but needs an in-progress state, a rule for what a second request sees while the first is running, and recovery for rows a crashed request left in progress. Two writes per request.
2. **Advisory lock on the key.** `pg_advisory_xact_lock(hashtext(key))`, then look up and insert inside one database transaction. Serialises callers explicitly, but needs a wrapping transaction, hash collisions make unrelated keys wait for each other, and correctness depends on every writer taking the lock.
3. **Redis (or another cache) with `SET NX`.** Fast and gives a natural TTL, but adds infrastructure and a second store that can disagree with PostgreSQL: the key can be set while the insert fails, or the insert commit while the key expires.
4. **Unique key column on `transactions` and `INSERT ... ON CONFLICT DO NOTHING`.** The nullable `idempotency_key` column is `UNIQUE` and stored with a `request_fingerprint` (SHA-256 of the request content) in the same row. A keyed request runs `INSERT ... ON CONFLICT (idempotency_key) DO NOTHING RETURNING id`; when no row comes back, it reads the stored row by key and returns it with its fingerprint.

## Decision

Option 4. The unique index is the lock: when two requests race, PostgreSQL makes the second `INSERT` wait until the first commits, then does nothing, so exactly one row is written and every caller reads the same transaction. Key and transaction are written atomically in one statement, so there is never a key without its transaction or the reverse, and no in-progress state exists to recover from. If the first request fails, its insert rolls back and stores nothing, and the waiting request inserts instead.

The repository returns the stored transaction, whether it was a replay, and the stored fingerprint; the service compares that fingerprint with the request's to answer a replay or refuse a reused key. It needs only the default `READ COMMITTED` isolation: the read after the conflict is a new statement and sees the committed row.

## Consequences

- Keys never expire. Pruning old keys (a TTL) is deferred; it would be a scheduled job that sets old `idempotency_key` and `request_fingerprint` values to NULL together, which the pair check allows.
- Key scope is global, since there is no caller identity. With authentication, the unique constraint becomes `(caller_id, idempotency_key)`.
- A replay returns the transaction rebuilt from the row, not a stored response body. That is enough while the response is the transaction itself; an endpoint with other side effects would need option 1.
- The fingerprint format (`ledger.Transaction.Fingerprint`) is stored with each row and must never change, or old keys would stop matching their retries.
- Requests without a key are plain inserts and are not deduplicated.

## When to revisit

An endpoint whose work spans several writes or an external call (a card network authorisation), which would need option 1's stored response and in-progress state; or a key volume large enough that the unique index on `transactions` costs more than a separate, prunable table.
