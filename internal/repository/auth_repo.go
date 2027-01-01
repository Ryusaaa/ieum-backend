package repository

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/Ryusaaa/ieum-backend/internal/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrEmailExists  = errors.New("email already registered")
	ErrNotFound     = errors.New("record not found")
	ErrTokenInvalid = errors.New("refresh token invalid or expired")
)

type UserRecord struct {
	ID           string
	Email        string
	PasswordHash string
}

type PostgresStore struct {
	pool *pgxpool.Pool
}

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore {
	return &PostgresStore{pool: pool}
}

func (s *PostgresStore) CreateUserWithProfile(
	ctx context.Context,
	user UserRecord,
	profile domain.Profile,
) (domain.Profile, error) {
	avatarJSON, err := json.Marshal(profile.AvatarConfig)
	if err != nil {
		return domain.Profile{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.Profile{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	_, err = tx.Exec(
		ctx,
		`INSERT INTO users (id, email, password_hash) VALUES ($1, $2, $3)`,
		user.ID,
		user.Email,
		user.PasswordHash,
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return domain.Profile{}, ErrEmailExists
		}
		return domain.Profile{}, err
	}

	_, err = tx.Exec(
		ctx,
		`INSERT INTO profiles (user_id, username, display_name, target_topik_level, preferred_language, avatar_config)
		 VALUES ($1, $2, $3, $4, $5, $6)`,
		profile.UserID,
		profile.Username,
		profile.DisplayName,
		profile.TargetTopikLevel,
		profile.PreferredLanguage,
		avatarJSON,
	)
	if err != nil {
		return domain.Profile{}, err
	}

	_, err = tx.Exec(ctx, `INSERT INTO profile_stats (user_id) VALUES ($1)`, profile.UserID)
	if err != nil {
		return domain.Profile{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.Profile{}, err
	}
	return s.GetProfile(ctx, profile.UserID)
}

func (s *PostgresStore) FindUserByEmail(ctx context.Context, email string) (UserRecord, error) {
	var u UserRecord
	err := s.pool.QueryRow(
		ctx,
		`SELECT id, email, COALESCE(password_hash, '') FROM users WHERE email = $1`,
		email,
	).Scan(&u.ID, &u.Email, &u.PasswordHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return UserRecord{}, ErrNotFound
	}
	return u, err
}

func (s *PostgresStore) GetProfile(ctx context.Context, userID string) (domain.Profile, error) {
	var p domain.Profile
	var avatarBytes []byte
	var lastStudy *time.Time
	err := s.pool.QueryRow(
		ctx,
		`SELECT p.user_id, COALESCE(p.username, p.user_id::TEXT), p.display_name, p.target_topik_level, p.preferred_language, p.avatar_config,
		        s.level, s.exp, s.streak_days, s.longest_streak_days, s.last_study_date
		 FROM profiles p
		 JOIN profile_stats s ON s.user_id = p.user_id
		 WHERE p.user_id = $1`,
		userID,
	).Scan(
		&p.UserID,
		&p.Username,
		&p.DisplayName,
		&p.TargetTopikLevel,
		&p.PreferredLanguage,
		&avatarBytes,
		&p.Stats.Level,
		&p.Stats.Exp,
		&p.Stats.StreakDays,
		&p.Stats.LongestStreakDays,
		&lastStudy,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Profile{}, ErrNotFound
	}
	if err != nil {
		return domain.Profile{}, err
	}
	if lastStudy != nil {
		formatted := lastStudy.Format("2006-01-02")
		p.Stats.LastStudyDate = &formatted
	}
	if err := json.Unmarshal(avatarBytes, &p.AvatarConfig); err != nil {
		return domain.Profile{}, err
	}
	return p, nil
}

func (s *PostgresStore) UpdateProfile(ctx context.Context, profile domain.Profile) (domain.Profile, error) {
	avatarJSON, err := json.Marshal(profile.AvatarConfig)
	if err != nil {
		return domain.Profile{}, err
	}
	tag, err := s.pool.Exec(
		ctx,
		`UPDATE profiles
		 SET display_name = $2,
		     target_topik_level = $3,
		     preferred_language = $4,
		     avatar_config = $5,
		     updated_at = NOW()
		 WHERE user_id = $1`,
		profile.UserID,
		profile.DisplayName,
		profile.TargetTopikLevel,
		profile.PreferredLanguage,
		avatarJSON,
	)
	if err != nil {
		return domain.Profile{}, err
	}
	if tag.RowsAffected() == 0 {
		return domain.Profile{}, ErrNotFound
	}
	return s.GetProfile(ctx, profile.UserID)
}

func (s *PostgresStore) SaveRefreshToken(
	ctx context.Context,
	id string,
	userID string,
	tokenHash string,
	expiresAt time.Time,
) error {
	_, err := s.pool.Exec(
		ctx,
		`INSERT INTO refresh_tokens (id, user_id, token_hash, expires_at) VALUES ($1, $2, $3, $4)`,
		id,
		userID,
		tokenHash,
		expiresAt,
	)
	return err
}

func (s *PostgresStore) RotateRefreshToken(
	ctx context.Context,
	oldHash string,
	newID string,
	newHash string,
	newExpiresAt time.Time,
	now time.Time,
) (string, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var userID string
	err = tx.QueryRow(
		ctx,
		`UPDATE refresh_tokens
		 SET revoked_at = $2
		 WHERE token_hash = $1 AND revoked_at IS NULL AND expires_at > $2
		 RETURNING user_id`,
		oldHash,
		now,
	).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrTokenInvalid
	}
	if err != nil {
		return "", err
	}

	if _, err := tx.Exec(
		ctx,
		`INSERT INTO refresh_tokens (id, user_id, token_hash, expires_at) VALUES ($1, $2, $3, $4)`,
		newID,
		userID,
		newHash,
		newExpiresAt,
	); err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return userID, nil
}

func (s *PostgresStore) RevokeRefreshToken(ctx context.Context, tokenHash string, now time.Time) error {
	_, err := s.pool.Exec(
		ctx,
		`UPDATE refresh_tokens SET revoked_at = $2 WHERE token_hash = $1 AND revoked_at IS NULL`,
		tokenHash,
		now,
	)
	return err
}
