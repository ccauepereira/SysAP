package identity

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/ccauepereira/SysAP/apps/api/internal/platform/auth"
	"github.com/ccauepereira/SysAP/apps/api/internal/platform/database"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

type birthdayTokenVerifier struct{ token auth.VerifiedToken }

func (v birthdayTokenVerifier) Verify(context.Context, string) (auth.VerifiedToken, error) {
	return v.token, nil
}

// TestBirthdaysIntegration requires a disposable, migrated database. The fixture
// writer must be able to insert synthetic auth users and clean up its own rows.
func TestBirthdaysIntegration(t *testing.T) {
	databaseURL := os.Getenv("SYSAP_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("SYSAP_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal("could not configure fixture database")
	}
	defer admin.Close()
	pool, err := database.NewPool(ctx, databaseURL)
	if err != nil {
		t.Fatal("could not configure API database")
	}
	defer pool.Close()
	resolver, err := auth.NewPostgresSessionResolver(pool)
	if err != nil {
		t.Fatal("could not configure session resolver")
	}
	location, err := time.LoadLocation("America/Fortaleza")
	if err != nil {
		t.Fatal("Fortaleza timezone is unavailable")
	}
	today := time.Now().In(location)
	civilDate := time.Date(today.Year(), today.Month(), today.Day(), 12, 0, 0, 0, time.UTC)
	birthDate := func(offset int) string {
		day := civilDate.AddDate(0, 0, offset)
		return fmt.Sprintf("2000-%02d-%02d", day.Month(), day.Day())
	}
	occurrence := func(offset int) string { return civilDate.AddDate(0, 0, offset).Format("2006-01-02") }

	orgA, orgB, emptyOrg := uuid.New(), uuid.New(), uuid.New()
	ownerID, ownerSubject := uuid.New(), uuid.New()
	emptyOwnerID, emptyOwnerSubject := uuid.New(), uuid.New()
	athleteID, athleteSubject := uuid.New(), uuid.New()
	trainerID, trainerSubject := uuid.New(), uuid.New()
	ownerAAL2, ownerAAL1, emptyOwnerSession, athleteSession, trainerSession := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	todayID, soonID, lastID, outsideID, inactiveID, suspendedID, foreignID := athleteID, uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	profileIDs := []uuid.UUID{ownerID, emptyOwnerID, athleteID, trainerID, soonID, lastID, outsideID, inactiveID, suspendedID, foreignID}
	subjectIDs := []uuid.UUID{ownerSubject, emptyOwnerSubject, athleteSubject, trainerSubject}
	sessionIDs := []uuid.UUID{ownerAAL2, ownerAAL1, emptyOwnerSession, athleteSession, trainerSession}
	organizationIDs := []uuid.UUID{orgA, orgB, emptyOrg}
	athleteIDs := []uuid.UUID{todayID, soonID, lastID, outsideID, inactiveID, suspendedID, foreignID}

	tx, err := admin.Begin(ctx)
	if err != nil {
		t.Fatal("could not begin synthetic fixture")
	}
	defer func() { _ = tx.Rollback(ctx) }()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, query, args...); err != nil {
			t.Fatal("could not create synthetic birthday fixture")
		}
	}
	for _, org := range organizationIDs {
		exec(`insert into app.organizations(id,name,timezone,status) values($1,'Synthetic organization','America/Fortaleza','active')`, org)
	}
	for _, subject := range subjectIDs {
		exec(`insert into auth.users(id,aud,role,email,raw_app_meta_data,raw_user_meta_data,created_at,updated_at) values($1,'authenticated','authenticated',$2,'{}'::jsonb,'{}'::jsonb,now(),now())`, subject, "fixture-"+subject.String()+"@example.test")
	}
	for _, actor := range []struct{ id, subject uuid.UUID }{{ownerID, ownerSubject}, {emptyOwnerID, emptyOwnerSubject}, {athleteID, athleteSubject}, {trainerID, trainerSubject}} {
		exec(`insert into app.profiles(id,auth_user_id,full_name) values($1,$2,'Synthetic person')`, actor.id, actor.subject)
	}
	for _, id := range []uuid.UUID{soonID, lastID, outsideID, inactiveID, suspendedID, foreignID} {
		exec(`insert into app.profiles(id,full_name) values($1,'Synthetic athlete')`, id)
	}
	for _, membership := range []struct {
		org, profile uuid.UUID
		role         string
	}{{orgA, ownerID, "owner"}, {emptyOrg, emptyOwnerID, "owner"}, {orgA, trainerID, "trainer"}} {
		exec(`insert into app.organization_memberships(id,organization_id,profile_id,role,status) values($1,$2,$3,$4,'active')`, uuid.New(), membership.org, membership.profile, membership.role)
	}
	for _, profile := range []uuid.UUID{ownerID, emptyOwnerID} {
		exec(`insert into app.mfa_factors(profile_id,provider_factor_id,status,verified_at) values($1,$2,'verified',now())`, profile, uuid.New())
	}
	for _, session := range []struct {
		id, profile, org uuid.UUID
		level            string
	}{{ownerAAL2, ownerID, orgA, "aal2"}, {ownerAAL1, ownerID, orgA, "aal1"}, {emptyOwnerSession, emptyOwnerID, emptyOrg, "aal2"}, {athleteSession, athleteID, orgA, "aal1"}, {trainerSession, trainerID, orgA, "aal1"}} {
		exec(`insert into app.auth_sessions(session_id,profile_id,organization_id,assurance_level) values($1,$2,$3,$4)`, session.id, session.profile, session.org, session.level)
	}
	seed := uuid.New()
	enrollmentBase := uint64(binary.BigEndian.Uint32(seed[:4])%100000000) * 100
	for i, athlete := range []struct {
		id, org                         uuid.UUID
		offset                          int
		profileStatus, membershipStatus string
	}{
		{todayID, orgA, 0, "activated", "active"}, {soonID, orgA, 5, "activated", "active"},
		{lastID, orgA, 30, "activated", "active"}, {outsideID, orgA, 31, "activated", "active"},
		{inactiveID, orgA, 0, "pending_activation", "active"}, {suspendedID, orgA, 0, "activated", "suspended"},
		{foreignID, orgB, 0, "activated", "active"},
	} {
		exec(`insert into app.athlete_profiles(id,organization_id,enrollment_number,display_name,phone_e164,birth_date,status) values($1,$2,$3,'Synthetic athlete','+15555550101',$4::date,$5)`, athlete.id, athlete.org, fmt.Sprintf("%010d", enrollmentBase+uint64(i)), birthDate(athlete.offset), athlete.profileStatus)
		exec(`insert into app.organization_memberships(id,organization_id,profile_id,role,status) values($1,$2,$3,'athlete',$4)`, uuid.New(), athlete.org, athlete.id, athlete.membershipStatus)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal("could not commit synthetic birthday fixture")
	}

	defer func() {
		cleanup, err := admin.Begin(ctx)
		if err != nil {
			t.Error("could not begin synthetic fixture cleanup")
			return
		}
		defer func() { _ = cleanup.Rollback(ctx) }()
		// Disable the last-owner trigger only inside this transaction. Every delete
		// is limited to UUIDs generated for this test.
		if _, err := cleanup.Exec(ctx, `set local session_replication_role = replica`); err != nil {
			t.Error("could not prepare synthetic fixture cleanup")
			return
		}
		for _, q := range []struct {
			sql string
			ids []uuid.UUID
		}{
			{`delete from app.auth_sessions where session_id = any($1::uuid[])`, sessionIDs},
			{`delete from app.mfa_factors where profile_id = any($1::uuid[])`, []uuid.UUID{ownerID, emptyOwnerID}},
			{`delete from app.organization_memberships where profile_id = any($1::uuid[])`, profileIDs},
			{`delete from app.athlete_profiles where id = any($1::uuid[])`, athleteIDs},
			{`delete from app.profiles where id = any($1::uuid[])`, profileIDs},
			{`delete from app.organizations where id = any($1::uuid[])`, organizationIDs},
			{`delete from auth.users where id = any($1::uuid[])`, subjectIDs},
		} {
			if _, err := cleanup.Exec(ctx, q.sql, q.ids); err != nil {
				t.Error("could not remove synthetic fixture rows")
				return
			}
		}
		if err := cleanup.Commit(ctx); err != nil {
			t.Error("could not commit synthetic fixture cleanup")
		}
	}()

	me := NewMeHandler(pool, slog.New(slog.NewTextHandler(io.Discard, nil))).(*meHandler)
	request := func(token auth.VerifiedToken, org uuid.UUID, self bool) *httptest.ResponseRecorder {
		t.Helper()
		var handler http.Handler = me.BirthdayHandler()
		path := "/v1/organizations/" + org.String() + "/birthdays"
		if self {
			handler, path = me, "/v1/me/athlete"
		}
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.SetPathValue("organization_id", org.String())
		req.Header.Set("X-Organization-ID", org.String())
		req.Header.Set("Authorization", "Bearer synthetic")
		response := httptest.NewRecorder()
		auth.Middleware(birthdayTokenVerifier{token}, resolver)(handler).ServeHTTP(response, req)
		return response
	}
	owner := auth.VerifiedToken{SubjectID: ownerSubject, SessionID: ownerAAL2, AAL: auth.AAL2}
	response := request(owner, orgA, false)
	if response.Code != http.StatusOK {
		t.Fatalf("owner list status = %d", response.Code)
	}
	var payload struct {
		Items []map[string]json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil || len(payload.Items) != 3 {
		t.Fatal("owner list did not contain exactly the expected active athletes")
	}
	want := map[string]string{todayID.String(): occurrence(0), soonID.String(): occurrence(5), lastID.String(): occurrence(30)}
	for _, item := range payload.Items {
		var id, date, name string
		if len(item) != 3 || json.Unmarshal(item["athlete_id"], &id) != nil || json.Unmarshal(item["date"], &date) != nil || json.Unmarshal(item["name"], &name) != nil || name == "" || want[id] != date {
			t.Fatal("birthday item did not match its expected occurrence or exposed additional fields")
		}
		delete(want, id)
	}
	if len(want) != 0 {
		t.Fatal("expected birthday occurrences were missing")
	}
	for _, tc := range []struct {
		name  string
		token auth.VerifiedToken
		org   uuid.UUID
	}{
		{"owner AAL1", auth.VerifiedToken{SubjectID: ownerSubject, SessionID: ownerAAL1, AAL: auth.AAL1}, orgA},
		{"athlete", auth.VerifiedToken{SubjectID: athleteSubject, SessionID: athleteSession, AAL: auth.AAL1}, orgA},
		{"trainer", auth.VerifiedToken{SubjectID: trainerSubject, SessionID: trainerSession, AAL: auth.AAL1}, orgA},
		{"other organization", owner, orgB},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := request(tc.token, tc.org, false).Code; got != http.StatusForbidden {
				t.Fatalf("status = %d, want 403", got)
			}
		})
	}
	empty := request(auth.VerifiedToken{SubjectID: emptyOwnerSubject, SessionID: emptyOwnerSession, AAL: auth.AAL2}, emptyOrg, false)
	var emptyPayload struct {
		Items []json.RawMessage `json:"items"`
	}
	if empty.Code != http.StatusOK || json.Unmarshal(empty.Body.Bytes(), &emptyPayload) != nil || emptyPayload.Items == nil || len(emptyPayload.Items) != 0 {
		t.Fatal("empty organization did not receive an empty list")
	}

	athlete := auth.VerifiedToken{SubjectID: athleteSubject, SessionID: athleteSession, AAL: auth.AAL1}
	self := request(athlete, orgA, true)
	var selfBody map[string]json.RawMessage
	var isBirthday bool
	if self.Code != http.StatusOK || json.Unmarshal(self.Body.Bytes(), &selfBody) != nil || json.Unmarshal(selfBody["birthday_today"], &isBirthday) != nil || !isBirthday {
		t.Fatal("athlete did not receive their own birthday indicator")
	}
	if _, exists := selfBody["birth_date"]; exists {
		t.Fatal("self response exposed birth_date")
	}
	if _, err := admin.Exec(ctx, `update app.athlete_profiles set birth_date=$2::date where id=$1`, athleteID, birthDate(1)); err != nil {
		t.Fatal("could not update synthetic birthday")
	}
	self = request(athlete, orgA, true)
	if self.Code != http.StatusOK || json.Unmarshal(self.Body.Bytes(), &selfBody) != nil || json.Unmarshal(selfBody["birthday_today"], &isBirthday) != nil || isBirthday {
		t.Fatal("athlete received a birthday indicator on a different day")
	}
	if time.Now().In(location).Format("2006-01-02") != civilDate.Format("2006-01-02") {
		t.Fatal("civil date changed during the test; rerun away from midnight")
	}
}
