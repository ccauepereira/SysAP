package academy

import (
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

// AttendanceStatus is a recorded decision. An absent record means unrecorded;
// in particular it must not be interpreted as an absence.
type AttendanceStatus string

const (
	AttendancePresent AttendanceStatus = "present"
	AttendanceAbsent  AttendanceStatus = "absent"
	AttendanceExcused AttendanceStatus = "excused"
)

func (s AttendanceStatus) valid() bool {
	return s == AttendancePresent || s == AttendanceAbsent || s == AttendanceExcused
}

var errInvalidAttendanceOccurrence = errors.New("invalid attendance occurrence")

// attendanceOccurrence identifies a recurring occurrence by group and civil
// date, or an extraordinary occurrence by its immutable session UUID. The
// identifiers must never be derived from the mutable start time.
type attendanceOccurrence struct {
	groupID   uuid.UUID
	date      string
	sessionID uuid.UUID
}

func parseAttendanceOccurrence(value string) (attendanceOccurrence, error) {
	if strings.HasPrefix(value, "routine:") {
		parts := strings.Split(value, ":")
		if len(parts) != 3 {
			return attendanceOccurrence{}, errInvalidAttendanceOccurrence
		}
		group, err := uuid.Parse(parts[1])
		date, dateErr := time.Parse("2006-01-02", parts[2])
		if err != nil || group == uuid.Nil || dateErr != nil || date.Format("2006-01-02") != parts[2] || group.String() != parts[1] {
			return attendanceOccurrence{}, errInvalidAttendanceOccurrence
		}
		return attendanceOccurrence{groupID: group, date: parts[2]}, nil
	}
	id, err := uuid.Parse(value)
	if err != nil || id == uuid.Nil || id.String() != value {
		return attendanceOccurrence{}, errInvalidAttendanceOccurrence
	}
	return attendanceOccurrence{sessionID: id}, nil
}

// attendanceOriginalStart interprets a documented original civil start in
// Fortaleza. Callers must obtain that original time from trustworthy history;
// the current time of a rescheduled session is not sufficient evidence.
func attendanceOriginalStart(date, clock string) (time.Time, error) {
	location, err := time.LoadLocation("America/Fortaleza")
	if err != nil {
		return time.Time{}, err
	}
	value := date + " " + clock
	start, err := time.ParseInLocation("2006-01-02 15:04", value, location)
	if err != nil || start.Format("2006-01-02 15:04") != value {
		return time.Time{}, errInvalidAttendanceOccurrence
	}
	return start.UTC(), nil
}

// attendanceEligibility is a conservative proof of membership at the
// original start. A closed membership without closedAt is not evidence of an
// open-ended interval. Other states without a closure are also inconclusive.
// The caller must establish that all fields refer to the same tenant, athlete
// and group. Intervals are [start, end), including at transfers or closure.
type attendanceEligibility struct {
	linkStartedAt       time.Time
	linkEndedAt         *time.Time
	membershipCreatedAt time.Time
	membershipStatus    string
	membershipClosedAt  *time.Time
}

func (e attendanceEligibility) provesAt(originalStart time.Time) bool {
	if originalStart.IsZero() || e.linkStartedAt.IsZero() || e.membershipCreatedAt.IsZero() {
		return false
	}
	if originalStart.Before(e.linkStartedAt) || originalStart.Before(e.membershipCreatedAt) {
		return false
	}
	if e.linkEndedAt != nil && (e.linkEndedAt.Before(e.linkStartedAt) || !originalStart.Before(*e.linkEndedAt)) {
		return false
	}
	if e.membershipClosedAt != nil {
		return !e.membershipClosedAt.Before(e.membershipCreatedAt) && originalStart.Before(*e.membershipClosedAt)
	}
	return e.membershipStatus == "active"
}
