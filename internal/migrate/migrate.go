package migrate

import (
	"context"
	"embed"
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	upMarker           = "-- +goose Up"
	downMarker         = "-- +goose Down"
	migrationLockID    = int64(73419283)
	createVersionTable = `CREATE TABLE IF NOT EXISTS schema_migrations (
		name TEXT PRIMARY KEY,
		applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	)`
)

func ApplyUp(ctx context.Context, pool *pgxpool.Pool, files embed.FS, dir string) error {
	return runDirection(ctx, pool, files, dir, false)
}

func ApplyDown(ctx context.Context, pool *pgxpool.Pool, files embed.FS, dir string) error {
	return runDirection(ctx, pool, files, dir, true)
}

func runDirection(
	ctx context.Context,
	pool *pgxpool.Pool,
	files embed.FS,
	dir string,
	down bool,
) error {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()

	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", migrationLockID); err != nil {
		return err
	}
	defer func() {
		_, _ = conn.Exec(context.Background(), "SELECT pg_advisory_unlock($1)", migrationLockID)
	}()

	if _, err := conn.Exec(ctx, createVersionTable); err != nil {
		return err
	}
	applied, err := loadApplied(ctx, conn)
	if err != nil {
		return err
	}

	names, err := listSQLFiles(files, dir, down)
	if err != nil {
		return err
	}
	for _, name := range names {
		if down && !applied[name] {
			continue
		}
		if !down && applied[name] {
			continue
		}
		if err := executeOne(ctx, conn, files, dir, name, down); err != nil {
			return err
		}
	}
	return nil
}

func listSQLFiles(files embed.FS, dir string, down bool) ([]string, error) {
	entries, err := files.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".sql") {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	if down {
		reverse(names)
	}
	return names, nil
}

func loadApplied(ctx context.Context, conn *pgxpool.Conn) (map[string]bool, error) {
	rows, err := conn.Query(ctx, "SELECT name FROM schema_migrations")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	applied := make(map[string]bool)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		applied[name] = true
	}
	return applied, rows.Err()
}

func executeOne(
	ctx context.Context,
	conn *pgxpool.Conn,
	files embed.FS,
	dir string,
	name string,
	down bool,
) error {
	raw, err := files.ReadFile(path.Join(dir, name))
	if err != nil {
		return err
	}
	sqlText := extractSection(string(raw), down)
	if strings.TrimSpace(sqlText) != "" {
		if _, err := conn.Exec(ctx, sqlText); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	if down {
		_, err = conn.Exec(ctx, "DELETE FROM schema_migrations WHERE name = $1", name)
		return err
	}
	_, err = conn.Exec(
		ctx,
		"INSERT INTO schema_migrations (name) VALUES ($1) ON CONFLICT (name) DO NOTHING",
		name,
	)
	return err
}

func extractSection(content string, down bool) string {
	upIndex := strings.Index(content, upMarker)
	downIndex := strings.Index(content, downMarker)
	if upIndex < 0 || downIndex < 0 || downIndex <= upIndex {
		return ""
	}
	if down {
		return content[downIndex+len(downMarker):]
	}
	return content[upIndex+len(upMarker) : downIndex]
}

func reverse(items []string) {
	for left, right := 0, len(items)-1; left < right; left, right = left+1, right-1 {
		items[left], items[right] = items[right], items[left]
	}
}
