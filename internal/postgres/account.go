package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/driver/pgdriver"

	"github.com/thiagosoeiro/visa-tech-challenge/internal/ledger"
)

const (
	// uniqueViolation is the SQLSTATE of a unique constraint violation.
	uniqueViolation = "23505"
	// documentNumberConstraint is PostgreSQL's default name for the unique
	// constraint on accounts.document_number (migration 0001).
	documentNumberConstraint = "accounts_document_number_key"
)

// accountRow is the bun model of the accounts table; it never leaves the package.
type accountRow struct {
	bun.BaseModel `bun:"table:accounts"`

	ID             int64  `bun:"id,pk,autoincrement"`
	DocumentNumber string `bun:"document_number,notnull"`
	Balance        int64  `bun:"balance,notnull"`
}

// toAccount maps a stored row to the domain account.
func (r accountRow) toAccount() (ledger.Account, error) {
	document, err := ledger.ParseDocumentNumber(r.DocumentNumber)
	if err != nil {
		// Not wrapped: a bad stored value is a storage fault, not invalid client input.
		return ledger.Account{}, fmt.Errorf("account %d: stored document number is invalid", r.ID)
	}
	return ledger.Account{ID: r.ID, DocumentNumber: document, Balance: ledger.Amount(r.Balance)}, nil
}

var _ ledger.AccountRepository = (*AccountRepository)(nil) // satisfies the ledger port

// AccountRepository stores and loads accounts.
type AccountRepository struct {
	db *bun.DB
}

// NewAccountRepository returns an AccountRepository backed by db.
func NewAccountRepository(db *bun.DB) *AccountRepository {
	return &AccountRepository{db: db}
}

// Create stores a new account for document and returns it with its assigned
// id. It fails with ledger.ErrDocumentNumberTaken when another account
// already has that document number.
func (r *AccountRepository) Create(ctx context.Context, document ledger.DocumentNumber) (ledger.Account, error) {
	row := accountRow{DocumentNumber: document.String()}
	if _, err := r.db.NewInsert().Model(&row).Returning("id").Exec(ctx); err != nil {
		if isDocumentNumberTaken(err) {
			return ledger.Account{}, fmt.Errorf("create account: %w", ledger.ErrDocumentNumberTaken)
		}
		return ledger.Account{}, fmt.Errorf("create account: %w", err)
	}
	return row.toAccount()
}

// FindByID loads the account with the given id. It fails with
// ledger.ErrAccountNotFound when there is none.
func (r *AccountRepository) FindByID(ctx context.Context, id int64) (ledger.Account, error) {
	var row accountRow
	if err := r.db.NewSelect().Model(&row).Where("id = ?", id).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ledger.Account{}, fmt.Errorf("find account %d: %w", id, ledger.ErrAccountNotFound)
		}
		return ledger.Account{}, fmt.Errorf("find account %d: %w", id, err)
	}
	return row.toAccount()
}

// isDocumentNumberTaken reports whether err is the unique violation on the
// document number, and not on some other constraint.
func isDocumentNumberTaken(err error) bool {
	pgErr, ok := errors.AsType[pgdriver.Error](err)
	return ok && pgErr.Field('C') == uniqueViolation && pgErr.Field('n') == documentNumberConstraint
}
