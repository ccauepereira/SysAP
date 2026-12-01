// Package academy implements the coach-facing academy workflows.
package academy

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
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

var errAccessDenied = errors.New("access denied")
var errGroupConflict = errors.New("training group already exists")
var errInvalidSchedule = errors.New("invalid weekly schedule")

type groupSchedule struct {
	Weekday  int    `json:"weekday"`
	StartsAt string `json:"starts_at"`
	EndsAt   string `json:"ends_at"`
}

type trainingGroup struct {
	ID       uuid.UUID       `json:"id"`
	Name     string          `json:"name"`
	Location string          `json:"location"`
	Status   string          `json:"status"`
	Schedule []groupSchedule `json:"schedule"`
}

type trainingGroupAthlete struct {
	ID               uuid.UUID `json:"athlete_id"`
	Name             string    `json:"name"`
	EnrollmentNumber string    `json:"enrollment_number"`
}

type groupService struct{ pool *database.Pool }

func validateSchedule(schedule []groupSchedule) error {
	if len(schedule) > 7 {
		return errInvalidSchedule
	}
	seen := map[int]bool{}
	for _, item := range schedule {
		if item.Weekday < 0 || item.Weekday > 6 || seen[item.Weekday] {
			return errInvalidSchedule
		}
		start, startErr := time.Parse("15:04", item.StartsAt)
		end, endErr := time.Parse("15:04", item.EndsAt)
		if startErr != nil || endErr != nil || !start.Before(end) {
			return errInvalidSchedule
		}
		seen[item.Weekday] = true
	}
	return nil
}

func (s groupService) create(ctx context.Context, actor auth.AuthenticatedContext, organizationID, name string) (trainingGroup, error) {
	return s.save(ctx, actor, organizationID, trainingGroup{Name: name}, false)
}

func (s groupService) createWithRoutine(ctx context.Context, actor auth.AuthenticatedContext, organizationID string, group trainingGroup) (trainingGroup, error) {
	if err := validateSchedule(group.Schedule); err != nil || len(group.Schedule) == 0 {
		return trainingGroup{}, errInvalidSchedule
	}
	return s.save(ctx, actor, organizationID, group, false)
}

func (s groupService) update(ctx context.Context, actor auth.AuthenticatedContext, organizationID string, id uuid.UUID, group trainingGroup) (trainingGroup, error) {
	if id == uuid.Nil || validateSchedule(group.Schedule) != nil {
		return trainingGroup{}, errInvalidSchedule
	}
	return s.save(ctx, actor, organizationID, group, true, id)
}

func (s groupService) save(ctx context.Context, actor auth.AuthenticatedContext, organizationID string, group trainingGroup, update bool, ids ...uuid.UUID) (trainingGroup, error) {
	group.Name = strings.TrimSpace(group.Name)
	group.Location = strings.TrimSpace(group.Location)
	if group.Name == "" || utf8.RuneCountInString(group.Name) > 120 || utf8.RuneCountInString(group.Location) > 200 {
		return trainingGroup{}, errInvalidSchedule
	}
	dbIdentity := database.AuthenticatedContext{SubjectID: pgtype.UUID{Bytes: actor.SubjectID, Valid: true}, SessionID: pgtype.UUID{Bytes: actor.SessionID, Valid: true}}
	err := authorization.WithMembershipContext(ctx, s.pool, dbIdentity, organizationID, actor.ProfileID.String(), func(tx pgx.Tx, membership authorization.Membership) error {
		if membership.Role != authorization.RoleOwner {
			return errAccessDenied
		}
		var active bool
		if err := tx.QueryRow(ctx, `select status = 'active' from app.organizations where id = $1`, organizationID).Scan(&active); err != nil {
			return err
		}
		if !active {
			return errAccessDenied
		}
		if err := identity.RequireAdministrativeAAL2(ctx, tx, actor, string(membership.Role)); err != nil {
			return errAccessDenied
		}
		if update {
			group.ID = ids[0]
			if _, err := tx.Exec(ctx, `insert into app.training_group_schedule_history(organization_id,training_group_id,group_name,location,schedule,changed_by_profile_id) select g.organization_id,g.id,g.name,g.location,coalesce((select jsonb_agg(jsonb_build_object('weekday',s.weekday,'starts_at',to_char(s.starts_at,'HH24:MI'),'ends_at',to_char(s.ends_at,'HH24:MI')) order by s.weekday) from app.training_group_schedules s where s.organization_id=g.organization_id and s.training_group_id=g.id),'[]'::jsonb),$3 from app.training_groups g where g.organization_id=$1 and g.id=$2 for update`, organizationID, group.ID, actor.ProfileID); err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, `update app.training_groups set name=$3, location=nullif($4,''), updated_at=now() where organization_id=$1 and id=$2 and status='active'`, organizationID, group.ID, group.Name, group.Location)
			if err != nil {
				return mapGroupWriteError(err)
			}
			if tag.RowsAffected() != 1 {
				return pgx.ErrNoRows
			}
			if _, err := tx.Exec(ctx, `delete from app.training_group_schedules where organization_id=$1 and training_group_id=$2`, organizationID, group.ID); err != nil {
				return err
			}
		} else if err := tx.QueryRow(ctx, `insert into app.training_groups (organization_id, name, location) values ($1,$2,nullif($3,'')) returning id`, organizationID, group.Name, group.Location).Scan(&group.ID); err != nil {
			return mapGroupWriteError(err)
		}
		for _, item := range group.Schedule {
			if _, err := tx.Exec(ctx, `insert into app.training_group_schedules (organization_id,training_group_id,weekday,starts_at,ends_at) values ($1,$2,$3,$4::time,$5::time)`, organizationID, group.ID, item.Weekday, item.StartsAt, item.EndsAt); err != nil {
				return mapGroupWriteError(err)
			}
		}
		return nil
	})
	if err == nil {
		group.Status = "active"
		group.Schedule = normalizeSchedule(group.Schedule)
	}
	return group, err
}

func mapGroupWriteError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return errGroupConflict
	}
	return err
}

func normalizeSchedule(schedule []groupSchedule) []groupSchedule {
	items := append([]groupSchedule(nil), schedule...)
	for i := range items {
		if len(items[i].StartsAt) == 5 {
			items[i].StartsAt += ":00"
		}
		if len(items[i].EndsAt) == 5 {
			items[i].EndsAt += ":00"
		}
	}
	return items
}

func (s groupService) list(ctx context.Context, actor auth.AuthenticatedContext, organizationID string, includeArchived bool) ([]trainingGroup, error) {
	items := make([]trainingGroup, 0)
	dbIdentity := database.AuthenticatedContext{SubjectID: pgtype.UUID{Bytes: actor.SubjectID, Valid: true}, SessionID: pgtype.UUID{Bytes: actor.SessionID, Valid: true}}
	err := authorization.WithMembershipContext(ctx, s.pool, dbIdentity, organizationID, actor.ProfileID.String(), func(tx pgx.Tx, membership authorization.Membership) error {
		if membership.Role != authorization.RoleOwner {
			return errAccessDenied
		}
		rows, err := tx.Query(ctx, `select g.id,g.name,coalesce(g.location,''),g.status,s.weekday,to_char(s.starts_at,'HH24:MI'),to_char(s.ends_at,'HH24:MI') from app.training_groups g left join app.training_group_schedules s on s.organization_id=g.organization_id and s.training_group_id=g.id where g.organization_id=$1 and ($2 or g.status='active') order by g.status,g.name,s.weekday`, organizationID, includeArchived)
		if err != nil {
			return err
		}
		defer rows.Close()
		indices := make(map[uuid.UUID]int)
		for rows.Next() {
			var item trainingGroup
			var status string
			var weekday *int
			var startsAt, endsAt *string
			if err := rows.Scan(&item.ID, &item.Name, &item.Location, &status, &weekday, &startsAt, &endsAt); err != nil {
				return err
			}
			index, exists := indices[item.ID]
			if !exists {
				item.Status = status
				item.Schedule = []groupSchedule{}
				items = append(items, item)
				index = len(items) - 1
				indices[item.ID] = index
			}
			if weekday != nil {
				items[index].Schedule = append(items[index].Schedule, groupSchedule{Weekday: *weekday, StartsAt: *startsAt, EndsAt: *endsAt})
			}
		}
		return rows.Err()
	})
	return items, err
}

func (s groupService) roster(ctx context.Context, actor auth.AuthenticatedContext, organizationID string, groupID uuid.UUID) ([]trainingGroupAthlete, error) {
	items := make([]trainingGroupAthlete, 0)
	dbIdentity := database.AuthenticatedContext{SubjectID: pgtype.UUID{Bytes: actor.SubjectID, Valid: true}, SessionID: pgtype.UUID{Bytes: actor.SessionID, Valid: true}}
	err := authorization.WithMembershipContext(ctx, s.pool, dbIdentity, organizationID, actor.ProfileID.String(), func(tx pgx.Tx, membership authorization.Membership) error {
		if membership.Role != authorization.RoleOwner {
			return errAccessDenied
		}
		if err := identity.RequireAdministrativeAAL2(ctx, tx, actor, string(membership.Role)); err != nil {
			return errAccessDenied
		}
		var exists bool
		if err := tx.QueryRow(ctx, `select exists(select 1 from app.training_groups where organization_id=$1 and id=$2)`, organizationID, groupID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return pgx.ErrNoRows
		}
		rows, err := tx.Query(ctx, `select ap.id,ap.display_name,ap.enrollment_number from app.athlete_profiles ap join app.organization_memberships m on m.organization_id=ap.organization_id and m.profile_id=ap.id and m.role='athlete' and m.status='active' join app.training_group_athletes ga on ga.athlete_profile_id=ap.id and ga.organization_id=ap.organization_id join app.training_groups g on g.id=ga.training_group_id and g.organization_id=ga.organization_id where ga.organization_id=$1 and ga.training_group_id=$2 and ga.ended_at is null and ap.status='activated' order by ap.display_name`, organizationID, groupID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item trainingGroupAthlete
			if err := rows.Scan(&item.ID, &item.Name, &item.EnrollmentNumber); err != nil {
				return err
			}
			items = append(items, item)
		}
		return rows.Err()
	})
	return items, err
}

func (s groupService) remove(ctx context.Context, actor auth.AuthenticatedContext, organizationID string, groupID uuid.UUID) (string, error) {
	dbIdentity := database.AuthenticatedContext{SubjectID: pgtype.UUID{Bytes: actor.SubjectID, Valid: true}, SessionID: pgtype.UUID{Bytes: actor.SessionID, Valid: true}}
	action := "deleted"
	err := authorization.WithMembershipContext(ctx, s.pool, dbIdentity, organizationID, actor.ProfileID.String(), func(tx pgx.Tx, membership authorization.Membership) error {
		if membership.Role != authorization.RoleOwner {
			return errAccessDenied
		}
		if err := identity.RequireAdministrativeAAL2(ctx, tx, actor, string(membership.Role)); err != nil {
			return errAccessDenied
		}
		var status string
		if err := tx.QueryRow(ctx, `select status from app.training_groups where organization_id=$1 and id=$2 for update`, organizationID, groupID).Scan(&status); err != nil {
			return err
		}
		if status != "active" {
			return pgx.ErrNoRows
		}
		var hasHistory bool
		if err := tx.QueryRow(ctx, `select
			exists(select 1 from app.training_group_athletes where organization_id=$1 and training_group_id=$2)
			or exists(select 1 from app.training_sessions where organization_id=$1 and training_group_id=$2)
			or exists(select 1 from app.training_group_schedule_history where organization_id=$1 and training_group_id=$2)
			or exists(select 1 from app.training_session_history where organization_id=$1 and training_group_id=$2)
			or exists(select 1 from app.attendance_occurrences where organization_id=$1 and training_group_id=$2)
			or exists(select 1 from app.general_notices where organization_id=$1 and training_group_id=$2)
			or exists(select 1 from app.general_notices_history where organization_id=$1 and training_group_id=$2)`, organizationID, groupID).Scan(&hasHistory); err != nil {
			return err
		}
		if hasHistory {
			tag, err := tx.Exec(ctx, `update app.training_groups set status='archived',updated_at=now() where organization_id=$1 and id=$2 and status='active'`, organizationID, groupID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return pgx.ErrNoRows
			}
			action = "archived"
			return nil
		}
		tag, err := tx.Exec(ctx, `delete from app.training_groups where organization_id=$1 and id=$2 and status='active'`, organizationID, groupID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return pgx.ErrNoRows
		}
		return nil
	})
	return action, err
}

type trainingGroupsHandler struct{ service groupService }

func NewTrainingGroupsHandler(pool *database.Pool) http.Handler {
	return &trainingGroupsHandler{service: groupService{pool: pool}}
}
func NewCreateTrainingGroupHandler(pool *database.Pool) http.Handler {
	return NewTrainingGroupsHandler(pool)
}

func (h *trainingGroupsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	actor, ok := auth.AuthenticatedContextFromContext(r.Context())
	if !ok {
		httpserver.WriteAuthenticationRequired(w, r.Context())
		return
	}
	organizationID, err := tenant.ParseOrganizationHeader(r.Header)
	if err != nil || organizationID != r.PathValue("organization_id") {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "invalid organization context")
		return
	}
	switch r.Method {
	case http.MethodGet:
		if r.PathValue("training_group_id") != "" {
			id, err := uuid.Parse(r.PathValue("training_group_id"))
			if err != nil {
				writeError(w, r, http.StatusBadRequest, "invalid_request", "invalid training group identifier")
				return
			}
			items, err := h.service.roster(r.Context(), actor, organizationID, id)
			if errors.Is(err, authorization.ErrUnauthorized) || errors.Is(err, errAccessDenied) {
				writeError(w, r, http.StatusForbidden, "access_denied", "acesso administrativo com MFA obrigatório")
				return
			}
			if errors.Is(err, pgx.ErrNoRows) {
				writeError(w, r, http.StatusNotFound, "resource_not_found", "turma não encontrada")
				return
			}
			if err != nil {
				writeError(w, r, http.StatusInternalServerError, "internal_error", "não foi possível consultar os atletas da turma")
				return
			}
			_ = json.NewEncoder(w).Encode(struct {
				Items []trainingGroupAthlete `json:"items"`
			}{items})
			return
		}
		items, err := h.service.list(r.Context(), actor, organizationID, r.URL.Query().Get("include_archived") == "true")
		if errors.Is(err, authorization.ErrUnauthorized) || errors.Is(err, errAccessDenied) {
			writeError(w, r, http.StatusForbidden, "access_denied", "access is denied")
			return
		}
		if err != nil {
			writeError(w, r, http.StatusInternalServerError, "internal_error", "an internal error occurred")
			return
		}
		_ = json.NewEncoder(w).Encode(struct {
			Items []trainingGroup `json:"items"`
		}{items})
	case http.MethodDelete:
		id, err := uuid.Parse(r.PathValue("training_group_id"))
		if err != nil {
			writeError(w, r, http.StatusBadRequest, "invalid_request", "invalid training group identifier")
			return
		}
		action, err := h.service.remove(r.Context(), actor, organizationID, id)
		switch {
		case errors.Is(err, authorization.ErrUnauthorized), errors.Is(err, errAccessDenied):
			writeError(w, r, http.StatusForbidden, "access_denied", "acesso administrativo com MFA obrigatório")
		case errors.Is(err, pgx.ErrNoRows):
			writeError(w, r, http.StatusNotFound, "resource_not_found", "turma não encontrada ou já arquivada")
		case err != nil:
			writeError(w, r, http.StatusInternalServerError, "internal_error", "não foi possível remover a turma")
		default:
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]string{"action": action})
		}
	case http.MethodPost, http.MethodPatch:
		var request trainingGroup
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&request) != nil || decoder.Decode(&struct{}{}) != io.EOF {
			writeError(w, r, http.StatusBadRequest, "invalid_request", "invalid request")
			return
		}
		if validateSchedule(request.Schedule) != nil || len(request.Schedule) == 0 {
			writeError(w, r, http.StatusUnprocessableEntity, "validation_failed", "informe dias e horários válidos")
			return
		}
		if r.Method == http.MethodPost {
			group, err := h.service.createWithRoutine(r.Context(), actor, organizationID, request)
			h.writeMutationResult(w, r, group, err, http.StatusCreated)
			return
		}
		id, err := uuid.Parse(r.PathValue("training_group_id"))
		if err != nil {
			writeError(w, r, http.StatusBadRequest, "invalid_request", "invalid training group identifier")
			return
		}
		group, err := h.service.update(r.Context(), actor, organizationID, id, request)
		h.writeMutationResult(w, r, group, err, http.StatusOK)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (h *trainingGroupsHandler) writeMutationResult(w http.ResponseWriter, r *http.Request, group trainingGroup, err error, successStatus int) {
	var dbErr *pgconn.PgError
	switch {
	case errors.Is(err, authorization.ErrUnauthorized), errors.Is(err, errAccessDenied):
		writeError(w, r, http.StatusForbidden, "access_denied", "access is denied")
	case errors.Is(err, pgx.ErrNoRows):
		writeError(w, r, http.StatusNotFound, "resource_not_found", "training group not found")
	case errors.Is(err, errGroupConflict):
		writeError(w, r, http.StatusConflict, "resource_conflict", "training group name already exists")
	case errors.Is(err, errInvalidSchedule):
		writeError(w, r, http.StatusUnprocessableEntity, "validation_failed", "weekly routine is invalid")
	case errors.As(err, &dbErr) && dbErr.Message == "attendance_history_locked":
		writeError(w, r, http.StatusConflict, "attendance_history_locked", "rotina possui chamada registrada; a política de alteração histórica ainda depende de decisão")
	case err != nil:
		writeError(w, r, http.StatusInternalServerError, "internal_error", "an internal error occurred")
	default:
		w.WriteHeader(successStatus)
		_ = json.NewEncoder(w).Encode(group)
	}
}

func writeError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": code, "message": message, "request_id": httpserver.RequestIDFromContext(r.Context())}})
}
