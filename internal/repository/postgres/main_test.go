//go:build integration

package postgres_test

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rizkysafdila/wallet-go/internal/repository/postgres"
)

var testPool *pgxpool.Pool

func TestMain(m *testing.M) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		fmt.Fprintln(os.Stderr, "TEST_DATABASE_URL not set; point it at a disposable Postgres database, e.g. postgres://user@127.0.0.1:5432/wallet_test?sslmode=disable")
		os.Exit(1)
	}
	// resetDB truncates tables; refuse to run against a non-test database.
	if !strings.Contains(url, "test") {
		fmt.Fprintln(os.Stderr, "TEST_DATABASE_URL must reference a database with \"test\" in its name")
		os.Exit(1)
	}
	ctx := context.Background()
	if err := postgres.Migrate(url); err != nil {
		fmt.Fprintln(os.Stderr, "migrate:", err)
		os.Exit(1)
	}
	var err error
	testPool, err = pgxpool.New(ctx, url)
	if err != nil {
		fmt.Fprintln(os.Stderr, "pool:", err)
		os.Exit(1)
	}
	code := m.Run()
	testPool.Close()
	os.Exit(code)
}

// resetDB wipes user data but keeps the seeded system account.
func resetDB(t *testing.T) {
	t.Helper()
	_, err := testPool.Exec(context.Background(), `
		DELETE FROM ledger_entries;
		DELETE FROM transactions;
		DELETE FROM accounts WHERE user_id IS NOT NULL;
		DELETE FROM users;
		UPDATE accounts SET balance = 0 WHERE user_id IS NULL;
	`)
	if err != nil {
		t.Fatalf("resetDB: %v", err)
	}
}
