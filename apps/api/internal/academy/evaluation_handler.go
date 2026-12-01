package academy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/ccauepereira/SysAP/apps/api/internal/identity"
	"github.com/ccauepereira/SysAP/apps/api/internal/platform/auth"
	"github.com/ccauepereira/SysAP/apps/api/internal/platform/authorization"
	"github.com/ccauepereira/SysAP/apps/api/internal/platform/database"
	"github.com/ccauepereira/SysAP/apps/api/internal/platform/httpserver"
	"github.com/ccauepereira/SysAP/apps/api/internal/platform/tenant"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

var errEvaluationInvalid = errors.New("invalid evaluation")
var errEvaluationConflict = errors.New("evaluation conflict")
var errEvaluationUnproven = errors.New("evaluation occurrence or eligibility cannot be proven")
var errEvaluationStoredGrades = errors.New("invalid stored evaluation grades")

type evaluationInput struct {
	OccurrenceID string            `json:"occurrence_id"`
	AthleteID    uuid.UUID         `json:"athlete_id"`
	Version      int64             `json:"version"`
	Grades       []json.RawMessage `json:"grades"`
	Feedback     string            `json:"feedback"`
}

func (in evaluationInput) parsedGrades() ([]pgtype.Int2, error) {
	if len(in.Grades) != evaluationGradeCount || !utf8.ValidString(in.Feedback) || utf8.RuneCountInString(in.Feedback) > 4000 {
		return nil, errEvaluationInvalid
	}
	result := make([]pgtype.Int2, len(in.Grades))
	for i, raw := range in.Grades {
		grade, err := parseEvaluationGradeJSON(raw)
		if err != nil {
			return nil, errEvaluationInvalid
		}
		if grade != nil {
			result[i] = pgtype.Int2{Int16: int16(grade.tenths), Valid: true}
		}
	}
	return result, nil
}

type evaluationView struct {
	ID           uuid.UUID         `json:"id"`
	AthleteID    uuid.UUID         `json:"athlete_id"`
	OccurrenceID string            `json:"occurrence_id"`
	Version      int64             `json:"version"`
	Grades       []json.RawMessage `json:"grades"`
	Average      json.RawMessage   `json:"average"`
	Class        *string           `json:"classification"`
	Feedback     string            `json:"feedback"`
	ChangedAt    time.Time         `json:"changed_at"`
}

func evaluationNumber(tenths int) json.RawMessage {
	return json.RawMessage(fmt.Sprintf("%d.%d", tenths/10, tenths%10))
}

func evaluationViewGrades(values []pgtype.Int2) ([]json.RawMessage, json.RawMessage, *string) {
	grades := make([]json.RawMessage, len(values))
	valid := make([]*evaluationGrade, len(values))
	for i, value := range values {
		grades[i] = json.RawMessage("null")
		if value.Valid {
			grade := evaluationGrade{tenths: int(value.Int16)}
			valid[i] = &grade
			grades[i] = evaluationNumber(grade.tenths)
		}
	}
	average := averageEvaluationGrades(valid)
	if average == nil {
		return grades, json.RawMessage("null"), nil
	}
	class := string(average.class())
	return grades, evaluationNumber(average.tenths), &class
}

type evaluationsHandler struct {
	pool    *database.Pool
	athlete bool
}

// NewEvaluationsAdminHandler handles POST, and GET/PUT with evaluation_id.
func NewEvaluationsAdminHandler(pool *database.Pool) http.Handler {
	return &evaluationsHandler{pool: pool}
}

// NewEvaluationsAthleteHandler handles collection and item GET for the current athlete only.
func NewEvaluationsAthleteHandler(pool *database.Pool) http.Handler {
	return &evaluationsHandler{pool: pool, athlete: true}
}

func (h *evaluationsHandler) withActor(ctx context.Context, actor auth.AuthenticatedContext, org string, fn func(pgx.Tx) error) error {
	id := database.AuthenticatedContext{SubjectID: pgtype.UUID{Bytes: actor.SubjectID, Valid: true}, SessionID: pgtype.UUID{Bytes: actor.SessionID, Valid: true}}
	return authorization.WithMembershipContext(ctx, h.pool, id, org, actor.ProfileID.String(), func(tx pgx.Tx, m authorization.Membership) error {
		if h.athlete {
			if m.Role != authorization.RoleAthlete {
				return errAccessDenied
			}
			var allowed bool
			if err := tx.QueryRow(ctx, `select app.evaluation_is_self($1)`, actor.ProfileID).Scan(&allowed); err != nil {
				return err
			}
			if !allowed {
				return errAccessDenied
			}
		} else {
			if m.Role != authorization.RoleOwner || identity.RequireAdministrativeAAL2(ctx, tx, actor, string(m.Role)) != nil {
				return errAccessDenied
			}
			var allowed bool
			if err := tx.QueryRow(ctx, `select app.evaluation_is_owner()`).Scan(&allowed); err != nil {
				return err
			}
			if !allowed {
				return errAccessDenied
			}
		}
		return fn(tx)
	})
}

func (h *evaluationsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	actor, ok := auth.AuthenticatedContextFromContext(r.Context())
	if !ok {
		httpserver.WriteAuthenticationRequired(w, r.Context())
		return
	}
	org, err := tenant.ParseOrganizationHeader(r.Header)
	if err != nil || (!h.athlete && org != r.PathValue("organization_id")) {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "invalid organization context")
		return
	}
	itemID := r.PathValue("evaluation_id")
	if !((r.Method == http.MethodGet && (itemID != "" || h.athlete)) || (!h.athlete && r.Method == http.MethodPost && itemID == "") || (!h.athlete && r.Method == http.MethodPut && itemID != "")) {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if h.athlete && r.Method == http.MethodGet && itemID == "" {
		offset, err := evaluationListOffset(r)
		if err != nil {
			writeError(w, r, http.StatusBadRequest, "invalid_request", "invalid pagination")
			return
		}
		var result evaluationList
		err = h.withActor(r.Context(), actor, org, func(tx pgx.Tx) error {
			var e error
			result, e = listOwnEvaluations(r.Context(), tx, org, actor.ProfileID, offset)
			return e
		})
		if err != nil {
			evaluationHTTPError(w, r, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(result)
		return
	}
	var id uuid.UUID
	if itemID != "" {
		id, err = uuid.Parse(itemID)
		if err != nil || id == uuid.Nil || id.String() != itemID {
			writeError(w, r, http.StatusBadRequest, "invalid_request", "invalid evaluation id")
			return
		}
	}
	var in evaluationInput
	var grades []pgtype.Int2
	if r.Method != http.MethodGet {
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 20000))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&in) != nil || decoder.Decode(&struct{}{}) != io.EOF {
			writeError(w, r, http.StatusBadRequest, "invalid_request", "invalid evaluation")
			return
		}
		grades, err = in.parsedGrades()
		if err != nil || (r.Method == http.MethodPost && (in.AthleteID == uuid.Nil || in.Version != 0 || in.OccurrenceID == "")) ||
			(r.Method == http.MethodPut && (in.Version < 1 || in.AthleteID != uuid.Nil || in.OccurrenceID != "")) {
			writeError(w, r, http.StatusBadRequest, "invalid_request", "invalid evaluation")
			return
		}
	}
	var view evaluationView
	err = h.withActor(r.Context(), actor, org, func(tx pgx.Tx) error {
		ctx := r.Context()
		if r.Method == http.MethodPost {
			var e error
			id, e = createEvaluation(ctx, tx, org, actor.ProfileID, in, grades)
			if e != nil {
				return e
			}
		} else if r.Method == http.MethodPut {
			if e := reviseEvaluation(ctx, tx, org, id, actor.ProfileID, in.Version, grades, in.Feedback); e != nil {
				return e
			}
		}
		var athlete any
		if h.athlete {
			athlete = actor.ProfileID
		}
		var e error
		view, e = readEvaluation(ctx, tx, org, id, athlete)
		return e
	})
	if err != nil {
		evaluationHTTPError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if r.Method == http.MethodPost {
		w.WriteHeader(http.StatusCreated)
	}
	_ = json.NewEncoder(w).Encode(view)
}

const evaluationListPageSize = 20

type evaluationSummary struct {
	ID                uuid.UUID       `json:"id"`
	SessionDate       string          `json:"session_date"`
	TrainingGroupName string          `json:"training_group_name"`
	Average           json.RawMessage `json:"average"`
	Class             *string         `json:"classification"`
}

type evaluationList struct {
	Items   []evaluationSummary `json:"items"`
	HasMore bool                `json:"has_more"`
}

func evaluationListOffset(r *http.Request) (int, error) {
	query := r.URL.Query()
	if len(query) == 0 {
		return 0, nil
	}
	values, ok := query["offset"]
	if len(query) != 1 || !ok || len(values) != 1 || values[0] == "" {
		return 0, errEvaluationInvalid
	}
	value, err := strconv.Atoi(values[0])
	if err != nil || value < 0 || value > 1000000 || strconv.Itoa(value) != values[0] {
		return 0, errEvaluationInvalid
	}
	return value, nil
}

// The tenant and athlete ID are derived only from the authenticated context.
func listOwnEvaluations(ctx context.Context, tx pgx.Tx, org string, athlete uuid.UUID, offset int) (evaluationList, error) {
	result := evaluationList{Items: make([]evaluationSummary, 0)}
	rows, err := tx.Query(ctx, `select e.id,o.session_date::text,g.name,r.grades_tenths
		from app.evaluations e
		join app.evaluation_occurrences o on o.organization_id=e.organization_id and o.id=e.occurrence_id
		join app.training_groups g on g.organization_id=o.organization_id and g.id=o.training_group_id
		join app.evaluation_revisions r on r.organization_id=e.organization_id and r.evaluation_id=e.id and r.version=e.version
		where e.organization_id=$1 and e.athlete_profile_id=$2
		order by o.session_date desc,o.original_starts_at desc,e.id desc limit $3 offset $4`, org, athlete, evaluationListPageSize+1, offset)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var item evaluationSummary
		var grades []pgtype.Int2
		if err := rows.Scan(&item.ID, &item.SessionDate, &item.TrainingGroupName, &grades); err != nil {
			return result, err
		}
		if len(grades) != evaluationGradeCount {
			return result, errEvaluationStoredGrades
		}
		if len(result.Items) == evaluationListPageSize {
			result.HasMore = true
			break
		}
		_, item.Average, item.Class = evaluationViewGrades(grades)
		result.Items = append(result.Items, item)
	}
	rows.Close()
	return result, rows.Err()
}

func evaluationHTTPError(w http.ResponseWriter, r *http.Request, err error) {
	var pgErr *pgconn.PgError
	switch {
	case errors.Is(err, errAccessDenied), errors.Is(err, authorization.ErrUnauthorized):
		writeError(w, r, http.StatusForbidden, "access_denied", "access denied")
	case errors.Is(err, errEvaluationInvalid), errors.Is(err, errInvalidEvaluationOccurrence):
		writeError(w, r, http.StatusBadRequest, "invalid_request", "invalid evaluation")
	case errors.Is(err, errEvaluationUnproven):
		writeError(w, r, http.StatusUnprocessableEntity, "eligibility_unproven", "occurrence or eligibility could not be proven")
	case errors.Is(err, errEvaluationConflict), errors.As(err, &pgErr) && pgErr.Code == "23505":
		writeError(w, r, http.StatusConflict, "evaluation_conflict", "evaluation already exists or version changed")
	case errors.Is(err, pgx.ErrNoRows):
		writeError(w, r, http.StatusNotFound, "not_found", "evaluation not found")
	default:
		writeError(w, r, http.StatusInternalServerError, "internal_error", "evaluation operation failed")
	}
}

func readEvaluation(ctx context.Context, tx pgx.Tx, org string, id uuid.UUID, athlete any) (evaluationView, error) {
	var view evaluationView
	var group uuid.UUID
	var date string
	var extraordinary *uuid.UUID
	var values []pgtype.Int2
	err := tx.QueryRow(ctx, `select e.id,e.athlete_profile_id,o.training_group_id,o.session_date::text,o.extraordinary_session_id,
		e.version,r.grades_tenths,r.feedback,r.changed_at from app.evaluations e
		join app.evaluation_occurrences o on o.organization_id=e.organization_id and o.id=e.occurrence_id
		join app.evaluation_revisions r on r.organization_id=e.organization_id and r.evaluation_id=e.id and r.version=e.version
		where e.organization_id=$1 and e.id=$2 and ($3::uuid is null or e.athlete_profile_id=$3)`, org, id, athlete).
		Scan(&view.ID, &view.AthleteID, &group, &date, &extraordinary, &view.Version, &values, &view.Feedback, &view.ChangedAt)
	if err != nil {
		return view, err
	}
	if len(values) != evaluationGradeCount {
		return view, errEvaluationStoredGrades
	}
	view.OccurrenceID = "routine:" + group.String() + ":" + date
	if extraordinary != nil {
		view.OccurrenceID = extraordinary.String()
	}
	view.Grades, view.Average, view.Class = evaluationViewGrades(values)
	return view, nil
}

func reviseEvaluation(ctx context.Context, tx pgx.Tx, org string, id, actor uuid.UUID, expected int64, grades []pgtype.Int2, feedback string) error {
	var next int64
	err := tx.QueryRow(ctx, `update app.evaluations set version=version+1 where organization_id=$1 and id=$2 and version=$3 returning version`, org, id, expected).Scan(&next)
	if errors.Is(err, pgx.ErrNoRows) {
		return errEvaluationConflict
	}
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `insert into app.evaluation_revisions(organization_id,evaluation_id,version,grades_tenths,feedback,changed_by_profile_id) values($1,$2,$3,$4,$5,$6)`, org, id, next, grades, feedback, actor)
	return err
}

func createEvaluation(ctx context.Context, tx pgx.Tx, org string, actor uuid.UUID, in evaluationInput, grades []pgtype.Int2) (uuid.UUID, error) {
	occ, err := parseEvaluationOccurrence(in.OccurrenceID)
	if err != nil {
		return uuid.Nil, err
	}
	if occ.sessionID != uuid.Nil {
		err = tx.QueryRow(ctx, `select training_group_id,session_date::text from app.training_sessions where organization_id=$1 and id=$2 and is_extraordinary`, org, occ.sessionID).Scan(&occ.groupID, &occ.date)
		if errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, errEvaluationUnproven
		}
		if err != nil {
			return uuid.Nil, err
		}
	}
	var group uuid.UUID
	err = tx.QueryRow(ctx, `select id from app.training_groups where organization_id=$1 and id=$2 and status='active' for update`, org, occ.groupID).Scan(&group)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, errEvaluationUnproven
	}
	if err != nil {
		return uuid.Nil, err
	}
	start, err := resolveEvaluationStart(ctx, tx, org, occ)
	if err != nil {
		return uuid.Nil, err
	}
	var eligible bool
	if err := tx.QueryRow(ctx, `select app.evaluation_eligible($1,$2,$3)`, group, in.AthleteID, start).Scan(&eligible); err != nil {
		return uuid.Nil, err
	}
	if !eligible {
		return uuid.Nil, errEvaluationUnproven
	}
	var extra any
	if occ.sessionID != uuid.Nil {
		extra = occ.sessionID
	}
	_, err = tx.Exec(ctx, `insert into app.evaluation_occurrences(organization_id,training_group_id,session_date,extraordinary_session_id,original_starts_at)
		values($1,$2,$3,$4,$5) on conflict do nothing`, org, group, occ.date, extra, start)
	if err != nil {
		return uuid.Nil, err
	}
	var occurrenceID uuid.UUID
	var savedStart time.Time
	err = tx.QueryRow(ctx, `select id,original_starts_at from app.evaluation_occurrences where organization_id=$1 and
		(($4::uuid is null and extraordinary_session_id is null and training_group_id=$2 and session_date=$3::date) or extraordinary_session_id=$4::uuid)`, org, group, occ.date, extra).Scan(&occurrenceID, &savedStart)
	if err != nil {
		return uuid.Nil, err
	}
	if !savedStart.Equal(start) {
		return uuid.Nil, errEvaluationUnproven
	}
	var id uuid.UUID
	err = tx.QueryRow(ctx, `insert into app.evaluations(organization_id,occurrence_id,athlete_profile_id) values($1,$2,$3) returning id`, org, occurrenceID, in.AthleteID).Scan(&id)
	if err != nil {
		return uuid.Nil, err
	}
	_, err = tx.Exec(ctx, `insert into app.evaluation_revisions(organization_id,evaluation_id,version,grades_tenths,feedback,changed_by_profile_id) values($1,$2,1,$3,$4,$5)`, org, id, grades, in.Feedback, actor)
	return id, err
}

func resolveEvaluationStart(ctx context.Context, tx pgx.Tx, org string, occ evaluationOccurrence) (time.Time, error) {
	var timezone string
	if err := tx.QueryRow(ctx, `select timezone from app.organizations where id=$1`, org).Scan(&timezone); err != nil {
		return time.Time{}, err
	}
	if timezone != "America/Fortaleza" {
		return time.Time{}, errEvaluationUnproven
	}
	date, err := time.Parse("2006-01-02", occ.date)
	if err != nil {
		return time.Time{}, errEvaluationUnproven
	}
	if occ.sessionID != uuid.Nil {
		var unchanged bool
		err = tx.QueryRow(ctx, `select status='confirmed' and created_at=updated_at and created_at <= (session_date + starts_at) at time zone 'America/Fortaleza'
			from app.training_sessions where organization_id=$1 and id=$2 and training_group_id=$3 and session_date=$4::date and is_extraordinary`, org, occ.sessionID, occ.groupID, occ.date).Scan(&unchanged)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && !unchanged {
			return time.Time{}, errEvaluationUnproven
		}
		if err != nil {
			return time.Time{}, err
		}
	}
	items, err := listSessionsTx(ctx, tx, org, []uuid.UUID{occ.groupID}, sessionWindow{from: date, to: date})
	if err != nil {
		return time.Time{}, err
	}
	match, err := selectEvaluationSession(items, occ)
	if err != nil {
		return time.Time{}, err
	}
	location, err := time.LoadLocation("America/Fortaleza")
	if err != nil {
		return time.Time{}, err
	}
	start, err := time.ParseInLocation("2006-01-02 15:04", occ.date+" "+match.StartsAt, location)
	if err != nil || start.After(time.Now()) {
		return time.Time{}, errEvaluationUnproven
	}
	return start.UTC(), nil
}

func selectEvaluationSession(items []trainingSession, occ evaluationOccurrence) (*trainingSession, error) {
	var match *trainingSession
	for i := range items {
		item := &items[i]
		if item.ID != inOccurrenceKey(occ) || item.Status != "confirmed" {
			continue
		}
		if match != nil {
			return nil, errEvaluationUnproven
		}
		match = item
	}
	if match == nil {
		return nil, errEvaluationUnproven
	}
	return match, nil
}

func inOccurrenceKey(occ evaluationOccurrence) string {
	if occ.sessionID != uuid.Nil {
		return occ.sessionID.String()
	}
	return "routine:" + occ.groupID.String() + ":" + occ.date
}
