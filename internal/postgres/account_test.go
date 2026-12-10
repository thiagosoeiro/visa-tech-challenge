package postgres_test

import (
	"errors"
	"testing"

	"github.com/thiagosoeiro/visa-tech-challenge/internal/ledger"
	"github.com/thiagosoeiro/visa-tech-challenge/internal/postgres"
)

func mustDocumentNumber(t *testing.T, text string) ledger.DocumentNumber {
	t.Helper()
	document, err := ledger.ParseDocumentNumber(text)
	if err != nil {
		t.Fatalf("ParseDocumentNumber(%q) error = %v", text, err)
	}
	return document
}

func TestAccountRepositoryCreateThenFindByID(t *testing.T) {
	t.Parallel()
	repo := postgres.NewAccountRepository(newMigratedDatabase(t))
	document := mustDocumentNumber(t, "12345678900")

	created, err := repo.Create(t.Context(), document)
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if created.ID <= 0 || created.DocumentNumber != document {
		t.Fatalf("Create() = %+v, want a positive id and document %s", created, document)
	}

	found, err := repo.FindByID(t.Context(), created.ID)
	if err != nil {
		t.Fatalf("FindByID(%d) error = %v", created.ID, err)
	}
	if found != created {
		t.Errorf("FindByID(%d) = %+v, want %+v", created.ID, found, created)
	}
}

func TestAccountRepositoryCreateAssignsDistinctIDs(t *testing.T) {
	t.Parallel()
	repo := postgres.NewAccountRepository(newMigratedDatabase(t))

	individual, err := repo.Create(t.Context(), mustDocumentNumber(t, "12345678900"))
	if err != nil {
		t.Fatalf("Create(individual) error = %v", err)
	}
	company, err := repo.Create(t.Context(), mustDocumentNumber(t, "12345678000199"))
	if err != nil {
		t.Fatalf("Create(company) error = %v", err)
	}
	if individual.ID == company.ID {
		t.Errorf("both accounts got id %d, want distinct ids", individual.ID)
	}
}

func TestAccountRepositoryErrors(t *testing.T) {
	t.Parallel()
	db := newMigratedDatabase(t)
	repo := postgres.NewAccountRepository(db)
	taken := mustDocumentNumber(t, "12345678900")
	existing, err := repo.Create(t.Context(), taken)
	if err != nil {
		t.Fatalf("setup Create() error = %v", err)
	}

	closedDB := newMigratedDatabase(t)
	if err := closedDB.Close(); err != nil {
		t.Fatalf("close database: %v", err)
	}
	closed := postgres.NewAccountRepository(closedDB)

	tests := []struct {
		name    string
		call    func() error
		wantErr error // nil when only a non-domain, wrapped error is expected
	}{
		{
			name:    "duplicate document number",
			call:    func() error { _, err := repo.Create(t.Context(), taken); return err },
			wantErr: ledger.ErrDocumentNumberTaken,
		},
		{
			name:    "unknown id",
			call:    func() error { _, err := repo.FindByID(t.Context(), existing.ID+1); return err },
			wantErr: ledger.ErrAccountNotFound,
		},
		{
			name: "create on a closed database",
			call: func() error { _, err := closed.Create(t.Context(), taken); return err },
		},
		{
			name: "find on a closed database",
			call: func() error { _, err := closed.FindByID(t.Context(), existing.ID); return err },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := tt.call()
			if err == nil {
				t.Fatal("error = nil, want an error")
			}
			if tt.wantErr != nil && !errors.Is(err, tt.wantErr) {
				t.Errorf("error = %v, want errors.Is %v", err, tt.wantErr)
			}
			if tt.wantErr == nil && (errors.Is(err, ledger.ErrDocumentNumberTaken) || errors.Is(err, ledger.ErrAccountNotFound)) {
				t.Errorf("error = %v, want an infrastructure error, not a domain one", err)
			}
			if err.Error() == errors.Unwrap(err).Error() {
				t.Errorf("error %q carries no context", err)
			}
		})
	}
}

func TestAccountRepositoryRejectsACorruptStoredDocumentNumber(t *testing.T) {
	t.Parallel()
	db := newMigratedDatabase(t)
	mustExec(t, db, "INSERT INTO accounts (id, document_number) VALUES (7, '123')")

	_, err := postgres.NewAccountRepository(db).FindByID(t.Context(), 7)
	if err == nil || errors.Is(err, ledger.ErrInvalidDocumentNumber) {
		t.Errorf("FindByID() error = %v, want a storage error that is not the client-input sentinel", err)
	}
}
