package identity

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/ccauepereira/SysAP/apps/api/internal/platform/auth"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestAthleteRemovalDeletesOnlyUnreferencedPendingOrArchivesHistory(t *testing.T) {
	pool, cleanup, _, athleteID, invitationID := setupActivationIntegrationTest(t)
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, os.Getenv("SYSAP_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal("cannot open isolated test database")
	}
	defer admin.Close()

	var organizationID, ownerID, ownerSubject uuid.UUID
	if err := admin.QueryRow(ctx, `select i.organization_id,i.invited_by_profile_id,p.auth_user_id from app.activation_invitations i join app.profiles p on p.id=i.invited_by_profile_id where i.id=$1`, invitationID).Scan(&organizationID, &ownerID, &ownerSubject); err != nil {
		t.Fatal("cannot load synthetic owner fixture")
	}
	trainerProfileID, trainerSubjectID := uuid.New(), uuid.New()
	var orphanSubjectID uuid.UUID
	t.Cleanup(func() {
		if orphanSubjectID != uuid.Nil {
			_, _ = admin.Exec(ctx, `delete from auth.users where id=$1`, orphanSubjectID)
		}
		_, _ = admin.Exec(ctx, `delete from app.organization_memberships where organization_id=$1 and profile_id=$2`, organizationID, trainerProfileID)
		_, _ = admin.Exec(ctx, `delete from app.profiles where id=$1`, trainerProfileID)
		_, _ = admin.Exec(ctx, `delete from auth.users where id=$1`, trainerSubjectID)
		_, _ = admin.Exec(ctx, `delete from app.mfa_factors where profile_id=$1`, ownerID)
		cleanup()
	})
	if _, err := admin.Exec(ctx, `insert into auth.users(id,aud,role,email,raw_app_meta_data,raw_user_meta_data,created_at,updated_at) values($1,'authenticated','authenticated',$2,'{}'::jsonb,'{}'::jsonb,now(),now())`, trainerSubjectID, trainerSubjectID.String()+"@example.test"); err != nil {
		t.Fatal("cannot create synthetic trainer auth fixture")
	}
	if _, err := admin.Exec(ctx, `insert into app.profiles(id,auth_user_id,full_name) values($1,$2,'Synthetic trainer')`, trainerProfileID, trainerSubjectID); err != nil {
		t.Fatal("cannot create synthetic trainer profile")
	}
	if _, err := admin.Exec(ctx, `insert into app.organization_memberships(organization_id,profile_id,role,status) values($1,$2,'trainer','active')`, organizationID, trainerProfileID); err != nil {
		t.Fatal("cannot create synthetic trainer membership")
	}
	if _, err := admin.Exec(ctx, `update app.activation_invitations set delivery_attempt_count=0 where id=$1`, invitationID); err != nil {
		t.Fatal("cannot establish synthetic no-delivery fixture")
	}
	sessionID := uuid.New()
	if _, err := admin.Exec(ctx, `insert into app.mfa_factors(profile_id,provider_factor_id,status,verified_at) values($1,$2,'verified',now())`, ownerID, uuid.New()); err != nil {
		t.Fatal("cannot establish synthetic MFA fixture")
	}
	var apiCanCall, publicCanCall bool
	if err := admin.QueryRow(ctx, `select has_function_privilege('sysap_api','app.remove_athlete_safely(uuid,uuid)','EXECUTE'),has_function_privilege('authenticated','app.remove_athlete_safely(uuid,uuid)','EXECUTE') or has_function_privilege('anon','app.remove_athlete_safely(uuid,uuid)','EXECUTE') or has_function_privilege('service_role','app.remove_athlete_safely(uuid,uuid)','EXECUTE')`).Scan(&apiCanCall, &publicCanCall); err != nil || !apiCanCall || publicCanCall {
		t.Fatal("athlete-removal database function privileges are not restricted to the API role")
	}
	if _, err := admin.Exec(ctx, `insert into app.auth_sessions(session_id,profile_id,organization_id,assurance_level) values($1,$2,$3,'aal2')`, sessionID, ownerID, organizationID); err != nil {
		t.Fatal("cannot establish synthetic owner session")
	}
	actor := auth.AuthenticatedContext{SubjectID: ownerSubject, ProfileID: ownerID, SessionID: sessionID, AAL: auth.AAL2}
	handler := auth.Middleware(manualVerifier{}, manualResolver{actor: actor})(NewAthleteAdminHandler(pool))
	remove := func(org, target uuid.UUID) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodDelete, "/v1/organizations/"+org.String()+"/athletes/"+target.String(), nil)
		request.SetPathValue("organization_id", org.String())
		request.SetPathValue("athlete_profile_id", target.String())
		request.Header.Set("X-Organization-ID", org.String())
		request.Header.Set("Authorization", "Bearer fixture")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response
	}
	withoutMFA := auth.AuthenticatedContext{SubjectID: ownerSubject, ProfileID: ownerID, SessionID: sessionID, AAL: auth.AAL1}
	withoutMFAHandler := auth.Middleware(manualVerifier{}, manualResolver{actor: withoutMFA})(NewAthleteAdminHandler(pool))
	requestWithoutMFA := httptest.NewRequest(http.MethodDelete, "/v1/organizations/"+organizationID.String()+"/athletes/"+athleteID.String(), nil)
	requestWithoutMFA.SetPathValue("organization_id", organizationID.String())
	requestWithoutMFA.SetPathValue("athlete_profile_id", athleteID.String())
	requestWithoutMFA.Header.Set("X-Organization-ID", organizationID.String())
	requestWithoutMFA.Header.Set("Authorization", "Bearer fixture")
	withoutMFAResponse := httptest.NewRecorder()
	withoutMFAHandler.ServeHTTP(withoutMFAResponse, requestWithoutMFA)
	if withoutMFAResponse.Code != http.StatusForbidden {
		t.Fatalf("owner without AAL2 removal status = %d", withoutMFAResponse.Code)
	}
	trainerActor := auth.AuthenticatedContext{SubjectID: trainerSubjectID, ProfileID: trainerProfileID, SessionID: uuid.New(), AAL: auth.AAL2}
	trainerHandler := auth.Middleware(manualVerifier{}, manualResolver{actor: trainerActor})(NewAthleteAdminHandler(pool))
	trainerRequest := httptest.NewRequest(http.MethodDelete, "/v1/organizations/"+organizationID.String()+"/athletes/"+athleteID.String(), nil)
	trainerRequest.SetPathValue("organization_id", organizationID.String())
	trainerRequest.SetPathValue("athlete_profile_id", athleteID.String())
	trainerRequest.Header.Set("X-Organization-ID", organizationID.String())
	trainerRequest.Header.Set("Authorization", "Bearer fixture")
	trainerResponse := httptest.NewRecorder()
	trainerHandler.ServeHTTP(trainerResponse, trainerRequest)
	if trainerResponse.Code != http.StatusForbidden {
		t.Fatalf("trainer removal status = %d", trainerResponse.Code)
	}

	response := remove(organizationID, athleteID)
	if response.Code != http.StatusOK {
		t.Fatalf("unreferenced pending athlete removal status = %d", response.Code)
	}
	var result struct {
		Action string `json:"action"`
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || result.Action != "deleted" || result.Reason != "never_activated_without_references" {
		t.Fatalf("API removal result did not match safe deletion: action=%q reason=%q", result.Action, result.Reason)
	}
	var profileRemains bool
	if err := admin.QueryRow(ctx, `select exists(select 1 from app.profiles where id=$1)`, athleteID).Scan(&profileRemains); err != nil || profileRemains {
		t.Fatal("safe deletion left the profile behind")
	}

	orphanProfileID := uuid.New()
	orphanSubjectID = uuid.New()
	orphanEmail := "orphan-" + orphanSubjectID.String() + "@example.test"
	orphanPhone := fmt.Sprintf("+1555%07d", binary.BigEndian.Uint32(orphanProfileID[:4])%10_000_000)
	orphanEnrollment := fmt.Sprintf("2026%06d", binary.BigEndian.Uint32(orphanProfileID[:4])%1_000_000)
	if _, err := admin.Exec(ctx, `insert into app.athlete_profiles(id,organization_id,enrollment_number,display_name,phone_e164,email,status) values($1,$2,$3,'Fictional pending athlete',$4,$5,'pending_activation')`, orphanProfileID, organizationID, orphanEnrollment, orphanPhone, orphanEmail); err != nil {
		t.Fatal("cannot create synthetic pending athlete with an orphan auth identity")
	}
	if _, err := admin.Exec(ctx, `insert into app.profiles(id,full_name) values($1,'Fictional pending athlete')`, orphanProfileID); err != nil {
		t.Fatal("cannot create synthetic pending profile")
	}
	if _, err := admin.Exec(ctx, `insert into app.organization_memberships(organization_id,profile_id,role,status) values($1,$2,'athlete','pending_activation')`, organizationID, orphanProfileID); err != nil {
		t.Fatal("cannot create synthetic pending membership")
	}
	orphanInvitationID := uuid.New()
	if _, err := admin.Exec(ctx, `insert into app.activation_invitations(id,profile_id,organization_id,role,invited_by_profile_id,status,expires_at,delivery_attempt_count) values($1,$2,$3,'athlete',$4,'pending',now()+interval '7 days',0)`, orphanInvitationID, orphanProfileID, organizationID, ownerID); err != nil {
		t.Fatal("cannot create synthetic pending invitation")
	}
	if _, err := admin.Exec(ctx, `insert into auth.users(id,aud,role,email,phone,raw_app_meta_data,raw_user_meta_data,created_at,updated_at) values($1,'authenticated','authenticated',$2,$3,'{}'::jsonb,'{}'::jsonb,now(),now())`, orphanSubjectID, orphanEmail, orphanPhone); err != nil {
		t.Fatal("cannot create synthetic orphan auth identity")
	}
	response = remove(organizationID, orphanProfileID)
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &result) != nil || result.Action != "archived" {
		t.Fatalf("pending athlete with a matching unlinked Auth identity was not archived (HTTP %d)", response.Code)
	}
	var orphanAuthPreserved, orphanProfileArchived bool
	if err := admin.QueryRow(ctx, `select exists(select 1 from auth.users where id=$1),exists(select 1 from app.athlete_profiles ap join app.profiles p on p.id=ap.id where ap.id=$2 and ap.status='archived' and p.auth_user_id is null)`, orphanSubjectID, orphanProfileID).Scan(&orphanAuthPreserved, &orphanProfileArchived); err != nil || !orphanAuthPreserved || !orphanProfileArchived {
		t.Fatal("archive did not preserve the unlinked Auth identity and pending profile")
	}

	linkedAthleteID := uuid.New()
	linkedSubjectID := uuid.New()
	groupID := uuid.New()
	enrollment := fmt.Sprintf("2026%06d", binary.BigEndian.Uint32(linkedAthleteID[:4])%1_000_000)
	if _, err := admin.Exec(ctx, `insert into app.athlete_profiles(id,organization_id,enrollment_number,display_name,phone_e164,status) values($1,$2,$3,'Fictional linked athlete','+15555550123','pending_activation')`, linkedAthleteID, organizationID, enrollment); err != nil {
		t.Fatal("cannot create linked synthetic athlete")
	}
	if _, err := admin.Exec(ctx, `insert into app.profiles(id,full_name) values($1,'Fictional linked athlete')`, linkedAthleteID); err != nil {
		t.Fatal("cannot create linked synthetic profile")
	}
	if _, err := admin.Exec(ctx, `insert into auth.users(id,aud,role,email,raw_app_meta_data,raw_user_meta_data,created_at,updated_at) values($1,'authenticated','authenticated',$2,'{}'::jsonb,'{}'::jsonb,now(),now())`, linkedSubjectID, "fake-"+linkedSubjectID.String()+"@example.test"); err != nil {
		t.Fatal("cannot create linked synthetic auth identity")
	}
	if _, err := admin.Exec(ctx, `update app.profiles set auth_user_id=$1 where id=$2`, linkedSubjectID, linkedAthleteID); err != nil {
		t.Fatal("cannot associate linked synthetic auth identity")
	}
	if _, err := admin.Exec(ctx, `insert into app.organization_memberships(organization_id,profile_id,role,status) values($1,$2,'athlete','pending_activation')`, organizationID, linkedAthleteID); err != nil {
		t.Fatal("cannot create linked synthetic membership")
	}
	linkedSessionID := uuid.New()
	if _, err := admin.Exec(ctx, `insert into app.auth_sessions(session_id,profile_id,organization_id,assurance_level) values($1,$2,$3,'aal1')`, linkedSessionID, linkedAthleteID, organizationID); err != nil {
		t.Fatal("cannot create linked synthetic local session")
	}
	if _, err := admin.Exec(ctx, `insert into app.training_groups(id,organization_id,name) values($1,$2,$3)`, groupID, organizationID, "Synthetic removal group "+groupID.String()); err != nil {
		t.Fatal("cannot create synthetic group")
	}
	if _, err := admin.Exec(ctx, `insert into app.training_group_athletes(organization_id,training_group_id,athlete_profile_id) values($1,$2,$3)`, organizationID, groupID, linkedAthleteID); err != nil {
		t.Fatal("cannot create synthetic group link")
	}
	response = remove(organizationID, linkedAthleteID)
	if response.Code != http.StatusOK {
		t.Fatalf("linked athlete removal status = %d", response.Code)
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || result.Action != "archived" {
		t.Fatal("linked athlete was not safely archived")
	}
	var status, membershipStatus string
	if err := admin.QueryRow(ctx, `select ap.status,m.status from app.athlete_profiles ap join app.organization_memberships m on m.profile_id=ap.id and m.organization_id=ap.organization_id where ap.id=$1`, linkedAthleteID).Scan(&status, &membershipStatus); err != nil || status != "archived" || membershipStatus != "closed" {
		t.Fatal("archive did not preserve profile and close organization access")
	}
	var authIdentityRemains, sessionRevoked bool
	if err := admin.QueryRow(ctx, `select exists(select 1 from auth.users where id=$1),exists(select 1 from app.auth_sessions where session_id=$2 and revoked_at is not null and revocation_reason='athlete_archived')`, linkedSubjectID, linkedSessionID).Scan(&authIdentityRemains, &sessionRevoked); err != nil || !authIdentityRemains || !sessionRevoked {
		t.Fatal("archive did not preserve the Auth identity and revoke its local tenant session")
	}
	var linkRemains bool
	if err := admin.QueryRow(ctx, `select exists(select 1 from app.training_group_athletes where athlete_profile_id=$1 and training_group_id=$2)`, linkedAthleteID, groupID).Scan(&linkRemains); err != nil || !linkRemains {
		t.Fatal("archive removed the athlete's group history")
	}
	if got := remove(uuid.New(), linkedAthleteID).Code; got != http.StatusForbidden {
		t.Fatalf("cross-organization removal status = %d", got)
	}
	if got := remove(organizationID, uuid.New()).Code; got != http.StatusNotFound {
		t.Fatalf("unknown athlete removal status = %d", got)
	}
}
