CREATE TABLE accounts (
    id              bigserial PRIMARY KEY,
    document_number varchar(14) NOT NULL UNIQUE,
    created_at      timestamptz NOT NULL DEFAULT now()
);

-- The Go code (ledger.OperationTypes) is the source of truth for operation
-- types; this table only gives transactions referential integrity, and a test
-- proves both agree (ADR-0004).
CREATE TABLE operation_types (
    id          smallint PRIMARY KEY,
    description text NOT NULL
);

INSERT INTO operation_types (id, description) VALUES
    (1, 'Normal Purchase'),
    (2, 'Purchase with installments'),
    (3, 'Withdrawal'),
    (4, 'Credit Voucher');

CREATE TABLE transactions (
    id                  bigserial PRIMARY KEY,
    account_id          bigint NOT NULL REFERENCES accounts,
    operation_type_id   smallint NOT NULL REFERENCES operation_types,
    amount              bigint NOT NULL CHECK (amount <> 0), -- signed cents
    event_date          timestamptz NOT NULL,
    idempotency_key     varchar(255) UNIQUE,
    request_fingerprint char(64), -- hex SHA-256 of the request, compared on replay
    CONSTRAINT transactions_idempotency_pair_check
        CHECK ((idempotency_key IS NULL) = (request_fingerprint IS NULL))
);

CREATE INDEX transactions_account_id_idx ON transactions (account_id);
