package academy

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"
	"strings"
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

var errInvalidSession = errors.New("invalid training session")
var errSessionConflict = errors.New("training session conflict")

type trainingSession struct {
	ID            string    `json:"session_id"`
	GroupID       uuid.UUID `json:"training_group_id"`
	GroupName     string    `json:"training_group_name"`
	Date          string    `json:"session_date"`
	StartsAt      string    `json:"starts_at"`
	EndsAt        string    `json:"ends_at"`
	Location      string    `json:"location"`
	Status        string    `json:"status"`
	Reason        string    `json:"reason,omitempty"`
	Extraordinary bool      `json:"is_extraordinary"`
	Recurring     bool      `json:"is_recurring"`
}

type sessionWindow struct{ from, to time.Time }

func parseSessionWindow(r *http.Request) (sessionWindow, error) {
	from, errFrom := time.Parse("2006-01-02", r.URL.Query().Get("from"))
	to, errTo := time.Parse("2006-01-02", r.URL.Query().Get("to"))
	if errFrom != nil || errTo != nil || to.Before(from) || to.Sub(from) > 92*24*time.Hour {
		return sessionWindow{}, errInvalidSession
	}
	return sessionWindow{from: from, to: to}, nil
}

type groupSessionSource struct {
	id                    uuid.UUID
	name, location        string
	weekday               int
	start, end            string
	validFrom, validUntil time.Time
}

func listSessionsTx(ctx context.Context, tx pgx.Tx, organizationID string, groupIDs []uuid.UUID, window sessionWindow) ([]trainingSession, error) {
	if len(groupIDs) == 0 {
		return []trainingSession{}, nil
	}
	var timezone string
	if err := tx.QueryRow(ctx, `select timezone from app.organizations where id=$1`, organizationID).Scan(&timezone); err != nil {
		return nil, err
	}
	location, err := time.LoadLocation(timezone)
	if err != nil {
		return nil, err
	}
	type selectedGroup struct {
		id             uuid.UUID
		name, location string
		createdAt      time.Time
	}
	groups, err := tx.Query(ctx, `select g.id,g.name,coalesce(g.location,''),g.created_at from app.training_groups g where g.organization_id=$1 and g.status='active' and g.id=any($2::uuid[]) order by g.name`, organizationID, groupIDs)
	if err != nil {
		return nil, err
	}
	selected := make([]selectedGroup, 0)
	createdAtByGroup := make(map[uuid.UUID]time.Time)
	for groups.Next() {
		var group selectedGroup
		if err := groups.Scan(&group.id, &group.name, &group.location, &group.createdAt); err != nil {
			groups.Close()
			return nil, err
		}
		selected = append(selected, group)
		createdAtByGroup[group.id] = group.createdAt
	}
	if err := groups.Err(); err != nil {
		groups.Close()
		return nil, err
	}
	groups.Close()
	var sources []groupSessionSource
	validFromByGroup := make(map[uuid.UUID]time.Time, len(createdAtByGroup))
	for id, createdAt := range createdAtByGroup {
		validFromByGroup[id] = createdAt
	}
	historyRows, err := tx.Query(ctx, `select training_group_id,group_name,coalesce(location,''),schedule,changed_at from app.training_group_schedule_history where organization_id=$1 and training_group_id=any($2::uuid[]) order by training_group_id,changed_at,id`, organizationID, groupIDs)
	if err != nil {
		return nil, err
	}
	for historyRows.Next() {
		var groupID uuid.UUID
		var name, oldLocation string
		var rawSchedule []byte
		var validUntil time.Time
		if err := historyRows.Scan(&groupID, &name, &oldLocation, &rawSchedule, &validUntil); err != nil {
			historyRows.Close()
			return nil, err
		}
		var schedule []groupSchedule
		if err := json.Unmarshal(rawSchedule, &schedule); err != nil {
			historyRows.Close()
			return nil, err
		}
		if err := appendScheduleSources(&sources, groupID, name, oldLocation, schedule, validFromByGroup[groupID], validUntil); err != nil {
			historyRows.Close()
			return nil, err
		}
		validFromByGroup[groupID] = validUntil
	}
	if err := historyRows.Err(); err != nil {
		historyRows.Close()
		return nil, err
	}
	historyRows.Close()
	currentRows, err := tx.Query(ctx, `select training_group_id,weekday,to_char(starts_at,'HH24:MI'),to_char(ends_at,'HH24:MI') from app.training_group_schedules where organization_id=$1 and training_group_id=any($2::uuid[]) order by training_group_id,weekday`, organizationID, groupIDs)
	if err != nil {
		return nil, err
	}
	currentSchedules := make(map[uuid.UUID][]groupSchedule, len(selected))
	for currentRows.Next() {
		var groupID uuid.UUID
		var rule groupSchedule
		if err := currentRows.Scan(&groupID, &rule.Weekday, &rule.StartsAt, &rule.EndsAt); err != nil {
			currentRows.Close()
			return nil, err
		}
		currentSchedules[groupID] = append(currentSchedules[groupID], rule)
	}
	if err := currentRows.Err(); err != nil {
		currentRows.Close()
		return nil, err
	}
	currentRows.Close()
	for _, group := range selected {
		if err := appendScheduleSources(&sources, group.id, group.name, group.location, currentSchedules[group.id], validFromByGroup[group.id], time.Time{}); err != nil {
			return nil, err
		}
	}
	rows, err := tx.Query(ctx, `select s.id::text,s.training_group_id,g.name,s.session_date::text,to_char(s.starts_at,'HH24:MI'),to_char(s.ends_at,'HH24:MI'),coalesce(s.location,''),s.status,coalesce(s.reason,''),s.is_extraordinary from app.training_sessions s join app.training_groups g on g.id=s.training_group_id and g.organization_id=s.organization_id where s.organization_id=$1 and s.training_group_id=any($2::uuid[]) and s.session_date between $3 and $4 order by s.session_date,s.starts_at`, organizationID, groupIDs, window.from, window.to)
	if err != nil {
		return nil, err
	}
	items := make([]trainingSession, 0)
	occupied := map[string]bool{}
	for rows.Next() {
		var item trainingSession
		if err := rows.Scan(&item.ID, &item.GroupID, &item.GroupName, &item.Date, &item.StartsAt, &item.EndsAt, &item.Location, &item.Status, &item.Reason, &item.Extraordinary); err != nil {
			rows.Close()
			return nil, err
		}
		if !item.Extraordinary {
			item.Recurring = true
			occupied[item.GroupID.String()+":"+item.Date] = true
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	for date := window.from; !date.After(window.to); date = date.AddDate(0, 0, 1) {
		for _, source := range sources {
			if int(date.Weekday()) != source.weekday || occupied[source.id.String()+":"+date.Format("2006-01-02")] {
				continue
			}
			start, err := time.Parse("15:04", source.start)
			if err != nil {
				return nil, err
			}
			occurrenceAt := time.Date(date.Year(), date.Month(), date.Day(), start.Hour(), start.Minute(), 0, 0, location)
			if occurrenceAt.Before(source.validFrom) || (!source.validUntil.IsZero() && !occurrenceAt.Before(source.validUntil)) {
				continue
			}
			items = append(items, trainingSession{ID: "routine:" + source.id.String() + ":" + date.Format("2006-01-02"), GroupID: source.id, GroupName: source.name, Date: date.Format("2006-01-02"), StartsAt: source.start, EndsAt: source.end, Location: source.location, Status: "confirmed", Recurring: true})
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Date != items[j].Date {
			return items[i].Date < items[j].Date
		}
		if items[i].StartsAt != items[j].StartsAt {
			return items[i].StartsAt < items[j].StartsAt
		}
		return items[i].GroupName < items[j].GroupName
	})
	return items, nil
}

func createAthleteTrainingNotices(ctx context.Context, tx pgx.Tx, organizationID string, sessionID string) error {
	_, err := tx.Exec(ctx, `select app.create_athlete_training_notices($1::uuid,$2::uuid)`, organizationID, sessionID)
	return err
}

func appendScheduleSources(sources *[]groupSessionSource, groupID uuid.UUID, name, location string, schedule []groupSchedule, validFrom, validUntil time.Time) error {
	for _, rule := range schedule {
		if rule.Weekday < 0 || rule.Weekday > 6 {
			return errInvalidSession
		}
		if _, err := time.Parse("15:04", rule.StartsAt); err != nil {
			return err
		}
		if _, err := time.Parse("15:04", rule.EndsAt); err != nil {
			return err
		}
		*sources = append(*sources, groupSessionSource{id: groupID, name: name, location: location, weekday: rule.Weekday, start: rule.StartsAt, end: rule.EndsAt, validFrom: validFrom, validUntil: validUntil})
	}
	return nil
}

type trainingSessionsHandler struct{ pool *database.Pool }

func NewTrainingSessionsHandler(pool *database.Pool) http.Handler {
	return &trainingSessionsHandler{pool: pool}
}

func (h *trainingSessionsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	actor, ok := auth.AuthenticatedContextFromContext(r.Context())
	if !ok {
		httpserver.WriteAuthenticationRequired(w, r.Context())
		return
	}
	org, err := tenant.ParseOrganizationHeader(r.Header)
	if err != nil || org != r.PathValue("organization_id") {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "invalid organization context")
		return
	}
	switch r.Method {
	case http.MethodGet:
		h.list(w, r, actor, org)
	case http.MethodPost:
		h.createExtraordinary(w, r, actor, org)
	case http.MethodPatch:
		if r.PathValue("session_id") != "" {
			h.updateExtraordinary(w, r, actor, org)
		} else {
			h.changeOccurrence(w, r, actor, org)
		}
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (h *trainingSessionsHandler) updateExtraordinary(w http.ResponseWriter, r *http.Request, actor auth.AuthenticatedContext, org string) {
	var q sessionMutation
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	if d.Decode(&q) != nil || d.Decode(&struct{}{}) != io.EOF {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	id, idErr := uuid.Parse(r.PathValue("session_id"))
	date, dateErr := time.Parse("2006-01-02", q.Date)
	if idErr != nil || dateErr != nil || !validTimes(q.StartsAt, q.EndsAt) || len(strings.TrimSpace(q.Location)) > 200 || strings.TrimSpace(q.Reason) == "" || (q.Status != "changed" && q.Status != "cancelled") {
		writeError(w, r, http.StatusUnprocessableEntity, "validation_failed", "informe data, horários e motivo válidos")
		return
	}
	var item trainingSession
	err := h.authorizeOwner(r.Context(), actor, org, func(tx pgx.Tx) error {
		if _, e := tx.Exec(r.Context(), `select s.id from app.training_sessions s where s.id=$1 and s.organization_id=$2 and s.is_extraordinary=true for update`, id, org); e != nil {
			return e
		}
		if _, e := tx.Exec(r.Context(), `insert into app.training_session_history(organization_id,training_session_id,training_group_id,session_date,starts_at,ends_at,location,status,reason,is_extraordinary,changed_by_profile_id) select s.organization_id,s.id,s.training_group_id,s.session_date,s.starts_at,s.ends_at,s.location,s.status,s.reason,s.is_extraordinary,$3 from app.training_sessions s where s.id=$1 and s.organization_id=$2 and s.is_extraordinary=true`, id, org, actor.ProfileID); e != nil {
			return e
		}
		err := tx.QueryRow(r.Context(), `update app.training_sessions s set session_date=$3,starts_at=$4::time,ends_at=$5::time,location=nullif($6,''),status=$7,reason=$8,updated_by_profile_id=$9,updated_at=now() from app.training_groups g where s.id=$1 and s.organization_id=$2 and s.is_extraordinary=true and g.id=s.training_group_id and g.organization_id=s.organization_id returning s.id::text,s.training_group_id,g.name,s.session_date::text,to_char(s.starts_at,'HH24:MI'),to_char(s.ends_at,'HH24:MI'),coalesce(s.location,''),s.status,coalesce(s.reason,''),s.is_extraordinary`, id, org, date, q.StartsAt, q.EndsAt, strings.TrimSpace(q.Location), q.Status, strings.TrimSpace(q.Reason), actor.ProfileID).Scan(&item.ID, &item.GroupID, &item.GroupName, &item.Date, &item.StartsAt, &item.EndsAt, &item.Location, &item.Status, &item.Reason, &item.Extraordinary)
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				return errSessionConflict
			}
			return err
		}
		return createAthleteTrainingNotices(r.Context(), tx, org, item.ID)
	})
	h.writeSessionMutation(w, r, item, err, http.StatusOK)
}

func (h *trainingSessionsHandler) list(w http.ResponseWriter, r *http.Request, actor auth.AuthenticatedContext, org string) {
	window, err := parseSessionWindow(r)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "informe um período válido de até 93 dias")
		return
	}
	groupFilter := r.URL.Query().Get("training_group_id")
	var filter uuid.UUID
	if groupFilter != "" {
		filter, err = uuid.Parse(groupFilter)
		if err != nil {
			writeError(w, r, http.StatusBadRequest, "invalid_request", "invalid training group identifier")
			return
		}
	}
	var items []trainingSession
	identity := database.AuthenticatedContext{SubjectID: pgtype.UUID{Bytes: actor.SubjectID, Valid: true}, SessionID: pgtype.UUID{Bytes: actor.SessionID, Valid: true}}
	err = authorization.WithMembershipContext(r.Context(), h.pool, identity, org, actor.ProfileID.String(), func(tx pgx.Tx, m authorization.Membership) error {
		if m.Role != authorization.RoleOwner {
			return errAccessDenied
		}
		if _, e := tx.Exec(r.Context(), `select set_config('app.current_organization_id',$1,true)`, org); e != nil {
			return e
		}
		groupIDs := []uuid.UUID{}
		if filter != uuid.Nil {
			var id uuid.UUID
			if e := tx.QueryRow(r.Context(), `select id from app.training_groups where id=$1 and organization_id=$2 and status='active'`, filter, org).Scan(&id); e != nil {
				return e
			}
			groupIDs = append(groupIDs, id)
		} else {
			rows, e := tx.Query(r.Context(), `select id from app.training_groups where organization_id=$1 and status='active'`, org)
			if e != nil {
				return e
			}
			for rows.Next() {
				var id uuid.UUID
				if e := rows.Scan(&id); e != nil {
					rows.Close()
					return e
				}
				groupIDs = append(groupIDs, id)
			}
			if e := rows.Err(); e != nil {
				rows.Close()
				return e
			}
			rows.Close()
		}
		var e error
		items, e = listSessionsTx(r.Context(), tx, org, groupIDs, window)
		return e
	})
	if errors.Is(err, authorization.ErrUnauthorized) || errors.Is(err, errAccessDenied) {
		writeError(w, r, http.StatusForbidden, "access_denied", "access is denied")
		return
	}
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "internal_error", "an internal error occurred")
		return
	}
	_ = json.NewEncoder(w).Encode(struct {
		Items []trainingSession `json:"items"`
	}{items})
}

type sessionMutation struct {
	GroupID  string `json:"training_group_id"`
	Date     string `json:"session_date"`
	StartsAt string `json:"starts_at"`
	EndsAt   string `json:"ends_at"`
	Location string `json:"location"`
	Status   string `json:"status"`
	Reason   string `json:"reason"`
}

func validTimes(start, end string) bool {
	a, e1 := time.Parse("15:04", start)
	b, e2 := time.Parse("15:04", end)
	return e1 == nil && e2 == nil && a.Before(b)
}

func (h *trainingSessionsHandler) authorizeOwner(ctx context.Context, actor auth.AuthenticatedContext, org string, fn func(pgx.Tx) error) error {
	id := database.AuthenticatedContext{SubjectID: pgtype.UUID{Bytes: actor.SubjectID, Valid: true}, SessionID: pgtype.UUID{Bytes: actor.SessionID, Valid: true}}
	return authorization.WithMembershipContext(ctx, h.pool, id, org, actor.ProfileID.String(), func(tx pgx.Tx, m authorization.Membership) error {
		if m.Role != authorization.RoleOwner {
			return errAccessDenied
		}
		if err := identity.RequireAdministrativeAAL2(ctx, tx, actor, string(m.Role)); err != nil {
			return errAccessDenied
		}
		if _, err := tx.Exec(ctx, `select set_config('app.current_organization_id',$1,true)`, org); err != nil {
			return err
		}
		return fn(tx)
	})
}

func (h *trainingSessionsHandler) createExtraordinary(w http.ResponseWriter, r *http.Request, actor auth.AuthenticatedContext, org string) {
	var q sessionMutation
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	if d.Decode(&q) != nil || d.Decode(&struct{}{}) != io.EOF {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	group, err := uuid.Parse(q.GroupID)
	date, dateErr := time.Parse("2006-01-02", q.Date)
	if err != nil || dateErr != nil || !validTimes(q.StartsAt, q.EndsAt) || len(strings.TrimSpace(q.Location)) > 200 {
		writeError(w, r, http.StatusUnprocessableEntity, "validation_failed", "dados do treino inválidos")
		return
	}
	if q.Status == "" {
		q.Status = "confirmed"
	}
	if q.Status != "confirmed" && q.Status != "changed" && q.Status != "cancelled" {
		writeError(w, r, http.StatusUnprocessableEntity, "validation_failed", "situação inválida")
		return
	}
	if q.Status != "confirmed" && strings.TrimSpace(q.Reason) == "" {
		writeError(w, r, http.StatusUnprocessableEntity, "validation_failed", "informe o motivo da alteração ou cancelamento")
		return
	}
	var item trainingSession
	err = h.authorizeOwner(r.Context(), actor, org, func(tx pgx.Tx) error {
		var name string
		if e := tx.QueryRow(r.Context(), `select name from app.training_groups where id=$1 and organization_id=$2 and status='active'`, group, org).Scan(&name); e != nil {
			return e
		}
		e := tx.QueryRow(r.Context(), `insert into app.training_sessions(organization_id,training_group_id,session_date,starts_at,ends_at,location,status,reason,is_extraordinary,created_by_profile_id,updated_by_profile_id) values($1,$2,$3,$4::time,$5::time,nullif($6,''),$7,nullif($8,''),true,$9,$9) returning id::text`, org, group, date, q.StartsAt, q.EndsAt, strings.TrimSpace(q.Location), q.Status, strings.TrimSpace(q.Reason), actor.ProfileID).Scan(&item.ID)
		if e != nil {
			var p *pgconn.PgError
			if errors.As(e, &p) && p.Code == "23505" {
				return errSessionConflict
			}
			return e
		}
		item.GroupID = group
		item.GroupName = name
		item.Date = q.Date
		item.StartsAt = q.StartsAt
		item.EndsAt = q.EndsAt
		item.Location = strings.TrimSpace(q.Location)
		item.Status = q.Status
		item.Reason = strings.TrimSpace(q.Reason)
		item.Extraordinary = true
		if item.Status != "confirmed" {
			return createAthleteTrainingNotices(r.Context(), tx, org, item.ID)
		}
		return nil
	})
	h.writeSessionMutation(w, r, item, err, http.StatusCreated)
}

func (h *trainingSessionsHandler) changeOccurrence(w http.ResponseWriter, r *http.Request, actor auth.AuthenticatedContext, org string) {
	var q sessionMutation
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	if d.Decode(&q) != nil || d.Decode(&struct{}{}) != io.EOF {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	group, err := uuid.Parse(r.PathValue("training_group_id"))
	date, dateErr := time.Parse("2006-01-02", r.PathValue("session_date"))
	if err != nil || dateErr != nil || q.Date != date.Format("2006-01-02") || !validTimes(q.StartsAt, q.EndsAt) || len(strings.TrimSpace(q.Location)) > 200 || strings.TrimSpace(q.Reason) == "" {
		writeError(w, r, http.StatusUnprocessableEntity, "validation_failed", "informe horários, local e motivo válidos")
		return
	}
	if q.Status != "changed" && q.Status != "cancelled" {
		writeError(w, r, http.StatusUnprocessableEntity, "validation_failed", "a ocorrência deve ser alterada ou cancelada")
		return
	}
	var item trainingSession
	err = h.authorizeOwner(r.Context(), actor, org, func(tx pgx.Tx) error {
		var name string
		var location *string
		if e := tx.QueryRow(r.Context(), `select name,location from app.training_groups where id=$1 and organization_id=$2 and status='active' for update`, group, org).Scan(&name, &location); e != nil {
			return e
		}
		weekday := int(date.Weekday())
		if _, e := tx.Exec(r.Context(), `insert into app.training_session_history(organization_id,training_session_id,training_group_id,session_date,starts_at,ends_at,location,status,reason,is_extraordinary,changed_by_profile_id) select s.organization_id,s.id,s.training_group_id,s.session_date,s.starts_at,s.ends_at,s.location,s.status,s.reason,false,$4::uuid from app.training_sessions s where s.organization_id=$1 and s.training_group_id=$2 and s.session_date=$3 and s.is_extraordinary=false union all select $1::uuid,null::uuid,$2::uuid,$3::date,sch.starts_at,sch.ends_at,$5::text,'confirmed'::text,null::text,false,$4::uuid from app.training_group_schedules sch where sch.organization_id=$1 and sch.training_group_id=$2 and sch.weekday=$6 and not exists(select 1 from app.training_sessions s where s.organization_id=$1 and s.training_group_id=$2 and s.session_date=$3 and s.is_extraordinary=false)`, org, group, date, actor.ProfileID, location, weekday); e != nil {
			return e
		}
		var scheduled bool
		if e := tx.QueryRow(r.Context(), `select exists(select 1 from app.training_group_schedules where organization_id=$1 and training_group_id=$2 and weekday=$3) or exists(select 1 from app.training_sessions where organization_id=$1 and training_group_id=$2 and session_date=$4 and is_extraordinary=false)`, org, group, weekday, date).Scan(&scheduled); e != nil {
			return e
		}
		if !scheduled {
			return pgx.ErrNoRows
		}
		e := tx.QueryRow(r.Context(), `insert into app.training_sessions(organization_id,training_group_id,session_date,starts_at,ends_at,location,status,reason,is_extraordinary,created_by_profile_id,updated_by_profile_id) values($1,$2,$3,$4::time,$5::time,nullif($6,''),$7,$8,false,$9,$9) on conflict (organization_id,training_group_id,session_date) where is_extraordinary=false do update set starts_at=excluded.starts_at,ends_at=excluded.ends_at,location=excluded.location,status=excluded.status,reason=excluded.reason,updated_by_profile_id=excluded.updated_by_profile_id,updated_at=now() returning id::text`, org, group, date, q.StartsAt, q.EndsAt, strings.TrimSpace(q.Location), q.Status, strings.TrimSpace(q.Reason), actor.ProfileID).Scan(&item.ID)
		if e != nil {
			return e
		}
		item.GroupID = group
		item.GroupName = name
		item.Date = q.Date
		item.StartsAt = q.StartsAt
		item.EndsAt = q.EndsAt
		item.Location = strings.TrimSpace(q.Location)
		item.Status = q.Status
		item.Reason = strings.TrimSpace(q.Reason)
		item.Recurring = true
		return createAthleteTrainingNotices(r.Context(), tx, org, item.ID)
	})
	h.writeSessionMutation(w, r, item, err, http.StatusOK)
}

func (h *trainingSessionsHandler) writeSessionMutation(w http.ResponseWriter, r *http.Request, item trainingSession, err error, status int) {
	var dbErr *pgconn.PgError
	switch {
	case errors.Is(err, authorization.ErrUnauthorized), errors.Is(err, errAccessDenied):
		writeError(w, r, http.StatusForbidden, "access_denied", "acesso administrativo com MFA obrigatório")
	case errors.Is(err, pgx.ErrNoRows):
		writeError(w, r, http.StatusNotFound, "resource_not_found", "turma não encontrada")
	case errors.Is(err, errSessionConflict):
		writeError(w, r, http.StatusConflict, "resource_conflict", "já existe treino nesse horário")
	case errors.As(err, &dbErr) && dbErr.Message == "attendance_history_locked":
		writeError(w, r, http.StatusConflict, "attendance_history_locked", "treino possui chamada registrada; a política de alteração histórica ainda depende de decisão")
	case err != nil:
		writeError(w, r, http.StatusInternalServerError, "internal_error", "não foi possível salvar o treino")
	default:
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(item)
	}
}

// AthleteSessionsHandler always derives the permitted groups from the authenticated
// athlete's active membership; no athlete or group identifier is accepted from the client.
type athleteSessionsHandler struct{ pool *database.Pool }

func NewAthleteSessionsHandler(pool *database.Pool) http.Handler {
	return &athleteSessionsHandler{pool: pool}
}
func (h *athleteSessionsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	actor, ok := auth.AuthenticatedContextFromContext(r.Context())
	if !ok {
		httpserver.WriteAuthenticationRequired(w, r.Context())
		return
	}
	org, err := tenant.ParseOrganizationHeader(r.Header)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "invalid organization context")
		return
	}
	window, err := parseSessionWindow(r)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "informe um período válido de até 93 dias")
		return
	}
	var items []trainingSession
	id := database.AuthenticatedContext{SubjectID: pgtype.UUID{Bytes: actor.SubjectID, Valid: true}, SessionID: pgtype.UUID{Bytes: actor.SessionID, Valid: true}}
	err = authorization.WithMembershipContext(r.Context(), h.pool, id, org, actor.ProfileID.String(), func(tx pgx.Tx, m authorization.Membership) error {
		if m.Role != authorization.RoleAthlete {
			return errAccessDenied
		}
		if _, e := tx.Exec(r.Context(), `select set_config('app.current_organization_id',$1,true)`, org); e != nil {
			return e
		}
		rows, e := tx.Query(r.Context(), `select a.training_group_id from app.training_group_athletes a join app.training_groups g on g.id=a.training_group_id and g.organization_id=a.organization_id where a.organization_id=$1 and a.athlete_profile_id=$2 and a.ended_at is null and g.status='active'`, org, actor.ProfileID)
		if e != nil {
			return e
		}
		ids := []uuid.UUID{}
		for rows.Next() {
			var group uuid.UUID
			if e := rows.Scan(&group); e != nil {
				rows.Close()
				return e
			}
			ids = append(ids, group)
		}
		if e := rows.Err(); e != nil {
			rows.Close()
			return e
		}
		rows.Close()
		items, e = listSessionsTx(r.Context(), tx, org, ids, window)
		return e
	})
	if errors.Is(err, authorization.ErrUnauthorized) || errors.Is(err, errAccessDenied) {
		writeError(w, r, http.StatusForbidden, "access_denied", "access is denied")
		return
	}
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "service_unavailable", "não foi possível consultar sua agenda")
		return
	}
	_ = json.NewEncoder(w).Encode(struct {
		Items []trainingSession `json:"items"`
	}{items})
}

type athleteTrainingNotice struct {
	ID        uuid.UUID `json:"id"`
	GroupName string    `json:"training_group_name"`
	Date      string    `json:"session_date"`
	StartsAt  string    `json:"starts_at"`
	EndsAt    string    `json:"ends_at"`
	Location  string    `json:"location"`
	Status    string    `json:"status"`
	Reason    string    `json:"reason"`
	CreatedAt time.Time `json:"created_at"`
}

type athleteTrainingNoticesHandler struct{ pool *database.Pool }

func NewAthleteTrainingNoticesHandler(pool *database.Pool) http.Handler {
	return &athleteTrainingNoticesHandler{pool: pool}
}

func (h *athleteTrainingNoticesHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	actor, ok := auth.AuthenticatedContextFromContext(r.Context())
	if !ok {
		httpserver.WriteAuthenticationRequired(w, r.Context())
		return
	}
	org, err := tenant.ParseOrganizationHeader(r.Header)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "invalid organization context")
		return
	}
	items := make([]athleteTrainingNotice, 0)
	identity := database.AuthenticatedContext{SubjectID: pgtype.UUID{Bytes: actor.SubjectID, Valid: true}, SessionID: pgtype.UUID{Bytes: actor.SessionID, Valid: true}}
	err = authorization.WithMembershipContext(r.Context(), h.pool, identity, org, actor.ProfileID.String(), func(tx pgx.Tx, membership authorization.Membership) error {
		if membership.Role != authorization.RoleAthlete {
			return errAccessDenied
		}
		rows, err := tx.Query(r.Context(), `select n.id,g.name,s.session_date::text,to_char(s.starts_at,'HH24:MI'),to_char(s.ends_at,'HH24:MI'),coalesce(s.location,''),s.status,coalesce(s.reason,''),n.created_at from app.athlete_training_notices n join app.training_sessions s on s.id=n.training_session_id and s.organization_id=n.organization_id join app.training_groups g on g.id=s.training_group_id and g.organization_id=s.organization_id where n.organization_id=$1 and n.athlete_profile_id=$2 order by n.created_at desc limit 100`, org, actor.ProfileID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item athleteTrainingNotice
			if err := rows.Scan(&item.ID, &item.GroupName, &item.Date, &item.StartsAt, &item.EndsAt, &item.Location, &item.Status, &item.Reason, &item.CreatedAt); err != nil {
				return err
			}
			items = append(items, item)
		}
		return rows.Err()
	})
	if errors.Is(err, authorization.ErrUnauthorized) || errors.Is(err, errAccessDenied) {
		writeError(w, r, http.StatusForbidden, "access_denied", "acesso negado")
		return
	}
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "service_unavailable", "não foi possível consultar os avisos")
		return
	}
	_ = json.NewEncoder(w).Encode(struct {
		Items []athleteTrainingNotice `json:"items"`
	}{items})
}
