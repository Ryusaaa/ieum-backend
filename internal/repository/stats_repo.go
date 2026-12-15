package repository

import (
	"context"
	"time"

	"github.com/Ryusaaa/ieum-backend/internal/domain"
)

func (s *PostgresStore) GetStudySummary(ctx context.Context, userID string, now time.Time) (domain.StudySummary, error) {
	var summary domain.StudySummary
	err := s.pool.QueryRow(
		ctx,
		`SELECT level, exp, streak_days, longest_streak_days
		 FROM profile_stats WHERE user_id = $1`,
		userID,
	).Scan(&summary.Level, &summary.Exp, &summary.StreakDays, &summary.LongestStreakDays)
	if err != nil {
		return domain.StudySummary{}, err
	}

	err = s.pool.QueryRow(
		ctx,
		`SELECT COUNT(*),
		        COUNT(*) FILTER (WHERE due_at <= $2),
		        COUNT(*) FILTER (WHERE repetitions >= 2)
		 FROM srs_cards WHERE user_id = $1`,
		userID, now.UTC(),
	).Scan(&summary.TotalCards, &summary.DueCards, &summary.MasteredCards)
	if err != nil {
		return domain.StudySummary{}, err
	}

	err = s.pool.QueryRow(
		ctx,
		`SELECT COUNT(*),
		        COALESCE(ROUND(AVG((correct_count::DOUBLE PRECISION * 100.0) / total_questions))::INTEGER, 0)
		 FROM topik_attempts WHERE user_id = $1`,
		userID,
	).Scan(&summary.TopikAttempts, &summary.AvgTopikScore)
	if err != nil {
		return domain.StudySummary{}, err
	}

	summary.ReadinessPercent = domain.ComputeReadinessPercent(
		summary.MasteredCards,
		summary.TotalCards,
		summary.AvgTopikScore,
	)
	return summary, nil
}
