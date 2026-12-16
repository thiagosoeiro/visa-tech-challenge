package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/uptrace/bun"

	"github.com/thiagosoeiro/visa-tech-challenge/internal/ledger"
)

// eventDatePrecision is the precision of a PostgreSQL timestamptz.
const eventDatePrecision = time.Microsecond

// transactionRow is the bun model of the transactions table; it never leaves
// the package. The key and fingerprint are NULL for a request without a key.
type transactionRow struct {
	bun.BaseModel `bun:"table:transactions"`

	ID                 int64     `bun:"id,pk,autoincrement"`
	AccountID          int64     `bun:"account_id,notnull"`
	OperationTypeID    int16     `bun:"operation_type_id,notnull"`
	Amount             int64     `bun:"amount,notnull"`
	EventDate          time.Time `bun:"event_date,notnull"`
	IdempotencyKey     string    `bun:"idempotency_key,nullzero"`
	RequestFingerprint string    `bun:"request_fingerprint,nullzero"`
}

// toTransaction maps a stored row to the domain transaction, with the event
// date in UTC.
func (r transactionRow) toTransaction() (ledger.Transaction, error) {
	opType, err := ledger.ParseOperationType(int64(r.OperationTypeID))
	if err != nil {
		// Not wrapped: a bad stored value is a storage fault, not invalid client input.
		return ledger.Transaction{}, fmt.Errorf("transaction %d: stored operation type %d is unknown", r.ID, r.OperationTypeID)
	}
	return ledger.Transaction{
		ID:            r.ID,
		AccountID:     r.AccountID,
		OperationType: opType,
		Amount:        ledger.Amount(r.Amount),
		EventDate:     r.EventDate.UTC(),
	}, nil
}

var _ ledger.TransactionRepository = (*TransactionRepository)(nil) // satisfies the ledger port

// TransactionRepository stores transactions, at most once per idempotency key.
type TransactionRepository struct {
	db *bun.DB
}

// NewTransactionRepository returns a TransactionRepository backed by db.
func NewTransactionRepository(db *bun.DB) *TransactionRepository {
	return &TransactionRepository{db: db}
}

// Create stores tx, applies its amount to the account's balance and returns
// it with its assigned id, all in one database transaction. The event date is
// truncated to microseconds, the precision PostgreSQL keeps, so the returned
// transaction equals the stored one.
//
// Without a key it always inserts a new row and fingerprint is ignored. With
// a key, the first request inserts the row with its fingerprint; any later
// one with the same key inserts nothing, leaves the balance as it is and gets
// the stored transaction back with replayed set and the fingerprint stored by
// the first request, which the caller compares with its own to tell a replay
// from a reused key.
//
// It fails with ledger.ErrAccountNotFound when tx names no account, and with
// ledger.ErrInsufficientBalance or ledger.ErrBalanceOutOfRange when the
// account cannot take the amount; a failed call stores nothing.
func (r *TransactionRepository) Create(
	ctx context.Context, tx ledger.Transaction, key *ledger.IdempotencyKey, fingerprint string,
) (stored ledger.Transaction, replayed bool, storedFingerprint string, err error) {
	err = r.db.RunInTx(ctx, nil, func(ctx context.Context, dbTx bun.Tx) error {
		stored, replayed, storedFingerprint, err = create(ctx, dbTx, tx, key, fingerprint)
		return err
	})
	if err != nil {
		return ledger.Transaction{}, false, "", fmt.Errorf("create transaction: %w", err)
	}
	return stored, replayed, storedFingerprint, nil
}

// create is Create inside the database transaction dbTx. It locks the account
// row first, so concurrent requests on one account queue there: each one
// reads the balance the previous one committed, and none can take the
// FOR KEY SHARE the transactions foreign key needs before locking, which
// would deadlock (ADR-0007). The replay check comes before the balance
// check, so a retried debit gets its transaction back even after the balance
// fell below it.
func create(
	ctx context.Context, dbTx bun.Tx, tx ledger.Transaction, key *ledger.IdempotencyKey, fingerprint string,
) (ledger.Transaction, bool, string, error) {
	var account accountRow
	err := dbTx.NewSelect().Model(&account).Where("id = ?", tx.AccountID).For("NO KEY UPDATE").Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return ledger.Transaction{}, false, "", ledger.ErrAccountNotFound
	}
	if err != nil {
		return ledger.Transaction{}, false, "", fmt.Errorf("lock account %d: %w", tx.AccountID, err)
	}

	row := transactionRow{
		AccountID:       tx.AccountID,
		OperationTypeID: int16(tx.OperationType), //nolint:gosec // ledger.OperationType ids are 1 to 4
		Amount:          int64(tx.Amount),
		EventDate:       tx.EventDate.UTC().Truncate(eventDatePrecision),
	}
	insert := dbTx.NewInsert().Model(&row).Returning("id")
	if key != nil {
		row.IdempotencyKey, row.RequestFingerprint = key.String(), fingerprint
		// Trade-off: the unique key settles concurrent requests with the
		// same key on different accounts, which the account lock does not
		// serialize. ON CONFLICT waits for a competing insert of the same key
		// to commit and then does nothing, so exactly one request writes and
		// no in-progress state is needed (ADR-0005).
		insert = insert.On("CONFLICT (idempotency_key) DO NOTHING")
	}
	if _, err := insert.Exec(ctx); err != nil {
		return ledger.Transaction{}, false, "", err
	}
	if key != nil && row.ID == 0 {
		// RETURNING gave no id (bun reports no error for zero rows): the key
		// was already stored, so this is a replay.
		return findByKey(ctx, dbTx, *key)
	}

	stored, err := row.toTransaction()
	if err != nil {
		return ledger.Transaction{}, false, "", err
	}
	if err := applyToBalance(ctx, dbTx, account, stored.Amount); err != nil {
		return ledger.Transaction{}, false, "", err
	}
	return stored, false, row.RequestFingerprint, nil
}

// applyToBalance adds amount to the locked account's balance, refusing what
// the ledger refuses.
func applyToBalance(ctx context.Context, dbTx bun.Tx, row accountRow, amount ledger.Amount) error {
	account, err := row.toAccount()
	if err != nil {
		return err
	}
	if account, err = account.Apply(amount); err != nil {
		return err
	}
	row.Balance = int64(account.Balance)
	if _, err := dbTx.NewUpdate().Model(&row).Column("balance").WherePK().Exec(ctx); err != nil {
		return fmt.Errorf("update balance of account %d: %w", row.ID, err)
	}
	return nil
}

// findByKey loads the transaction an earlier request stored under key, for a
// replay.
func findByKey(ctx context.Context, db bun.IDB, key ledger.IdempotencyKey) (ledger.Transaction, bool, string, error) {
	var row transactionRow
	if err := db.NewSelect().Model(&row).Where("idempotency_key = ?", key.String()).Scan(ctx); err != nil {
		return ledger.Transaction{}, false, "", fmt.Errorf("find transaction by idempotency key: %w", err)
	}
	stored, err := row.toTransaction()
	if err != nil {
		return ledger.Transaction{}, false, "", err
	}
	return stored, true, row.RequestFingerprint, nil
}
