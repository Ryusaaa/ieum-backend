package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

type fakePinger struct {
	err error
}

func (f fakePinger) Ping(_ context.Context) error {
	return f.err
}

func TestHealthEndpoint(t *testing.T) {
	tests := []struct {
		name           string
		pingErr        error
		wantStatus     int
		wantBodyStatus string
		wantDBState    string
	}{
		{
			name:           "returns ok when database is reachable",
			pingErr:        nil,
			wantStatus:     http.StatusOK,
			wantBodyStatus: "ok",
			wantDBState:    "connected",
		},
		{
			name:           "returns service unavailable when database ping fails",
			pingErr:        errors.New("connection refused"),
			wantStatus:     http.StatusServiceUnavailable,
			wantBodyStatus: "degraded",
			wantDBState:    "unavailable",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			router := NewRouter(fakePinger{err: tc.pingErr}, nil, nil, nil, nil, nil, nil, "test-secret")
			req := httptest.NewRequest(http.MethodGet, "/v1/health", nil)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			var got healthResponse
			if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
				t.Fatalf("decode body: %v", err)
			}
			if got.Status != tc.wantBodyStatus || got.Database != tc.wantDBState {
				t.Fatalf("got %+v, want status=%s db=%s", got, tc.wantBodyStatus, tc.wantDBState)
			}
		})
	}
}
