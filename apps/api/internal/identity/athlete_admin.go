package identity

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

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

type athleteAdminHandler struct{ pool *database.Pool }

func NewAthleteAdminHandler(pool *database.Pool) http.Handler {
	return &athleteAdminHandler{pool: pool}
}

type athleteAdminRecord struct {
	ID             string                 `json:"athlete_id"`
	Name           string                 `json:"name"`
	Enrollment     string                 `json:"enrollment_number"`
	BirthDate      string                 `json:"birth_date"`
	Locality       string                 `json:"locality"`
	Position       string                 `json:"football_position"`
	GroupID        string                 `json:"training_group_id,omitempty"`
	GroupName      string                 `json:"training_group_name,omitempty"`
	TrainingGroups []athleteAdminGroup    `json:"training_groups"`
	Guardians      []athleteAdminGuardian `json:"guardians"`
}

type athleteAdminGroup struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type athleteAdminGuardian struct {
	LinkID             string     `json:"link_id"`
	ProfileID          string     `json:"profile_id"`
	AccessIdentifier   string     `json:"access_identifier"`
	Name               string     `json:"name"`
	Relationship       string     `json:"relationship_label"`
	AccountStatus      string     `json:"account_status"`
	LinkStatus         string     `json:"link_status"`
	IsLegalGuardian    bool       `json:"is_legal_guardian"`
	HasFinancialAccess bool       `json:"has_financial_access"`
	AuthorizedAt       time.Time  `json:"authorized_at"`
	ClosedAt           *time.Time `json:"closed_at,omitempty"`
}

type athleteRemovalResponse struct {
	Action string `json:"action"`
	Reason string `json:"reason"`
}

func (h *athleteAdminHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	actor, ok := auth.AuthenticatedContextFromContext(r.Context())
	if !ok {
		httpserver.WriteAuthenticationRequired(w, r.Context())
		return
	}
	org, err := tenant.ParseOrganizationHeader(r.Header)
	if err != nil || org != r.PathValue("organization_id") {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: errorDetail{Code: "invalid_request", Message: "invalid organization context", RequestID: httpserver.RequestIDFromContext(r.Context())}})
		return
	}
	athleteID, err := uuid.Parse(r.PathValue("athlete_profile_id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: errorDetail{Code: "invalid_request", Message: "invalid athlete identifier", RequestID: httpserver.RequestIDFromContext(r.Context())}})
		return
	}
	switch r.Method {
	case http.MethodGet:
		h.get(w, r, actor, org, athleteID)
	case http.MethodPatch:
		h.patch(w, r, actor, org, athleteID)
	case http.MethodDelete:
		h.remove(w, r, actor, org, athleteID)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (h *athleteAdminHandler) remove(w http.ResponseWriter, r *http.Request, actor auth.AuthenticatedContext, org string, id uuid.UUID) {
	var result athleteRemovalResponse
	err := h.withOwner(r, actor, org, func(tx pgx.Tx) error {
		return tx.QueryRow(r.Context(), `select action,reason from app.remove_athlete_safely($1,$2)`, org, id).Scan(&result.Action, &result.Reason)
	})
	if errors.Is(err, authorization.ErrUnauthorized) || errors.Is(err, errInvitationForbidden) {
		h.respond(w, r, err)
		return
	}
	var databaseError *pgconn.PgError
	if errors.As(err, &databaseError) && databaseError.Code == "42501" {
		h.respond(w, r, errInvitationForbidden)
		return
	}
	if errors.As(err, &databaseError) && databaseError.Code == "P0002" {
		h.respond(w, r, pgx.ErrNoRows)
		return
	}
	if errors.As(err, &databaseError) && databaseError.Code == "23514" && databaseError.Message == "athlete with financial records cannot be removed" {
		writeJSON(w, http.StatusConflict, errorResponse{Error: errorDetail{Code: "financial_history_blocks_removal", Message: "remoção indisponível enquanto houver registros financeiros", RequestID: httpserver.RequestIDFromContext(r.Context())}})
		return
	}
	if h.respond(w, r, err) {
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *athleteAdminHandler) withOwner(r *http.Request, actor auth.AuthenticatedContext, org string, fn func(pgx.Tx) error) error {
	id := database.AuthenticatedContext{SubjectID: pgtype.UUID{Bytes: actor.SubjectID, Valid: true}, SessionID: pgtype.UUID{Bytes: actor.SessionID, Valid: true}}
	return authorization.WithMembershipContext(r.Context(), h.pool, id, org, actor.ProfileID.String(), func(tx pgx.Tx, m authorization.Membership) error {
		if m.Role != authorization.RoleOwner {
			return errInvitationForbidden
		}
		if err := RequireAdministrativeAAL2(r.Context(), tx, actor, string(m.Role)); err != nil {
			return errMFARequired
		}
		if err := validateActiveInvitationOrganization(r.Context(), tx, org); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `select set_config('app.current_organization_id',$1,true)`, org); err != nil {
			return err
		}
		return fn(tx)
	})
}

func (h *athleteAdminHandler) get(w http.ResponseWriter, r *http.Request, actor auth.AuthenticatedContext, org string, id uuid.UUID) {
	var record athleteAdminRecord
	err := h.withOwner(r, actor, org, func(tx pgx.Tx) error {
		if err := tx.QueryRow(r.Context(), `select ap.id::text,ap.display_name,ap.enrollment_number,coalesce(ap.birth_date::text,''),coalesce(ap.locality,''),coalesce(ap.football_position,'') from app.athlete_profiles ap join app.organization_memberships m on m.profile_id=ap.id and m.organization_id=ap.organization_id and m.role='athlete' and m.status='active' join app.profiles p on p.id=ap.id where ap.id=$1 and ap.organization_id=$2 and ap.status='activated'`, id, org).Scan(&record.ID, &record.Name, &record.Enrollment, &record.BirthDate, &record.Locality, &record.Position); err != nil {
			return err
		}
		record.TrainingGroups = []athleteAdminGroup{}
		rows, err := tx.Query(r.Context(), `select g.id::text,g.name from app.training_group_athletes a join app.training_groups g on g.id=a.training_group_id and g.organization_id=a.organization_id where a.athlete_profile_id=$1 and a.organization_id=$2 and a.ended_at is null and g.status='active' order by g.name`, id, org)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var group athleteAdminGroup
			if err := rows.Scan(&group.ID, &group.Name); err != nil {
				return err
			}
			record.TrainingGroups = append(record.TrainingGroups, group)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		record.Guardians = []athleteAdminGuardian{}
		guardianRows, err := tx.Query(r.Context(), `select l.id::text,gp.profile_id::text,gp.access_identifier,p.full_name,l.relationship_label,m.status,l.status,l.is_legal_guardian,l.has_financial_access,l.authorized_at,l.closed_at from app.guardian_athlete_links l join app.guardian_profiles gp on gp.organization_id=l.organization_id and gp.id=l.guardian_profile_id join app.profiles p on p.id=gp.profile_id join app.organization_memberships m on m.organization_id=gp.organization_id and m.profile_id=gp.profile_id where l.organization_id=$1 and l.athlete_profile_id=$2 order by l.created_at,l.id`, org, id)
		if err != nil {
			return err
		}
		defer guardianRows.Close()
		for guardianRows.Next() {
			var guardian athleteAdminGuardian
			if err := guardianRows.Scan(&guardian.LinkID, &guardian.ProfileID, &guardian.AccessIdentifier, &guardian.Name, &guardian.Relationship, &guardian.AccountStatus, &guardian.LinkStatus, &guardian.IsLegalGuardian, &guardian.HasFinancialAccess, &guardian.AuthorizedAt, &guardian.ClosedAt); err != nil {
				return err
			}
			record.Guardians = append(record.Guardians, guardian)
		}
		return guardianRows.Err()
	})
	if h.respond(w, r, err) {
		return
	}
	writeJSON(w, http.StatusOK, record)
}

func (h *athleteAdminHandler) patch(w http.ResponseWriter, r *http.Request, actor auth.AuthenticatedContext, org string, id uuid.UUID) {
	var q struct {
		Name           string `json:"name"`
		BirthDate      string `json:"birth_date"`
		Locality       string `json:"locality"`
		Position       string `json:"football_position"`
		CurrentGroupID string `json:"current_training_group_id"`
		GroupID        string `json:"training_group_id"`
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	if d.Decode(&q) != nil || d.Decode(&struct{}{}) != io.EOF {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: errorDetail{Code: "invalid_request", Message: "invalid request", RequestID: httpserver.RequestIDFromContext(r.Context())}})
		return
	}
	q.Name = strings.TrimSpace(q.Name)
	q.Locality = strings.TrimSpace(q.Locality)
	q.Position = strings.TrimSpace(q.Position)
	var groupID, currentGroupID uuid.UUID
	var groupErr, currentGroupErr error
	if q.GroupID != "" {
		groupID, groupErr = uuid.Parse(q.GroupID)
	}
	if q.CurrentGroupID != "" {
		currentGroupID, currentGroupErr = uuid.Parse(q.CurrentGroupID)
	}
	if q.Name == "" || utf8.RuneCountInString(q.Name) > 160 || utf8.RuneCountInString(q.Locality) > 200 || groupErr != nil || currentGroupErr != nil || (currentGroupID == uuid.Nil) != (groupID == uuid.Nil) || (currentGroupID != uuid.Nil && currentGroupID == groupID) || !validAthletePosition(q.Position) {
		writeJSON(w, http.StatusUnprocessableEntity, errorResponse{Error: errorDetail{Code: "validation_failed", Message: "confira os dados cadastrais e a turma", RequestID: httpserver.RequestIDFromContext(r.Context())}})
		return
	}
	var birthDate any
	if q.BirthDate != "" {
		parsed, err := time.Parse("2006-01-02", q.BirthDate)
		if err != nil || parsed.After(time.Now().UTC()) {
			writeJSON(w, http.StatusUnprocessableEntity, errorResponse{Error: errorDetail{Code: "validation_failed", Message: "data de nascimento inválida", RequestID: httpserver.RequestIDFromContext(r.Context())}})
			return
		}
		birthDate = parsed
	}
	var record athleteAdminRecord
	err := h.withOwner(r, actor, org, func(tx pgx.Tx) error {
		if groupID != uuid.Nil {
			var linked bool
			if err := tx.QueryRow(r.Context(), `select exists(select 1 from app.training_groups where id=$1 and organization_id=$2 and status='active')`, groupID, org).Scan(&linked); err != nil {
				return err
			}
			if !linked {
				return pgx.ErrNoRows
			}
		}
		var exists bool
		if err := tx.QueryRow(r.Context(), `select exists(select 1 from app.athlete_profiles ap join app.organization_memberships m on m.profile_id=ap.id and m.organization_id=ap.organization_id and m.role='athlete' and m.status='active' where ap.id=$1 and ap.organization_id=$2 and ap.status='activated')`, id, org).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return pgx.ErrNoRows
		}
		if currentGroupID != uuid.Nil {
			tag, err := tx.Exec(r.Context(), `update app.training_group_athletes set ended_at=now(),ended_reason='transfer' where organization_id=$1 and athlete_profile_id=$2 and training_group_id=$3 and ended_at is null`, org, id, currentGroupID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return pgx.ErrNoRows
			}
			if currentGroupID != groupID {
				if _, err := tx.Exec(r.Context(), `insert into app.training_group_athletes(organization_id,training_group_id,athlete_profile_id) values($1,$2,$3) on conflict (organization_id,training_group_id,athlete_profile_id) where ended_at is null do nothing`, org, groupID, id); err != nil {
					return err
				}
			}
		}
		profileTag, err := tx.Exec(r.Context(), `update app.athlete_profiles set display_name=$3,birth_date=$4,locality=nullif($5,''),football_position=nullif($6,''),updated_at=now() where id=$1 and organization_id=$2`, id, org, q.Name, birthDate, q.Locality, q.Position)
		if err != nil {
			return err
		}
		if profileTag.RowsAffected() != 1 {
			return pgx.ErrNoRows
		}
		userProfileTag, err := tx.Exec(r.Context(), `update app.profiles set full_name=$2,updated_at=now() where id=$1`, id, q.Name)
		if err != nil {
			return err
		}
		if userProfileTag.RowsAffected() != 1 {
			return pgx.ErrNoRows
		}
		if err := tx.QueryRow(r.Context(), `select ap.id::text,ap.display_name,ap.enrollment_number,coalesce(ap.birth_date::text,''),coalesce(ap.locality,''),coalesce(ap.football_position,'') from app.athlete_profiles ap where ap.id=$1 and ap.organization_id=$2`, id, org).Scan(&record.ID, &record.Name, &record.Enrollment, &record.BirthDate, &record.Locality, &record.Position); err != nil {
			return err
		}
		record.TrainingGroups = []athleteAdminGroup{}
		rows, err := tx.Query(r.Context(), `select g.id::text,g.name from app.training_group_athletes a join app.training_groups g on g.id=a.training_group_id and g.organization_id=a.organization_id where a.athlete_profile_id=$1 and a.organization_id=$2 and a.ended_at is null and g.status='active' order by g.name`, id, org)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var group athleteAdminGroup
			if err := rows.Scan(&group.ID, &group.Name); err != nil {
				return err
			}
			record.TrainingGroups = append(record.TrainingGroups, group)
		}
		return rows.Err()
	})
	if h.respond(w, r, err) {
		return
	}
	writeJSON(w, http.StatusOK, record)
}

func validAthletePosition(position string) bool {
	return position == "" || position == "goalkeeper" || position == "defender" || position == "midfielder" || position == "forward"
}

func (h *athleteAdminHandler) respond(w http.ResponseWriter, r *http.Request, err error) bool {
	requestID := httpserver.RequestIDFromContext(r.Context())
	switch {
	case err == nil:
		return false
	case errors.Is(err, authorization.ErrUnauthorized), errors.Is(err, errInvitationForbidden):
		writeJSON(w, http.StatusForbidden, errorResponse{Error: errorDetail{Code: "access_denied", Message: "acesso negado", RequestID: requestID}})
	case errors.Is(err, errMFARequired):
		writeJSON(w, http.StatusForbidden, errorResponse{Error: errorDetail{Code: "mfa_required", Message: "confirmação de identidade necessária", RequestID: requestID}})
	case errors.Is(err, pgx.ErrNoRows):
		writeJSON(w, http.StatusNotFound, errorResponse{Error: errorDetail{Code: "resource_not_found", Message: "atleta não encontrado", RequestID: requestID}})
	default:
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: errorDetail{Code: "service_unavailable", Message: "não foi possível concluir a operação", RequestID: requestID}})
	}
	return true
}
