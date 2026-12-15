package repository

import (
	"context"

	"github.com/Ryusaaa/ieum-backend/internal/domain"
)

type LearningUnitView struct {
	ID         string `json:"id"`
	TopikLevel int    `json:"topik_level"`
	UnitOrder  int    `json:"unit_order"`
	Title      string `json:"title"`
	Topic      string `json:"topic"`
	Status     string `json:"status"`
	Score      int    `json:"score"`
}

func (s *PostgresStore) ListLearningPath(ctx context.Context, userID string) ([]LearningUnitView, error) {
	rows, err := s.pool.Query(
		ctx,
		`SELECT u.id, u.topik_level, u.unit_order, u.title, u.topic,
		        COALESCE(p.status, 'available'), COALESCE(p.score, 0)
		 FROM learning_units u
		 LEFT JOIN user_unit_progress p ON p.unit_id = u.id AND p.user_id = $1
		 ORDER BY u.topik_level ASC, u.unit_order ASC`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	units := make([]LearningUnitView, 0)
	for rows.Next() {
		var u LearningUnitView
		if err := rows.Scan(&u.ID, &u.TopikLevel, &u.UnitOrder, &u.Title, &u.Topic, &u.Status, &u.Score); err != nil {
			return nil, err
		}
		units = append(units, u)
	}
	return units, rows.Err()
}

func (s *PostgresStore) RecordTopikAttempt(
	ctx context.Context,
	attemptID string,
	userID string,
	in domain.TopikAttemptInput,
) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(
		ctx,
		`INSERT INTO topik_attempts (id, user_id, section, topik_level, total_questions, correct_count, duration_seconds)
		 VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		attemptID, userID, in.Section, in.TopikLevel, in.TotalQuestions, in.CorrectCount, in.DurationSeconds,
	); err != nil {
		return err
	}

	expGain := in.CorrectCount * 15
	if expGain > 0 {
		if _, err := tx.Exec(
			ctx,
			`UPDATE profile_stats
			 SET exp = exp + $2,
			     level = GREATEST(1, ((exp + $2) / 100)::INTEGER + 1),
			     updated_at = NOW()
			 WHERE user_id = $1`,
			userID, expGain,
		); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
