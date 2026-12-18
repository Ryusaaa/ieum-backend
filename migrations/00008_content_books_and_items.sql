-- +goose Up
CREATE TABLE IF NOT EXISTS content_books (
    id UUID PRIMARY KEY,
    slug TEXT NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9_]+$'),
    source_checksum TEXT NOT NULL CHECK (char_length(source_checksum) = 64),
    title TEXT NOT NULL CHECK (btrim(title) <> ''),
    kind TEXT NOT NULL CHECK (kind IN ('kosakata', 'tata_bahasa', 'teks')),
    level TEXT NOT NULL CHECK (level IN ('basic', 'topik1', 'intermediate', 'topik2', 'mixed')),
    visibility TEXT NOT NULL DEFAULT 'private' CHECK (visibility IN ('private', 'public')),
    version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
    item_count INTEGER NOT NULL DEFAULT 0 CHECK (item_count >= 0),
    needs_review_count INTEGER NOT NULL DEFAULT 0 CHECK (needs_review_count >= 0),
    payload_bytes BIGINT NOT NULL DEFAULT 0 CHECK (payload_bytes >= 0),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS content_items (
    id UUID PRIMARY KEY,
    book_id UUID NOT NULL REFERENCES content_books(id) ON DELETE CASCADE,
    chapter TEXT NOT NULL DEFAULT '',
    position INTEGER NOT NULL CHECK (position >= 1),
    type TEXT NOT NULL CHECK (type IN (
        'kartu_kosakata',
        'soal_pilihan',
        'soal_tata_bahasa',
        'teks_bacaan'
    )),
    payload JSONB NOT NULL CHECK (jsonb_typeof(payload) = 'object'),
    content_hash TEXT NOT NULL CHECK (char_length(content_hash) = 64),
    status TEXT NOT NULL CHECK (status IN ('ok', 'needs_review')),
    version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (book_id, position)
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_content_items_ok_unique_hash
    ON content_items (book_id, content_hash)
    WHERE status = 'ok';

CREATE INDEX IF NOT EXISTS idx_content_items_book_status_position
    ON content_items (book_id, status, position);

CREATE INDEX IF NOT EXISTS idx_content_items_book_status_version_position
    ON content_items (book_id, status, version, position);

-- +goose Down
DROP INDEX IF EXISTS idx_content_items_book_status_version_position;
DROP INDEX IF EXISTS idx_content_items_book_status_position;
DROP INDEX IF EXISTS idx_content_items_ok_unique_hash;
DROP TABLE IF EXISTS content_items;
DROP TABLE IF EXISTS content_books;
