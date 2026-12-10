package postgres_test

import (
	"context"
	"flag"
	"log"
	"net/url"
	"os"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/uptrace/bun"

	"github.com/thiagosoeiro/visa-tech-challenge/internal/postgres"
)

const postgresImage = "postgres:17-alpine"

// server is the PostgreSQL container shared by every integration test of the
// package; it stays nil under -short, which skips them.
var server struct {
	dsn   string  // DSN of the container's default database
	admin *bun.DB // connection used to create one database per test
	seq   atomic.Int64
}

func TestMain(m *testing.M) {
	os.Exit(runTests(m))
}

func runTests(m *testing.M) int {
	flag.Parse()
	if testing.Short() {
		return m.Run()
	}

	ctx := context.Background()
	container, err := tcpostgres.Run(ctx, postgresImage,
		tcpostgres.WithDatabase("ledger"),
		tcpostgres.WithUsername("ledger"),
		tcpostgres.WithPassword("ledger"),
		tcpostgres.BasicWaitStrategies(),
		// Parallel tests each open their own pool, and the concurrency tests
		// open many connections at once; the default 100 runs out.
		testcontainers.WithCmdArgs("-c", "max_connections=500"),
	)
	defer func() {
		if err := testcontainers.TerminateContainer(container); err != nil {
			log.Printf("terminate postgres container: %v", err)
		}
	}()
	if err != nil {
		log.Printf("start postgres container: %v", err)
		return 1
	}

	server.dsn, err = container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		log.Printf("postgres connection string: %v", err)
		return 1
	}
	server.admin, err = postgres.Open(ctx, server.dsn)
	if err != nil {
		log.Printf("open admin connection: %v", err)
		return 1
	}
	defer func() { _ = server.admin.Close() }()

	return m.Run()
}

// newDatabase creates an empty database on the shared container, so each test
// starts from a fresh schema, and returns a connection to it.
func newDatabase(t *testing.T) *bun.DB {
	t.Helper()
	return openDatabase(t, newDatabaseDSN(t))
}

// newDatabaseDSN creates an empty database on the shared container and
// returns its DSN.
func newDatabaseDSN(t *testing.T) string {
	t.Helper()
	if server.admin == nil {
		t.Skip("integration test: needs Docker, skipped under -short")
	}

	name := "test_" + strconv.FormatInt(server.seq.Add(1), 10)
	if _, err := server.admin.ExecContext(t.Context(), "CREATE DATABASE "+name); err != nil {
		t.Fatalf("create database %s: %v", name, err)
	}

	dsn, err := url.Parse(server.dsn)
	if err != nil {
		t.Fatalf("parse container dsn: %v", err)
	}
	dsn.Path = "/" + name
	return dsn.String()
}

// openDatabase opens a connection pool closed when the test ends.
func openDatabase(t *testing.T, dsn string) *bun.DB {
	t.Helper()
	db, err := postgres.Open(t.Context(), dsn)
	if err != nil {
		t.Fatalf("open %s: %v", dsn, err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// newMigratedDatabase is newDatabase with the schema migrations applied.
func newMigratedDatabase(t *testing.T) *bun.DB {
	t.Helper()
	db := newDatabase(t)
	if err := postgres.Migrate(t.Context(), db); err != nil {
		t.Fatalf("Migrate() error = %v", err)
	}
	return db
}

// mustExec runs a statement the test relies on as setup.
func mustExec(t *testing.T, db bun.IDB, query string, args ...any) {
	t.Helper()
	if _, err := db.ExecContext(t.Context(), query, args...); err != nil {
		t.Fatalf("setup %q: %v", query, err)
	}
}
