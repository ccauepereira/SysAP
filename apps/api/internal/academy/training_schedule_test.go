package academy

import (
	"net/http/httptest"
	"testing"
)

func TestValidateSchedule(t *testing.T) {
	tests := []struct {
		name     string
		schedule []groupSchedule
		valid    bool
	}{
		{"valid distinct weekdays", []groupSchedule{{Weekday: 2, StartsAt: "18:00", EndsAt: "19:30"}, {Weekday: 4, StartsAt: "19:00", EndsAt: "20:30"}}, true},
		{"same day duplicated", []groupSchedule{{Weekday: 2, StartsAt: "18:00", EndsAt: "19:00"}, {Weekday: 2, StartsAt: "20:00", EndsAt: "21:00"}}, false},
		{"weekday out of range", []groupSchedule{{Weekday: 7, StartsAt: "18:00", EndsAt: "19:00"}}, false},
		{"invalid clock", []groupSchedule{{Weekday: 1, StartsAt: "25:00", EndsAt: "26:00"}}, false},
		{"end is not after start", []groupSchedule{{Weekday: 1, StartsAt: "19:00", EndsAt: "19:00"}}, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateSchedule(test.schedule)
			if (err == nil) != test.valid {
				t.Fatalf("valid=%v, err=%v", test.valid, err)
			}
		})
	}
}

func TestParseSessionWindow(t *testing.T) {
	tests := []struct {
		name, from, to string
		valid          bool
	}{
		{"93 inclusive dates", "2026-11-02", "2027-02-02", true},
		{"94 inclusive dates", "2026-11-02", "2027-02-03", false},
		{"reversed", "2026-11-03", "2026-11-02", false},
		{"invalid date", "2026-02-30", "2026-03-01", false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest("GET", "/?from="+test.from+"&to="+test.to, nil)
			_, err := parseSessionWindow(request)
			if (err == nil) != test.valid {
				t.Fatalf("valid=%v, err=%v", test.valid, err)
			}
		})
	}
}
