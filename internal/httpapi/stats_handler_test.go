package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Ryusaaa/ieum-backend/internal/auth"
	"github.com/Ryusaaa/ieum-backend/internal/domain"
)

type memoryStatsStore struct {
	summary domain.StudySummary
}

func (m memoryStatsStore) GetStudySummary(_ context.Context, _ string, _ time.Time) (domain.StudySummary, error) {
	return m.summary, nil
}

func TestStatsSummaryEndpoint(t *testing.T) {
	secret := "stats-secret"
	want := domain.StudySummary{
		Level:            3,
		Exp:              240,
		StreakDays:       5,
		TotalCards:       10,
		MasteredCards:    6,
		TopikAttempts:    2,
		AvgTopikScore:    80,
		ReadinessPercent: 70,
	}
	router := NewRouter(fakePinger{}, nil, nil, nil, nil, nil, NewStatsHandler(memoryStatsStore{summary: want}), secret)
	token, _ := auth.SignAccessToken("user-1", secret, 15*time.Minute, time.Now())

	req := httptest.NewRequest(http.MethodGet, "/v1/stats/summary", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var got domain.StudySummary
	_ = json.NewDecoder(rec.Body).Decode(&got)
	if got.ReadinessPercent != 70 || got.Level != 3 {
		t.Fatalf("got %+v, want readiness=70 level=3", got)
	}
}
