package domain

import (
	"errors"
	"testing"
)

func TestValidateTopikAttempt(t *testing.T) {
	tests := []struct {
		name string
		in   TopikAttemptInput
		want error
	}{
		{
			"valid reading attempt",
			TopikAttemptInput{Section: "reading", TopikLevel: 1, TotalQuestions: 10, CorrectCount: 8, DurationSeconds: 120},
			nil,
		},
		{
			"invalid section",
			TopikAttemptInput{Section: "speaking", TopikLevel: 1, TotalQuestions: 10, CorrectCount: 5},
			ErrInvalidTopikSection,
		},
		{
			"correct exceeds total",
			TopikAttemptInput{Section: "listening", TopikLevel: 2, TotalQuestions: 5, CorrectCount: 6},
			ErrInvalidAttemptScore,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateTopikAttempt(tc.in)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
	if got := ScorePercent(8, 10); got != 80 {
		t.Fatalf("ScorePercent(8, 10) = %d, want 80", got)
	}
}
