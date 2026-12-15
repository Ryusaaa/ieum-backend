package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Ryusaaa/ieum-backend/internal/auth"
	"github.com/Ryusaaa/ieum-backend/internal/domain"
	"github.com/Ryusaaa/ieum-backend/internal/repository"
	"github.com/Ryusaaa/ieum-backend/internal/service"
)

type memorySRSStore struct {
	vocab   []repository.VocabItem
	cards   map[string]repository.DueCard
	applied map[string]bool
}

func newMemorySRSStore() *memorySRSStore {
	return &memorySRSStore{
		cards:   make(map[string]repository.DueCard),
		applied: make(map[string]bool),
	}
}

func (m *memorySRSStore) ListVocab(_ context.Context, topikLevel int) ([]repository.VocabItem, error) {
	if topikLevel == 0 {
		return m.vocab, nil
	}
	out := make([]repository.VocabItem, 0)
	for _, v := range m.vocab {
		if v.TopikLevel == topikLevel {
			out = append(out, v)
		}
	}
	return out, nil
}

func (m *memorySRSStore) CreateVocabAndCard(
	_ context.Context,
	_ string,
	cardID string,
	item repository.VocabItem,
) (repository.VocabItem, error) {
	item.IsUserCreated = true
	m.vocab = append(m.vocab, item)
	m.cards[cardID] = repository.DueCard{
		CardID: cardID,
		Vocab:  item,
		State:  domain.CardState{EaseFactor: domain.DefaultEaseFactor, DueAt: time.Now().UTC()},
	}
	return item, nil
}

func (m *memorySRSStore) ListDueCards(_ context.Context, _ string, _ time.Time) ([]repository.DueCard, error) {
	out := make([]repository.DueCard, 0, len(m.cards))
	for _, c := range m.cards {
		out = append(out, c)
	}
	return out, nil
}

func (m *memorySRSStore) ApplyReviewEvent(
	_ context.Context,
	_ string,
	event repository.ReviewEvent,
	scheduler domain.Scheduler,
) (bool, error) {
	if m.applied[event.ClientEventID] {
		return false, nil
	}
	card, ok := m.cards[event.CardID]
	if !ok {
		return false, repository.ErrNotFound
	}
	next, err := scheduler.Schedule(card.State, event.Grade, event.ReviewedAt)
	if err != nil {
		return false, err
	}
	card.State = next
	m.cards[event.CardID] = card
	m.applied[event.ClientEventID] = true
	return true, nil
}

func TestSRSCreateAndIdempotentSync(t *testing.T) {
	store := newMemorySRSStore()
	srsSvc := service.NewSRSService(store, domain.SM2Scheduler{})
	secret := "srs-test-secret"
	router := NewRouter(fakePinger{}, nil, nil, NewSRSHandler(srsSvc), nil, nil, nil, secret)
	token, err := auth.SignAccessToken("user-1", secret, 15*time.Minute, time.Now())
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}

	createBody := `{"hangul":"이음","romanization":"ieum","meaning_id":"penghubung","meaning_en":"connection","topik_level":1}`
	createReq := httptest.NewRequest(http.MethodPost, "/v1/vocab", bytes.NewBufferString(createBody))
	createReq.Header.Set("Authorization", "Bearer "+token)
	createRec := httptest.NewRecorder()
	router.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create vocab status = %d, body=%s", createRec.Code, createRec.Body.String())
	}

	dueReq := httptest.NewRequest(http.MethodGet, "/v1/srs/due", nil)
	dueReq.Header.Set("Authorization", "Bearer "+token)
	dueRec := httptest.NewRecorder()
	router.ServeHTTP(dueRec, dueReq)
	var dueResp struct {
		Cards []repository.DueCard `json:"cards"`
	}
	_ = json.NewDecoder(dueRec.Body).Decode(&dueResp)
	if len(dueResp.Cards) != 1 {
		t.Fatalf("due cards = %d, want 1", len(dueResp.Cards))
	}

	syncPayload := `{"events":[{"client_event_id":"ev-1","card_id":"` + dueResp.Cards[0].CardID + `","grade":4,"reviewed_at":"2026-12-15T12:00:00Z"}]}`
	for i, wantApplied := range []int{1, 0} {
		syncReq := httptest.NewRequest(http.MethodPost, "/v1/srs/sync", bytes.NewBufferString(syncPayload))
		syncReq.Header.Set("Authorization", "Bearer "+token)
		syncRec := httptest.NewRecorder()
		router.ServeHTTP(syncRec, syncReq)
		if syncRec.Code != http.StatusOK {
			t.Fatalf("sync #%d status = %d", i, syncRec.Code)
		}
		var res service.SyncResult
		_ = json.NewDecoder(syncRec.Body).Decode(&res)
		if res.AppliedCount != wantApplied {
			t.Fatalf("sync #%d applied = %d, want %d", i, res.AppliedCount, wantApplied)
		}
	}
}
