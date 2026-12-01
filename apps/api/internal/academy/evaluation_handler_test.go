package academy

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestEvaluationInputGrades(t *testing.T) {
	missing := func(n int) []json.RawMessage {
		items := make([]json.RawMessage, n)
		for i := range items {
			items[i] = json.RawMessage("null")
		}
		return items
	}
	withFirst := func(value string) []json.RawMessage {
		items := missing(10)
		items[0] = json.RawMessage(value)
		return items
	}
	for _, tt := range []struct {
		name   string
		grades []json.RawMessage
		text   string
		valid  bool
	}{
		{"zero and absent", []json.RawMessage{json.RawMessage("0"), json.RawMessage("null"), json.RawMessage("10.0"), json.RawMessage("null"), json.RawMessage("null"), json.RawMessage("null"), json.RawMessage("null"), json.RawMessage("null"), json.RawMessage("null"), json.RawMessage("null")}, "Feedback", true},
		{"all absent", []json.RawMessage{json.RawMessage("null"), json.RawMessage("null"), json.RawMessage("null"), json.RawMessage("null"), json.RawMessage("null"), json.RawMessage("null"), json.RawMessage("null"), json.RawMessage("null"), json.RawMessage("null"), json.RawMessage("null")}, "", true},
		{"nine grades", missing(9), "", false},
		{"eleven grades", missing(11), "", false},
		{"missing grades", nil, "", false},
		{"extra precision", withFirst("4.50"), "", false},
		{"string", withFirst(`"4"`), "", false},
		{"long feedback", withFirst("4"), strings.Repeat("a", 4001), false},
		{"invalid UTF-8", withFirst("4"), string([]byte{0xff}), false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := (evaluationInput{Grades: tt.grades, Feedback: tt.text}).parsedGrades()
			if (err == nil) != tt.valid {
				t.Fatalf("got error %v", err)
			}
			if tt.name == "zero and absent" && (!got[0].Valid || got[0].Int16 != 0 || got[1].Valid || got[2].Int16 != 100) {
				t.Fatalf("incorrect grades: %#v", got)
			}
		})
	}
}

type evaluationRevisionFakeTx struct {
	pgx.Tx
	version   int64
	revisions []int64
}

type evaluationRevisionFakeRow struct {
	version int64
	err     error
}

func (r evaluationRevisionFakeRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	*dest[0].(*int64) = r.version
	return nil
}

func (tx *evaluationRevisionFakeTx) QueryRow(_ context.Context, _ string, args ...any) pgx.Row {
	if args[2].(int64) != tx.version {
		return evaluationRevisionFakeRow{err: pgx.ErrNoRows}
	}
	tx.version++
	return evaluationRevisionFakeRow{version: tx.version}
}

func (tx *evaluationRevisionFakeTx) Exec(_ context.Context, _ string, args ...any) (pgconn.CommandTag, error) {
	tx.revisions = append(tx.revisions, args[2].(int64))
	return pgconn.NewCommandTag("INSERT 0 1"), nil
}

func TestEvaluationRevisionRejectsStaleVersion(t *testing.T) {
	tx := &evaluationRevisionFakeTx{version: 1}
	id := uuid.MustParse("11111111-1111-4111-8111-111111111111")
	if err := reviseEvaluation(context.Background(), tx, id.String(), id, id, 1, []pgtype.Int2{{Valid: true}}, "first"); err != nil {
		t.Fatal(err)
	}
	if err := reviseEvaluation(context.Background(), tx, id.String(), id, id, 1, []pgtype.Int2{{Valid: true}}, "stale"); !errors.Is(err, errEvaluationConflict) {
		t.Fatalf("stale update: %v", err)
	}
	if tx.version != 2 || len(tx.revisions) != 1 || tx.revisions[0] != 2 {
		t.Fatalf("version=%d revisions=%v", tx.version, tx.revisions)
	}
}

func TestEvaluationSessionProof(t *testing.T) {
	group := uuid.MustParse("11111111-1111-4111-8111-111111111111")
	occ := evaluationOccurrence{groupID: group, date: "2026-11-02"}
	key := inOccurrenceKey(occ)
	for _, tt := range []struct {
		name  string
		items []trainingSession
		valid bool
	}{
		{"recurring occurrence", []trainingSession{{ID: key, Status: "confirmed"}}, true},
		{"cancelled", []trainingSession{{ID: key, Status: "cancelled"}}, false},
		{"changed override", []trainingSession{{ID: "22222222-2222-4222-8222-222222222222", Status: "changed"}}, false},
		{"missing", nil, false},
		{"ambiguous", []trainingSession{{ID: key, Status: "confirmed"}, {ID: key, Status: "confirmed"}}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := selectEvaluationSession(tt.items, occ)
			if (err == nil) != tt.valid {
				t.Fatalf("error %v", err)
			}
		})
	}
}

func TestEvaluationViewGrades(t *testing.T) {
	for _, tt := range []struct {
		name    string
		values  []pgtype.Int2
		average string
		class   string
	}{
		{"absent", []pgtype.Int2{{}}, "null", ""},
		{"zero", []pgtype.Int2{{Valid: true}}, "0.0", "red"},
		{"half up changes class", []pgtype.Int2{{Int16: 45, Valid: true}, {Int16: 46, Valid: true}}, "4.6", "yellow"},
		{"perfect", []pgtype.Int2{{Int16: 99, Valid: true}, {Int16: 100, Valid: true}}, "10.0", "special"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, mean, class := evaluationViewGrades(tt.values)
			if string(mean) != tt.average {
				t.Fatalf("average %s, want %s", mean, tt.average)
			}
			if (class == nil) != (tt.class == "") || class != nil && *class != tt.class {
				t.Fatalf("class %v, want %q", class, tt.class)
			}
		})
	}
}

func TestEvaluationHandlersRequireAuthentication(t *testing.T) {
	for _, handler := range []http.Handler{NewEvaluationsAdminHandler(nil), NewEvaluationsAthleteHandler(nil)} {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))
		if recorder.Code != http.StatusUnauthorized {
			t.Fatalf("got status %d", recorder.Code)
		}
	}
}

func TestEvaluationListOffset(t *testing.T) {
	for _, test := range []struct {
		query string
		want  int
		valid bool
	}{
		{"", 0, true}, {"?offset=20", 20, true}, {"?offset=0", 0, true},
		{"?athlete_id=other", 0, false}, {"?offset=-1", 0, false}, {"?offset=01", 0, false},
		{"?offset=1&offset=2", 0, false}, {"?offset=1000001", 0, false},
	} {
		offset, err := evaluationListOffset(httptest.NewRequest(http.MethodGet, "/"+test.query, nil))
		if (err == nil) != test.valid || err == nil && offset != test.want {
			t.Errorf("query %s: offset=%d err=%v", test.query, offset, err)
		}
	}
}

type evaluationListFakeTx struct {
	pgx.Tx
	query string
	args  []any
	rows  *evaluationListFakeRows
}

func (tx *evaluationListFakeTx) Query(_ context.Context, query string, args ...any) (pgx.Rows, error) {
	tx.query, tx.args = query, args
	return tx.rows, nil
}

type evaluationListFakeRows struct {
	pgx.Rows
	remaining int
	closed    bool
	err       error
}

func (r *evaluationListFakeRows) Next() bool {
	if r.remaining == 0 {
		return false
	}
	r.remaining--
	return true
}
func (r *evaluationListFakeRows) Scan(dest ...any) error {
	*dest[0].(*uuid.UUID) = uuid.MustParse("11111111-1111-4111-8111-111111111111")
	*dest[1].(*string) = "2026-11-02"
	*dest[2].(*string) = "Turma fictícia"
	*dest[3].(*[]pgtype.Int2) = make([]pgtype.Int2, evaluationGradeCount)
	(*dest[3].(*[]pgtype.Int2))[0] = pgtype.Int2{Int16: 0, Valid: true}
	return nil
}
func (r *evaluationListFakeRows) Close()     { r.closed = true }
func (r *evaluationListFakeRows) Err() error { return r.err }

func TestEvaluationListUsesActorAndTenant(t *testing.T) {
	actor := uuid.MustParse("11111111-1111-4111-8111-111111111111")
	rows := &evaluationListFakeRows{remaining: 21}
	tx := &evaluationListFakeTx{rows: rows}
	result, err := listOwnEvaluations(context.Background(), tx, "tenant", actor, 20)
	if err != nil || len(result.Items) != 20 || !result.HasMore || !rows.closed {
		t.Fatalf("result=%+v err=%v closed=%v", result, err, rows.closed)
	}
	if !strings.Contains(tx.query, "e.organization_id=$1 and e.athlete_profile_id=$2") || tx.args[0] != "tenant" || tx.args[1] != actor || tx.args[2] != 21 || tx.args[3] != 20 {
		t.Fatalf("incorrect query context: %q %v", tx.query, tx.args)
	}
	if string(result.Items[0].Average) != "0.0" || result.Items[0].Class == nil || *result.Items[0].Class != "red" {
		t.Fatalf("incorrect average: %+v", result.Items[0])
	}
	emptyTx := &evaluationListFakeTx{rows: &evaluationListFakeRows{}}
	empty, err := listOwnEvaluations(context.Background(), emptyTx, "tenant", actor, 0)
	if err != nil || empty.Items == nil || len(empty.Items) != 0 || empty.HasMore {
		t.Fatalf("empty result=%+v err=%v", empty, err)
	}
}
