package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Ryusaaa/ieum-backend/internal/auth"
	"github.com/Ryusaaa/ieum-backend/internal/domain"
	"github.com/Ryusaaa/ieum-backend/internal/repository"
)

var ErrInvalidVocabInput = errors.New("hangul and meaning are required")

type SRSStore interface {
	ListVocab(ctx context.Context, topikLevel int) ([]repository.VocabItem, error)
	CreateVocabAndCard(ctx context.Context, userID string, cardID string, item repository.VocabItem) (repository.VocabItem, error)
	ListDueCards(ctx context.Context, userID string, now time.Time) ([]repository.DueCard, error)
	ApplyReviewEvent(ctx context.Context, userID string, event repository.ReviewEvent, scheduler domain.Scheduler) (bool, error)
}

type SyncResult struct {
	AppliedCount int `json:"applied_count"`
	SkippedCount int `json:"skipped_count"`
}

type SRSService struct {
	store     SRSStore
	scheduler domain.Scheduler
	now       func() time.Time
}

func NewSRSService(store SRSStore, scheduler domain.Scheduler) *SRSService {
	return &SRSService{store: store, scheduler: scheduler, now: time.Now}
}

func (s *SRSService) ListVocab(ctx context.Context, topikLevel int) ([]repository.VocabItem, error) {
	return s.store.ListVocab(ctx, topikLevel)
}

func (s *SRSService) CreateUserVocab(
	ctx context.Context,
	userID string,
	item repository.VocabItem,
) (repository.VocabItem, error) {
	if strings.TrimSpace(item.Hangul) == "" || (strings.TrimSpace(item.MeaningID) == "" && strings.TrimSpace(item.MeaningEN) == "") {
		return repository.VocabItem{}, ErrInvalidVocabInput
	}
	if item.TopikLevel < domain.MinTopikLevel || item.TopikLevel > domain.MaxTopikLevel {
		return repository.VocabItem{}, domain.ErrInvalidTopikLevel
	}
	vocabID, err := auth.NewUUID()
	if err != nil {
		return repository.VocabItem{}, err
	}
	cardID, err := auth.NewUUID()
	if err != nil {
		return repository.VocabItem{}, err
	}
	item.ID = vocabID
	if item.Category == "" {
		item.Category = "personal"
	}
	return s.store.CreateVocabAndCard(ctx, userID, cardID, item)
}

func (s *SRSService) ListDue(ctx context.Context, userID string) ([]repository.DueCard, error) {
	return s.store.ListDueCards(ctx, userID, s.now().UTC())
}

func (s *SRSService) SyncReviews(
	ctx context.Context,
	userID string,
	events []repository.ReviewEvent,
) (SyncResult, error) {
	var result SyncResult
	for _, ev := range events {
		applied, err := s.store.ApplyReviewEvent(ctx, userID, ev, s.scheduler)
		if err != nil {
			return result, err
		}
		if applied {
			result.AppliedCount++
		} else {
			result.SkippedCount++
		}
	}
	return result, nil
}
