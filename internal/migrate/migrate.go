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
	upMarker   = "-- +goose Up"
	downMarker = "-- +goose Down"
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
	entries, err := files.ReadDir(dir)
	if err != nil {
		return err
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
	for _, name := range names {
		raw, err := files.ReadFile(path.Join(dir, name))
		if err != nil {
			return err
		}
		sqlText := extractSection(string(raw), down)
		if strings.TrimSpace(sqlText) == "" {
			continue
		}
		if _, err := pool.Exec(ctx, sqlText); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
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
