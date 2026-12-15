package migrate_test

import (
	"context"
	"os"
	"testing"

	"github.com/Ryusaaa/ieum-backend/internal/database"
	"github.com/Ryusaaa/ieum-backend/internal/migrate"
	"github.com/Ryusaaa/ieum-backend/migrations"
)

func TestMigrationsUpAndDownAgainstPostgres(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL not set; skipping real PostgreSQL migration test")
	}
	ctx := context.Background()
	pool, err := database.OpenPool(ctx, databaseURL)
	if err != nil {
		t.Fatalf("open pool: %v", err)
	}
	defer pool.Close()

	if err := migrate.ApplyDown(ctx, pool, migrations.Files, "."); err != nil {
		t.Fatalf("apply down before test: %v", err)
	}
	if err := migrate.ApplyUp(ctx, pool, migrations.Files, "."); err != nil {
		t.Fatalf("apply up from empty db: %v", err)
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM profiles").Scan(&count); err != nil {
		t.Fatalf("query profiles after up: %v", err)
	}
	if err := migrate.ApplyDown(ctx, pool, migrations.Files, "."); err != nil {
		t.Fatalf("apply down: %v", err)
	}
}
