-- +goose Up
CREATE TABLE IF NOT EXISTS vocab_items (
    id UUID PRIMARY KEY,
    hangul TEXT NOT NULL,
    romanization TEXT NOT NULL DEFAULT '',
    meaning_id TEXT NOT NULL,
    meaning_en TEXT NOT NULL,
    meaning_ko TEXT NOT NULL DEFAULT '',
    topik_level SMALLINT NOT NULL CHECK (topik_level BETWEEN 1 AND 6),
    category TEXT NOT NULL DEFAULT 'general',
    is_user_created BOOLEAN NOT NULL DEFAULT FALSE,
    created_by UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS srs_cards (
    id UUID PRIMARY KEY,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    vocab_id UUID NOT NULL REFERENCES vocab_items(id) ON DELETE CASCADE,
    ease_factor DOUBLE PRECISION NOT NULL DEFAULT 2.5 CHECK (ease_factor >= 1.3),
    interval_days INTEGER NOT NULL DEFAULT 0 CHECK (interval_days >= 0),
    repetitions INTEGER NOT NULL DEFAULT 0 CHECK (repetitions >= 0),
    due_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (user_id, vocab_id)
);

CREATE TABLE IF NOT EXISTS srs_review_logs (
    client_event_id UUID PRIMARY KEY,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    card_id UUID NOT NULL REFERENCES srs_cards(id) ON DELETE CASCADE,
    grade SMALLINT NOT NULL CHECK (grade BETWEEN 0 AND 5),
    reviewed_at TIMESTAMPTZ NOT NULL,
    synced_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_vocab_items_topik_level ON vocab_items (topik_level);
CREATE INDEX IF NOT EXISTS idx_srs_cards_user_due ON srs_cards (user_id, due_at);
CREATE INDEX IF NOT EXISTS idx_srs_review_logs_user_reviewed ON srs_review_logs (user_id, reviewed_at DESC);

-- +goose Down
DROP INDEX IF EXISTS idx_srs_review_logs_user_reviewed;
DROP INDEX IF EXISTS idx_srs_cards_user_due;
DROP INDEX IF EXISTS idx_vocab_items_topik_level;
DROP TABLE IF EXISTS srs_review_logs;
DROP TABLE IF EXISTS srs_cards;
DROP TABLE IF EXISTS vocab_items;
