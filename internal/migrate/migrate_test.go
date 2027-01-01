package migrate_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"testing"

	"github.com/Ryusaaa/ieum-backend/internal/database"
	"github.com/Ryusaaa/ieum-backend/internal/migrate"
	"github.com/Ryusaaa/ieum-backend/migrations"
	"github.com/jackc/pgx/v5/pgxpool"
)

func openIsolatedSchemaPool(t *testing.T, ctx context.Context, databaseURL string) *pgxpool.Pool {
	t.Helper()
	adminPool, err := database.OpenPool(ctx, databaseURL)
	if err != nil {
		t.Fatalf("open admin pool: %v", err)
	}
	suffixBytes := make([]byte, 4)
	if _, err := rand.Read(suffixBytes); err != nil {
		adminPool.Close()
		t.Fatalf("random schema suffix: %v", err)
	}
	schemaName := "test_mig_" + hex.EncodeToString(suffixBytes)
	if _, err := adminPool.Exec(ctx, fmt.Sprintf("CREATE SCHEMA %s", schemaName)); err != nil {
		adminPool.Close()
		t.Fatalf("create schema %s: %v", schemaName, err)
	}
	t.Cleanup(func() {
		_, _ = adminPool.Exec(context.Background(), fmt.Sprintf("DROP SCHEMA IF EXISTS %s CASCADE", schemaName))
		adminPool.Close()
	})

	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		t.Fatalf("parse pool config: %v", err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schemaName
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("open isolated pool: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func TestMigrationsUpAndDownAgainstPostgres(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL not set; skipping real PostgreSQL migration test")
	}
	ctx := context.Background()
	pool := openIsolatedSchemaPool(t, ctx, databaseURL)

	if err := migrate.ApplyDown(ctx, pool, migrations.Files, "."); err != nil {
		t.Fatalf("apply down on empty schema: %v", err)
	}
	if err := migrate.ApplyUp(ctx, pool, migrations.Files, "."); err != nil {
		t.Fatalf("apply up from empty db: %v", err)
	}
	if err := migrate.ApplyUp(ctx, pool, migrations.Files, "."); err != nil {
		t.Fatalf("idempotent second apply up: %v", err)
	}

	userID := "11111111-1111-1111-1111-111111111111"
	if _, err := pool.Exec(
		ctx,
		"INSERT INTO users (id, email, password_hash) VALUES ($1, $2, $3)",
		userID,
		"learner@ieum.test",
		"hash",
	); err != nil {
		t.Fatalf("insert user: %v", err)
	}

	if _, err := pool.Exec(
		ctx,
		`INSERT INTO profiles (user_id, display_name, target_topik_level, preferred_language, avatar_config)
		 VALUES ($1, $2, $3, $4, $5)`,
		userID,
		"Minji",
		2,
		"ko",
		`{"base":"default"}`,
	); err != nil {
		t.Fatalf("insert profile: %v", err)
	}

	if _, err := pool.Exec(
		ctx,
		`INSERT INTO profiles (user_id, display_name, target_topik_level, preferred_language, avatar_config)
		 VALUES ($1, $2, $3, $4, $5)`,
		"22222222-2222-2222-2222-222222222222",
		"Invalid",
		2,
		"jp",
		`{}`,
	); err == nil {
		t.Fatal("expected preferred_language check constraint error for 'jp'")
	}

	if _, err := pool.Exec(ctx, "INSERT INTO profile_stats (user_id, level, exp, streak_days) VALUES ($1, 3, 250, 5)", userID); err != nil {
		t.Fatalf("insert profile_stats: %v", err)
	}

	if _, err := pool.Exec(
		ctx,
		"INSERT INTO friendships (id, requester_id, addressee_id) VALUES ($1, $2, $2)",
		"33333333-3333-3333-3333-333333333333",
		userID,
	); err == nil {
		t.Fatal("expected self-friendship check constraint error")
	}

	if _, err := pool.Exec(
		ctx,
		"INSERT INTO feed_posts (id, author_id, post_type, body) VALUES ($1, $2, $3, $4)",
		"44444444-4444-4444-4444-444444444444",
		userID,
		"streak",
		"Reached 5-day streak",
	); err != nil {
		t.Fatalf("insert feed_post: %v", err)
	}

	bookID := "55555555-5555-5555-5555-555555555555"
	checksum := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if _, err := pool.Exec(
		ctx,
		`INSERT INTO content_books (id, slug, source_checksum, title, kind, level, item_count, needs_review_count, payload_bytes)
		 VALUES ($1, $2, $3, $4, $5, $6, 1, 0, 42)`,
		bookID,
		"sample_vocab_book",
		checksum,
		"Sample Vocab",
		"kosakata",
		"intermediate",
	); err != nil {
		t.Fatalf("insert content_book: %v", err)
	}

	var defaultVisibility string
	if err := pool.QueryRow(ctx, "SELECT visibility FROM content_books WHERE id = $1", bookID).Scan(&defaultVisibility); err != nil {
		t.Fatalf("select visibility: %v", err)
	}
	if defaultVisibility != "private" {
		t.Fatalf("expected default visibility private, got %s", defaultVisibility)
	}

	if _, err := pool.Exec(
		ctx,
		`INSERT INTO content_items (id, book_id, chapter, position, type, payload, content_hash, status, version, item_key)
		 VALUES ($1, $2, $3, 1, $4, $5::jsonb, $6, 'ok', 1, 'ch1-item-1')`,
		"66666666-6666-6666-6666-666666666666",
		bookID,
		"Ch 1",
		"kartu_kosakata",
		`{"korean":"학교","meaning":"school"}`,
		checksum,
	); err != nil {
		t.Fatalf("insert content_item: %v", err)
	}

	if err := migrate.ApplyDown(ctx, pool, migrations.Files, "."); err != nil {
		t.Fatalf("apply down: %v", err)
	}
}
