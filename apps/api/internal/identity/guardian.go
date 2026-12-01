package identity

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net/http"
	"strings"
	"time"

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

const guardianActivationValidity = 10 * time.Minute

type guardianHandler struct {
	db         *database.Pool
	pepper     []byte
	admin      SupabaseAuthAdmin
	logger     *slog.Logger
	clock      func() time.Time
	codeSource func() (string, error)
}

func NewGuardianHandler(db *database.Pool, pepper string, logger *slog.Logger) http.Handler {
	return newGuardianHandler(db, []byte(pepper), NewSupabaseAuthAdmin(), logger, time.Now, randomSixDigitCode)
}

func newGuardianHandler(db *database.Pool, pepper []byte, admin SupabaseAuthAdmin, logger *slog.Logger, clock func() time.Time, codeSource func() (string, error)) http.Handler {
	if clock == nil {
		clock = time.Now
	}
	if codeSource == nil {
		codeSource = randomSixDigitCode
	}
	return &guardianHandler{db: db, pepper: pepper, admin: admin, logger: logger, clock: clock, codeSource: codeSource}
}

func randomSixDigitCode() (string, error) {
	value, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", value.Int64()), nil
}

func (h *guardianHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	switch r.URL.Path {
	case "/v1/guardian-activation/verify":
		h.verify(w, r)
	case "/v1/guardian-activation/complete":
		h.complete(w, r)
	case "/v1/me/guardian/athletes":
		h.listLinkedAthletes(w, r)
	case "/v1/organizations/guardians":
		h.listGuardians(w, r)
	default:
		if r.PathValue("organization_id") != "" && r.PathValue("invitation_id") == "" && r.Method == http.MethodGet {
			h.listGuardians(w, r)
			return
		}
		if r.PathValue("invitation_id") != "" && r.Method == http.MethodPost {
			h.issueCode(w, r)
			return
		}
		h.fail(w, r, http.StatusNotFound, "not_found")
	}
}

func (h *guardianHandler) issueCode(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	actor, ok := auth.AuthenticatedContextFromContext(ctx)
	if !ok {
		httpserver.WriteAuthenticationRequired(w, ctx)
		return
	}
	orgID, err := tenant.ParseOrganizationHeader(r.Header)
	if err != nil || orgID != r.PathValue("organization_id") {
		h.fail(w, r, http.StatusBadRequest, "invalid_request")
		return
	}
	invitationID, err := uuid.Parse(r.PathValue("invitation_id"))
	if err != nil || len(h.pepper) < 32 {
		h.fail(w, r, http.StatusBadRequest, "invalid_request")
		return
	}
	identity := database.AuthenticatedContext{SubjectID: pgtype.UUID{Bytes: actor.SubjectID, Valid: true}, SessionID: pgtype.UUID{Bytes: actor.SessionID, Valid: true}}
	now := h.clock().UTC()
	code := ""
	var expires time.Time
	err = authorization.WithMembershipContext(ctx, h.db, identity, orgID, actor.ProfileID.String(), func(tx pgx.Tx, member authorization.Membership) error {
		if member.Role != authorization.RoleOwner {
			return errInvitationForbidden
		}
		if err := RequireAdministrativeAAL2(ctx, tx, actor, string(member.Role)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `set local sysap.guardian_activation_flow = 'true'`); err != nil {
			return err
		}
		var guardianID, guardianProfileID uuid.UUID
		var invitationExpiry time.Time
		if err := tx.QueryRow(ctx, `select gp.id, gp.profile_id, i.expires_at from app.guardian_invitations i join app.guardian_profiles gp on gp.organization_id=i.organization_id and gp.id=i.guardian_profile_id where i.id=$1 and i.organization_id=$2 and i.status='pending' and i.expires_at>$3 for update of i`, invitationID, orgID, now).Scan(&guardianID, &guardianProfileID, &invitationExpiry); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `select set_config('sysap.guardian_activation_profile_id',$1,true)`, guardianProfileID.String()); err != nil {
			return err
		}
		var pendingMembership bool
		if err := tx.QueryRow(ctx, `select exists(select 1 from app.organization_memberships where organization_id=$1 and profile_id=$2 and role='guardian' and status='pending_activation')`, orgID, guardianProfileID).Scan(&pendingMembership); err != nil {
			return err
		}
		if !pendingMembership {
			return pgx.ErrNoRows
		}
		var issued int
		if err := tx.QueryRow(ctx, `select count(*) from app.guardian_activation_challenges where invitation_id=$1 and created_at>$2`, invitationID, now.Add(-24*time.Hour)).Scan(&issued); err != nil {
			return err
		}
		if issued >= 4 {
			return errGuardianIssueLimit
		}
		expires = now.Add(guardianActivationValidity)
		if invitationExpiry.Before(expires) {
			expires = invitationExpiry
		}
		for attempt := 0; attempt < 8; attempt++ {
			candidate, err := h.codeSource()
			if err != nil {
				return err
			}
			if !activationCode.MatchString(candidate) {
				return errors.New("invalid code generator result")
			}
			var collision bool
			if err := tx.QueryRow(ctx, `select exists(select 1 from app.guardian_activation_challenges where invitation_id=$1 and expires_at>$2 and code_hmac=$3)`, invitationID, now, h.mac(candidate)).Scan(&collision); err != nil {
				return err
			}
			if !collision {
				code = candidate
				break
			}
		}
		if code == "" {
			return errors.New("code generation exhausted")
		}
		if _, err := tx.Exec(ctx, `update app.guardian_activation_challenges set invalidated_at=$1 where invitation_id=$2 and invalidated_at is null and consumed_at is null`, now, invitationID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `update app.guardian_activation_proofs set consumed_at=$1 where invitation_id=$2 and consumed_at is null`, now, invitationID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `insert into app.guardian_activation_challenges(invitation_id,code_hmac,expires_at) values($1,$2,$3)`, invitationID, h.mac(code), expires)
		return err
	})
	if err != nil {
		if errors.Is(err, errMFARequired) {
			h.fail(w, r, http.StatusForbidden, "mfa_required")
			return
		}
		if errors.Is(err, errGuardianIssueLimit) {
			h.fail(w, r, http.StatusTooManyRequests, "activation_issue_limit")
			return
		}
		if errors.Is(err, authorization.ErrUnauthorized) || errors.Is(err, errInvitationForbidden) || errors.Is(err, pgx.ErrNoRows) {
			h.fail(w, r, http.StatusForbidden, "access_denied")
			return
		}
		h.logActivationIssueFailure(r, "guardian_activation_code_issue_failed", err)
		h.fail(w, r, http.StatusServiceUnavailable, "service_unavailable")
		return
	}
	var identifier string
	if err := h.db.WithTransaction(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `set local sysap.guardian_activation_flow='true'`); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `select gp.access_identifier from app.guardian_invitations i join app.guardian_profiles gp on gp.id=i.guardian_profile_id where i.id=$1`, invitationID).Scan(&identifier)
	}); err != nil {
		h.logActivationIssueFailure(r, "guardian_activation_identifier_lookup_failed", err)
		h.fail(w, r, http.StatusServiceUnavailable, "service_unavailable")
		return
	}
	writeJSON(w, http.StatusCreated, struct {
		AccessIdentifier string    `json:"access_identifier"`
		Code             string    `json:"code"`
		ExpiresAt        time.Time `json:"expires_at"`
	}{identifier, code, expires})
}

// logActivationIssueFailure records only structural database diagnostics. The
// raw provider/database error may contain identifiers or submitted values and
// must never be copied to logs.
func (h *guardianHandler) logActivationIssueFailure(r *http.Request, event string, err error) {
	if h.logger == nil {
		return
	}
	var postgresError *pgconn.PgError
	databaseCode := ""
	databaseFailureKind := ""
	if errors.As(err, &postgresError) {
		databaseCode = postgresError.Code
		if postgresError.Code == "42501" {
			if strings.Contains(strings.ToLower(postgresError.Message), "row-level security") {
				databaseFailureKind = "row_level_security_policy"
			} else {
				databaseFailureKind = "database_privilege"
			}
		}
	}
	failureStage := "database_operation"
	switch err.Error() {
	case "profile_update_failed", "membership_update_failed", "invitation_update_failed", "invalid_proof", "auth_failed":
		failureStage = err.Error()
	}
	if errors.Is(err, errGuardianProfileUpdate) {
		failureStage = "profile_update_failed"
	}
	if errors.Is(err, errGuardianMembershipUpdate) {
		failureStage = "membership_update_failed"
	}
	h.logger.Error(event,
		"request_id", httpserver.RequestIDFromContext(r.Context()),
		"error_type", fmt.Sprintf("%T", err),
		"postgres_code", databaseCode,
		"database_failure_kind", databaseFailureKind,
		"failure_stage", failureStage,
	)
}

var errGuardianIssueLimit = errors.New("guardian activation issue limit")
var errGuardianProfileUpdate = errors.New("profile_update_failed")
var errGuardianMembershipUpdate = errors.New("membership_update_failed")

func (h *guardianHandler) verify(w http.ResponseWriter, r *http.Request) {
	var q struct {
		AccessIdentifier string `json:"access_identifier"`
		Code             string `json:"code"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&q) != nil || !activationEnrollment.MatchString(q.AccessIdentifier) || !activationCode.MatchString(q.Code) || len(h.pepper) < 32 {
		h.fail(w, r, http.StatusUnauthorized, "activation_failed")
		return
	}
	proof := ""
	invalid := false
	err := h.db.WithTransaction(r.Context(), func(tx pgx.Tx) error {
		now := h.clock().UTC()
		if _, err := tx.Exec(r.Context(), `set local sysap.guardian_activation_flow='true'`); err != nil {
			return err
		}
		var profileID uuid.UUID
		if err := tx.QueryRow(r.Context(), `select profile_id from app.guardian_profiles where access_identifier=$1`, q.AccessIdentifier).Scan(&profileID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `select set_config('sysap.guardian_activation_profile_id',$1,true)`, profileID.String()); err != nil {
			return err
		}
		var challengeID, invitationID uuid.UUID
		var codeHMAC []byte
		if err := tx.QueryRow(r.Context(), `select c.id,c.invitation_id,c.code_hmac from app.guardian_activation_challenges c join app.guardian_invitations i on i.id=c.invitation_id join app.guardian_profiles gp on gp.id=i.guardian_profile_id join app.organization_memberships m on m.organization_id=gp.organization_id and m.profile_id=gp.profile_id where gp.access_identifier=$1 and c.invalidated_at is null and c.consumed_at is null and c.expires_at>$2 and c.attempts<5 and i.status='pending' and i.expires_at>$2 and m.status='pending_activation' for update of c`, q.AccessIdentifier, now).Scan(&challengeID, &invitationID, &codeHMAC); err != nil {
			return err
		}
		if !hmac.Equal(codeHMAC, h.mac(q.Code)) {
			invalid = true
			_, err := tx.Exec(r.Context(), `update app.guardian_activation_challenges set attempts=attempts+1 where id=$1`, challengeID)
			return err
		}
		var bytes [24]byte
		if _, err := rand.Read(bytes[:]); err != nil {
			return err
		}
		proof = hex.EncodeToString(bytes[:])
		if _, err := tx.Exec(r.Context(), `update app.guardian_activation_challenges set consumed_at=$1 where id=$2`, now, challengeID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `insert into app.guardian_activation_proofs(invitation_id,proof_hmac,expires_at) values($1,$2,$3)`, invitationID, h.mac(proof), now.Add(guardianActivationValidity)); err != nil {
			return err
		}
		return nil
	})
	if err != nil || invalid {
		h.fail(w, r, http.StatusUnauthorized, "activation_failed")
		return
	}
	writeJSON(w, http.StatusOK, struct {
		ActivationProof string `json:"activation_proof"`
	}{proof})
}

func (h *guardianHandler) complete(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Proof    string `json:"activation_proof"`
		Password string `json:"password"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&q) != nil || !IsValidPassword(q.Password) || len(h.pepper) < 32 {
		h.fail(w, r, http.StatusUnprocessableEntity, "validation_failed")
		return
	}
	proofBytes, err := hex.DecodeString(q.Proof)
	if err != nil || len(proofBytes) != 24 {
		h.fail(w, r, http.StatusUnauthorized, "activation_failed")
		return
	}
	var authID uuid.UUID
	var providerErr error
	err = h.db.WithTransaction(r.Context(), func(tx pgx.Tx) error {
		now := h.clock().UTC()
		if _, err := tx.Exec(r.Context(), `set local sysap.guardian_activation_flow='true'`); err != nil {
			return err
		}
		var proofID, invitationID, guardianID, profileID uuid.UUID
		var email, identifier, name string
		if err := tx.QueryRow(r.Context(), `select ap.id,i.id,gp.id,gp.profile_id,gp.email,gp.access_identifier from app.guardian_activation_proofs ap join app.guardian_invitations i on i.id=ap.invitation_id join app.guardian_profiles gp on gp.id=i.guardian_profile_id where ap.proof_hmac=$1 and ap.expires_at>$2 and ap.consumed_at is null and i.status='pending' and i.expires_at>$2 for update of ap,i`, h.mac(q.Proof), now).Scan(&proofID, &invitationID, &guardianID, &profileID, &email, &identifier); err != nil {
			return errors.New("invalid_proof")
		}
		if _, err := tx.Exec(r.Context(), `select set_config('sysap.guardian_activation_profile_id',$1,true)`, profileID.String()); err != nil {
			return err
		}
		if err := tx.QueryRow(r.Context(), `select full_name from app.profiles where id=$1 and auth_user_id is null`, profileID).Scan(&name); err != nil {
			return errors.New("invalid_proof")
		}
		cmd, err := tx.Exec(r.Context(), `update app.guardian_activation_proofs set consumed_at=$1 where id=$2 and consumed_at is null`, now, proofID)
		if err != nil || cmd.RowsAffected() != 1 {
			return errors.New("invalid_proof")
		}
		authID, err = h.admin.CreateUserWithEmail(r.Context(), strings.TrimSpace(email), "", q.Password)
		if err != nil {
			if errors.Is(err, errAuthIdentityConflict) || errors.Is(err, errAuthWeakPassword) {
				return err
			}
			providerErr = err
			return errors.New("auth_failed")
		}
		cmd, err = tx.Exec(r.Context(), `update app.profiles set auth_user_id=$2,full_name=$3,updated_at=$4 where id=$1 and auth_user_id is null`, profileID, authID, name, now)
		if err != nil {
			return fmt.Errorf("%w: %w", errGuardianProfileUpdate, err)
		}
		if cmd.RowsAffected() != 1 {
			return errGuardianProfileUpdate
		}
		if _, err := tx.Exec(r.Context(), `insert into app.login_enrollments(enrollment_number,profile_id,organization_id) select $1,$2,organization_id from app.guardian_profiles where id=$3`, identifier, profileID, guardianID); err != nil {
			return err
		}
		cmd, err = tx.Exec(r.Context(), `update app.organization_memberships set status='active',activated_at=$2,updated_at=$2 where profile_id=$1 and role='guardian' and status='pending_activation'`, profileID, now)
		if err != nil {
			return fmt.Errorf("%w: %w", errGuardianMembershipUpdate, err)
		}
		if cmd.RowsAffected() != 1 {
			return errGuardianMembershipUpdate
		}
		cmd, err = tx.Exec(r.Context(), `update app.guardian_invitations set status='consumed',updated_at=$2 where id=$1 and status='pending'`, invitationID, now)
		if err != nil || cmd.RowsAffected() != 1 {
			return errors.New("invitation_update_failed")
		}
		return nil
	})
	if err != nil {
		if authID != uuid.Nil {
			if deleteErr := h.admin.DeleteUser(context.Background(), authID); deleteErr != nil && h.logger != nil {
				h.logger.Error("guardian_activation_auth_compensation_failed", "request_id", httpserver.RequestIDFromContext(r.Context()))
			}
		}
		if errors.Is(err, errAuthIdentityConflict) {
			h.fail(w, r, http.StatusConflict, "identity_conflict")
			return
		}
		if errors.Is(err, errAuthWeakPassword) {
			h.fail(w, r, http.StatusUnprocessableEntity, "password_policy_mismatch")
			return
		}
		if err.Error() == "invalid_proof" {
			h.fail(w, r, http.StatusUnauthorized, "activation_failed")
			return
		}
		if err.Error() == "auth_failed" {
			if h.logger != nil {
				h.logger.Error("guardian_activation_auth_provider_failed", "request_id", httpserver.RequestIDFromContext(r.Context()), "provider_error", providerErr != nil)
			}
			h.fail(w, r, http.StatusServiceUnavailable, "service_unavailable")
			return
		}
		h.logActivationIssueFailure(r, "guardian_activation_complete_failed", err)
		h.fail(w, r, http.StatusConflict, "activation_failed")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type guardianAthleteSummary struct {
	AthleteID          uuid.UUID              `json:"athlete_id"`
	Name               string                 `json:"name"`
	EnrollmentNumber   string                 `json:"enrollment_number"`
	Relationship       string                 `json:"relationship"`
	HasFinancialAccess bool                   `json:"has_financial_access"`
	TrainingGroups     []athleteTrainingGroup `json:"training_groups"`
}

func (h *guardianHandler) listLinkedAthletes(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	actor, ok := auth.AuthenticatedContextFromContext(ctx)
	if !ok {
		httpserver.WriteAuthenticationRequired(w, ctx)
		return
	}
	orgID, err := tenant.ParseOrganizationHeader(r.Header)
	if err != nil {
		h.fail(w, r, http.StatusBadRequest, "invalid_request")
		return
	}
	identity := database.AuthenticatedContext{SubjectID: pgtype.UUID{Bytes: actor.SubjectID, Valid: true}, SessionID: pgtype.UUID{Bytes: actor.SessionID, Valid: true}}
	items := make([]guardianAthleteSummary, 0)
	err = authorization.WithMembershipContext(ctx, h.db, identity, orgID, actor.ProfileID.String(), func(tx pgx.Tx, m authorization.Membership) error {
		if m.Role != authorization.RoleGuardian {
			return authorization.ErrUnauthorized
		}
		if err := validateActiveInvitationOrganization(ctx, tx, orgID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `select a.id,a.display_name,a.enrollment_number,l.relationship_label,l.has_financial_access from app.guardian_athlete_links l join app.athlete_profiles a on a.organization_id=l.organization_id and a.id=l.athlete_profile_id join app.guardian_profiles gp on gp.organization_id=l.organization_id and gp.id=l.guardian_profile_id where l.organization_id=$1 and gp.profile_id=$2 and l.status='active' and a.status='activated' order by a.display_name`, orgID, actor.ProfileID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item guardianAthleteSummary
			if err := rows.Scan(&item.AthleteID, &item.Name, &item.EnrollmentNumber, &item.Relationship, &item.HasFinancialAccess); err != nil {
				return err
			}
			item.TrainingGroups = make([]athleteTrainingGroup, 0)
			items = append(items, item)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows.Close()
		for i := range items {
			groupRows, err := tx.Query(ctx, `select g.id,g.name,coalesce(g.location,'') from app.training_group_athletes ga join app.training_groups g on g.organization_id=ga.organization_id and g.id=ga.training_group_id where ga.organization_id=$1 and ga.athlete_profile_id=$2 and ga.ended_at is null and g.status='active' order by g.name`, orgID, items[i].AthleteID)
			if err != nil {
				return err
			}
			for groupRows.Next() {
				var group athleteTrainingGroup
				if err := groupRows.Scan(&group.ID, &group.Name, &group.Location); err != nil {
					groupRows.Close()
					return err
				}
				group.Schedule = make([]athleteGroupSchedule, 0)
				items[i].TrainingGroups = append(items[i].TrainingGroups, group)
			}
			if err := groupRows.Err(); err != nil {
				groupRows.Close()
				return err
			}
			groupRows.Close()
			for j := range items[i].TrainingGroups {
				rules, err := tx.Query(ctx, `select weekday,to_char(starts_at,'HH24:MI'),to_char(ends_at,'HH24:MI') from app.training_group_schedules where organization_id=$1 and training_group_id=$2 order by weekday`, orgID, items[i].TrainingGroups[j].ID)
				if err != nil {
					return err
				}
				for rules.Next() {
					var rule athleteGroupSchedule
					if err := rules.Scan(&rule.Weekday, &rule.StartsAt, &rule.EndsAt); err != nil {
						rules.Close()
						return err
					}
					items[i].TrainingGroups[j].Schedule = append(items[i].TrainingGroups[j].Schedule, rule)
				}
				if err := rules.Err(); err != nil {
					rules.Close()
					return err
				}
				rules.Close()
			}
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, authorization.ErrUnauthorized) || errors.Is(err, errInvitationForbidden) {
			h.fail(w, r, http.StatusForbidden, "access_denied")
		} else {
			h.fail(w, r, http.StatusServiceUnavailable, "service_unavailable")
		}
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Items []guardianAthleteSummary `json:"items"`
	}{items})
}

func (h *guardianHandler) listGuardians(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	actor, ok := auth.AuthenticatedContextFromContext(ctx)
	if !ok {
		httpserver.WriteAuthenticationRequired(w, ctx)
		return
	}
	orgID, err := tenant.ParseOrganizationHeader(r.Header)
	if err != nil || orgID != r.PathValue("organization_id") {
		h.fail(w, r, http.StatusBadRequest, "invalid_request")
		return
	}
	identity := database.AuthenticatedContext{SubjectID: pgtype.UUID{Bytes: actor.SubjectID, Valid: true}, SessionID: pgtype.UUID{Bytes: actor.SessionID, Valid: true}}
	items := make([]guardianOption, 0)
	err = authorization.WithMembershipContext(ctx, h.db, identity, orgID, actor.ProfileID.String(), func(tx pgx.Tx, member authorization.Membership) error {
		if member.Role != authorization.RoleOwner {
			return authorization.ErrUnauthorized
		}
		if err := RequireAdministrativeAAL2(ctx, tx, actor, string(member.Role)); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `select gp.profile_id,p.full_name,m.status,gi.id,gp.access_identifier from app.guardian_profiles gp join app.profiles p on p.id=gp.profile_id join app.organization_memberships m on m.organization_id=gp.organization_id and m.profile_id=gp.profile_id left join app.guardian_invitations gi on gi.organization_id=gp.organization_id and gi.guardian_profile_id=gp.id and gi.status='pending' where gp.organization_id=$1 and m.role='guardian' and m.status in ('active','pending_activation') order by p.full_name`, orgID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item guardianOption
			if err := rows.Scan(&item.ProfileID, &item.Name, &item.Status, &item.InvitationID, &item.AccessIdentifier); err != nil {
				return err
			}
			items = append(items, item)
		}
		return rows.Err()
	})
	if err != nil {
		h.fail(w, r, http.StatusForbidden, "access_denied")
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Items []guardianOption `json:"items"`
	}{items})
}

type guardianOption struct {
	ProfileID        uuid.UUID  `json:"profile_id"`
	Name             string     `json:"name"`
	Status           string     `json:"status"`
	InvitationID     *uuid.UUID `json:"invitation_id,omitempty"`
	AccessIdentifier string     `json:"access_identifier,omitempty"`
}

func (h *guardianHandler) mac(value string) []byte {
	key := h.pepper
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(value))
	return mac.Sum(nil)
}

func (h *guardianHandler) fail(w http.ResponseWriter, r *http.Request, status int, code string) {
	writeJSON(w, status, errorResponse{Error: errorDetail{Code: code, Message: "Não foi possível concluir a operação.", RequestID: httpserver.RequestIDFromContext(r.Context())}})
}
