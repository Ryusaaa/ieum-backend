package domain

import (
	"errors"
	"testing"
	"time"
)

func TestSM2Scheduler(t *testing.T) {
	scheduler := SM2Scheduler{}
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

	tests := []struct {
		name         string
		current      CardState
		grade        int
		wantReps     int
		wantInterval int
		wantMinEase  float64
		wantErr      error
	}{
		{
			name:         "first passing review sets 1 day",
			current:      CardState{EaseFactor: 2.5, IntervalDays: 0, Repetitions: 0},
			grade:        4,
			wantReps:     1,
			wantInterval: 1,
			wantMinEase:  2.5,
		},
		{
			name:         "second passing review sets 6 days",
			current:      CardState{EaseFactor: 2.5, IntervalDays: 1, Repetitions: 1},
			grade:        5,
			wantReps:     2,
			wantInterval: 6,
			wantMinEase:  2.6,
		},
		{
			name:         "third passing review multiplies by ease",
			current:      CardState{EaseFactor: 2.5, IntervalDays: 6, Repetitions: 2},
			grade:        4,
			wantReps:     3,
			wantInterval: 15,
			wantMinEase:  2.5,
		},
		{
			name:         "failing grade resets repetitions to 0 and interval to 1",
			current:      CardState{EaseFactor: 2.5, IntervalDays: 15, Repetitions: 3},
			grade:        2,
			wantReps:     0,
			wantInterval: 1,
			wantMinEase:  MinEaseFactor,
		},
		{
			name:    "rejects out of range grade",
			current: CardState{EaseFactor: 2.5},
			grade:   6,
			wantErr: ErrInvalidGrade,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			next, err := scheduler.Schedule(tc.current, tc.grade, now)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr != nil {
				return
			}
			if next.Repetitions != tc.wantReps || next.IntervalDays != tc.wantInterval {
				t.Fatalf("got reps=%d interval=%d, want reps=%d interval=%d",
					next.Repetitions, next.IntervalDays, tc.wantReps, tc.wantInterval)
			}
			if next.EaseFactor < tc.wantMinEase {
				t.Fatalf("ease = %v, want >= %v", next.EaseFactor, tc.wantMinEase)
			}
		})
	}
}
