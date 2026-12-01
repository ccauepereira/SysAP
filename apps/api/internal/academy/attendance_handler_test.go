package academy

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestAttendanceUnrecordedIsNull(t *testing.T) {
	value, err := json.Marshal(attendanceRosterEntry{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(value), `"status":null`) || !strings.Contains(string(value), `"version":null`) {
		t.Fatalf("unrecorded attendance was not represented as null: %s", value)
	}
}

func TestAttendanceSessionChangeConflict(t *testing.T) {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPatch, "/", nil)
	(&trainingSessionsHandler{}).writeSessionMutation(w, r, trainingSession{}, &pgconn.PgError{Code: "P0001", Message: "attendance_history_locked"}, http.StatusOK)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "política de alteração histórica") {
		t.Fatalf("unexpected response %d: %s", w.Code, w.Body.String())
	}
}

func TestAttendanceScheduleChangeConflict(t *testing.T) {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPatch, "/", nil)
	(&trainingGroupsHandler{}).writeMutationResult(w, r, trainingGroup{}, &pgconn.PgError{Code: "P0001", Message: "attendance_history_locked"}, http.StatusOK)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "política de alteração histórica") {
		t.Fatalf("unexpected response %d: %s", w.Code, w.Body.String())
	}
}
