package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Ryusaaa/ieum-backend/internal/auth"
	"github.com/Ryusaaa/ieum-backend/internal/domain"
	"github.com/jackc/pgx/v5"
)

const contentBookSelectColumns = `id, slug, source_checksum, title, kind, level, visibility, version, item_count, needs_review_count, payload_bytes, updated_at`

type contentBookSummary struct {
	itemCount        int
	needsReviewCount int
	payloadBytes     int64
}

func (s *PostgresStore) UpsertContentBook(
	ctx context.Context,
	book domain.ContentBook,
	items []domain.ContentItem,
) (domain.ContentBook, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.ContentBook{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	existing, found, err := lockContentBookBySlug(ctx, tx, book.Slug)
	if err != nil {
		return domain.ContentBook{}, err
	}
	if found && existing.SourceChecksum == book.SourceChecksum {
		if err := tx.Commit(ctx); err != nil {
			return domain.ContentBook{}, err
		}
		return existing, nil
	}

	summary := summarizeContentItems(items)
	book.ItemCount = summary.itemCount
	book.NeedsReviewCount = summary.needsReviewCount
	book.PayloadBytes = summary.payloadBytes
	if book.Visibility == "" {
		book.Visibility = domain.VisibilityPrivate
	}

	var saved domain.ContentBook
	var priorVersions map[string]int
	if found {
		priorVersions, err = loadExistingItemVersions(ctx, tx, existing.ID)
		if err != nil {
			return domain.ContentBook{}, err
		}
		saved, err = updateContentBookRecord(ctx, tx, existing.ID, existing.Version+1, book)
		if err != nil {
			return domain.ContentBook{}, err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM content_items WHERE book_id = $1`, existing.ID); err != nil {
			return domain.ContentBook{}, err
		}
	} else {
		saved, err = insertContentBookRecord(ctx, tx, book)
		if err != nil {
			return domain.ContentBook{}, err
		}
	}

	if err := insertContentItems(ctx, tx, saved.ID, saved.Version, priorVersions, items); err != nil {
		return domain.ContentBook{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.ContentBook{}, err
	}
	return saved, nil
}

func (s *PostgresStore) ListAccessibleContentBooks(
	ctx context.Context,
	includePrivate bool,
) ([]domain.ContentBook, error) {
	query := `SELECT ` + contentBookSelectColumns + ` FROM content_books ORDER BY slug ASC`
	if !includePrivate {
		query = `SELECT ` + contentBookSelectColumns + ` FROM content_books WHERE visibility = 'public' ORDER BY slug ASC`
	}
	rows, err := s.pool.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	books := make([]domain.ContentBook, 0)
	for rows.Next() {
		book, err := scanContentBook(rows)
		if err != nil {
			return nil, err
		}
		books = append(books, book)
	}
	return books, rows.Err()
}

func (s *PostgresStore) GetContentBookBySlug(
	ctx context.Context,
	slug string,
) (domain.ContentBook, error) {
	row := s.pool.QueryRow(
		ctx,
		`SELECT `+contentBookSelectColumns+` FROM content_books WHERE slug = $1`,
		slug,
	)
	book, err := scanContentBook(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ContentBook{}, ErrNotFound
		}
		return domain.ContentBook{}, err
	}
	return book, nil
}

func (s *PostgresStore) ListContentItemsPage(
	ctx context.Context,
	bookID string,
	afterPosition int,
	limit int,
	sinceVersion int,
	itemType string,
	chapter string,
) ([]domain.ContentItem, bool, error) {
	query, args := buildContentItemsPageQuery(bookID, afterPosition, limit, sinceVersion, itemType, chapter)
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()

	items := make([]domain.ContentItem, 0, limit)
	for rows.Next() {
		var item domain.ContentItem
		err := rows.Scan(
			&item.ID,
			&item.BookID,
			&item.Chapter,
			&item.Position,
			&item.Type,
			&item.Payload,
			&item.ContentHash,
			&item.Status,
			&item.Version,
		)
		if err != nil {
			return nil, false, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	hasMore := false
	if len(items) > limit {
		hasMore = true
		items = items[:limit]
	}
	return items, hasMore, nil
}

func buildContentItemsPageQuery(
	bookID string,
	afterPosition int,
	limit int,
	sinceVersion int,
	itemType string,
	chapter string,
) (string, []any) {
	var b strings.Builder
	b.WriteString(`SELECT id, book_id, chapter, position, type, payload, content_hash, status, version FROM content_items WHERE book_id = $1 AND status = 'ok' AND position > $2`)
	args := []any{bookID, afterPosition}
	argIdx := 3
	if sinceVersion > 0 {
		fmt.Fprintf(&b, ` AND version > $%d`, argIdx)
		args = append(args, sinceVersion)
		argIdx++
	}
	if itemType != "" {
		fmt.Fprintf(&b, ` AND type = $%d`, argIdx)
		args = append(args, itemType)
		argIdx++
	}
	if chapter != "" {
		fmt.Fprintf(&b, ` AND chapter = $%d`, argIdx)
		args = append(args, chapter)
		argIdx++
	}
	fmt.Fprintf(&b, ` ORDER BY position ASC LIMIT $%d`, argIdx)
	args = append(args, limit+1)
	return b.String(), args
}

func lockContentBookBySlug(
	ctx context.Context,
	tx pgx.Tx,
	slug string,
) (domain.ContentBook, bool, error) {
	row := tx.QueryRow(
		ctx,
		`SELECT `+contentBookSelectColumns+` FROM content_books WHERE slug = $1 FOR UPDATE`,
		slug,
	)
	book, err := scanContentBook(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ContentBook{}, false, nil
		}
		return domain.ContentBook{}, false, err
	}
	return book, true, nil
}

func loadExistingItemVersions(
	ctx context.Context,
	tx pgx.Tx,
	bookID string,
) (map[string]int, error) {
	rows, err := tx.Query(
		ctx,
		`SELECT content_hash, version FROM content_items WHERE book_id = $1 AND status = 'ok'`,
		bookID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	versions := make(map[string]int)
	for rows.Next() {
		var hash string
		var version int
		if err := rows.Scan(&hash, &version); err != nil {
			return nil, err
		}
		versions[hash] = version
	}
	return versions, rows.Err()
}

func insertContentBookRecord(
	ctx context.Context,
	tx pgx.Tx,
	book domain.ContentBook,
) (domain.ContentBook, error) {
	bookID := book.ID
	if bookID == "" {
		var err error
		bookID, err = auth.NewUUID()
		if err != nil {
			return domain.ContentBook{}, err
		}
	}
	row := tx.QueryRow(
		ctx,
		`INSERT INTO content_books (
			id, slug, source_checksum, title, kind, level, visibility, version, item_count, needs_review_count, payload_bytes
		) VALUES ($1, $2, $3, $4, $5, $6, $7, 1, $8, $9, $10)
		RETURNING `+contentBookSelectColumns,
		bookID,
		book.Slug,
		book.SourceChecksum,
		book.Title,
		book.Kind,
		book.Level,
		book.Visibility,
		book.ItemCount,
		book.NeedsReviewCount,
		book.PayloadBytes,
	)
	return scanContentBook(row)
}

func updateContentBookRecord(
	ctx context.Context,
	tx pgx.Tx,
	bookID string,
	newVersion int,
	book domain.ContentBook,
) (domain.ContentBook, error) {
	row := tx.QueryRow(
		ctx,
		`UPDATE content_books
		 SET source_checksum = $2,
		     title = $3,
		     kind = $4,
		     level = $5,
		     visibility = $6,
		     version = $7,
		     item_count = $8,
		     needs_review_count = $9,
		     payload_bytes = $10,
		     updated_at = NOW()
		 WHERE id = $1
		 RETURNING `+contentBookSelectColumns,
		bookID,
		book.SourceChecksum,
		book.Title,
		book.Kind,
		book.Level,
		book.Visibility,
		newVersion,
		book.ItemCount,
		book.NeedsReviewCount,
		book.PayloadBytes,
	)
	return scanContentBook(row)
}

func insertContentItems(
	ctx context.Context,
	tx pgx.Tx,
	bookID string,
	bookVersion int,
	priorVersions map[string]int,
	items []domain.ContentItem,
) error {
	for _, item := range items {
		itemID := item.ID
		if itemID == "" {
			var err error
			itemID, err = auth.NewUUID()
			if err != nil {
				return err
			}
		}
		itemVersion := bookVersion
		if item.Status == domain.ItemStatusOK {
			if prev, ok := priorVersions[item.ContentHash]; ok {
				itemVersion = prev
			}
		}
		_, err := tx.Exec(
			ctx,
			`INSERT INTO content_items (
				id, book_id, chapter, position, type, payload, content_hash, status, version
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
			itemID,
			bookID,
			item.Chapter,
			item.Position,
			item.Type,
			item.Payload,
			item.ContentHash,
			item.Status,
			itemVersion,
		)
		if err != nil {
			return err
		}
	}
	return nil
}

func summarizeContentItems(items []domain.ContentItem) contentBookSummary {
	var summary contentBookSummary
	for _, item := range items {
		if item.Status == domain.ItemStatusOK {
			summary.itemCount++
			summary.payloadBytes += int64(len(item.Payload))
		} else if item.Status == domain.ItemStatusNeedsReview {
			summary.needsReviewCount++
		}
	}
	return summary
}

type contentBookScanner interface {
	Scan(dest ...any) error
}

func scanContentBook(row contentBookScanner) (domain.ContentBook, error) {
	var book domain.ContentBook
	err := row.Scan(
		&book.ID,
		&book.Slug,
		&book.SourceChecksum,
		&book.Title,
		&book.Kind,
		&book.Level,
		&book.Visibility,
		&book.Version,
		&book.ItemCount,
		&book.NeedsReviewCount,
		&book.PayloadBytes,
		&book.UpdatedAt,
	)
	if err != nil {
		return domain.ContentBook{}, err
	}
	return book, nil
}
