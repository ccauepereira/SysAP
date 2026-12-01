package academy

import (
	"testing"
	"time"
)

func TestAttendanceDomainEligibility(t *testing.T) {
	start := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	before := start.Add(-time.Second)
	after := start.Add(time.Second)
	cases := []struct {
		name   string
		link   time.Time
		end    *time.Time
		member time.Time
		status string
		closed *time.Time
		want   bool
	}{
		{"active at start", start, nil, before, "active", nil, true},
		{"link begins later", after, nil, before, "active", nil, false},
		{"link ends at start", before, &start, before, "active", nil, false},
		{"link ends later", before, &after, before, "active", nil, true},
		{"membership begins later", before, nil, after, "active", nil, false},
		{"closed at start", before, nil, before, "closed", &start, false},
		{"closed later", before, nil, before, "closed", &after, true},
		{"closed without date", before, nil, before, "closed", nil, false},
		{"missing link date", time.Time{}, nil, before, "active", nil, false},
		{"inverted link", start, &before, before, "active", nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := (attendanceEligibility{tc.link, tc.end, tc.member, tc.status, tc.closed}).provesAt(start)
			if got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestAttendanceDomainOriginalStart(t *testing.T) {
	got, err := attendanceOriginalStart("2026-11-02", "09:30")
	if err != nil || !got.Equal(time.Date(2026, 11, 2, 12, 30, 0, 0, time.UTC)) {
		t.Fatalf("start = %v, error = %v", got, err)
	}
	for _, date := range []string{"2026-02-30", "2026-1-02", ""} {
		if _, err := attendanceOriginalStart(date, "09:30"); err == nil {
			t.Errorf("accepted %q", date)
		}
	}
}

func TestAttendanceDomainOccurrenceAndStatus(t *testing.T) {
	const id = "6d3320bc-2aa7-4e08-8d02-917a6520998a"
	for _, value := range []string{id, "routine:" + id + ":2026-11-02"} {
		if _, err := parseAttendanceOccurrence(value); err != nil {
			t.Errorf("%q: %v", value, err)
		}
	}
	for _, value := range []string{"", "routine:" + id + ":2026-02-30", "routine:" + id, "00000000-0000-0000-0000-000000000000"} {
		if _, err := parseAttendanceOccurrence(value); err == nil {
			t.Errorf("accepted %q", value)
		}
	}
	for _, status := range []AttendanceStatus{AttendancePresent, AttendanceAbsent, AttendanceExcused} {
		if !status.valid() {
			t.Errorf("rejected %q", status)
		}
	}
	if AttendanceStatus("").valid() {
		t.Fatal("unrecorded must not be a recorded status")
	}
}
