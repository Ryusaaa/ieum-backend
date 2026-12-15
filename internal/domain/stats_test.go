package domain

import "testing"

func TestComputeReadinessPercent(t *testing.T) {
	tests := []struct {
		name     string
		mastered int
		total    int
		avgScore int
		want     int
	}{
		{"zero cards and zero score", 0, 0, 0, 0},
		{"half mastered and 80 score", 5, 10, 80, 65},
		{"all mastered and 100 score", 10, 10, 100, 100},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ComputeReadinessPercent(tc.mastered, tc.total, tc.avgScore); got != tc.want {
				t.Fatalf("got %d, want %d", got, tc.want)
			}
		})
	}
}
