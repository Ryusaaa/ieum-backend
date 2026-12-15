-- +goose Up
ALTER TABLE profiles
    ADD COLUMN IF NOT EXISTS username TEXT;

UPDATE profiles p
SET username = LOWER(REGEXP_REPLACE(SPLIT_PART(u.email, '@', 1), '[^a-zA-Z0-9_]+', '_', 'g')) || '_' || LEFT(REPLACE(p.user_id::TEXT, '-', ''), 4)
FROM users u
WHERE u.id = p.user_id AND (p.username IS NULL OR p.username = '');

CREATE UNIQUE INDEX IF NOT EXISTS idx_profiles_username ON profiles (LOWER(username));

CREATE TABLE IF NOT EXISTS tutor_sandbox_configs (
    user_id UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    target_level SMALLINT NOT NULL DEFAULT 1 CHECK (target_level BETWEEN 1 AND 6),
    focus_skill TEXT NOT NULL DEFAULT 'general' CHECK (focus_skill IN ('general', 'reading', 'listening', 'writing', 'speaking', 'grammar')),
    teaching_style TEXT NOT NULL DEFAULT 'gentle' CHECK (teaching_style IN ('gentle', 'structured', 'exam_coach')),
    correction_level TEXT NOT NULL DEFAULT 'detailed' CHECK (correction_level IN ('light', 'detailed')),
    custom_prompt TEXT NOT NULL DEFAULT '',
    use_sandbox_mock BOOLEAN NOT NULL DEFAULT FALSE,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- +goose Down
DROP TABLE IF EXISTS tutor_sandbox_configs;
DROP INDEX IF EXISTS idx_profiles_username;
ALTER TABLE IF EXISTS profiles
    DROP COLUMN IF EXISTS username;
