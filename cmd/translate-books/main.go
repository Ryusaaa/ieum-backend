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
	"time"

	"github.com/Ryusaaa/ieum-backend/internal/bookimport"
	"github.com/Ryusaaa/ieum-backend/internal/database"
	"github.com/Ryusaaa/ieum-backend/internal/tutor"
	"github.com/jackc/pgx/v5/pgxpool"
)

type translateCLI struct {
	databaseURL string
	dryRun      bool
	batchSize   int
	limit       int
	setPublic   bool
	bookSlug    string
}

type pendingVocabRow struct {
	id      string
	korean  string
	meaning string
	payload map[string]any
}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "translate-books: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	cfg, err := parseFlags(args)
	if err != nil {
		return err
	}
	ctx := context.Background()
	pool, err := database.OpenPool(ctx, cfg.databaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	rows, err := loadPendingVocab(ctx, pool, cfg.bookSlug, cfg.limit)
	if err != nil {
		return err
	}

	batchCount := 0
	if len(rows) > 0 {
		batchCount = (len(rows) + cfg.batchSize - 1) / cfg.batchSize
	}

	report := bookimport.TranslateReport{
		DryRun:       cfg.dryRun,
		PendingCount: len(rows),
		BatchCount:   batchCount,
	}

	sampleLimit := 20
	if len(rows) < sampleLimit {
		sampleLimit = len(rows)
	}
	for i := 0; i < sampleLimit; i++ {
		report.Samples = append(report.Samples, bookimport.VocabBatchEntry{
			ID:      rows[i].id,
			Korean:  rows[i].korean,
			Meaning: rows[i].meaning,
		})
	}

	if !cfg.dryRun {
		if cfg.setPublic {
			tag, err := pool.Exec(ctx, `UPDATE content_books SET visibility = 'public', updated_at = NOW() WHERE visibility <> 'public'`)
			if err != nil {
				return err
			}
			report.PublicUpdated = tag.RowsAffected()
		}
		provider := buildProvider()
		translated, skipped, err := translateAndPersist(ctx, pool, provider, rows, cfg.batchSize)
		if err != nil {
			return err
		}
		report.TranslatedCount = translated
		report.SkippedCount = skipped
	}

	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(report)
}

func parseFlags(args []string) (translateCLI, error) {
	fs := flag.NewFlagSet("translate-books", flag.ContinueOnError)
	var cfg translateCLI
	fs.StringVar(&cfg.databaseURL, "database-url", os.Getenv("DATABASE_URL"), "PostgreSQL connection URL")
	fs.BoolVar(&cfg.dryRun, "dry-run", true, "report pending items without calling AI or mutating DB")
	fs.IntVar(&cfg.batchSize, "batch-size", 25, "number of vocab items per translation request")
	fs.IntVar(&cfg.limit, "limit", 0, "optional max items to process (0 = all)")
	fs.BoolVar(&cfg.setPublic, "set-public", false, "mark all imported books as public when dry-run=false")
	fs.StringVar(&cfg.bookSlug, "book-slug", "", "optional single book slug filter")
	if err := fs.Parse(args); err != nil {
		return translateCLI{}, err
	}
	if strings.TrimSpace(cfg.databaseURL) == "" {
		return translateCLI{}, errors.New("--database-url or DATABASE_URL is required")
	}
	if cfg.batchSize < 1 {
		cfg.batchSize = 25
	}
	return cfg, nil
}

func buildProvider() tutor.Provider {
	if strings.EqualFold(strings.TrimSpace(os.Getenv("AI_PROVIDER")), "fake") {
		return tutor.FakeProvider{}
	}
	return tutor.NewAgnesProvider(
		os.Getenv("AI_API_KEY"),
		os.Getenv("AI_BASE_URL"),
		os.Getenv("AI_MODEL"),
	)
}

func loadPendingVocab(
	ctx context.Context,
	pool *pgxpool.Pool,
	bookSlug string,
	limit int,
) ([]pendingVocabRow, error) {
	query := `
SELECT ci.id::text, ci.payload
FROM content_items ci
JOIN content_books cb ON cb.id = ci.book_id
WHERE ci.type = 'kartu_kosakata'
  AND ci.status = 'ok'
  AND COALESCE(ci.payload->>'meaning_id', '') = ''
  AND ($1 = '' OR cb.slug = $1)
ORDER BY cb.slug, ci.position ASC
`
	if limit > 0 {
		query += fmt.Sprintf("LIMIT %d\n", limit)
	}
	dbRows, err := pool.Query(ctx, query, strings.TrimSpace(bookSlug))
	if err != nil {
		return nil, err
	}
	defer dbRows.Close()

	var results []pendingVocabRow
	for dbRows.Next() {
		var id string
		var rawPayload []byte
		if err := dbRows.Scan(&id, &rawPayload); err != nil {
			return nil, err
		}
		var payload map[string]any
		if err := json.Unmarshal(rawPayload, &payload); err != nil {
			continue
		}
		korean, _ := payload["korean"].(string)
		meaning, _ := payload["meaning"].(string)
		if strings.TrimSpace(korean) == "" || strings.TrimSpace(meaning) == "" {
			continue
		}
		results = append(results, pendingVocabRow{
			id:      id,
			korean:  korean,
			meaning: meaning,
			payload: payload,
		})
	}
	return results, dbRows.Err()
}

func translateAndPersist(
	ctx context.Context,
	pool *pgxpool.Pool,
	provider tutor.Provider,
	rows []pendingVocabRow,
	batchSize int,
) (int, int, error) {
	translated := 0
	skipped := 0
	for start := 0; start < len(rows); start += batchSize {
		end := start + batchSize
		if end > len(rows) {
			end = len(rows)
		}
		chunk := rows[start:end]
		entries := make([]bookimport.VocabBatchEntry, 0, len(chunk))
		for _, item := range chunk {
			entries = append(entries, bookimport.VocabBatchEntry{
				ID:      item.id,
				Korean:  item.korean,
				Meaning: item.meaning,
			})
		}
		tokensCh, errCh := provider.StreamReply(ctx, tutor.ChatRequest{
			Prompt:   bookimport.BuildBatchTranslationPrompt(entries),
			Language: "id",
			Mode:     tutor.ModeTranslate,
		})
		var buf strings.Builder
		for tok := range tokensCh {
			buf.WriteString(tok)
		}
		if err := <-errCh; err != nil {
			return translated, skipped, err
		}
		parsed, err := bookimport.ParseBatchTranslationJSON(buf.String())
		if err != nil {
			skipped += len(chunk)
			continue
		}
		for _, item := range chunk {
			meaningID := parsed[item.id]
			updated, changed := bookimport.ApplyMachineTranslation(item.payload, meaningID)
			if !changed {
				skipped++
				continue
			}
			encoded, err := json.Marshal(updated)
			if err != nil {
				skipped++
				continue
			}
			if _, err := pool.Exec(ctx, `UPDATE content_items SET payload = $1::jsonb WHERE id = $2::uuid`, encoded, item.id); err != nil {
				return translated, skipped, err
			}
			translated++
		}
		time.Sleep(250 * time.Millisecond)
	}
	return translated, skipped, nil
}
