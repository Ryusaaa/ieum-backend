package repository

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"strings"
	"testing"

	"github.com/Ryusaaa/ieum-backend/internal/domain"
	"github.com/Ryusaaa/ieum-backend/migrations"
	"github.com/jackc/pgx/v5/pgxpool"
)

func openIsolatedContentStore(t *testing.T) *PostgresStore {
	t.Helper()
	dbURL := strings.TrimSpace(os.Getenv("TEST_DATABASE_URL"))
	if dbURL == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}

	ctx := context.Background()
	schemaName := "test_content_" + randomHex(t, 8)

	adminPool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatalf("open admin pool: %v", err)
	}
	if _, err := adminPool.Exec(ctx, "CREATE SCHEMA "+schemaName); err != nil {
		adminPool.Close()
		t.Fatalf("create schema %s: %v", schemaName, err)
	}
	t.Cleanup(func() {
		_, _ = adminPool.Exec(context.Background(), "DROP SCHEMA IF EXISTS "+schemaName+" CASCADE")
		adminPool.Close()
	})

	poolCfg, err := pgxpool.ParseConfig(dbURL)
	if err != nil {
		t.Fatalf("parse db url: %v", err)
	}
	if poolCfg.ConnConfig.RuntimeParams == nil {
		poolCfg.ConnConfig.RuntimeParams = make(map[string]string)
	}
	poolCfg.ConnConfig.RuntimeParams["search_path"] = schemaName

	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		t.Fatalf("open isolated pool: %v", err)
	}
	t.Cleanup(pool.Close)

	applyContentMigrationUp(t, ctx, pool)
	return NewPostgresStore(pool)
}

func applyContentMigrationUp(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	raw1, err := fs.ReadFile(migrations.Files, "00001_init_users_profiles.sql")
	if err != nil {
		t.Fatalf("read migration 00001: %v", err)
	}
	upSQL1 := strings.Split(string(raw1), "-- +goose Down")[0]
	if _, err := pool.Exec(ctx, upSQL1); err != nil {
		t.Fatalf("apply migration 00001: %v", err)
	}
	raw8, err := fs.ReadFile(migrations.Files, "00008_content_books_and_items.sql")
	if err != nil {
		t.Fatalf("read migration 00008: %v", err)
	}
	upSQL8 := strings.Split(string(raw8), "-- +goose Down")[0]
	if _, err := pool.Exec(ctx, upSQL8); err != nil {
		t.Fatalf("apply migration 00008: %v", err)
	}
	raw9, err := fs.ReadFile(migrations.Files, "00009_content_ownership_and_import_jobs.sql")
	if err != nil {
		t.Fatalf("read migration 00009: %v", err)
	}
	upSQL9 := strings.Split(string(raw9), "-- +goose Down")[0]
	if _, err := pool.Exec(ctx, upSQL9); err != nil {
		t.Fatalf("apply migration 00009: %v", err)
	}
}

func randomHex(t *testing.T, byteLen int) string {
	t.Helper()
	buf := make([]byte, byteLen)
	if _, err := rand.Read(buf); err != nil {
		t.Fatalf("generate random bytes: %v", err)
	}
	return hex.EncodeToString(buf)
}

func sha256Hex(input string) string {
	sum := sha256.Sum256([]byte(input))
	return hex.EncodeToString(sum[:])
}

func TestContentRepositoryUpsertAccessAndPagination(t *testing.T) {
	store := openIsolatedContentStore(t)
	ctx := context.Background()

	item1 := domain.ContentItem{
		Chapter:     "1과",
		Position:    1,
		Type:        domain.ItemTypeVocabCard,
		Payload:     json.RawMessage(`{"hangul":"가계부","meaning_en":"household ledger"}`),
		ItemKey:     "item-1",
		ContentHash: sha256Hex("item-1"),
		Status:      domain.ItemStatusOK,
	}
	item2 := domain.ContentItem{
		Chapter:     "1과",
		Position:    2,
		Type:        domain.ItemTypeMultipleChoice,
		Payload:     json.RawMessage(`{"prompt_ko":"맞는 것을 고르세요.","options":["가","나"],"answer_index":0}`),
		ItemKey:     "item-2",
		ContentHash: sha256Hex("item-2"),
		Status:      domain.ItemStatusOK,
	}
	reviewItem := domain.ContentItem{
		Chapter:     "1과",
		Position:    3,
		Type:        domain.ItemTypeGrammar,
		Payload:     json.RawMessage(`{"review_reason":"missing_answer_key"}`),
		ItemKey:     "item-3",
		ContentHash: sha256Hex("item-3-review"),
		Status:      domain.ItemStatusNeedsReview,
	}

	privateBook := domain.ContentBook{
		Slug:           "kiip_private_book",
		SourceChecksum: sha256Hex("checksum-v1"),
		Title:          "KIIP Private",
		Kind:           domain.BookKindText,
		Level:          domain.BookLevelIntermediate,
		Visibility:     domain.VisibilityPrivate,
	}

	savedV1, err := store.UpsertContentBook(ctx, privateBook, []domain.ContentItem{item1, item2, reviewItem})
	if err != nil {
		t.Fatalf("upsert v1: %v", err)
	}
	if savedV1.Version != 1 || savedV1.ItemCount != 2 || savedV1.NeedsReviewCount != 1 {
		t.Fatalf("unexpected v1 metadata: %+v", savedV1)
	}

	idempotent, err := store.UpsertContentBook(ctx, privateBook, []domain.ContentItem{item1, item2, reviewItem})
	if err != nil {
		t.Fatalf("idempotent upsert: %v", err)
	}
	if idempotent.Version != 1 || idempotent.ID != savedV1.ID {
		t.Fatalf("expected version 1 idempotent result, got %+v", idempotent)
	}

	item3 := domain.ContentItem{
		Chapter:     "2과",
		Position:    4,
		Type:        domain.ItemTypeReading,
		Payload:     json.RawMessage(`{"title_ko":"문화","body_ko":"한국 문화입니다."}`),
		ItemKey:     "item-4",
		ContentHash: sha256Hex("item-4-v2"),
		Status:      domain.ItemStatusOK,
	}
	privateBook.SourceChecksum = sha256Hex("checksum-v2")
	savedV2, err := store.UpsertContentBook(ctx, privateBook, []domain.ContentItem{item1, item2, reviewItem, item3})
	if err != nil {
		t.Fatalf("upsert v2: %v", err)
	}
	if savedV2.Version != 2 || savedV2.ItemCount != 3 || savedV2.NeedsReviewCount != 1 {
		t.Fatalf("unexpected v2 metadata: %+v", savedV2)
	}

	publicBook := domain.ContentBook{
		Slug:           "alpha_public_vocab",
		SourceChecksum: sha256Hex("public-v1"),
		Title:          "Public Vocab",
		Kind:           domain.BookKindVocab,
		Level:          domain.BookLevelTopik1,
		Visibility:     domain.VisibilityPublic,
		RightsBasis:    domain.RightsBasisOpenLicense,
	}
	if _, err := store.UpsertContentBook(ctx, publicBook, []domain.ContentItem{item1}); err != nil {
		t.Fatalf("upsert public book: %v", err)
	}

	publicOnly, err := store.ListAccessibleContentBooks(ctx, "", false)
	if err != nil {
		t.Fatalf("list public books: %v", err)
	}
	if len(publicOnly) != 1 || publicOnly[0].Slug != "alpha_public_vocab" {
		t.Fatalf("expected only public book, got %+v", publicOnly)
	}

	allBooks, err := store.ListAccessibleContentBooks(ctx, "", true)
	if err != nil {
		t.Fatalf("list all books: %v", err)
	}
	if len(allBooks) != 2 || allBooks[0].Slug != "alpha_public_vocab" || allBooks[1].Slug != "kiip_private_book" {
		t.Fatalf("expected sorted public+private books, got %+v", allBooks)
	}

	if _, err := store.GetContentBookBySlug(ctx, "missing_slug"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}

	page1, hasMore1, err := store.ListContentItemsPage(ctx, savedV2.ID, 0, 2, 0, "", "")
	if err != nil {
		t.Fatalf("list page 1: %v", err)
	}
	if !hasMore1 || len(page1) != 2 || page1[0].Position != 1 || page1[1].Position != 2 {
		t.Fatalf("unexpected page 1: hasMore=%v items=%+v", hasMore1, page1)
	}

	page2, hasMore2, err := store.ListContentItemsPage(ctx, savedV2.ID, page1[1].Position, 2, 0, "", "")
	if err != nil {
		t.Fatalf("list page 2: %v", err)
	}
	if hasMore2 || len(page2) != 1 || page2[0].Position != 4 || page2[0].Status != domain.ItemStatusOK {
		t.Fatalf("unexpected page 2 (needs_review must be excluded): hasMore=%v items=%+v", hasMore2, page2)
	}

	diffItems, diffMore, err := store.ListContentItemsPage(ctx, savedV2.ID, 0, 10, 1, "", "")
	if err != nil {
		t.Fatalf("list sinceVersion=1: %v", err)
	}
	if diffMore || len(diffItems) != 1 || diffItems[0].Position != 4 || diffItems[0].Version != 2 {
		t.Fatalf("expected only v2 item for sinceVersion=1, got %+v", diffItems)
	}

	filtered, _, err := store.ListContentItemsPage(ctx, savedV2.ID, 0, 10, 0, domain.ItemTypeReading, "2과")
	if err != nil {
		t.Fatalf("list filtered: %v", err)
	}
	if len(filtered) != 1 || filtered[0].Position != 4 {
		t.Fatalf("expected 1 filtered reading item, got %+v", filtered)
	}
}
