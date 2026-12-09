package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/driver/pgdriver"

	"github.com/thiagosoeiro/visa-tech-challenge/internal/ledger"
)

const (
	// foreignKeyViolation is the SQLSTATE of a foreign key violation.
	foreignKeyViolation = "23503"
	// transactionAccountConstraint is PostgreSQL's default name for the
	// foreign key from transactions.account_id to accounts (migration 0001).
	transactionAccountConstraint = "transactions_account_id_fkey"
	// eventDatePrecision is the precision of a PostgreSQL timestamptz.
	eventDatePrecision = time.Microsecond
)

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

// Create stores tx and returns it with its assigned id. The event date is
// truncated to microseconds, the precision PostgreSQL keeps, so the returned
// transaction equals the stored one.
//
// Without a key it always inserts a new row and fingerprint is ignored. With
// a key, the first request inserts the row with its fingerprint; any later
// one with the same key inserts nothing and gets the stored transaction back
// with replayed set and the fingerprint stored by the first request, which
// the caller compares with its own to tell a replay from a reused key.
//
// It fails with ledger.ErrAccountNotFound when tx names no account.
func (r *TransactionRepository) Create(
	ctx context.Context, tx ledger.Transaction, key *ledger.IdempotencyKey, fingerprint string,
) (stored ledger.Transaction, replayed bool, storedFingerprint string, err error) {
	row := transactionRow{
		AccountID:       tx.AccountID,
		OperationTypeID: int16(tx.OperationType), //nolint:gosec // ledger.OperationType ids are 1 to 4
		Amount:          int64(tx.Amount),
		EventDate:       tx.EventDate.UTC().Truncate(eventDatePrecision),
	}
	insert := r.db.NewInsert().Model(&row).Returning("id")
	if key != nil {
		row.IdempotencyKey, row.RequestFingerprint = key.String(), fingerprint
		// Trade-off: the unique key settles concurrent requests. ON CONFLICT
		// waits for a competing insert of the same key to commit and then
		// does nothing, so exactly one request writes and no lock or
		// in-progress state is needed (ADR-0005).
		insert = insert.On("CONFLICT (idempotency_key) DO NOTHING")
	}

	if _, err := insert.Exec(ctx); err != nil {
		if isTransactionAccountMissing(err) {
			return ledger.Transaction{}, false, "", fmt.Errorf("create transaction: %w", ledger.ErrAccountNotFound)
		}
		return ledger.Transaction{}, false, "", fmt.Errorf("create transaction: %w", err)
	}
	if key != nil && row.ID == 0 {
		// RETURNING gave no id (bun reports no error for zero rows): the key
		// was already stored, so this is a replay.
		return r.findByKey(ctx, *key)
	}
	stored, err = row.toTransaction()
	return stored, false, row.RequestFingerprint, err
}

// findByKey loads the transaction an earlier request stored under key, for a
// replay.
func (r *TransactionRepository) findByKey(
	ctx context.Context, key ledger.IdempotencyKey,
) (ledger.Transaction, bool, string, error) {
	var row transactionRow
	if err := r.db.NewSelect().Model(&row).Where("idempotency_key = ?", key.String()).Scan(ctx); err != nil {
		return ledger.Transaction{}, false, "", fmt.Errorf("find transaction by idempotency key: %w", err)
	}
	stored, err := row.toTransaction()
	if err != nil {
		return ledger.Transaction{}, false, "", err
	}
	return stored, true, row.RequestFingerprint, nil
}

// isTransactionAccountMissing reports whether err is the foreign key
// violation on the account, and not on the operation type.
func isTransactionAccountMissing(err error) bool {
	pgErr, ok := errors.AsType[pgdriver.Error](err)
	return ok && pgErr.Field('C') == foreignKeyViolation && pgErr.Field('n') == transactionAccountConstraint
}
