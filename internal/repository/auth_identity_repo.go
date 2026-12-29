package repository

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/Ryusaaa/ieum-backend/internal/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func (s *PostgresStore) FindUserByAuthIdentity(
	ctx context.Context,
	provider string,
	subject string,
) (UserRecord, error) {
	var u UserRecord
	err := s.pool.QueryRow(
		ctx,
		`SELECT u.id, u.email, COALESCE(u.password_hash, '')
		 FROM auth_identities ai
		 JOIN users u ON u.id = ai.user_id
		 WHERE ai.provider = $1 AND ai.subject = $2`,
		provider,
		subject,
	).Scan(&u.ID, &u.Email, &u.PasswordHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return UserRecord{}, ErrNotFound
	}
	return u, err
}

func (s *PostgresStore) LinkAuthIdentity(
	ctx context.Context,
	provider string,
	subject string,
	userID string,
) error {
	_, err := s.pool.Exec(
		ctx,
		`INSERT INTO auth_identities (provider, subject, user_id)
		 VALUES ($1, $2, $3::uuid)`,
		provider,
		subject,
		userID,
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return ErrEmailExists
		}
		return err
	}
	return nil
}

func (s *PostgresStore) CreateGoogleUserWithProfile(
	ctx context.Context,
	user UserRecord,
	profile domain.Profile,
	subject string,
) (domain.Profile, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.Profile{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	_, err = tx.Exec(
		ctx,
		`INSERT INTO users (id, email, password_hash) VALUES ($1, $2, NULL)`,
		user.ID,
		user.Email,
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return domain.Profile{}, ErrEmailExists
		}
		return domain.Profile{}, err
	}

	avatarJSON, err := json.Marshal(profile.AvatarConfig)
	if err != nil {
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

	if _, err := tx.Exec(ctx, `INSERT INTO profile_stats (user_id) VALUES ($1)`, profile.UserID); err != nil {
		return domain.Profile{}, err
	}

	if _, err := tx.Exec(
		ctx,
		`INSERT INTO auth_identities (provider, subject, user_id) VALUES ('google', $1, $2::uuid)`,
		subject,
		user.ID,
	); err != nil {
		return domain.Profile{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.Profile{}, err
	}
	return s.GetProfile(ctx, profile.UserID)
}
