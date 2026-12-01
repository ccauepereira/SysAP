package academy

import (
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

var errInvalidEvaluationOccurrence = errors.New("invalid evaluation occurrence")

// evaluationOccurrence identifies the occurrence independently of its time.
// The organization is supplied by the authenticated tenant context.
type evaluationOccurrence struct {
	groupID   uuid.UUID
	date      string
	sessionID uuid.UUID
}

func parseEvaluationOccurrence(value string) (evaluationOccurrence, error) {
	if strings.HasPrefix(value, "routine:") {
		parts := strings.Split(value, ":")
		if len(parts) != 3 {
			return evaluationOccurrence{}, errInvalidEvaluationOccurrence
		}
		group, err := uuid.Parse(parts[1])
		date, dateErr := time.Parse("2006-01-02", parts[2])
		if err != nil || group == uuid.Nil || group.String() != parts[1] || dateErr != nil || date.Format("2006-01-02") != parts[2] {
			return evaluationOccurrence{}, errInvalidEvaluationOccurrence
		}
		return evaluationOccurrence{groupID: group, date: parts[2]}, nil
	}
	id, err := uuid.Parse(value)
	if err != nil || id == uuid.Nil || id.String() != value {
		return evaluationOccurrence{}, errInvalidEvaluationOccurrence
	}
	return evaluationOccurrence{sessionID: id}, nil
}

// evaluationEligibility is evidence from the same organization, athlete and
// group. Intervals are half-open; incomplete or contradictory evidence fails.
type evaluationEligibility struct {
	linkStartedAt       time.Time
	linkEndedAt         *time.Time
	membershipCreatedAt time.Time
	membershipStatus    string
	membershipClosedAt  *time.Time
}

func (e evaluationEligibility) provesAt(start time.Time) bool {
	if start.IsZero() || e.linkStartedAt.IsZero() || e.membershipCreatedAt.IsZero() || start.Before(e.linkStartedAt) || start.Before(e.membershipCreatedAt) {
		return false
	}
	if e.linkEndedAt != nil && (e.linkEndedAt.Before(e.linkStartedAt) || !start.Before(*e.linkEndedAt)) {
		return false
	}
	if e.membershipClosedAt != nil {
		return !e.membershipClosedAt.Before(e.membershipCreatedAt) && start.Before(*e.membershipClosedAt)
	}
	return e.membershipStatus == "active"
}
