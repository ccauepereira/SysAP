package academy

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/ccauepereira/SysAP/apps/api/internal/identity"
	"github.com/ccauepereira/SysAP/apps/api/internal/platform/auth"
	"github.com/ccauepereira/SysAP/apps/api/internal/platform/database"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// This suite must only run against an explicitly provisioned disposable
// PostgreSQL instance with all migrations applied. The administrative URL
// needs permission to SET LOCAL session_replication_role for ID-scoped cleanup;
// no reset, migration, shared fixture, or external service is used.
func TestAttendancePostgresIntegration(t *testing.T) {
	if os.Getenv("SYSAP_ATTENDANCE_DISPOSABLE_DATABASE") != "yes" {
		t.Skip("requires explicit disposable PostgreSQL opt-in")
	}
	url := os.Getenv("SYSAP_ATTENDANCE_TEST_DATABASE_URL")
	if url == "" {
		t.Fatal("SYSAP_ATTENDANCE_TEST_DATABASE_URL must identify the disposable database")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal("cannot configure isolated administrative pool")
	}
	t.Cleanup(admin.Close)
	pool, err := database.NewPool(ctx, url)
	if err != nil {
		t.Fatal("cannot configure isolated application pool")
	}
	t.Cleanup(pool.Close)
	// Fail before creating fixtures if this disposable database does not permit
	// cleanup of the last synthetic owner in a session-local transaction.
	cleanupProbe, err := admin.Begin(ctx)
	if err != nil {
		t.Fatal("cannot start disposable cleanup capability check")
	}
	_, err = cleanupProbe.Exec(ctx, `set local session_replication_role = replica`)
	_ = cleanupProbe.Rollback(ctx)
	if err != nil {
		t.Fatal("disposable database must allow session-local fixture cleanup")
	}

	org, otherOrg := uuid.New(), uuid.New()
	group, destinationGroup, otherGroup := uuid.New(), uuid.New(), uuid.New()
	ownerID, ownerSubject, ownerSession, ownerAAL1Session := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	athlete1, athlete2, subject1, subject2 := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	session1, session2 := uuid.New(), uuid.New()
	extra, cancelled, lockSession := uuid.New(), uuid.New(), uuid.New()
	profiles := []uuid.UUID{ownerID, athlete1, athlete2}
	subjects := []uuid.UUID{ownerSubject, subject1, subject2}
	orgs := []uuid.UUID{org, otherOrg}
	// The last-owner trigger prevents ordinary removal of a test organization.
	// Bypass triggers only in this cleanup transaction, with exact generated IDs.
	t.Cleanup(func() {
		tx, e := admin.Begin(ctx)
		if e != nil {
			t.Errorf("begin ID-scoped cleanup: %v", e)
			return
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, e = tx.Exec(ctx, `set local session_replication_role = replica`); e != nil {
			t.Errorf("cleanup requires disposable superuser: %v", e)
			return
		}
		for _, q := range []struct {
			sql string
			ids []uuid.UUID
		}{
			{`delete from app.attendance_audit where organization_id=any($1::uuid[])`, orgs},
			{`delete from app.attendance_records where organization_id=any($1::uuid[])`, orgs},
			{`delete from app.attendance_occurrences where organization_id=any($1::uuid[])`, orgs},
			{`delete from app.athlete_training_notices where organization_id=any($1::uuid[])`, orgs},
			{`delete from app.training_session_history where organization_id=any($1::uuid[])`, orgs},
			{`delete from app.training_group_schedule_history where organization_id=any($1::uuid[])`, orgs},
			{`delete from app.training_sessions where organization_id=any($1::uuid[])`, orgs},
			{`delete from app.training_group_schedules where organization_id=any($1::uuid[])`, orgs},
			{`delete from app.training_group_athletes where organization_id=any($1::uuid[])`, orgs},
			{`delete from app.training_groups where organization_id=any($1::uuid[])`, orgs},
			{`delete from app.auth_sessions where profile_id=any($1::uuid[])`, profiles},
			{`delete from app.mfa_factors where profile_id=any($1::uuid[])`, profiles},
			{`delete from app.organization_memberships where organization_id=any($1::uuid[])`, orgs},
			{`delete from app.athlete_profiles where id=any($1::uuid[])`, profiles},
			{`delete from app.profiles where id=any($1::uuid[])`, profiles},
			{`delete from app.organizations where id=any($1::uuid[])`, orgs},
			{`delete from auth.users where id=any($1::uuid[])`, subjects},
		} {
			if _, e = tx.Exec(ctx, q.sql, q.ids); e != nil {
				t.Errorf("ID-scoped cleanup failed: %v", e)
				return
			}
		}
		if e = tx.Commit(ctx); e != nil {
			t.Errorf("commit cleanup: %v", e)
		}
	})

	fortaleza, err := time.LoadLocation("America/Fortaleza")
	if err != nil {
		t.Fatal(err)
	}
	day := time.Now().In(fortaleza).AddDate(0, 0, -2)
	date := day.Format("2006-01-02")
	before := day.AddDate(0, 0, -10)
	queries := []struct {
		sql  string
		args []any
	}{
		{`insert into auth.users(id,aud,role,email,raw_app_meta_data,raw_user_meta_data,created_at,updated_at) values($1,'authenticated','authenticated',$2,'{}','{}',now(),now()),($3,'authenticated','authenticated',$4,'{}','{}',now(),now()),($5,'authenticated','authenticated',$6,'{}','{}',now(),now())`, []any{ownerSubject, ownerSubject.String() + "@example.test", subject1, subject1.String() + "@example.test", subject2, subject2.String() + "@example.test"}},
		{`insert into app.organizations(id,name,timezone,status) values($1,'Fictional attendance','America/Fortaleza','active'),($2,'Fictional other','America/Fortaleza','active')`, []any{org, otherOrg}},
		{`insert into app.profiles(id,auth_user_id,full_name) values($1,$2,'Fictional owner'),($3,$4,'Fictional athlete one'),($5,$6,'Fictional athlete two')`, []any{ownerID, ownerSubject, athlete1, subject1, athlete2, subject2}},
		{`insert into app.athlete_profiles(id,organization_id,enrollment_number,display_name,phone_e164,status) values($1,$2,$3,'Athlete one','+15555550123','activated'),($4,$2,$5,'Athlete two','+15555550124','activated')`, []any{athlete1, org, attendanceTestEnrollment(athlete1), athlete2, attendanceTestEnrollment(athlete2)}},
		{`insert into app.organization_memberships(organization_id,profile_id,role,status,created_at) values($1,$2,'owner','active',$5),($1,$3,'athlete','active',$5),($1,$4,'athlete','active',$5)`, []any{org, ownerID, athlete1, athlete2, before}},
		{`insert into app.auth_sessions(session_id,profile_id,organization_id,assurance_level) values($1,$2,$3,'aal2'),($4,$5,$3,'aal1'),($6,$7,$3,'aal1'),($8,$2,$3,'aal1')`, []any{ownerSession, ownerID, org, session1, athlete1, session2, athlete2, ownerAAL1Session}},
		{`insert into app.mfa_factors(profile_id,provider_factor_id,status,verified_at) values($1,$2,'verified',now())`, []any{ownerID, uuid.New()}},
		{`insert into app.training_groups(id,organization_id,name,created_at) values($1,$2,'Fictional group',$6),($3,$2,'Fictional destination',$6),($4,$5,'Other group',$6)`, []any{group, org, destinationGroup, otherGroup, otherOrg, before}},
		{`insert into app.training_group_schedules(organization_id,training_group_id,weekday,starts_at,ends_at,created_at) values($1,$2,$3,'10:00','11:00',$4)`, []any{org, group, int(day.Weekday()), before}},
		{`insert into app.training_group_athletes(organization_id,training_group_id,athlete_profile_id,created_at) values($1,$2,$3,$5),($1,$2,$4,$5)`, []any{org, group, athlete1, athlete2, before}},
		{`insert into app.training_sessions(id,organization_id,training_group_id,session_date,starts_at,ends_at,status,reason,is_extraordinary,created_by_profile_id,updated_by_profile_id) values($1,$3,$4,$5,'12:00','13:00','confirmed',null,true,$6,$6),($2,$3,$4,$5,'14:00','15:00','cancelled','Fictional cancellation',true,$6,$6),($7,$3,$4,$5,'16:00','17:00','confirmed',null,true,$6,$6)`, []any{extra, cancelled, org, group, date, ownerID, lockSession}},
	}
	for _, q := range queries {
		if _, err := admin.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatalf("create synthetic fixture: %v", err)
		}
	}
	owner := auth.AuthenticatedContext{SubjectID: ownerSubject, ProfileID: ownerID, SessionID: ownerSession, AAL: auth.AAL2}
	first := auth.AuthenticatedContext{SubjectID: subject1, ProfileID: athlete1, SessionID: session1, AAL: auth.AAL1}
	second := auth.AuthenticatedContext{SubjectID: subject2, ProfileID: athlete2, SessionID: session2, AAL: auth.AAL1}
	call := func(actor auth.AuthenticatedContext, athlete bool, orgID uuid.UUID, method, query string, body any) *httptest.ResponseRecorder {
		var payload []byte
		if body != nil {
			payload, _ = json.Marshal(body)
		}
		var handler http.Handler = NewAttendanceAdminHandler(pool)
		if athlete {
			handler = NewAttendanceAthleteHandler(pool)
		}
		handler = auth.Middleware(testVerifier{}, testResolver{actor: actor})(handler)
		req := httptest.NewRequest(method, "/attendance"+query, bytes.NewReader(payload))
		req.SetPathValue("organization_id", orgID.String())
		req.Header.Set("X-Organization-ID", orgID.String())
		req.Header.Set("Authorization", "Bearer synthetic")
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		return res
	}
	decision := attendanceInput{Occurrence: "routine:" + group.String() + ":" + date, GroupID: group, Date: date, AthleteID: athlete1, Status: AttendancePresent}
	openInput := struct {
		Occurrence string    `json:"occurrence"`
		GroupID    uuid.UUID `json:"training_group_id"`
		Date       string    `json:"session_date"`
	}{decision.Occurrence, group, date}
	open := func(actor auth.AuthenticatedContext, orgID uuid.UUID, input any) *httptest.ResponseRecorder {
		payload, _ := json.Marshal(input)
		handler := auth.Middleware(testVerifier{}, testResolver{actor: actor})(NewAttendanceOpenHandler(pool))
		req := httptest.NewRequest(http.MethodPost, "/attendance/open", bytes.NewReader(payload))
		req.SetPathValue("organization_id", orgID.String())
		req.Header.Set("X-Organization-ID", orgID.String())
		req.Header.Set("Authorization", "Bearer synthetic")
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		return res
	}
	openedResponse := open(owner, org, openInput)
	var opened attendanceOpenResult
	if openedResponse.Code != http.StatusOK || json.Unmarshal(openedResponse.Body.Bytes(), &opened) != nil || opened.OccurrenceID == uuid.Nil || len(opened.Roster) != 2 {
		t.Fatalf("open empty attendance: %d %s", openedResponse.Code, openedResponse.Body.String())
	}
	for _, row := range opened.Roster {
		if row.Name == "" || row.Status != nil || row.Version != nil {
			t.Fatal("opening must return named, unrecorded athletes")
		}
	}
	var openedRecords int
	if err := admin.QueryRow(ctx, `select count(*) from app.attendance_records where organization_id=$1 and occurrence_id=$2`, org, opened.OccurrenceID).Scan(&openedRecords); err != nil || openedRecords != 0 {
		t.Fatal("opening must not record attendance")
	}
	startOpen := make(chan struct{})
	openResults := make(chan *httptest.ResponseRecorder, 2)
	var openWG sync.WaitGroup
	for i := 0; i < 2; i++ {
		openWG.Add(1)
		go func() { defer openWG.Done(); <-startOpen; openResults <- open(owner, org, openInput) }()
	}
	close(startOpen)
	openWG.Wait()
	close(openResults)
	for res := range openResults {
		var again attendanceOpenResult
		if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &again) != nil || again.OccurrenceID != opened.OccurrenceID {
			t.Fatalf("idempotent concurrent open: %d %s", res.Code, res.Body.String())
		}
	}
	// A future workout must not create a snapshot that would lock its schedule.
	futureInput := openInput
	futureInput.Date = day.AddDate(0, 0, 7).Format("2006-01-02")
	futureInput.Occurrence = "routine:" + group.String() + ":" + futureInput.Date
	if res := open(owner, org, futureInput); res.Code != http.StatusConflict {
		t.Fatalf("future opening status = %d, want conflict", res.Code)
	}
	var futureCount int
	if err := admin.QueryRow(ctx, `select count(*) from app.attendance_occurrences where organization_id=$1 and training_group_id=$2 and session_date=$3`, org, group, futureInput.Date).Scan(&futureCount); err != nil || futureCount != 0 {
		t.Fatal("future opening created a snapshot")
	}
	futureStart, err := attendanceOriginalStart(futureInput.Date, "10:00")
	if err != nil {
		t.Fatal(err)
	}
	ownerDB := database.AuthenticatedContext{SubjectID: pgtype.UUID{Bytes: ownerSubject, Valid: true}, SessionID: pgtype.UUID{Bytes: ownerSession, Valid: true}, OrganizationID: pgtype.UUID{Bytes: org, Valid: true}}
	err = pool.WithAuthenticatedContext(ctx, ownerDB, func(tx pgx.Tx) error {
		_, e := tx.Exec(ctx, `insert into app.attendance_occurrences(organization_id,training_group_id,session_date,original_starts_at,original_ends_at) values($1,$2,$3,$4,$5)`, org, group, futureInput.Date, futureStart, futureStart.Add(time.Hour))
		return e
	})
	var futureDBError *pgconn.PgError
	if !errors.As(err, &futureDBError) || futureDBError.Message != "attendance_future_session" {
		t.Fatalf("database future snapshot guard failed: %v", err)
	}
	// Hold the extraordinary row, wait until opening blocks on it, and verify
	// that opening has not already locked the group. This checks lock order
	// against the session-edit path without relying on scheduler timing.
	heldSession, err := admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = heldSession.Rollback(ctx) }()
	if _, err := heldSession.Exec(ctx, `select id from app.training_sessions where id=$1 for update`, lockSession); err != nil {
		t.Fatal(err)
	}
	lockInput := openInput
	lockInput.Occurrence = lockSession.String()
	lockResult := make(chan *httptest.ResponseRecorder, 1)
	go func() { lockResult <- open(owner, org, lockInput) }()
	deadline := time.Now().Add(5 * time.Second)
	var waiting bool
	for time.Now().Before(deadline) {
		if err := admin.QueryRow(ctx, `select exists(select 1 from pg_stat_activity where datname=current_database() and wait_event_type='Lock' and position('is_extraordinary=true for update' in query)>0)`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !waiting {
		t.Fatal("opening did not wait on the session row")
	}
	groupProbe, err := admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, probeErr := groupProbe.Exec(ctx, `select id from app.training_groups where id=$1 for update nowait`, group)
	_ = groupProbe.Rollback(ctx)
	if probeErr != nil {
		t.Fatalf("opening acquired group before session: %v", probeErr)
	}
	if err := heldSession.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case res := <-lockResult:
		if res.Code != http.StatusOK {
			t.Fatalf("opening after session unlock: %d %s", res.Code, res.Body.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("opening did not finish after session unlock")
	}
	var openedOccurrences int
	if err := admin.QueryRow(ctx, `select count(*) from app.attendance_occurrences where organization_id=$1 and training_group_id=$2 and session_date=$3 and extraordinary_session_id is null`, org, group, date).Scan(&openedOccurrences); err != nil || openedOccurrences != 1 {
		t.Fatal("concurrent opens created duplicate occurrences")
	}
	cancelledInput := openInput
	cancelledInput.Occurrence = cancelled.String()
	if res := open(owner, org, cancelledInput); res.Code != http.StatusConflict {
		t.Fatalf("opening cancelled occurrence: %d", res.Code)
	}
	aal1Open := owner
	aal1Open.AAL = auth.AAL1
	if res := open(aal1Open, org, openInput); res.Code != http.StatusForbidden {
		t.Fatalf("AAL1 open: %d", res.Code)
	}
	post := func(in attendanceInput) *httptest.ResponseRecorder {
		return call(owner, false, org, http.MethodPost, "", in)
	}
	response := post(decision)
	var saved attendanceResult
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &saved) != nil || saved.Version != 1 || saved.Status != AttendancePresent {
		t.Fatalf("initial attendance: HTTP %d %s", response.Code, response.Body.String())
	}
	if saved.OccurrenceID != opened.OccurrenceID {
		t.Fatal("decision did not reuse opened occurrence")
	}
	var roster []attendanceRosterEntry
	response = call(owner, false, org, http.MethodGet, "?occurrence_id="+saved.OccurrenceID.String(), nil)
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &roster) != nil {
		t.Fatalf("roster: HTTP %d %s", response.Code, response.Body.String())
	}
	var unrecorded bool
	for _, row := range roster {
		if row.AthleteID == athlete2 && row.Status == nil && row.Version == nil {
			unrecorded = true
		}
	}
	if !unrecorded {
		t.Fatal("eligible athlete without a decision must be unrecorded, not absent")
	}
	decision.AthleteID = athlete2
	decision.Status = AttendanceAbsent
	if response = post(decision); response.Code != http.StatusOK {
		t.Fatalf("record absence: %d %s", response.Code, response.Body.String())
	}
	decision.Status = AttendanceExcused
	decision.ExpectedVersion = 1
	if response = post(decision); response.Code != http.StatusOK {
		t.Fatalf("correct to excused: %d %s", response.Code, response.Body.String())
	}
	if response = post(decision); response.Code != http.StatusConflict {
		t.Fatalf("stale correction: %d", response.Code)
	}

	// SYSAP-ACADEMY-101: exactly one concurrent correction can use version 2.
	start := make(chan struct{})
	codes := make(chan int, 2)
	var wg sync.WaitGroup
	for _, status := range []AttendanceStatus{AttendancePresent, AttendanceAbsent} {
		wg.Add(1)
		go func(status AttendanceStatus) {
			defer wg.Done()
			<-start
			in := decision
			in.Status = status
			in.ExpectedVersion = 2
			codes <- post(in).Code
		}(status)
	}
	close(start)
	wg.Wait()
	close(codes)
	success, conflict := 0, 0
	for code := range codes {
		if code == http.StatusOK {
			success++
		}
		if code == http.StatusConflict {
			conflict++
		}
	}
	if success != 1 || conflict != 1 {
		t.Fatalf("concurrent corrections: success=%d conflict=%d", success, conflict)
	}
	var count, auditCount int
	var version int64
	if err := admin.QueryRow(ctx, `select count(*),max(version) from app.attendance_records where organization_id=$1 and occurrence_id=$2 and athlete_profile_id=$3`, org, saved.OccurrenceID, athlete2).Scan(&count, &version); err != nil || count != 1 || version != 3 {
		t.Fatalf("record/version mismatch: %d %d %v", count, version, err)
	}
	if err := admin.QueryRow(ctx, `select count(*) from app.attendance_audit where organization_id=$1 and occurrence_id=$2 and athlete_profile_id=$3`, org, saved.OccurrenceID, athlete2).Scan(&auditCount); err != nil || auditCount != 3 {
		t.Fatalf("audit count=%d: %v", auditCount, err)
	}
	// A current suspension must not hide an earlier recorded decision. It must
	// not, however, grant permission to create or correct a decision.
	if _, err := admin.Exec(ctx, `update app.organization_memberships set status='suspended',suspended_at=now() where organization_id=$1 and profile_id=$2`, org, athlete2); err != nil {
		t.Fatal(err)
	}
	response = call(owner, false, org, http.MethodGet, "?occurrence_id="+saved.OccurrenceID.String(), nil)
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &roster) != nil {
		t.Fatalf("suspended historical roster: %d", response.Code)
	}
	var suspendedRecorded bool
	for _, row := range roster {
		if row.AthleteID == athlete2 && row.Status != nil && row.Version != nil && *row.Version == 3 {
			suspendedRecorded = true
		}
	}
	if !suspendedRecorded {
		t.Fatal("existing attendance disappeared after suspension")
	}
	ineligible := decision
	ineligible.ExpectedVersion = 3
	ineligible.Status = AttendancePresent
	if res := post(ineligible); res.Code != http.StatusConflict {
		t.Fatalf("ineligible correction status = %d", res.Code)
	}
	ineligible.Occurrence = extra.String()
	ineligible.ExpectedVersion = 0
	if res := post(ineligible); res.Code != http.StatusConflict {
		t.Fatalf("ineligible new attendance status = %d", res.Code)
	}
	if _, err := admin.Exec(ctx, `update app.organization_memberships set status='active',suspended_at=null where organization_id=$1 and profile_id=$2`, org, athlete2); err != nil {
		t.Fatal(err)
	}

	extraInput := openInput
	extraInput.Occurrence = extra.String()
	startExtra := make(chan struct{})
	extraResults := make(chan *httptest.ResponseRecorder, 2)
	var extraWG sync.WaitGroup
	for i := 0; i < 2; i++ {
		extraWG.Add(1)
		go func() { defer extraWG.Done(); <-startExtra; extraResults <- open(owner, org, extraInput) }()
	}
	close(startExtra)
	extraWG.Wait()
	close(extraResults)
	var extraOccurrence uuid.UUID
	for res := range extraResults {
		var item attendanceOpenResult
		if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &item) != nil || item.OccurrenceID == uuid.Nil {
			t.Fatalf("concurrent first open: %d %s", res.Code, res.Body.String())
		}
		if extraOccurrence != uuid.Nil && item.OccurrenceID != extraOccurrence {
			t.Fatal("concurrent opens returned different occurrences")
		}
		extraOccurrence = item.OccurrenceID
	}
	sessionHandler := auth.Middleware(testVerifier{}, testResolver{actor: owner})(NewTrainingSessionsHandler(pool))
	cancelOpened := func() *httptest.ResponseRecorder {
		change := httptest.NewRequest(http.MethodPatch, "/training-sessions/"+extra.String(), bytes.NewBufferString(`{"session_date":"`+date+`","starts_at":"12:00","ends_at":"13:00","status":"cancelled","reason":"Synthetic cancellation"}`))
		change.SetPathValue("organization_id", org.String())
		change.SetPathValue("session_id", extra.String())
		change.Header.Set("X-Organization-ID", org.String())
		change.Header.Set("Authorization", "Bearer synthetic")
		res := httptest.NewRecorder()
		sessionHandler.ServeHTTP(res, change)
		return res
	}
	if res := cancelOpened(); res.Code != http.StatusConflict {
		t.Fatalf("cancellation after opening empty attendance: %d %s", res.Code, res.Body.String())
	}
	decision.Occurrence = extra.String()
	decision.AthleteID = athlete1
	decision.Status = AttendancePresent
	decision.ExpectedVersion = 0
	if response = post(decision); response.Code != http.StatusOK {
		t.Fatalf("extraordinary occurrence: %d %s", response.Code, response.Body.String())
	}
	response = cancelOpened()
	if response.Code != http.StatusConflict {
		t.Fatalf("cancellation after attendance: %d %s", response.Code, response.Body.String())
	}
	decision.Occurrence = cancelled.String()
	if response = post(decision); response.Code != http.StatusConflict {
		t.Fatalf("cancelled occurrence accepted: %d", response.Code)
	}
	var cancelledCount int
	if err := admin.QueryRow(ctx, `select count(*) from app.attendance_occurrences where extraordinary_session_id=$1`, cancelled).Scan(&cancelledCount); err != nil || cancelledCount != 0 {
		t.Fatal("cancelled workout created an occurrence")
	}

	withoutMFA := owner
	withoutMFA.AAL = auth.AAL1
	if response = call(withoutMFA, false, org, http.MethodPost, "", decision); response.Code != http.StatusForbidden {
		t.Fatalf("AAL1 owner: %d", response.Code)
	}
	if response = call(first, false, org, http.MethodPost, "", decision); response.Code != http.StatusForbidden {
		t.Fatalf("athlete write: %d", response.Code)
	}
	if response = call(owner, false, otherOrg, http.MethodGet, "", nil); response.Code != http.StatusForbidden {
		t.Fatalf("other organization: %d", response.Code)
	}
	response = call(first, true, org, http.MethodGet, "?athlete_profile_id="+athlete2.String(), nil)
	var self []attendanceResult
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &self) != nil || len(self) != 2 {
		t.Fatalf("athlete self query: %d %s", response.Code, response.Body.String())
	}
	for _, item := range self {
		if item.AthleteID != athlete1 {
			t.Fatal("athlete can read another athlete's attendance")
		}
	}
	response = call(second, true, org, http.MethodGet, "", nil)
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &self) != nil || len(self) != 1 || self[0].AthleteID != athlete2 {
		t.Fatalf("second athlete query: %d %s", response.Code, response.Body.String())
	}

	// Assert tenant and self restrictions at the sysap_api/RLS boundary as well.
	dbActor := database.AuthenticatedContext{SubjectID: pgtype.UUID{Bytes: subject1, Valid: true}, SessionID: pgtype.UUID{Bytes: session1, Valid: true}, OrganizationID: pgtype.UUID{Bytes: org, Valid: true}}
	if err := pool.WithAuthenticatedContext(ctx, dbActor, func(tx pgx.Tx) error {
		var own, other, cross int
		if err := tx.QueryRow(ctx, `select count(*) filter (where athlete_profile_id=$1),count(*) filter (where athlete_profile_id=$2),count(*) filter (where organization_id=$3) from app.attendance_records`, athlete1, athlete2, otherOrg).Scan(&own, &other, &cross); err != nil {
			return err
		}
		if own != 2 || other != 0 || cross != 0 {
			return fmt.Errorf("RLS exposed records: own=%d other=%d cross=%d", own, other, cross)
		}
		tag, err := tx.Exec(ctx, `update app.attendance_records set status='absent',version=version+1 where organization_id=$1 and athlete_profile_id=$2`, org, athlete1)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 0 {
			return fmt.Errorf("athlete changed attendance through RLS")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	wrongTenant := dbActor
	wrongTenant.OrganizationID = pgtype.UUID{Bytes: otherOrg, Valid: true}
	if err := pool.WithAuthenticatedContext(ctx, wrongTenant, func(tx pgx.Tx) error {
		var visible int
		if err := tx.QueryRow(ctx, `select count(*) from app.attendance_records where organization_id=$1`, org).Scan(&visible); err != nil {
			return err
		}
		if visible != 0 {
			return fmt.Errorf("RLS exposed another organization")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	aal1DB := database.AuthenticatedContext{SubjectID: pgtype.UUID{Bytes: ownerSubject, Valid: true}, SessionID: pgtype.UUID{Bytes: ownerAAL1Session, Valid: true}, OrganizationID: pgtype.UUID{Bytes: org, Valid: true}}
	if err := pool.WithAuthenticatedContext(ctx, aal1DB, func(tx pgx.Tx) error {
		var visible int
		if err := tx.QueryRow(ctx, `select count(*) from app.attendance_records where organization_id=$1`, org).Scan(&visible); err != nil {
			return err
		}
		if visible != 0 {
			return fmt.Errorf("RLS exposed attendance to AAL1 owner")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Historical transfer ends the link after the occurrence; the decision and
	// the roster must still reflect the proven interval at original start.
	transfer, err := admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = transfer.Exec(ctx, `update app.training_group_athletes set ended_at=now(),ended_reason='transfer' where organization_id=$1 and training_group_id=$2 and athlete_profile_id=$3`, org, group, athlete1); err == nil {
		_, err = transfer.Exec(ctx, `insert into app.training_group_athletes(organization_id,training_group_id,athlete_profile_id) values($1,$2,$3)`, org, destinationGroup, athlete1)
	}
	if err != nil {
		_ = transfer.Rollback(ctx)
		t.Fatal(err)
	}
	if err = transfer.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	response = call(owner, false, org, http.MethodGet, "?occurrence_id="+saved.OccurrenceID.String(), nil)
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &roster) != nil {
		t.Fatalf("historic roster: %d", response.Code)
	}
	var retained bool
	for _, row := range roster {
		if row.AthleteID == athlete1 && row.Status != nil && *row.Status == AttendancePresent {
			retained = true
		}
	}
	if !retained {
		t.Fatal("transfer erased historical eligibility or attendance")
	}

	remove := auth.Middleware(testVerifier{}, testResolver{actor: owner})(identity.NewAthleteAdminHandler(pool))
	req := httptest.NewRequest(http.MethodDelete, "/athletes/"+athlete1.String(), nil)
	req.SetPathValue("organization_id", org.String())
	req.SetPathValue("athlete_profile_id", athlete1.String())
	req.Header.Set("X-Organization-ID", org.String())
	req.Header.Set("Authorization", "Bearer synthetic")
	response = httptest.NewRecorder()
	remove.ServeHTTP(response, req)
	if response.Code != http.StatusOK {
		t.Fatalf("safe athlete removal: %d %s", response.Code, response.Body.String())
	}
	var action struct {
		Action string `json:"action"`
	}
	if json.Unmarshal(response.Body.Bytes(), &action) != nil || action.Action != "archived" {
		t.Fatalf("athlete history was not archived: %s", response.Body.String())
	}
	if action, err := (groupService{pool: pool}).remove(ctx, owner, org.String(), group); err != nil || action != "archived" {
		t.Fatalf("group history was not archived: %s %v", action, err)
	}
	if res := open(owner, org, openInput); res.Code != http.StatusOK {
		t.Fatalf("reopen existing archived group attendance: %d %s", res.Code, res.Body.String())
	}
	archivedCorrection := attendanceInput{Occurrence: openInput.Occurrence, GroupID: group, Date: date, AthleteID: athlete1, Status: AttendanceAbsent, ExpectedVersion: 1}
	if res := post(archivedCorrection); res.Code != http.StatusOK {
		t.Fatalf("correct attendance in archived group: %d %s", res.Code, res.Body.String())
	}
	if res := open(owner, org, extraInput); res.Code != http.StatusOK {
		t.Fatalf("reopen extraordinary attendance in archived group: %d %s", res.Code, res.Body.String())
	}
	archivedCorrection.Occurrence = extra.String()
	archivedCorrection.Status = AttendanceExcused
	if res := post(archivedCorrection); res.Code != http.StatusOK {
		t.Fatalf("correct extraordinary attendance in archived group: %d %s", res.Code, res.Body.String())
	}
	unknownArchived := openInput
	unknownArchived.Date = day.AddDate(0, 0, -7).Format("2006-01-02")
	unknownArchived.Occurrence = "routine:" + group.String() + ":" + unknownArchived.Date
	if res := open(owner, org, unknownArchived); res.Code != http.StatusNotFound {
		t.Fatalf("new archived occurrence status = %d", res.Code)
	}
	var records int
	if err := admin.QueryRow(ctx, `select count(*) from app.attendance_records where organization_id=$1 and athlete_profile_id=$2`, org, athlete1).Scan(&records); err != nil || records != 2 {
		t.Fatalf("safe removal lost history: %d %v", records, err)
	}
}

func attendanceTestEnrollment(id uuid.UUID) string {
	return fmt.Sprintf("2026%06d", binary.BigEndian.Uint32(id[:4])%1_000_000)
}
