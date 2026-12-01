package academy

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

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

var errAttendanceConflict = errors.New("attendance version conflict")
var errAttendanceUnresolved = errors.New("original occurrence cannot be established")
var errAttendanceFuture = errors.New("attendance occurrence has not started")

type attendanceHandler struct {
	pool    *database.Pool
	athlete bool
	open    bool
}

// NewAttendanceAdminHandler is deliberately not registered in the server.
// POST accepts one decision and expected_version (zero means not yet recorded).
func NewAttendanceAdminHandler(pool *database.Pool) http.Handler {
	return &attendanceHandler{pool: pool}
}

// NewAttendanceOpenHandler opens or reuses an occurrence without decisions.
func NewAttendanceOpenHandler(pool *database.Pool) http.Handler {
	return &attendanceHandler{pool: pool, open: true}
}

// NewAttendanceAthleteHandler lists only the current athlete's recorded decisions.
func NewAttendanceAthleteHandler(pool *database.Pool) http.Handler {
	return &attendanceHandler{pool: pool, athlete: true}
}

type attendanceInput struct {
	Occurrence      string           `json:"occurrence"`
	GroupID         uuid.UUID        `json:"training_group_id"`
	Date            string           `json:"session_date"`
	AthleteID       uuid.UUID        `json:"athlete_profile_id"`
	Status          AttendanceStatus `json:"status"`
	ExpectedVersion int64            `json:"expected_version"`
}

type attendanceResult struct {
	OccurrenceID  uuid.UUID        `json:"occurrence_id"`
	GroupID       uuid.UUID        `json:"training_group_id"`
	Date          string           `json:"session_date"`
	AthleteID     uuid.UUID        `json:"athlete_profile_id"`
	Status        AttendanceStatus `json:"status"`
	Version       int64            `json:"version"`
	OriginalStart time.Time        `json:"original_start"`
}

type attendanceRosterEntry struct {
	AthleteID uuid.UUID         `json:"athlete_profile_id"`
	Name      string            `json:"name"`
	Status    *AttendanceStatus `json:"status"`
	Version   *int64            `json:"version"`
}

type attendanceOpenResult struct {
	OccurrenceID  uuid.UUID               `json:"occurrence_id"`
	OriginalStart time.Time               `json:"original_start"`
	Roster        []attendanceRosterEntry `json:"roster"`
}

func (h *attendanceHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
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
	var input attendanceInput
	if !h.athlete && r.Method == http.MethodPost {
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		dec.DisallowUnknownFields()
		if dec.Decode(&input) != nil || dec.Decode(&struct{}{}) != io.EOF || input.GroupID == uuid.Nil || (h.open && (input.AthleteID != uuid.Nil || input.Status != "" || input.ExpectedVersion != 0)) || (!h.open && (input.AthleteID == uuid.Nil || !input.Status.valid() || input.ExpectedVersion < 0)) {
			writeError(w, r, http.StatusBadRequest, "invalid_request", "dados de frequência inválidos")
			return
		}
	} else if r.Method != http.MethodGet || h.open {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	ident := database.AuthenticatedContext{SubjectID: pgtype.UUID{Bytes: actor.SubjectID, Valid: true}, SessionID: pgtype.UUID{Bytes: actor.SessionID, Valid: true}}
	var output any
	err = authorization.WithMembershipContext(r.Context(), h.pool, ident, org, actor.ProfileID.String(), func(tx pgx.Tx, m authorization.Membership) error {
		if h.athlete {
			if m.Role != authorization.RoleAthlete {
				return errAccessDenied
			}
		} else {
			if m.Role != authorization.RoleOwner {
				return errAccessDenied
			}
			if identity.RequireAdministrativeAAL2(r.Context(), tx, actor, string(m.Role)) != nil {
				return errAccessDenied
			}
		}
		if r.Method == http.MethodGet {
			if !h.athlete && r.URL.Query().Get("occurrence_id") != "" {
				occurrenceID, e := uuid.Parse(r.URL.Query().Get("occurrence_id"))
				if e != nil || occurrenceID == uuid.Nil {
					return errAttendanceUnresolved
				}
				var exists bool
				if e = tx.QueryRow(r.Context(), `select exists(select 1 from app.attendance_occurrences where organization_id=$1 and id=$2)`, org, occurrenceID).Scan(&exists); e != nil {
					return e
				}
				if !exists {
					return pgx.ErrNoRows
				}
				items, e := attendanceRoster(r, tx, occurrenceID)
				if e != nil {
					return e
				}
				output = items
				return nil
			}
			items := []attendanceResult{}
			rows, e := tx.Query(r.Context(), `select o.id,o.training_group_id,o.session_date::text,r.athlete_profile_id,r.status,r.version,o.original_starts_at from app.attendance_records r join app.attendance_occurrences o on o.organization_id=r.organization_id and o.id=r.occurrence_id where r.organization_id=$1 and ($2::uuid is null or r.athlete_profile_id=$2) order by o.original_starts_at desc,o.id`, org, func() any {
				if h.athlete {
					return actor.ProfileID
				}
				return nil
			}())
			if e != nil {
				return e
			}
			defer rows.Close()
			for rows.Next() {
				var item attendanceResult
				if e = rows.Scan(&item.OccurrenceID, &item.GroupID, &item.Date, &item.AthleteID, &item.Status, &item.Version, &item.OriginalStart); e != nil {
					return e
				}
				items = append(items, item)
			}
			if e = rows.Err(); e != nil {
				return e
			}
			output = items
			return nil
		}
		if h.open {
			id, start, e := resolveAttendanceOccurrence(r, tx, org, input)
			if e != nil {
				return e
			}
			items, e := attendanceRoster(r, tx, id)
			if e != nil {
				return e
			}
			output = attendanceOpenResult{OccurrenceID: id, OriginalStart: start, Roster: items}
			return nil
		}
		result, e := writeAttendance(r, tx, org, actor, input)
		output = result
		return e
	})
	var dbErr *pgconn.PgError
	switch {
	case errors.Is(err, authorization.ErrUnauthorized), errors.Is(err, errAccessDenied):
		writeError(w, r, 403, "access_denied", "acesso não autorizado")
	case errors.Is(err, errAttendanceConflict), errors.Is(err, errAttendanceUnresolved):
		writeError(w, r, 409, "attendance_conflict", "frequência concorrente ou horário original não comprovado")
	case errors.Is(err, errAttendanceFuture):
		writeError(w, r, 409, "session_not_started", "chamada disponível somente após o início original do treino")
	case errors.As(err, &dbErr) && dbErr.Message == "attendance_not_eligible":
		writeError(w, r, 409, "athlete_not_eligible", "vínculo não comprovado no início original do treino")
	case errors.As(err, &dbErr) && dbErr.Message == "attendance_cancelled_session":
		writeError(w, r, 409, "session_cancelled", "treino cancelado não permite chamada")
	case errors.As(err, &dbErr) && dbErr.Message == "attendance_future_session":
		writeError(w, r, 409, "session_not_started", "chamada disponível somente após o início original do treino")
	case errors.As(err, &dbErr) && (dbErr.Code == "40P01" || dbErr.Code == "40001"):
		writeError(w, r, 409, "attendance_conflict", "outra operação alterou a chamada; atualize e tente novamente")
	case errors.Is(err, pgx.ErrNoRows):
		writeError(w, r, 404, "resource_not_found", "treino ou turma não encontrados")
	case err != nil:
		writeError(w, r, 500, "internal_error", "não foi possível consultar ou registrar frequência")
	default:
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(output)
	}
}

func attendanceRoster(r *http.Request, tx pgx.Tx, id uuid.UUID) ([]attendanceRosterEntry, error) {
	rows, err := tx.Query(r.Context(), `select athlete_profile_id,display_name,status,version from app.attendance_roster($1)`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []attendanceRosterEntry{}
	for rows.Next() {
		var item attendanceRosterEntry
		if err := rows.Scan(&item.AthleteID, &item.Name, &item.Status, &item.Version); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func resolveAttendanceOccurrence(r *http.Request, tx pgx.Tx, org string, input attendanceInput) (uuid.UUID, time.Time, error) {
	occ, err := parseAttendanceOccurrence(input.Occurrence)
	day, dateErr := time.Parse("2006-01-02", input.Date)
	if err != nil || dateErr != nil || day.Format("2006-01-02") != input.Date || (occ.sessionID == uuid.Nil && (occ.groupID != input.GroupID || occ.date != input.Date)) {
		return uuid.Nil, time.Time{}, errAttendanceUnresolved
	}
	// Extraordinary edits lock the session first. Match that order before
	// acquiring the group lock to avoid a session/group lock cycle.
	if occ.sessionID != uuid.Nil {
		var sessionID uuid.UUID
		if err = tx.QueryRow(r.Context(), `select id from app.training_sessions where organization_id=$1 and training_group_id=$2 and id=$3 and is_extraordinary=true for update`, org, input.GroupID, occ.sessionID).Scan(&sessionID); err != nil {
			return uuid.Nil, time.Time{}, err
		}
	}
	var groupStatus string
	if err = tx.QueryRow(r.Context(), `select status from app.training_groups where organization_id=$1 and id=$2 for update`, org, input.GroupID).Scan(&groupStatus); err != nil {
		return uuid.Nil, time.Time{}, err
	}
	var databaseNow time.Time
	if err = tx.QueryRow(r.Context(), `select statement_timestamp()`).Scan(&databaseNow); err != nil {
		return uuid.Nil, time.Time{}, err
	}
	var timezone string
	if err = tx.QueryRow(r.Context(), `select timezone from app.organizations where id=$1`, org).Scan(&timezone); err != nil {
		return uuid.Nil, time.Time{}, err
	}
	if timezone != "America/Fortaleza" {
		return uuid.Nil, time.Time{}, errAttendanceUnresolved
	}
	var occurrenceID uuid.UUID
	var originalStart time.Time
	var sessionID any
	if occ.sessionID != uuid.Nil {
		sessionID = occ.sessionID
	}
	err = tx.QueryRow(r.Context(), `select id,original_starts_at from app.attendance_occurrences where organization_id=$1 and training_group_id=$2 and session_date=$4 and (($3::uuid is null and extraordinary_session_id is null) or extraordinary_session_id=$3)`, org, input.GroupID, sessionID, day).Scan(&occurrenceID, &originalStart)
	if errors.Is(err, pgx.ErrNoRows) {
		if groupStatus != "active" {
			return uuid.Nil, time.Time{}, pgx.ErrNoRows
		}
		items, e := listSessionsTx(r.Context(), tx, org, []uuid.UUID{input.GroupID}, sessionWindow{from: day, to: day})
		if e != nil {
			return uuid.Nil, time.Time{}, e
		}
		var chosen *trainingSession
		for i := range items {
			item := &items[i]
			if item.ID == input.Occurrence {
				if chosen != nil {
					return uuid.Nil, time.Time{}, errAttendanceUnresolved
				}
				chosen = item
			}
		}
		if chosen == nil || chosen.Status != "confirmed" {
			return uuid.Nil, time.Time{}, errAttendanceUnresolved
		}
		if occ.sessionID != uuid.Nil {
			if !chosen.Extraordinary {
				return uuid.Nil, time.Time{}, errAttendanceUnresolved
			}
			var historical bool
			if e = tx.QueryRow(r.Context(), `select exists(select 1 from app.training_session_history where organization_id=$1 and training_session_id=$2)`, org, occ.sessionID).Scan(&historical); e != nil {
				return uuid.Nil, time.Time{}, e
			}
			if historical {
				return uuid.Nil, time.Time{}, errAttendanceUnresolved
			}
		} else if !chosen.Recurring || chosen.Extraordinary {
			return uuid.Nil, time.Time{}, errAttendanceUnresolved
		}
		originalStart, e = attendanceOriginalStart(input.Date, chosen.StartsAt)
		if e != nil {
			return uuid.Nil, time.Time{}, e
		}
		if originalStart.After(databaseNow) {
			return uuid.Nil, time.Time{}, errAttendanceFuture
		}
		end, e := attendanceOriginalStart(input.Date, chosen.EndsAt)
		if e != nil {
			return uuid.Nil, time.Time{}, e
		}
		err = tx.QueryRow(r.Context(), `insert into app.attendance_occurrences(organization_id,training_group_id,session_date,extraordinary_session_id,original_starts_at,original_ends_at,original_location) values($1,$2,$3,$4,$5,$6,nullif($7,'')) returning id`, org, input.GroupID, day, sessionID, originalStart, end, chosen.Location).Scan(&occurrenceID)
	}
	if err != nil {
		return uuid.Nil, time.Time{}, err
	}
	if originalStart.After(databaseNow) {
		return uuid.Nil, time.Time{}, errAttendanceFuture
	}
	return occurrenceID, originalStart, nil
}

func writeAttendance(r *http.Request, tx pgx.Tx, org string, actor auth.AuthenticatedContext, input attendanceInput) (attendanceResult, error) {
	var result attendanceResult
	occurrenceID, originalStart, err := resolveAttendanceOccurrence(r, tx, org, input)
	if err != nil {
		return result, err
	}
	var version int64
	if input.ExpectedVersion == 0 {
		err = tx.QueryRow(r.Context(), `insert into app.attendance_records(organization_id,occurrence_id,athlete_profile_id,status,version,updated_by_profile_id) values($1,$2,$3,$4,1,$5) on conflict do nothing returning version`, org, occurrenceID, input.AthleteID, input.Status, actor.ProfileID).Scan(&version)
	} else {
		err = tx.QueryRow(r.Context(), `update app.attendance_records set status=$4,version=version+1,updated_by_profile_id=$5,updated_at=now() where organization_id=$1 and occurrence_id=$2 and athlete_profile_id=$3 and version=$6 returning version`, org, occurrenceID, input.AthleteID, input.Status, actor.ProfileID, input.ExpectedVersion).Scan(&version)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return result, errAttendanceConflict
	}
	if err != nil {
		return result, err
	}
	return attendanceResult{occurrenceID, input.GroupID, input.Date, input.AthleteID, input.Status, version, originalStart}, nil
}
