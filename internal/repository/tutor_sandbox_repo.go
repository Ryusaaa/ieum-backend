package repository

import (
	"context"
	"errors"

	"github.com/Ryusaaa/ieum-backend/internal/tutor"
	"github.com/jackc/pgx/v5"
)

func (s *PostgresStore) GetTutorSandbox(ctx context.Context, userID string) (tutor.SandboxConfig, error) {
	cfg := tutor.DefaultSandboxConfig()
	err := s.pool.QueryRow(
		ctx,
		`SELECT target_level, focus_skill, teaching_style, correction_level, custom_prompt, use_sandbox_mock
		 FROM tutor_sandbox_configs
		 WHERE user_id = $1`,
		userID,
	).Scan(
		&cfg.TargetLevel,
		&cfg.FocusSkill,
		&cfg.TeachingStyle,
		&cfg.CorrectionLevel,
		&cfg.CustomPrompt,
		&cfg.UseSandboxMock,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return tutor.DefaultSandboxConfig(), nil
	}
	if err != nil {
		return tutor.SandboxConfig{}, err
	}
	return cfg.Normalized(), nil
}

func (s *PostgresStore) UpsertTutorSandbox(
	ctx context.Context,
	userID string,
	raw tutor.SandboxConfig,
) (tutor.SandboxConfig, error) {
	cfg := raw.Normalized()
	_, err := s.pool.Exec(
		ctx,
		`INSERT INTO tutor_sandbox_configs (user_id, target_level, focus_skill, teaching_style, correction_level, custom_prompt, use_sandbox_mock, updated_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, NOW())
		 ON CONFLICT (user_id)
		 DO UPDATE SET
		     target_level = EXCLUDED.target_level,
		     focus_skill = EXCLUDED.focus_skill,
		     teaching_style = EXCLUDED.teaching_style,
		     correction_level = EXCLUDED.correction_level,
		     custom_prompt = EXCLUDED.custom_prompt,
		     use_sandbox_mock = EXCLUDED.use_sandbox_mock,
		     updated_at = NOW()`,
		userID,
		cfg.TargetLevel,
		cfg.FocusSkill,
		cfg.TeachingStyle,
		cfg.CorrectionLevel,
		cfg.CustomPrompt,
		cfg.UseSandboxMock,
	)
	if err != nil {
		return tutor.SandboxConfig{}, err
	}
	return cfg, nil
}
