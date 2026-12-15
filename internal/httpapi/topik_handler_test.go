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
)

type memoryTopikStore struct {
	attempts []domain.TopikAttemptInput
}

func (m *memoryTopikStore) ListLearningPath(_ context.Context, _ string) ([]repository.LearningUnitView, error) {
	return []repository.LearningUnitView{
		{ID: "u-1", TopikLevel: 1, UnitOrder: 1, Title: "Hangul Dasar", Topic: "hangul", Status: "available", Score: 0},
	}, nil
}

func (m *memoryTopikStore) RecordTopikAttempt(_ context.Context, _ string, _ string, in domain.TopikAttemptInput) error {
	m.attempts = append(m.attempts, in)
	return nil
}

func TestTopikAttemptSubmission(t *testing.T) {
	store := &memoryTopikStore{}
	secret := "topik-secret"
	router := NewRouter(fakePinger{}, nil, nil, nil, NewTopikHandler(store), nil, nil, secret)
	token, _ := auth.SignAccessToken("user-1", secret, 15*time.Minute, time.Now())

	body := `{"section":"reading","topik_level":1,"total_questions":4,"correct_count":3,"duration_seconds":95}`
	req := httptest.NewRequest(http.MethodPost, "/v1/topik/attempts", bytes.NewBufferString(body))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		ScorePercent int `json:"score_percent"`
	}
	_ = json.NewDecoder(rec.Body).Decode(&resp)
	if resp.ScorePercent != 75 {
		t.Fatalf("score_percent = %d, want 75", resp.ScorePercent)
	}
}
