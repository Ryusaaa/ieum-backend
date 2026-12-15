-- +goose Up
CREATE TABLE IF NOT EXISTS learning_units (
    id UUID PRIMARY KEY,
    topik_level SMALLINT NOT NULL CHECK (topik_level BETWEEN 1 AND 6),
    unit_order INTEGER NOT NULL CHECK (unit_order >= 1),
    title TEXT NOT NULL,
    topic TEXT NOT NULL,
    UNIQUE (topik_level, unit_order)
);

CREATE TABLE IF NOT EXISTS user_unit_progress (
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    unit_id UUID NOT NULL REFERENCES learning_units(id) ON DELETE CASCADE,
    status TEXT NOT NULL DEFAULT 'locked' CHECK (status IN ('locked', 'available', 'completed')),
    score INTEGER NOT NULL DEFAULT 0 CHECK (score BETWEEN 0 AND 100),
    completed_at TIMESTAMPTZ,
    PRIMARY KEY (user_id, unit_id)
);

CREATE TABLE IF NOT EXISTS topik_attempts (
    id UUID PRIMARY KEY,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    section TEXT NOT NULL CHECK (section IN ('listening', 'reading', 'writing')),
    topik_level SMALLINT NOT NULL CHECK (topik_level BETWEEN 1 AND 6),
    total_questions INTEGER NOT NULL CHECK (total_questions > 0),
    correct_count INTEGER NOT NULL CHECK (correct_count >= 0),
    duration_seconds INTEGER NOT NULL CHECK (duration_seconds >= 0),
    submitted_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_topik_attempts_user_submitted ON topik_attempts (user_id, submitted_at DESC);

-- +goose Down
DROP INDEX IF EXISTS idx_topik_attempts_user_submitted;
DROP TABLE IF EXISTS topik_attempts;
DROP TABLE IF EXISTS user_unit_progress;
DROP TABLE IF EXISTS learning_units;
