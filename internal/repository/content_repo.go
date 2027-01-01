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

const contentBookSelectColumns = `id, slug, source_checksum, title, kind, level, visibility, COALESCE(owner_id::text, ''), rights_basis, version, item_count, needs_review_count, payload_bytes, updated_at`

type contentBookSummary struct {
	itemCount        int
	needsReviewCount int
	payloadBytes     int64
}

type existingItemMeta struct {
	contentHash string
	position    int
	chapter     string
	status      string
	version     int
	deleted     bool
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
	if book.RightsBasis == "" {
		book.RightsBasis = domain.RightsBasisPersonalUse
	}

	var saved domain.ContentBook
	var priorItems map[string]existingItemMeta
	if found {
		priorItems, err = loadExistingItemMeta(ctx, tx, existing.ID)
		if err != nil {
			return domain.ContentBook{}, err
		}
		saved, err = updateContentBookRecord(ctx, tx, existing.ID, existing.Version+1, book)
		if err != nil {
			return domain.ContentBook{}, err
		}
		if _, err := tx.Exec(
			ctx,
			`UPDATE content_items SET position = position + 1000000 WHERE book_id = $1 AND deleted_at IS NULL`,
			existing.ID,
		); err != nil {
			return domain.ContentBook{}, err
		}
	} else {
		saved, err = insertContentBookRecord(ctx, tx, book)
		if err != nil {
			return domain.ContentBook{}, err
		}
	}

	if err := upsertContentItems(ctx, tx, saved.ID, saved.Version, priorItems, items); err != nil {
		return domain.ContentBook{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.ContentBook{}, err
	}
	return saved, nil
}

func (s *PostgresStore) ListAccessibleContentBooks(
	ctx context.Context,
	userID string,
	includeAllPrivate bool,
) ([]domain.ContentBook, error) {
	var rows pgx.Rows
	var err error
	if includeAllPrivate {
		rows, err = s.pool.Query(ctx, `SELECT `+contentBookSelectColumns+` FROM content_books ORDER BY slug ASC`)
	} else if strings.TrimSpace(userID) != "" {
		rows, err = s.pool.Query(
			ctx,
			`SELECT `+contentBookSelectColumns+` FROM content_books WHERE visibility = 'public' OR owner_id::text = $1 ORDER BY slug ASC`,
			userID,
		)
	} else {
		rows, err = s.pool.Query(ctx, `SELECT `+contentBookSelectColumns+` FROM content_books WHERE visibility = 'public' ORDER BY slug ASC`)
	}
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
			&item.ItemKey,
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

func (s *PostgresStore) ListRemovedItemKeys(
	ctx context.Context,
	bookID string,
	sinceVersion int,
) ([]string, error) {
	rows, err := s.pool.Query(
		ctx,
		`SELECT item_key FROM content_items WHERE book_id = $1 AND deleted_at IS NOT NULL AND version > $2 ORDER BY item_key ASC`,
		bookID,
		sinceVersion,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	removed := make([]string, 0)
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, err
		}
		removed = append(removed, key)
	}
	return removed, rows.Err()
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
	b.WriteString(`SELECT id, book_id, item_key, chapter, position, type, payload, content_hash, status, version FROM content_items WHERE book_id = $1 AND deleted_at IS NULL AND status = 'ok' AND position > $2`)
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

func loadExistingItemMeta(
	ctx context.Context,
	tx pgx.Tx,
	bookID string,
) (map[string]existingItemMeta, error) {
	rows, err := tx.Query(
		ctx,
		`SELECT item_key, content_hash, position, chapter, status, version, deleted_at IS NOT NULL FROM content_items WHERE book_id = $1`,
		bookID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	meta := make(map[string]existingItemMeta)
	for rows.Next() {
		var key string
		var entry existingItemMeta
		if err := rows.Scan(
			&key,
			&entry.contentHash,
			&entry.position,
			&entry.chapter,
			&entry.status,
			&entry.version,
			&entry.deleted,
		); err != nil {
			return nil, err
		}
		meta[key] = entry
	}
	return meta, rows.Err()
}

func nullableUUID(raw string) any {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	return trimmed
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
			id, slug, source_checksum, title, kind, level, visibility, owner_id, rights_basis, version, item_count, needs_review_count, payload_bytes
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, 1, $10, $11, $12)
		RETURNING `+contentBookSelectColumns,
		bookID,
		book.Slug,
		book.SourceChecksum,
		book.Title,
		book.Kind,
		book.Level,
		book.Visibility,
		nullableUUID(book.OwnerID),
		book.RightsBasis,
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
		     owner_id = $7,
		     rights_basis = $8,
		     version = $9,
		     item_count = $10,
		     needs_review_count = $11,
		     payload_bytes = $12,
		     updated_at = NOW()
		 WHERE id = $1
		 RETURNING `+contentBookSelectColumns,
		bookID,
		book.SourceChecksum,
		book.Title,
		book.Kind,
		book.Level,
		book.Visibility,
		nullableUUID(book.OwnerID),
		book.RightsBasis,
		newVersion,
		book.ItemCount,
		book.NeedsReviewCount,
		book.PayloadBytes,
	)
	return scanContentBook(row)
}

func upsertContentItems(
	ctx context.Context,
	tx pgx.Tx,
	bookID string,
	bookVersion int,
	priorItems map[string]existingItemMeta,
	items []domain.ContentItem,
) error {
	activeKeys := make([]string, 0, len(items))
	for _, item := range items {
		itemID := item.ID
		if itemID == "" {
			var err error
			itemID, err = auth.NewUUID()
			if err != nil {
				return err
			}
		}
		itemKey := strings.TrimSpace(item.ItemKey)
		if itemKey == "" {
			itemKey = itemID
		}
		activeKeys = append(activeKeys, itemKey)
		itemVersion := bookVersion
		if prev, ok := priorItems[itemKey]; ok &&
			!prev.deleted &&
			prev.contentHash == item.ContentHash &&
			prev.position == item.Position &&
			prev.chapter == item.Chapter &&
			prev.status == item.Status {
			itemVersion = prev.version
		}
		_, err := tx.Exec(
			ctx,
			`INSERT INTO content_items (
				id, book_id, item_key, chapter, position, type, payload, content_hash, status, version, deleted_at
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, NULL)
			ON CONFLICT (book_id, item_key) DO UPDATE SET
				chapter = EXCLUDED.chapter,
				position = EXCLUDED.position,
				type = EXCLUDED.type,
				payload = EXCLUDED.payload,
				content_hash = EXCLUDED.content_hash,
				status = EXCLUDED.status,
				version = EXCLUDED.version,
				deleted_at = NULL`,
			itemID,
			bookID,
			itemKey,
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
	if len(activeKeys) == 0 {
		_, err := tx.Exec(
			ctx,
			`UPDATE content_items SET deleted_at = NOW(), version = $2 WHERE book_id = $1 AND deleted_at IS NULL`,
			bookID,
			bookVersion,
		)
		return err
	}
	_, err := tx.Exec(
		ctx,
		`UPDATE content_items SET deleted_at = NOW(), version = $2 WHERE book_id = $1 AND deleted_at IS NULL AND NOT (item_key = ANY($3))`,
		bookID,
		bookVersion,
		activeKeys,
	)
	return err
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
		&book.OwnerID,
		&book.RightsBasis,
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
