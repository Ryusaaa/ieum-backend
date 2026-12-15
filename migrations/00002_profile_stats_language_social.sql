-- +goose Up
ALTER TABLE profiles
    ADD COLUMN IF NOT EXISTS preferred_language TEXT NOT NULL DEFAULT 'id'
    CHECK (preferred_language IN ('id', 'en', 'ko'));

CREATE TABLE IF NOT EXISTS profile_stats (
    user_id UUID PRIMARY KEY REFERENCES profiles(user_id) ON DELETE CASCADE,
    level INTEGER NOT NULL DEFAULT 1 CHECK (level >= 1),
    exp BIGINT NOT NULL DEFAULT 0 CHECK (exp >= 0),
    streak_days INTEGER NOT NULL DEFAULT 0 CHECK (streak_days >= 0),
    longest_streak_days INTEGER NOT NULL DEFAULT 0 CHECK (longest_streak_days >= 0),
    last_study_date DATE,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS friendships (
    id UUID PRIMARY KEY,
    requester_id UUID NOT NULL REFERENCES profiles(user_id) ON DELETE CASCADE,
    addressee_id UUID NOT NULL REFERENCES profiles(user_id) ON DELETE CASCADE,
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'accepted', 'blocked')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK (requester_id <> addressee_id),
    UNIQUE (requester_id, addressee_id)
);

CREATE INDEX IF NOT EXISTS idx_friendships_addressee_status ON friendships (addressee_id, status);
CREATE INDEX IF NOT EXISTS idx_friendships_requester_status ON friendships (requester_id, status);

CREATE TABLE IF NOT EXISTS feed_posts (
    id UUID PRIMARY KEY,
    author_id UUID NOT NULL REFERENCES profiles(user_id) ON DELETE CASCADE,
    post_type TEXT NOT NULL CHECK (post_type IN ('milestone', 'streak', 'note')),
    body TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_feed_posts_author_created ON feed_posts (author_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_feed_posts_created ON feed_posts (created_at DESC);

-- +goose Down
DROP INDEX IF EXISTS idx_feed_posts_created;
DROP INDEX IF EXISTS idx_feed_posts_author_created;
DROP TABLE IF EXISTS feed_posts;

DROP INDEX IF EXISTS idx_friendships_requester_status;
DROP INDEX IF EXISTS idx_friendships_addressee_status;
DROP TABLE IF EXISTS friendships;

DROP TABLE IF EXISTS profile_stats;

ALTER TABLE IF EXISTS profiles
    DROP COLUMN IF EXISTS preferred_language;
