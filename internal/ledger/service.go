package ledger

import (
	"context"
	"time"
)

// AccountRepository stores and loads accounts. Create fails with
// ErrDocumentNumberTaken for a document number already in use; FindByID
// fails with ErrAccountNotFound for an unknown id.
type AccountRepository interface {
	Create(ctx context.Context, document DocumentNumber) (Account, error)
	FindByID(ctx context.Context, id int64) (Account, error)
}

// TransactionRepository stores transactions, at most once per idempotency
// key, and applies each new one to its account's balance (Account.Apply) in
// the same atomic write. With a key already stored it stores nothing, leaves
// the balance as it is and returns the stored transaction with replayed set
// and the fingerprint stored with it. It fails with ErrAccountNotFound when
// the transaction names no account, and with ErrInsufficientBalance or
// ErrBalanceOutOfRange when the account cannot take the amount; a failure
// stores nothing.
type TransactionRepository interface {
	Create(ctx context.Context, tx Transaction, key *IdempotencyKey, fingerprint string) (
		stored Transaction, replayed bool, storedFingerprint string, err error)
}

// CreateTransactionCommand is a client's request for a transaction, as
// received: Amount is the positive decimal text the client stated, such as
// "123.45". The service validates every field.
type CreateTransactionCommand struct {
	AccountID       int64
	OperationTypeID int64
	Amount          string
}

// CreateTransactionResult is the transaction a request produced. Replayed
// reports that an earlier request with the same idempotency key and content
// stored it, so nothing new was stored.
type CreateTransactionResult struct {
	Transaction Transaction
	Replayed    bool
}

// Service holds the ledger's use cases.
type Service struct {
	accounts     AccountRepository
	transactions TransactionRepository
	now          func() time.Time
}

// NewService returns a Service on the given repositories, taking event dates
// from now.
func NewService(accounts AccountRepository, transactions TransactionRepository, now func() time.Time) *Service {
	return &Service{accounts: accounts, transactions: transactions, now: now}
}

// CreateAccount opens an account for the document number the client sent.
func (s *Service) CreateAccount(ctx context.Context, documentNumber string) (Account, error) {
	document, err := ParseDocumentNumber(documentNumber)
	if err != nil {
		return Account{}, err
	}
	return s.accounts.Create(ctx, document)
}

// GetAccount loads the account with the given id.
func (s *Service) GetAccount(ctx context.Context, id int64) (Account, error) {
	return s.accounts.FindByID(ctx, id)
}

// CreateTransaction records the transaction cmd requests, dated now in UTC.
// key is optional (nil for none). A key already used by a request with the
// same content returns that request's transaction as a replay; with
// different content it fails with ErrIdempotencyKeyReused. A failed request
// stores nothing.
func (s *Service) CreateTransaction(
	ctx context.Context, cmd CreateTransactionCommand, key *IdempotencyKey,
) (CreateTransactionResult, error) {
	amount, err := ParseAmount(cmd.Amount)
	if err != nil {
		return CreateTransactionResult{}, err
	}
	tx, err := NewTransaction(cmd.AccountID, OperationType(cmd.OperationTypeID), amount, s.now())
	if err != nil {
		return CreateTransactionResult{}, err
	}
	var fingerprint string
	if key != nil {
		fingerprint = tx.Fingerprint()
	}
	stored, replayed, storedFingerprint, err := s.transactions.Create(ctx, tx, key, fingerprint)
	if err != nil {
		return CreateTransactionResult{}, err
	}
	if replayed && storedFingerprint != fingerprint {
		return CreateTransactionResult{}, ErrIdempotencyKeyReused
	}
	return CreateTransactionResult{Transaction: stored, Replayed: replayed}, nil
}
