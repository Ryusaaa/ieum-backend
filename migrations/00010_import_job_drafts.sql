-- +goose Up
ALTER TABLE import_jobs
    ADD COLUMN IF NOT EXISTS title TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS kind TEXT NOT NULL DEFAULT 'kosakata',
    ADD COLUMN IF NOT EXISTS level TEXT NOT NULL DEFAULT 'mixed',
    ADD COLUMN IF NOT EXISTS rights_basis TEXT NOT NULL DEFAULT 'personal_use',
    ADD COLUMN IF NOT EXISTS draft_items JSONB NOT NULL DEFAULT '[]'::jsonb;

-- +goose Down
ALTER TABLE import_jobs
    DROP COLUMN IF EXISTS draft_items,
    DROP COLUMN IF EXISTS rights_basis,
    DROP COLUMN IF EXISTS level,
    DROP COLUMN IF EXISTS kind,
    DROP COLUMN IF EXISTS title;
