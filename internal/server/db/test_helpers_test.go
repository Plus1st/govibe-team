package db

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func openTestStore(t *testing.T) (*PostgresStore, func()) {
	t.Helper()

	baseDSN := os.Getenv("POSTGRES_TEST_DSN")
	if baseDSN == "" {
		t.Skip("POSTGRES_TEST_DSN is not set")
	}

	baseDB, err := sql.Open("pgx", baseDSN)
	if err != nil {
		t.Fatalf("open base db: %v", err)
	}

	schemaName := "test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := baseDB.ExecContext(context.Background(), "CREATE SCHEMA "+schemaName); err != nil {
		t.Fatalf("create schema: %v", err)
	}

	schemaDSN, err := withSearchPath(baseDSN, schemaName)
	if err != nil {
		t.Fatalf("build schema dsn: %v", err)
	}

	store, err := Open(schemaDSN)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}

	if err := store.Ping(context.Background()); err != nil {
		t.Fatalf("ping store: %v", err)
	}

	migrations, err := filepath.Glob(filepath.Join("..", "..", "..", "migrations", "*.up.sql"))
	if err != nil {
		t.Fatalf("glob migrations: %v", err)
	}
	sort.Strings(migrations)
	for _, migration := range migrations {
		upSQL, err := os.ReadFile(migration)
		if err != nil {
			t.Fatalf("read migration %s: %v", migration, err)
		}
		if _, err := store.db.ExecContext(context.Background(), string(upSQL)); err != nil {
			t.Fatalf("apply migration %s: %v", migration, err)
		}
	}

	cleanup := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		_ = store.Close()
		_, _ = baseDB.ExecContext(ctx, fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", schemaName))
		_ = baseDB.Close()
	}

	return store, cleanup
}

func withSearchPath(rawDSN, schemaName string) (string, error) {
	if strings.HasPrefix(rawDSN, "postgres://") || strings.HasPrefix(rawDSN, "postgresql://") {
		parsed, err := url.Parse(rawDSN)
		if err != nil {
			return "", err
		}
		query := parsed.Query()
		query.Set("search_path", schemaName)
		parsed.RawQuery = query.Encode()
		return parsed.String(), nil
	}

	if strings.Contains(rawDSN, "search_path=") {
		return rawDSN, nil
	}
	return rawDSN + " search_path=" + schemaName, nil
}
