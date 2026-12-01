package identity

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/ccauepereira/SysAP/apps/api/internal/platform/auth"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestAthleteSelfUsesAuthenticatedIdentityAndTenant(t *testing.T) {
	pool, cleanup, enrollment, profileID, invitationID := setupActivationIntegrationTest(t)
	defer cleanup()
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, os.Getenv("SYSAP_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	var org, owner, ownerSubject uuid.UUID
	if err := admin.QueryRow(ctx, `select i.organization_id,i.invited_by_profile_id,p.auth_user_id from app.activation_invitations i join app.profiles p on p.id=i.invited_by_profile_id where i.id=$1`, invitationID).Scan(&org, &owner, &ownerSubject); err != nil {
		t.Fatal(err)
	}
	subject, session, group := uuid.New(), uuid.New(), uuid.New()
	queries := []struct {
		sql  string
		args []any
	}{
		{`insert into auth.users(id,aud,role,email,raw_app_meta_data,raw_user_meta_data,created_at,updated_at) values($1,'authenticated','authenticated',$2,'{}'::jsonb,'{}'::jsonb,now(),now())`, []any{subject, "fake-" + subject.String() + "@example.test"}},
		{`update app.profiles set auth_user_id=$1 where id=$2`, []any{subject, profileID}},
		{`update app.athlete_profiles set status='activated' where id=$1`, []any{profileID}},
		{`update app.organization_memberships set status='active',activated_at=now() where profile_id=$1`, []any{profileID}},
		{`insert into app.auth_sessions(session_id,profile_id,organization_id,assurance_level) values($1,$2,$3,'aal1')`, []any{session, profileID, org}},
		{`insert into app.training_groups(id,organization_id,name) values($1,$2,'Turma fictícia')`, []any{group, org}},
		{`update app.training_groups set location='Campo fictício' where id=$1`, []any{group}},
		{`insert into app.training_group_athletes(organization_id,training_group_id,athlete_profile_id) values($1,$2,$3)`, []any{org, group, profileID}},
		{`insert into app.training_group_schedules(organization_id,training_group_id,weekday,starts_at,ends_at) values($1,$2,2,'18:00','19:30')`, []any{org, group}},
	}
	for _, q := range queries {
		if _, err := admin.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	defer func() {
		_, _ = admin.Exec(ctx, `delete from app.training_group_athletes where training_group_id=$1`, group)
		_, _ = admin.Exec(ctx, `delete from app.training_groups where id=$1`, group)
	}()
	handler := NewMeHandler(pool, slog.Default())
	request := func(actor auth.AuthenticatedContext, organization uuid.UUID) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/v1/me/athlete?profile_id="+owner.String(), nil)
		req.Header.Set("Authorization", "Bearer fixture")
		req.Header.Set("X-Organization-ID", organization.String())
		rec := httptest.NewRecorder()
		auth.Middleware(manualVerifier{}, manualResolver{actor})(handler).ServeHTTP(rec, req)
		return rec
	}
	actor := auth.AuthenticatedContext{SubjectID: subject, ProfileID: profileID, SessionID: session, AAL: auth.AAL1}
	response := request(actor, org)
	if response.Code != http.StatusOK {
		t.Fatalf("self status = %d", response.Code)
	}
	var body struct {
		Name           string   `json:"name"`
		Enrollment     string   `json:"enrollment_number"`
		Groups         []string `json:"groups"`
		TrainingGroups []struct {
			ID       uuid.UUID `json:"id"`
			Name     string    `json:"name"`
			Location string    `json:"location"`
			Schedule []struct {
				Weekday  int    `json:"weekday"`
				StartsAt string `json:"starts_at"`
				EndsAt   string `json:"ends_at"`
			} `json:"schedule"`
		} `json:"training_groups"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || body.Name != "Test Athlete" || body.Enrollment != enrollment || len(body.Groups) != 1 || body.Groups[0] != "Turma fictícia" || len(body.TrainingGroups) != 1 || body.TrainingGroups[0].ID != group || body.TrainingGroups[0].Location != "Campo fictício" || len(body.TrainingGroups[0].Schedule) != 1 || body.TrainingGroups[0].Schedule[0].Weekday != 2 || body.TrainingGroups[0].Schedule[0].StartsAt != "18:00" {
		t.Fatal("self response did not match the authenticated athlete")
	}
	if got := request(actor, uuid.New()).Code; got != http.StatusForbidden {
		t.Fatalf("other tenant status = %d", got)
	}
	ownerActor := auth.AuthenticatedContext{SubjectID: ownerSubject, ProfileID: owner, SessionID: uuid.New(), AAL: auth.AAL2}
	if got := request(ownerActor, org).Code; got != http.StatusForbidden {
		t.Fatalf("owner status = %d", got)
	}
}

func TestAthleteAdminTransferPreservesOtherActiveGroupLinks(t *testing.T) {
	pool, cleanup, _, athleteID, invitationID := setupActivationIntegrationTest(t)
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, os.Getenv("SYSAP_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal("cannot open isolated test database")
	}
	defer admin.Close()
	var orgID, ownerID, ownerSubject uuid.UUID
	if err := admin.QueryRow(ctx, `select i.organization_id,i.invited_by_profile_id,p.auth_user_id from app.activation_invitations i join app.profiles p on p.id=i.invited_by_profile_id where i.id=$1`, invitationID).Scan(&orgID, &ownerID, &ownerSubject); err != nil {
		t.Fatal("failed to inspect synthetic owner fixture")
	}
	oldGroup, retainedGroup, newGroup := uuid.New(), uuid.New(), uuid.New()
	if _, err := admin.Exec(ctx, `update app.athlete_profiles set status='activated' where id=$1`, athleteID); err != nil {
		t.Fatal("failed to activate synthetic athlete fixture")
	}
	if _, err := admin.Exec(ctx, `update app.organization_memberships set status='active',activated_at=now() where profile_id=$1 and organization_id=$2`, athleteID, orgID); err != nil {
		t.Fatal("failed to activate synthetic membership fixture")
	}
	for _, group := range []struct {
		id   uuid.UUID
		name string
	}{{oldGroup, "Turma antiga fictícia"}, {retainedGroup, "Outra turma fictícia"}, {newGroup, "Turma nova fictícia"}} {
		if _, err := admin.Exec(ctx, `insert into app.training_groups(id,organization_id,name) values($1,$2,$3)`, group.id, orgID, group.name); err != nil {
			t.Fatal("failed to create synthetic group fixture")
		}
	}
	for _, group := range []uuid.UUID{oldGroup, retainedGroup} {
		if _, err := admin.Exec(ctx, `insert into app.training_group_athletes(organization_id,training_group_id,athlete_profile_id) values($1,$2,$3)`, orgID, group, athleteID); err != nil {
			t.Fatal("failed to link synthetic athlete fixture")
		}
	}
	if _, err := admin.Exec(ctx, `insert into app.mfa_factors(profile_id,provider_factor_id,status,verified_at) values($1,$2,'verified',now())`, ownerID, uuid.New()); err != nil {
		t.Fatal("failed to create synthetic MFA authorization fixture")
	}
	defer func() {
		_, _ = admin.Exec(ctx, `delete from app.mfa_factors where profile_id=$1`, ownerID)
		_, _ = admin.Exec(ctx, `delete from app.training_group_athletes where organization_id=$1`, orgID)
		_, _ = admin.Exec(ctx, `delete from app.training_groups where organization_id=$1`, orgID)
		cleanup()
	}()
	owner := auth.AuthenticatedContext{SubjectID: ownerSubject, ProfileID: ownerID, SessionID: uuid.New(), AAL: auth.AAL2}
	probeRequest := httptest.NewRequest(http.MethodGet, "/", nil)
	probeRequest.Header.Set("X-Organization-ID", orgID.String())
	var ownerPredicate, athleteProfileVisible bool
	probeErr := (&athleteAdminHandler{pool: pool}).withOwner(probeRequest, owner, orgID.String(), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select app.current_subject_is_owner_for_athlete($1),exists(select 1 from app.profiles where id=$1)`, athleteID).Scan(&ownerPredicate, &athleteProfileVisible)
	})
	if probeErr != nil || !ownerPredicate || !athleteProfileVisible {
		t.Fatalf("owner's narrowly scoped profile visibility failed (predicate=%t, visible=%t)", ownerPredicate, athleteProfileVisible)
	}
	handler := auth.Middleware(manualVerifier{}, manualResolver{actor: owner})(NewAthleteAdminHandler(pool))
	request := httptest.NewRequest(http.MethodPatch, "/v1/organizations/"+orgID.String()+"/athletes/"+athleteID.String(), strings.NewReader(`{"name":"Nome atualizado","birth_date":"1995-04-03","locality":"Fortaleza","football_position":"midfielder","current_training_group_id":"`+oldGroup.String()+`","training_group_id":"`+newGroup.String()+`"}`))
	request.SetPathValue("organization_id", orgID.String())
	request.SetPathValue("athlete_profile_id", athleteID.String())
	request.Header.Set("X-Organization-ID", orgID.String())
	request.Header.Set("Authorization", "Bearer fixture")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("owner transfer status = %d, response=%s", response.Code, response.Body.String())
	}
	var enrollment string
	if err := admin.QueryRow(ctx, `select enrollment_number from app.athlete_profiles where id=$1`, athleteID).Scan(&enrollment); err != nil || enrollment == "" {
		t.Fatal("transfer did not preserve the athlete's enrollment")
	}
	var ended, retained, destination bool
	if err := admin.QueryRow(ctx, `select exists(select 1 from app.training_group_athletes where athlete_profile_id=$1 and training_group_id=$2 and ended_at is not null),exists(select 1 from app.training_group_athletes where athlete_profile_id=$1 and training_group_id=$3 and ended_at is null),exists(select 1 from app.training_group_athletes where athlete_profile_id=$1 and training_group_id=$4 and ended_at is null)`, athleteID, oldGroup, retainedGroup, newGroup).Scan(&ended, &retained, &destination); err != nil || !ended || !retained || !destination {
		t.Fatal("transfer did not preserve history and unrelated active group links")
	}
	var profileName string
	if err := admin.QueryRow(ctx, `select full_name from app.profiles where id=$1`, athleteID).Scan(&profileName); err != nil || profileName != "Nome atualizado" {
		t.Fatal("athlete profile name was not synchronized")
	}
}
