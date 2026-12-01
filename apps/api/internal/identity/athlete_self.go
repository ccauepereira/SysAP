package identity

import (
	"errors"
	"net/http"

	"github.com/ccauepereira/SysAP/apps/api/internal/platform/auth"
	"github.com/ccauepereira/SysAP/apps/api/internal/platform/authorization"
	"github.com/ccauepereira/SysAP/apps/api/internal/platform/database"
	"github.com/ccauepereira/SysAP/apps/api/internal/platform/httpserver"
	"github.com/ccauepereira/SysAP/apps/api/internal/platform/tenant"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type athleteGroupSchedule struct {
	Weekday  int    `json:"weekday"`
	StartsAt string `json:"starts_at"`
	EndsAt   string `json:"ends_at"`
}

type athleteTrainingGroup struct {
	ID       uuid.UUID              `json:"id"`
	Name     string                 `json:"name"`
	Location string                 `json:"location"`
	Schedule []athleteGroupSchedule `json:"schedule"`
}

func (h *meHandler) serveAthleteSelf(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	ctx := r.Context()
	actor, ok := auth.AuthenticatedContextFromContext(ctx)
	if !ok {
		httpserver.WriteAuthenticationRequired(w, ctx)
		return
	}
	org, err := tenant.ParseOrganizationHeader(r.Header)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: errorDetail{Code: "invalid_request", Message: "invalid organization context", RequestID: httpserver.RequestIDFromContext(ctx)}})
		return
	}
	result := struct {
		Name           string                 `json:"name"`
		Enrollment     string                 `json:"enrollment_number"`
		Groups         []string               `json:"groups"`
		TrainingGroups []athleteTrainingGroup `json:"training_groups"`
		BirthdayToday  bool                   `json:"birthday_today"`
	}{Groups: []string{}, TrainingGroups: []athleteTrainingGroup{}}
	identity := database.AuthenticatedContext{SubjectID: pgtype.UUID{Bytes: actor.SubjectID, Valid: true}, SessionID: pgtype.UUID{Bytes: actor.SessionID, Valid: true}}
	err = authorization.WithMembershipContext(ctx, h.databasePool, identity, org, actor.ProfileID.String(), func(tx pgx.Tx, membership authorization.Membership) error {
		if membership.Role != authorization.RoleAthlete {
			return authorization.ErrUnauthorized
		}
		if err := validateActiveInvitationOrganization(ctx, tx, org); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `select display_name,enrollment_number, coalesce(to_char(birth_date,'MM-DD') = to_char(now() at time zone 'America/Fortaleza','MM-DD'), false) from app.athlete_profiles where id=$1 and organization_id=$2 and status='activated'`, actor.ProfileID, org).Scan(&result.Name, &result.Enrollment, &result.BirthdayToday); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `select g.id,g.name,coalesce(g.location,'') from app.training_group_athletes a join app.training_groups g on g.id=a.training_group_id and g.organization_id=a.organization_id where a.athlete_profile_id=$1 and a.organization_id=$2 and a.ended_at is null and g.status='active' order by g.name`, actor.ProfileID, org)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item athleteTrainingGroup
			if err := rows.Scan(&item.ID, &item.Name, &item.Location); err != nil {
				return err
			}
			item.Schedule = []athleteGroupSchedule{}
			result.Groups = append(result.Groups, item.Name)
			result.TrainingGroups = append(result.TrainingGroups, item)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows.Close()
		for i := range result.TrainingGroups {
			rules, err := tx.Query(ctx, `select weekday,to_char(starts_at,'HH24:MI'),to_char(ends_at,'HH24:MI') from app.training_group_schedules where organization_id=$1 and training_group_id=$2 order by weekday`, org, result.TrainingGroups[i].ID)
			if err != nil {
				return err
			}
			for rules.Next() {
				var rule athleteGroupSchedule
				if err := rules.Scan(&rule.Weekday, &rule.StartsAt, &rule.EndsAt); err != nil {
					rules.Close()
					return err
				}
				result.TrainingGroups[i].Schedule = append(result.TrainingGroups[i].Schedule, rule)
			}
			if err := rules.Err(); err != nil {
				rules.Close()
				return err
			}
			rules.Close()
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, authorization.ErrUnauthorized) || errors.Is(err, errInvitationForbidden) || errors.Is(err, pgx.ErrNoRows) {
			writeJSON(w, http.StatusForbidden, errorResponse{Error: errorDetail{Code: "access_denied", Message: "access denied", RequestID: httpserver.RequestIDFromContext(ctx)}})
			return
		}
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: errorDetail{Code: "identity_verification_unavailable", Message: "identity verification unavailable", RequestID: httpserver.RequestIDFromContext(ctx)}})
		return
	}
	writeJSON(w, http.StatusOK, result)
}
