package academy

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ccauepereira/SysAP/apps/api/internal/platform/auth"
	"github.com/ccauepereira/SysAP/apps/api/internal/platform/authorization"
	"github.com/ccauepereira/SysAP/apps/api/internal/platform/database"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestTrainingGroupRequiresActiveOwnerAndMFA(t *testing.T) {
	dbURL := os.Getenv("SYSAP_TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("isolated PostgreSQL not configured")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal("cannot open isolated test database")
	}
	t.Cleanup(admin.Close)
	pool, err := database.NewPool(ctx, dbURL)
	if err != nil {
		t.Fatal("cannot open application test pool")
	}
	t.Cleanup(pool.Close)
	orgID, profileID, subjectID := uuid.New(), uuid.New(), uuid.New()
	otherOrg, athleteProfile, athleteSubject := uuid.New(), uuid.New(), uuid.New()
	unlinkedProfile, unlinkedSubject := uuid.New(), uuid.New()
	t.Cleanup(func() {
		_, _ = admin.Exec(ctx, "delete from app.athlete_training_notices where organization_id = any($1::uuid[])", []uuid.UUID{orgID, otherOrg})
		_, _ = admin.Exec(ctx, "delete from app.training_session_history where organization_id = any($1::uuid[])", []uuid.UUID{orgID, otherOrg})
		_, _ = admin.Exec(ctx, "delete from app.training_sessions where organization_id = any($1::uuid[])", []uuid.UUID{orgID, otherOrg})
		_, _ = admin.Exec(ctx, "delete from app.training_group_schedule_history where organization_id = any($1::uuid[])", []uuid.UUID{orgID, otherOrg})
		_, _ = admin.Exec(ctx, "delete from app.training_group_schedules where organization_id = any($1::uuid[])", []uuid.UUID{orgID, otherOrg})
		_, _ = admin.Exec(ctx, "delete from app.training_group_athletes where organization_id = any($1::uuid[])", []uuid.UUID{orgID, otherOrg})
		_, _ = admin.Exec(ctx, "delete from app.training_groups where organization_id = any($1::uuid[])", []uuid.UUID{orgID, otherOrg})
		_, _ = admin.Exec(ctx, "delete from app.mfa_factors where profile_id = $1", profileID)
		// Keep the synthetic owner and organization because the database's
		// last-owner trigger intentionally forbids deleting the final owner.
		_, _ = admin.Exec(ctx, "delete from app.organization_memberships where organization_id = $1 and profile_id = $2", orgID, athleteProfile)
		_, _ = admin.Exec(ctx, "delete from app.organization_memberships where organization_id = $1 and profile_id = $2", orgID, unlinkedProfile)
		_, _ = admin.Exec(ctx, "delete from app.athlete_profiles where id = $1", athleteProfile)
		_, _ = admin.Exec(ctx, "delete from app.athlete_profiles where id = $1", unlinkedProfile)
		_, _ = admin.Exec(ctx, "delete from app.profiles where id = $1", athleteProfile)
		_, _ = admin.Exec(ctx, "delete from app.profiles where id = $1", unlinkedProfile)
		_, _ = admin.Exec(ctx, "delete from auth.users where id = $1", athleteSubject)
		_, _ = admin.Exec(ctx, "delete from auth.users where id = $1", unlinkedSubject)
		_, _ = admin.Exec(ctx, "delete from app.organizations where id = $1", otherOrg)
	})
	queries := []struct {
		sql  string
		args []any
	}{
		{"insert into auth.users (id, aud, role, email, raw_app_meta_data, raw_user_meta_data, created_at, updated_at) values ($1, 'authenticated', 'authenticated', $2, '{}'::jsonb, '{}'::jsonb, now(), now())", []any{subjectID, subjectID.String() + "@example.test"}},
		{"insert into auth.users (id, aud, role, email, raw_app_meta_data, raw_user_meta_data, created_at, updated_at) values ($1, 'authenticated', 'authenticated', $2, '{}'::jsonb, '{}'::jsonb, now(), now())", []any{athleteSubject, athleteSubject.String() + "@example.test"}},
		{"insert into auth.users (id, aud, role, email, raw_app_meta_data, raw_user_meta_data, created_at, updated_at) values ($1, 'authenticated', 'authenticated', $2, '{}'::jsonb, '{}'::jsonb, now(), now())", []any{unlinkedSubject, unlinkedSubject.String() + "@example.test"}},
		{"insert into app.organizations (id, name, timezone, status) values ($1, 'Fictional Org', 'America/Fortaleza', 'active'), ($2, 'Other Fictional Org', 'America/Fortaleza', 'active')", []any{orgID, otherOrg}},
		{"insert into app.profiles (id, auth_user_id, full_name) values ($1, $2, 'Fictional Owner'), ($3, $4, 'Fictional Athlete'), ($5, $6, 'Unlinked Fictional Athlete')", []any{profileID, subjectID, athleteProfile, athleteSubject, unlinkedProfile, unlinkedSubject}},
		{"insert into app.athlete_profiles (id, organization_id, enrollment_number, display_name, phone_e164, status) values ($1,$2,$3,'Fictional Athlete','+15555550123','activated')", []any{athleteProfile, orgID, fmt.Sprintf("2026%06d", binary.BigEndian.Uint32(athleteProfile[:4])%1_000_000)}},
		{"insert into app.athlete_profiles (id, organization_id, enrollment_number, display_name, phone_e164, status) values ($1,$2,$3,'Unlinked Fictional Athlete','+15555550124','activated')", []any{unlinkedProfile, orgID, fmt.Sprintf("2026%06d", binary.BigEndian.Uint32(unlinkedProfile[:4])%1_000_000)}},
		{"insert into app.organization_memberships (organization_id, profile_id, role, status) values ($1, $2, 'owner', 'active'), ($1, $3, 'athlete', 'active'), ($1, $4, 'athlete', 'active')", []any{orgID, profileID, athleteProfile, unlinkedProfile}},
		{"insert into app.mfa_factors (profile_id, provider_factor_id, status, verified_at) values ($1, $2, 'verified', now())", []any{profileID, uuid.New()}},
	}
	for _, q := range queries {
		if _, err := admin.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatal("failed to set up isolated fixtures")
		}
	}
	service := groupService{pool: pool}
	owner := auth.AuthenticatedContext{SubjectID: subjectID, ProfileID: profileID, SessionID: uuid.New(), AAL: auth.AAL2}
	weekly := trainingGroup{Name: "Turma fictícia", Location: "Campo de teste", Schedule: []groupSchedule{{Weekday: 2, StartsAt: "18:00", EndsAt: "19:30"}}}
	group, err := service.createWithRoutine(ctx, owner, orgID.String(), weekly)
	if err != nil || group.ID == uuid.Nil || group.Name != "Turma fictícia" {
		t.Fatal("verified owner could not create group")
	}
	if _, err := admin.Exec(ctx, `insert into app.training_group_athletes(organization_id,training_group_id,athlete_profile_id) values($1,$2,$3)`, orgID, group.ID, athleteProfile); err != nil {
		t.Fatal("failed to attach fictional athlete to group")
	}
	roster, err := service.roster(ctx, owner, orgID.String(), group.ID)
	if err != nil || len(roster) != 1 || roster[0].Name != "Fictional Athlete" || roster[0].EnrollmentNumber == "" {
		t.Fatal("owner could not query the minimal roster for the own group")
	}
	dbIdentity := database.AuthenticatedContext{SubjectID: pgtype.UUID{Bytes: owner.SubjectID, Valid: true}, SessionID: pgtype.UUID{Bytes: owner.SessionID, Valid: true}}
	var ownerCanNotifyAthlete bool
	if err := authorization.WithMembershipContext(ctx, pool, dbIdentity, orgID.String(), profileID.String(), func(tx pgx.Tx, _ authorization.Membership) error {
		return tx.QueryRow(ctx, `select app.current_subject_is_owner_for_athlete($1)`, athleteProfile).Scan(&ownerCanNotifyAthlete)
	}); err != nil || !ownerCanNotifyAthlete {
		t.Fatal("owner context did not authorize the activated athlete notice recipient")
	}
	if _, err := service.roster(ctx, owner, otherOrg.String(), group.ID); !errors.Is(err, authorization.ErrUnauthorized) {
		t.Fatal("roster query did not reject cross-organization access")
	}
	fortaleza, err := time.LoadLocation("America/Fortaleza")
	if err != nil {
		t.Fatal("failed to load academy timezone")
	}
	today := time.Now().In(fortaleza)
	todayDate := time.Date(today.Year(), today.Month(), today.Day(), 12, 0, 0, 0, fortaleza)
	pastTuesday := todayDate
	for !pastTuesday.Before(todayDate) || pastTuesday.Weekday() != time.Tuesday {
		pastTuesday = pastTuesday.AddDate(0, 0, -1)
	}
	futureTuesday := todayDate
	for !futureTuesday.After(todayDate) || futureTuesday.Weekday() != time.Tuesday {
		futureTuesday = futureTuesday.AddDate(0, 0, 1)
	}
	createdBeforePastOccurrence := time.Date(pastTuesday.Year(), pastTuesday.Month(), pastTuesday.Day(), 0, 0, 0, 0, fortaleza).Add(-24 * time.Hour)
	if _, err := admin.Exec(ctx, `update app.training_groups set created_at=$2 where id=$1`, group.ID, createdBeforePastOccurrence); err != nil {
		t.Fatal("failed to prepare historical schedule fixture")
	}
	weekly.Location = "Campo atualizado"
	weekly.Schedule = []groupSchedule{{Weekday: 2, StartsAt: "18:15", EndsAt: "19:30"}}
	group, err = service.update(ctx, owner, orgID.String(), group.ID, weekly)
	if err != nil {
		t.Fatal("verified owner could not update group routine")
	}
	var scheduleHistoryCount int
	if err := admin.QueryRow(ctx, `select count(*) from app.training_group_schedule_history where organization_id=$1 and training_group_id=$2`, orgID, group.ID).Scan(&scheduleHistoryCount); err != nil || scheduleHistoryCount != 1 {
		t.Fatal("previous weekly routine was not preserved")
	}
	if _, err := service.createWithRoutine(ctx, owner, orgID.String(), weekly); !errors.Is(err, errGroupConflict) {
		t.Fatal("duplicate group was not rejected")
	}
	owner.AAL = auth.AAL1
	if _, err := service.create(ctx, owner, orgID.String(), "Sem MFA"); !errors.Is(err, errAccessDenied) {
		t.Fatal("owner without MFA was not rejected")
	}
	owner.AAL = auth.AAL2
	if _, err := service.create(ctx, owner, otherOrg.String(), "Outra organização"); !errors.Is(err, authorization.ErrUnauthorized) {
		t.Fatal("cross-organization access was not rejected")
	}
	athlete := auth.AuthenticatedContext{SubjectID: athleteSubject, ProfileID: athleteProfile, SessionID: uuid.New(), AAL: auth.AAL2}
	if _, err := service.create(ctx, athlete, orgID.String(), "Sem permissão"); !errors.Is(err, errAccessDenied) {
		t.Fatal("athlete was not rejected")
	}
	handler := auth.Middleware(testVerifier{}, testResolver{actor: owner})(NewCreateTrainingGroupHandler(pool))
	request := httptest.NewRequest(http.MethodPost, "/v1/organizations/"+orgID.String()+"/training-groups", strings.NewReader(`{"name":"Turma HTTP","location":"Quadra de teste","schedule":[{"weekday":4,"starts_at":"19:00","ends_at":"20:00"}]}`))
	request.SetPathValue("organization_id", orgID.String())
	request.Header.Set("X-Organization-ID", orgID.String())
	request.Header.Set("Authorization", "Bearer fixture")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("HTTP create status = %d", response.Code)
	}
	date := futureTuesday
	dateText := date.Format("2006-01-02")
	windowQuery := "?from=" + dateText + "&to=" + date.AddDate(0, 0, 2).Format("2006-01-02")
	ownerSessions := auth.Middleware(testVerifier{}, testResolver{actor: owner})(NewTrainingSessionsHandler(pool))
	ownerWindow := windowQuery + "&training_group_id=" + group.ID.String()
	listRequest := httptest.NewRequest(http.MethodGet, "/v1/organizations/"+orgID.String()+"/training-sessions"+ownerWindow, nil)
	listRequest.SetPathValue("organization_id", orgID.String())
	listRequest.Header.Set("X-Organization-ID", orgID.String())
	listRequest.Header.Set("Authorization", "Bearer fixture")
	listResponse := httptest.NewRecorder()
	ownerSessions.ServeHTTP(listResponse, listRequest)
	var listed struct {
		Items []trainingSession `json:"items"`
	}
	if listResponse.Code != http.StatusOK || json.Unmarshal(listResponse.Body.Bytes(), &listed) != nil || len(listed.Items) != 1 || !listed.Items[0].Recurring || listed.Items[0].StartsAt != "18:15" {
		t.Fatalf("weekly routine was not projected into the agenda (status %d)", listResponse.Code)
	}
	pastDateText := pastTuesday.Format("2006-01-02")
	pastRequest := httptest.NewRequest(http.MethodGet, "/v1/organizations/"+orgID.String()+"/training-sessions?from="+pastDateText+"&to="+pastDateText+"&training_group_id="+group.ID.String(), nil)
	pastRequest.SetPathValue("organization_id", orgID.String())
	pastRequest.Header.Set("X-Organization-ID", orgID.String())
	pastRequest.Header.Set("Authorization", "Bearer fixture")
	pastResponse := httptest.NewRecorder()
	ownerSessions.ServeHTTP(pastResponse, pastRequest)
	var pastListed struct {
		Items []trainingSession `json:"items"`
	}
	if pastResponse.Code != http.StatusOK || json.Unmarshal(pastResponse.Body.Bytes(), &pastListed) != nil || len(pastListed.Items) != 1 || pastListed.Items[0].StartsAt != "18:00" || pastListed.Items[0].Location != "Campo de teste" {
		t.Fatalf("historical schedule version was not preserved in agenda (status %d)", pastResponse.Code)
	}
	mutation := `{"training_group_id":"` + group.ID.String() + `","session_date":"` + dateText + `","starts_at":"18:30","ends_at":"19:30","location":"Campo alternativo","status":"changed","reason":"Manutenção do campo"}`
	changeRequest := httptest.NewRequest(http.MethodPatch, "/v1/organizations/"+orgID.String()+"/training-groups/"+group.ID.String()+"/sessions/"+dateText, strings.NewReader(mutation))
	changeRequest.SetPathValue("organization_id", orgID.String())
	changeRequest.SetPathValue("training_group_id", group.ID.String())
	changeRequest.SetPathValue("session_date", dateText)
	changeRequest.Header.Set("X-Organization-ID", orgID.String())
	changeRequest.Header.Set("Authorization", "Bearer fixture")
	changeResponse := httptest.NewRecorder()
	ownerSessions.ServeHTTP(changeResponse, changeRequest)
	if changeResponse.Code != http.StatusOK {
		t.Fatalf("weekly occurrence change status = %d", changeResponse.Code)
	}
	listRequest = httptest.NewRequest(http.MethodGet, "/v1/organizations/"+orgID.String()+"/training-sessions"+ownerWindow, nil)
	listRequest.SetPathValue("organization_id", orgID.String())
	listRequest.Header.Set("X-Organization-ID", orgID.String())
	listRequest.Header.Set("Authorization", "Bearer fixture")
	listResponse = httptest.NewRecorder()
	ownerSessions.ServeHTTP(listResponse, listRequest)
	listed = struct {
		Items []trainingSession `json:"items"`
	}{}
	if listResponse.Code != http.StatusOK || json.Unmarshal(listResponse.Body.Bytes(), &listed) != nil || len(listed.Items) != 1 || listed.Items[0].Status != "changed" || !listed.Items[0].Recurring {
		t.Fatalf("dated override did not replace the weekly projection (status %d)", listResponse.Code)
	}
	var historyCount int
	if err := admin.QueryRow(ctx, `select count(*) from app.training_session_history where organization_id=$1 and training_group_id=$2 and session_date=$3`, orgID, group.ID, date).Scan(&historyCount); err != nil || historyCount != 1 {
		t.Fatal("dated change was not preserved in history")
	}
	var noticeCount int
	if err := admin.QueryRow(ctx, `select count(*) from app.athlete_training_notices where organization_id=$1 and training_session_id=(select id from app.training_sessions where organization_id=$1 and training_group_id=$2 and session_date=$3 and not is_extraordinary)`, orgID, group.ID, date).Scan(&noticeCount); err != nil || noticeCount != 1 {
		t.Fatal("schedule change did not persist exactly one in-app athlete notice")
	}
	createExtraordinary := func(start string) trainingSession {
		body := `{"training_group_id":"` + group.ID.String() + `","session_date":"` + dateText + `","starts_at":"` + start + `","ends_at":"21:30","location":"Campo extra","status":"confirmed"}`
		request := httptest.NewRequest(http.MethodPost, "/v1/organizations/"+orgID.String()+"/training-sessions", strings.NewReader(body))
		request.SetPathValue("organization_id", orgID.String())
		request.Header.Set("X-Organization-ID", orgID.String())
		request.Header.Set("Authorization", "Bearer fixture")
		response := httptest.NewRecorder()
		ownerSessions.ServeHTTP(response, request)
		var created trainingSession
		if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &created) != nil || !created.Extraordinary {
			t.Fatalf("extraordinary session creation failed (status %d)", response.Code)
		}
		return created
	}
	createExtraordinary("20:00")
	secondExtraordinary := createExtraordinary("20:30")
	conflictingPatch := `{"training_group_id":"` + group.ID.String() + `","session_date":"` + dateText + `","starts_at":"20:00","ends_at":"21:30","location":"Campo extra","status":"changed","reason":"Ajuste fictício"}`
	conflictRequest := httptest.NewRequest(http.MethodPatch, "/v1/organizations/"+orgID.String()+"/training-sessions/"+secondExtraordinary.ID, strings.NewReader(conflictingPatch))
	conflictRequest.SetPathValue("organization_id", orgID.String())
	conflictRequest.SetPathValue("session_id", secondExtraordinary.ID)
	conflictRequest.Header.Set("X-Organization-ID", orgID.String())
	conflictRequest.Header.Set("Authorization", "Bearer fixture")
	conflictResponse := httptest.NewRecorder()
	ownerSessions.ServeHTTP(conflictResponse, conflictRequest)
	if conflictResponse.Code != http.StatusConflict {
		t.Fatalf("duplicate extraordinary-session update status = %d, want 409", conflictResponse.Code)
	}
	athlete = auth.AuthenticatedContext{SubjectID: athleteSubject, ProfileID: athleteProfile, SessionID: uuid.New(), AAL: auth.AAL1}
	athleteSessions := auth.Middleware(testVerifier{}, testResolver{actor: athlete})(NewAthleteSessionsHandler(pool))
	athleteRequest := httptest.NewRequest(http.MethodGet, "/v1/me/athlete/training-sessions"+windowQuery, nil)
	athleteRequest.Header.Set("X-Organization-ID", orgID.String())
	athleteRequest.Header.Set("Authorization", "Bearer fixture")
	athleteResponse := httptest.NewRecorder()
	athleteSessions.ServeHTTP(athleteResponse, athleteRequest)
	var athleteItems struct {
		Items []trainingSession `json:"items"`
	}
	if athleteResponse.Code != http.StatusOK || json.Unmarshal(athleteResponse.Body.Bytes(), &athleteItems) != nil || len(athleteItems.Items) != 3 {
		t.Fatalf("athlete agenda returned %d items for the linked group (status %d)", len(athleteItems.Items), athleteResponse.Code)
	}
	for _, item := range athleteItems.Items {
		if item.GroupID != group.ID {
			t.Fatal("athlete agenda exposed an unlinked group")
		}
	}
	otherOrgRequest := httptest.NewRequest(http.MethodGet, "/v1/me/athlete/training-sessions"+windowQuery, nil)
	otherOrgRequest.Header.Set("X-Organization-ID", otherOrg.String())
	otherOrgRequest.Header.Set("Authorization", "Bearer fixture")
	otherOrgResponse := httptest.NewRecorder()
	athleteSessions.ServeHTTP(otherOrgResponse, otherOrgRequest)
	if otherOrgResponse.Code != http.StatusForbidden {
		t.Fatalf("cross-organization athlete agenda status = %d, want 403", otherOrgResponse.Code)
	}
	noticeHandler := auth.Middleware(testVerifier{}, testResolver{actor: athlete})(NewAthleteTrainingNoticesHandler(pool))
	noticeRequest := httptest.NewRequest(http.MethodGet, "/v1/me/athlete/training-notices", nil)
	noticeRequest.Header.Set("X-Organization-ID", orgID.String())
	noticeRequest.Header.Set("Authorization", "Bearer fixture")
	noticeResponse := httptest.NewRecorder()
	noticeHandler.ServeHTTP(noticeResponse, noticeRequest)
	var notices struct {
		Items []athleteTrainingNotice `json:"items"`
	}
	if noticeResponse.Code != http.StatusOK || json.Unmarshal(noticeResponse.Body.Bytes(), &notices) != nil || len(notices.Items) != 1 || notices.Items[0].Status != "changed" {
		t.Fatalf("athlete notice query returned unexpected response (status %d)", noticeResponse.Code)
	}
	cancelMutation := `{"training_group_id":"` + group.ID.String() + `","session_date":"` + dateText + `","starts_at":"18:30","ends_at":"19:30","location":"Campo alternativo","status":"cancelled","reason":"Interdição fictícia"}`
	cancelRequest := httptest.NewRequest(http.MethodPatch, "/v1/organizations/"+orgID.String()+"/training-groups/"+group.ID.String()+"/sessions/"+dateText, strings.NewReader(cancelMutation))
	cancelRequest.SetPathValue("organization_id", orgID.String())
	cancelRequest.SetPathValue("training_group_id", group.ID.String())
	cancelRequest.SetPathValue("session_date", dateText)
	cancelRequest.Header.Set("X-Organization-ID", orgID.String())
	cancelRequest.Header.Set("Authorization", "Bearer fixture")
	cancelResponse := httptest.NewRecorder()
	ownerSessions.ServeHTTP(cancelResponse, cancelRequest)
	if cancelResponse.Code != http.StatusOK || !strings.Contains(cancelResponse.Body.String(), `"status":"cancelled"`) {
		t.Fatalf("weekly occurrence cancellation status = %d, want 200 and cancelled", cancelResponse.Code)
	}
	noticeRequest = httptest.NewRequest(http.MethodGet, "/v1/me/athlete/training-notices", nil)
	noticeRequest.Header.Set("X-Organization-ID", orgID.String())
	noticeRequest.Header.Set("Authorization", "Bearer fixture")
	noticeResponse = httptest.NewRecorder()
	noticeHandler.ServeHTTP(noticeResponse, noticeRequest)
	notices = struct {
		Items []athleteTrainingNotice `json:"items"`
	}{}
	if noticeResponse.Code != http.StatusOK || json.Unmarshal(noticeResponse.Body.Bytes(), &notices) != nil || len(notices.Items) != 1 || notices.Items[0].Status != "cancelled" {
		t.Fatalf("athlete cancellation notice query returned unexpected response (status %d)", noticeResponse.Code)
	}
	unlinkedAthlete := auth.AuthenticatedContext{SubjectID: unlinkedSubject, ProfileID: unlinkedProfile, SessionID: uuid.New(), AAL: auth.AAL1}
	unlinkedSessions := auth.Middleware(testVerifier{}, testResolver{actor: unlinkedAthlete})(NewAthleteSessionsHandler(pool))
	unlinkedRequest := httptest.NewRequest(http.MethodGet, "/v1/me/athlete/training-sessions"+windowQuery, nil)
	unlinkedRequest.Header.Set("X-Organization-ID", orgID.String())
	unlinkedRequest.Header.Set("Authorization", "Bearer fixture")
	unlinkedResponse := httptest.NewRecorder()
	unlinkedSessions.ServeHTTP(unlinkedResponse, unlinkedRequest)
	unlinkedItems := struct {
		Items []trainingSession `json:"items"`
	}{}
	if unlinkedResponse.Code != http.StatusOK || json.Unmarshal(unlinkedResponse.Body.Bytes(), &unlinkedItems) != nil || len(unlinkedItems.Items) != 0 {
		t.Fatalf("unlinked athlete could see another athlete's agenda (status %d)", unlinkedResponse.Code)
	}
	unlinkedNoticeHandler := auth.Middleware(testVerifier{}, testResolver{actor: unlinkedAthlete})(NewAthleteTrainingNoticesHandler(pool))
	unlinkedNoticeResponse := httptest.NewRecorder()
	unlinkedNoticeRequest := httptest.NewRequest(http.MethodGet, "/v1/me/athlete/training-notices", nil)
	unlinkedNoticeRequest.Header.Set("X-Organization-ID", orgID.String())
	unlinkedNoticeRequest.Header.Set("Authorization", "Bearer fixture")
	unlinkedNoticeHandler.ServeHTTP(unlinkedNoticeResponse, unlinkedNoticeRequest)
	unlinkedNotices := struct {
		Items []athleteTrainingNotice `json:"items"`
	}{}
	if unlinkedNoticeResponse.Code != http.StatusOK || json.Unmarshal(unlinkedNoticeResponse.Body.Bytes(), &unlinkedNotices) != nil || len(unlinkedNotices.Items) != 0 {
		t.Fatalf("unlinked athlete could see another athlete's notices (status %d)", unlinkedNoticeResponse.Code)
	}
	otherNoticeRequest := httptest.NewRequest(http.MethodGet, "/v1/me/athlete/training-notices", nil)
	otherNoticeRequest.Header.Set("X-Organization-ID", otherOrg.String())
	otherNoticeRequest.Header.Set("Authorization", "Bearer fixture")
	otherNoticeResponse := httptest.NewRecorder()
	noticeHandler.ServeHTTP(otherNoticeResponse, otherNoticeRequest)
	if otherNoticeResponse.Code != http.StatusForbidden {
		t.Fatalf("cross-organization notice status = %d, want 403", otherNoticeResponse.Code)
	}
	var count int
	if err := admin.QueryRow(ctx, "select count(*) from app.training_groups where organization_id = $1", orgID).Scan(&count); err != nil || count != 2 {
		t.Fatal("unexpected persisted groups")
	}
	owner.AAL = auth.AAL1
	if _, err := service.remove(ctx, owner, orgID.String(), group.ID); !errors.Is(err, errAccessDenied) {
		t.Fatal("group removal without AAL2 was not rejected")
	}
	owner.AAL = auth.AAL2
	athleteActor := auth.AuthenticatedContext{SubjectID: athleteSubject, ProfileID: athleteProfile, SessionID: uuid.New(), AAL: auth.AAL2}
	if _, err := service.remove(ctx, athleteActor, orgID.String(), group.ID); !errors.Is(err, errAccessDenied) {
		t.Fatal("group removal by non-owner was not rejected")
	}
	if _, err := service.remove(ctx, owner, otherOrg.String(), group.ID); !errors.Is(err, authorization.ErrUnauthorized) {
		t.Fatal("cross-organization group removal was not rejected")
	}
	if _, err := service.remove(ctx, owner, orgID.String(), group.ID); err != nil {
		t.Fatal("group with athletes and history was not archived")
	}
	var archivedStatus string
	if err := admin.QueryRow(ctx, `select status from app.training_groups where organization_id=$1 and id=$2`, orgID, group.ID).Scan(&archivedStatus); err != nil || archivedStatus != "archived" {
		t.Fatal("archiving did not preserve the group record")
	}
	activeGroups, err := service.list(ctx, owner, orgID.String(), false)
	if err != nil || len(activeGroups) != 1 || activeGroups[0].ID == group.ID {
		t.Fatal("archived group still appears in active group queries")
	}
	allGroups, err := service.list(ctx, owner, orgID.String(), true)
	if err != nil || len(allGroups) != 2 {
		t.Fatal("archived group was not retained in administrative history queries")
	}
	var retainedSessions, retainedLinks int
	if err := admin.QueryRow(ctx, `select count(*) from app.training_sessions where organization_id=$1 and training_group_id=$2`, orgID, group.ID).Scan(&retainedSessions); err != nil || retainedSessions != 3 {
		t.Fatal("archiving removed historical or scheduled session records")
	}
	if err := admin.QueryRow(ctx, `select count(*) from app.training_group_athletes where organization_id=$1 and training_group_id=$2`, orgID, group.ID).Scan(&retainedLinks); err != nil || retainedLinks != 1 {
		t.Fatal("archiving removed athlete membership history")
	}
	empty, err := service.createWithRoutine(ctx, owner, orgID.String(), trainingGroup{Name: "Turma vazia", Location: "", Schedule: []groupSchedule{{Weekday: 5, StartsAt: "18:00", EndsAt: "19:00"}}})
	if err != nil {
		t.Fatal("could not create disposable empty test group")
	}
	if action, err := service.remove(ctx, owner, orgID.String(), empty.ID); err != nil || action != "deleted" {
		t.Fatal("empty group without history was not deleted")
	}
	var remainingGroup bool
	if err := admin.QueryRow(ctx, `select exists(select 1 from app.training_groups where organization_id=$1 and id=$2)`, orgID, empty.ID).Scan(&remainingGroup); err != nil || remainingGroup {
		t.Fatal("empty group still exists after confirmed deletion")
	}
}

type testVerifier struct{}

func (testVerifier) Verify(context.Context, string) (auth.VerifiedToken, error) {
	return auth.VerifiedToken{}, nil
}

type testResolver struct{ actor auth.AuthenticatedContext }

func (r testResolver) Resolve(context.Context, auth.VerifiedToken, string) (auth.AuthenticatedContext, error) {
	return r.actor, nil
}

func TestTrainingGroupHandlerRejectsUnauthenticated(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/v1/organizations/invalid/training-groups", strings.NewReader(`{"name":"Fictícia"}`))
	response := httptest.NewRecorder()
	NewCreateTrainingGroupHandler(nil).ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", response.Code)
	}
}
