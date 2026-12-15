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

	if err := migrate.ApplyDown(ctx, pool, migrations.Files, "."); err != nil {
		t.Fatalf("apply down: %v", err)
	}
}
