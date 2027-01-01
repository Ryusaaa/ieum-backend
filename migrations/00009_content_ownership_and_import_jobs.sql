-- +goose Up
ALTER TABLE content_books
    ADD COLUMN IF NOT EXISTS owner_id UUID REFERENCES users(id) ON DELETE CASCADE,
    ADD COLUMN IF NOT EXISTS rights_basis TEXT NOT NULL DEFAULT 'personal_use'
        CHECK (rights_basis IN ('own_work', 'open_license', 'personal_use'));

ALTER TABLE content_books
    DROP CONSTRAINT IF EXISTS public_needs_license;

ALTER TABLE content_books
    ADD CONSTRAINT public_needs_license
        CHECK (visibility = 'private' OR rights_basis <> 'personal_use') NOT VALID;

ALTER TABLE content_items
    ADD COLUMN IF NOT EXISTS item_key TEXT,
    ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ;

UPDATE content_items SET item_key = id::text WHERE item_key IS NULL;

ALTER TABLE content_items
    ALTER COLUMN item_key SET NOT NULL;

ALTER TABLE content_items
    DROP CONSTRAINT IF EXISTS content_items_book_id_position_key;

CREATE UNIQUE INDEX IF NOT EXISTS content_items_key
    ON content_items (book_id, item_key);

CREATE UNIQUE INDEX IF NOT EXISTS content_items_live_position
    ON content_items (book_id, position)
    WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS import_jobs (
    id UUID PRIMARY KEY,
    owner_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    book_slug TEXT NOT NULL,
    source_checksum TEXT NOT NULL CHECK (char_length(source_checksum) = 64),
    status TEXT NOT NULL,
    stage_progress INTEGER NOT NULL DEFAULT 0 CHECK (stage_progress BETWEEN 0 AND 100),
    error_code TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (owner_id, source_checksum)
);

-- +goose Down
DROP TABLE IF EXISTS import_jobs;
DROP INDEX IF EXISTS content_items_live_position;
DROP INDEX IF EXISTS content_items_key;
ALTER TABLE content_items ADD CONSTRAINT content_items_book_id_position_key UNIQUE (book_id, position);
ALTER TABLE content_items DROP COLUMN IF EXISTS deleted_at;
ALTER TABLE content_items DROP COLUMN IF EXISTS item_key;
ALTER TABLE content_books DROP CONSTRAINT IF EXISTS public_needs_license;
ALTER TABLE content_books DROP COLUMN IF EXISTS rights_basis;
ALTER TABLE content_books DROP COLUMN IF EXISTS owner_id;
