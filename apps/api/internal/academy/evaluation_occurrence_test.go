package academy

import (
	"testing"
	"time"
)

func TestEvaluationOccurrenceIdentity(t *testing.T) {
	for _, tt := range []struct {
		value string
		valid bool
	}{
		{"routine:11111111-1111-4111-8111-111111111111:2026-11-02", true},
		{"11111111-1111-4111-8111-111111111111", true},
		{"routine:11111111-1111-4111-8111-111111111111:2026-02-30", false},
		{"routine:11111111-1111-4111-8111-111111111111:2026-11-02:18:00", false},
		{"00000000-0000-0000-0000-000000000000", false},
		{"not-an-occurrence", false},
	} {
		_, err := parseEvaluationOccurrence(tt.value)
		if (err == nil) != tt.valid {
			t.Errorf("%q: error %v", tt.value, err)
		}
	}
}

func TestEvaluationEligibility(t *testing.T) {
	start := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	before, after := start.Add(-time.Hour), start.Add(time.Hour)
	for _, tt := range []struct {
		name string
		e    evaluationEligibility
		want bool
	}{
		{"active", evaluationEligibility{before, nil, before, "active", nil}, true},
		{"start inclusive", evaluationEligibility{start, nil, start, "active", nil}, true},
		{"link ended at start", evaluationEligibility{before, &start, before, "active", nil}, false},
		{"link ends later", evaluationEligibility{before, &after, before, "active", nil}, true},
		{"closed after", evaluationEligibility{before, nil, before, "closed", &after}, true},
		{"closed at start", evaluationEligibility{before, nil, before, "closed", &start}, false},
		{"closed without date", evaluationEligibility{before, nil, before, "closed", nil}, false},
		{"missing link start", evaluationEligibility{time.Time{}, nil, before, "active", nil}, false},
		{"membership starts later", evaluationEligibility{before, nil, after, "active", nil}, false},
		{"contradictory interval", evaluationEligibility{start, &before, before, "active", nil}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.e.provesAt(start); got != tt.want {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}
