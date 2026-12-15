package repository

import (
	"context"
	"time"

	"github.com/Ryusaaa/ieum-backend/internal/domain"
	"github.com/jackc/pgx/v5"
)

type VocabItem struct {
	ID            string `json:"id"`
	Hangul        string `json:"hangul"`
	Romanization  string `json:"romanization"`
	MeaningID     string `json:"meaning_id"`
	MeaningEN     string `json:"meaning_en"`
	MeaningKO     string `json:"meaning_ko"`
	TopikLevel    int    `json:"topik_level"`
	Category      string `json:"category"`
	IsUserCreated bool   `json:"is_user_created"`
}

type DueCard struct {
	CardID string           `json:"card_id"`
	Vocab  VocabItem        `json:"vocab"`
	State  domain.CardState `json:"state"`
}

type ReviewEvent struct {
	ClientEventID string    `json:"client_event_id"`
	CardID        string    `json:"card_id"`
	Grade         int       `json:"grade"`
	ReviewedAt    time.Time `json:"reviewed_at"`
}

func (s *PostgresStore) ListVocab(ctx context.Context, topikLevel int) ([]VocabItem, error) {
	query := `SELECT id, hangul, romanization, meaning_id, meaning_en, meaning_ko, topik_level, category, is_user_created
	          FROM vocab_items`
	var rows pgx.Rows
	var err error
	if topikLevel > 0 {
		rows, err = s.pool.Query(ctx, query+` WHERE topik_level = $1 ORDER BY created_at ASC`, topikLevel)
	} else {
		rows, err = s.pool.Query(ctx, query+` ORDER BY topik_level ASC, created_at ASC`)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]VocabItem, 0)
	for rows.Next() {
		var item VocabItem
		if err := rows.Scan(
			&item.ID, &item.Hangul, &item.Romanization, &item.MeaningID,
			&item.MeaningEN, &item.MeaningKO, &item.TopikLevel, &item.Category, &item.IsUserCreated,
		); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *PostgresStore) CreateVocabAndCard(
	ctx context.Context,
	userID string,
	cardID string,
	item VocabItem,
) (VocabItem, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return VocabItem{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(
		ctx,
		`INSERT INTO vocab_items (id, hangul, romanization, meaning_id, meaning_en, meaning_ko, topik_level, category, is_user_created, created_by)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, TRUE, $9)`,
		item.ID, item.Hangul, item.Romanization, item.MeaningID,
		item.MeaningEN, item.MeaningKO, item.TopikLevel, item.Category, userID,
	); err != nil {
		return VocabItem{}, err
	}
	if _, err := tx.Exec(
		ctx,
		`INSERT INTO srs_cards (id, user_id, vocab_id) VALUES ($1, $2, $3)`,
		cardID, userID, item.ID,
	); err != nil {
		return VocabItem{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return VocabItem{}, err
	}
	item.IsUserCreated = true
	return item, nil
}

func (s *PostgresStore) ListDueCards(ctx context.Context, userID string, now time.Time) ([]DueCard, error) {
	rows, err := s.pool.Query(
		ctx,
		`SELECT c.id, c.ease_factor, c.interval_days, c.repetitions, c.due_at,
		        v.id, v.hangul, v.romanization, v.meaning_id, v.meaning_en, v.meaning_ko, v.topik_level, v.category, v.is_user_created
		 FROM srs_cards c
		 JOIN vocab_items v ON v.id = c.vocab_id
		 WHERE c.user_id = $1 AND c.due_at <= $2
		 ORDER BY c.due_at ASC`,
		userID, now,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	cards := make([]DueCard, 0)
	for rows.Next() {
		var card DueCard
		if err := rows.Scan(
			&card.CardID, &card.State.EaseFactor, &card.State.IntervalDays, &card.State.Repetitions, &card.State.DueAt,
			&card.Vocab.ID, &card.Vocab.Hangul, &card.Vocab.Romanization, &card.Vocab.MeaningID,
			&card.Vocab.MeaningEN, &card.Vocab.MeaningKO, &card.Vocab.TopikLevel, &card.Vocab.Category, &card.Vocab.IsUserCreated,
		); err != nil {
			return nil, err
		}
		cards = append(cards, card)
	}
	return cards, rows.Err()
}

func (s *PostgresStore) ApplyReviewEvent(
	ctx context.Context,
	userID string,
	event ReviewEvent,
	scheduler domain.Scheduler,
) (bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(
		ctx,
		`INSERT INTO srs_review_logs (client_event_id, user_id, card_id, grade, reviewed_at)
		 VALUES ($1, $2, $3, $4, $5)
		 ON CONFLICT (client_event_id) DO NOTHING`,
		event.ClientEventID, userID, event.CardID, event.Grade, event.ReviewedAt,
	)
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() == 0 {
		return false, tx.Commit(ctx)
	}

	var current domain.CardState
	err = tx.QueryRow(
		ctx,
		`SELECT ease_factor, interval_days, repetitions, due_at
		 FROM srs_cards
		 WHERE id = $1 AND user_id = $2
		 FOR UPDATE`,
		event.CardID, userID,
	).Scan(&current.EaseFactor, &current.IntervalDays, &current.Repetitions, &current.DueAt)
	if err != nil {
		return false, err
	}

	next, err := scheduler.Schedule(current, event.Grade, event.ReviewedAt)
	if err != nil {
		return false, err
	}
	if _, err := tx.Exec(
		ctx,
		`UPDATE srs_cards
		 SET ease_factor = $2, interval_days = $3, repetitions = $4, due_at = $5, updated_at = NOW()
		 WHERE id = $1`,
		event.CardID, next.EaseFactor, next.IntervalDays, next.Repetitions, next.DueAt,
	); err != nil {
		return false, err
	}

	expGain := 10
	if event.Grade < domain.PassingGrade {
		expGain = 2
	}
	if _, err := tx.Exec(
		ctx,
		`UPDATE profile_stats
		 SET exp = exp + $2,
		     level = GREATEST(1, ((exp + $2) / 100)::INTEGER + 1),
		     last_study_date = $3::DATE,
		     updated_at = NOW()
		 WHERE user_id = $1`,
		userID, expGain, event.ReviewedAt.UTC().Format("2006-01-02"),
	); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}
