-- Balance in cents, never negative; kept in step with the transactions of the
-- account under a row lock (ADR-0007).
ALTER TABLE accounts ADD COLUMN balance bigint NOT NULL DEFAULT 0;

-- Accounts that already recorded transactions start from what they recorded.
UPDATE accounts AS a
SET balance = recorded.total
FROM (SELECT account_id, sum(amount) AS total FROM transactions GROUP BY account_id) AS recorded
WHERE recorded.account_id = a.id;

-- Added after the backfill, so an account whose transactions sum below zero
-- fails the migration instead of starting with a balance it never had.
ALTER TABLE accounts ADD CONSTRAINT accounts_balance_check CHECK (balance >= 0);
