package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/Ryusaaa/ieum-backend/internal/bookimport"
	"github.com/Ryusaaa/ieum-backend/internal/database"
	"github.com/Ryusaaa/ieum-backend/internal/domain"
	"github.com/Ryusaaa/ieum-backend/internal/migrate"
	"github.com/Ryusaaa/ieum-backend/internal/repository"
	"github.com/Ryusaaa/ieum-backend/migrations"
)

type cliConfig struct {
	dir         string
	dryRun      bool
	databaseURL string
	visibility  string
}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "import-books: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	cfg, err := parseFlags(args)
	if err != nil {
		return err
	}

	parsedBooks, report, err := bookimport.ParseDirectory(cfg.dir, cfg.visibility)
	if err != nil {
		return err
	}

	if !cfg.dryRun {
		if err := persistBooks(context.Background(), cfg.databaseURL, parsedBooks); err != nil {
			return err
		}
	}

	return writeJSONReport(out, report)
}

func parseFlags(args []string) (cliConfig, error) {
	fs := flag.NewFlagSet("import-books", flag.ContinueOnError)
	var cfg cliConfig
	fs.StringVar(&cfg.dir, "dir", "", "directory containing reference markdown books")
	fs.BoolVar(&cfg.dryRun, "dry-run", true, "parse and validate without writing to PostgreSQL")
	fs.StringVar(&cfg.databaseURL, "database-url", os.Getenv("DATABASE_URL"), "PostgreSQL connection URL")
	fs.StringVar(&cfg.visibility, "visibility", domain.VisibilityPrivate, "book visibility (private or public)")

	if err := fs.Parse(args); err != nil {
		return cliConfig{}, err
	}
	cfg.dir = strings.TrimSpace(cfg.dir)
	if cfg.dir == "" {
		return cliConfig{}, errors.New("--dir is required")
	}
	if err := bookimport.ValidateVisibility(cfg.visibility); err != nil {
		return cliConfig{}, err
	}
	if !cfg.dryRun && strings.TrimSpace(cfg.databaseURL) == "" {
		return cliConfig{}, errors.New("--database-url or DATABASE_URL is required when --dry-run=false")
	}
	return cfg, nil
}

func persistBooks(
	ctx context.Context,
	databaseURL string,
	parsedBooks []bookimport.ParsedBook,
) error {
	pool, err := database.OpenPool(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	if err := migrate.ApplyUp(ctx, pool, migrations.Files, "."); err != nil {
		return err
	}

	store := repository.NewPostgresStore(pool)
	for _, parsed := range parsedBooks {
		if _, err := store.UpsertContentBook(ctx, parsed.Book, parsed.Items); err != nil {
			return fmt.Errorf("upsert %s: %w", parsed.Book.Slug, err)
		}
	}
	return nil
}

func writeJSONReport(out io.Writer, report bookimport.ImportReport) error {
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	encoder.SetEscapeHTML(false)
	return encoder.Encode(report)
}
