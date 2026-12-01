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
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/ccauepereira/SysAP/apps/api/internal/platform/auth"
	"github.com/ccauepereira/SysAP/apps/api/internal/platform/authorization"
	"github.com/ccauepereira/SysAP/apps/api/internal/platform/database"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SYSAP-ACADEMY-901: run only against an explicitly isolated, migrated test
// database. The fixture connection must bypass RLS, SET ROLE sysap_api, and
// set session_replication_role locally for last-owner cleanup. This test does
// not exercise real JWT verification or Supabase Auth.
func TestGeneralNoticesPostgresIntegration(t *testing.T) {
	dbURL := os.Getenv("SYSAP_TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("SYSAP_TEST_DATABASE_URL is not set; isolated PostgreSQL integration not run")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal("cannot configure fixture pool")
	}
	t.Cleanup(admin.Close)
	pool, err := database.NewPool(ctx, dbURL)
	if err != nil {
		t.Fatal("cannot configure application pool")
	}
	t.Cleanup(pool.Close)

	org, otherOrg := uuid.New(), uuid.New()
	groupA, groupB, groupHistory := uuid.New(), uuid.New(), uuid.New()
	type person struct {
		profile, subject uuid.UUID
		role             string
		org              uuid.UUID
	}
	owner := person{uuid.New(), uuid.New(), "owner", org}
	athleteA := person{uuid.New(), uuid.New(), "athlete", org}
	athleteB := person{uuid.New(), uuid.New(), "athlete", org}
	otherAthlete := person{uuid.New(), uuid.New(), "athlete", otherOrg}
	trainer := person{uuid.New(), uuid.New(), "trainer", org}
	people := []person{owner, athleteA, athleteB, otherAthlete, trainer}
	sessions := make(map[uuid.UUID]uuid.UUID, len(people))
	for _, p := range people {
		sessions[p.profile] = uuid.New()
	}
	ownerAAL1Session, ownerRevokedSession, athleteRevokedSession := uuid.New(), uuid.New(), uuid.New()
	profiles, subjects := make([]uuid.UUID, 0, len(people)), make([]uuid.UUID, 0, len(people))
	for _, p := range people {
		profiles = append(profiles, p.profile)
		subjects = append(subjects, p.subject)
	}
	orgs := []uuid.UUID{org, otherOrg}

	// Atomic setup means a failed fixture cannot leave half an organization.
	tx, err := admin.Begin(ctx)
	if err != nil {
		t.Fatal("cannot start fixture transaction")
	}
	defer func() { _ = tx.Rollback(ctx) }()
	execFixture := func(query string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, query, args...); err != nil {
			t.Fatalf("fixture setup failed: %v", err)
		}
	}
	for _, p := range people {
		execFixture(`insert into auth.users(id,aud,role,email,raw_app_meta_data,raw_user_meta_data,created_at,updated_at) values($1,'authenticated','authenticated',$2,'{}','{}',now(),now())`, p.subject, p.subject.String()+"@example.test")
	}
	execFixture(`insert into app.organizations(id,name,timezone,status) values($1,'Fictional notices A','America/Fortaleza','active'),($2,'Fictional notices B','America/Fortaleza','active')`, org, otherOrg)
	for _, p := range people {
		execFixture(`insert into app.profiles(id,auth_user_id,full_name) values($1,$2,'Fictional person')`, p.profile, p.subject)
		execFixture(`insert into app.organization_memberships(organization_id,profile_id,role,status) values($1,$2,$3,'active')`, p.org, p.profile, p.role)
		if p.role == "athlete" {
			enrollment := fmt.Sprintf("%010d", binary.BigEndian.Uint32(p.profile[:4]))
			execFixture(`insert into app.athlete_profiles(id,organization_id,enrollment_number,display_name,phone_e164,status) values($1,$2,$3,'Fictional athlete','+15555550123','activated')`, p.profile, p.org, enrollment)
		}
		level := "aal1"
		if p.role == "owner" || p.role == "trainer" {
			level = "aal2"
		}
		execFixture(`insert into app.auth_sessions(session_id,profile_id,organization_id,assurance_level) values($1,$2,$3,$4)`, sessions[p.profile], p.profile, p.org, level)
	}
	execFixture(`insert into app.auth_sessions(session_id,profile_id,organization_id,assurance_level,revoked_at,revocation_reason) values($1,$2,$3,'aal2',now(),'test'),($4,$5,$3,'aal1',now(),'test')`, ownerRevokedSession, owner.profile, org, athleteRevokedSession, athleteA.profile)
	execFixture(`insert into app.auth_sessions(session_id,profile_id,organization_id,assurance_level) values($1,$2,$3,'aal1')`, ownerAAL1Session, owner.profile, org)
	execFixture(`insert into app.mfa_factors(profile_id,provider_factor_id,status,verified_at) values($1,$2,'verified',now())`, owner.profile, uuid.New())
	execFixture(`insert into app.training_groups(id,organization_id,name) values($1,$3,'Fictional group A'),($2,$3,'Fictional group B')`, groupA, groupB, org)
	execFixture(`insert into app.training_groups(id,organization_id,name) values($1,$2,'Fictional historical group')`, groupHistory, org)
	execFixture(`insert into app.training_group_athletes(organization_id,training_group_id,athlete_profile_id) values($1,$2,$3),($1,$4,$5)`, org, groupA, athleteA.profile, groupB, athleteB.profile)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal("fixture transaction could not commit")
	}
	t.Cleanup(func() {
		cleanup, err := admin.Begin(ctx)
		if err != nil {
			t.Errorf("cannot start fixture cleanup: %v", err)
			return
		}
		defer func() { _ = cleanup.Rollback(ctx) }()
		// Only this transaction temporarily bypasses the last-owner trigger.
		// Every affected row is constrained to IDs generated by this test.
		queries := []struct {
			sql  string
			args []any
		}{
			{`delete from app.general_notices_history where organization_id=any($1::uuid[])`, []any{orgs}},
			{`delete from app.general_notices where organization_id=any($1::uuid[])`, []any{orgs}},
			{`delete from app.training_group_athletes where organization_id=any($1::uuid[])`, []any{orgs}},
			{`delete from app.training_groups where id=any($1::uuid[]) and organization_id=$2`, []any{[]uuid.UUID{groupA, groupB, groupHistory}, org}},
			{`delete from app.mfa_factors where profile_id=$1`, []any{owner.profile}},
			{`delete from app.auth_sessions where profile_id=any($1::uuid[]) and organization_id=any($2::uuid[])`, []any{profiles, orgs}},
			{`delete from app.athlete_profiles where id=any($1::uuid[]) and organization_id=any($2::uuid[])`, []any{profiles, orgs}},
			{`set local session_replication_role = replica`, nil},
			{`delete from app.organization_memberships where profile_id=any($1::uuid[]) and organization_id=any($2::uuid[])`, []any{profiles, orgs}},
			{`set local session_replication_role = origin`, nil},
			{`delete from app.profiles where id=any($1::uuid[])`, []any{profiles}},
			{`delete from auth.users where id=any($1::uuid[])`, []any{subjects}},
			{`delete from app.organizations where id=any($1::uuid[])`, []any{orgs}},
		}
		for _, q := range queries {
			if _, err := cleanup.Exec(ctx, q.sql, q.args...); err != nil {
				t.Errorf("fixture cleanup failed: %v", err)
				return
			}
		}
		if err := cleanup.Commit(ctx); err != nil {
			t.Errorf("fixture cleanup commit failed: %v", err)
		}
	})

	actor := func(p person, aal auth.AssuranceLevel) auth.AuthenticatedContext {
		session := sessions[p.profile]
		if p.profile == owner.profile && aal == auth.AAL1 {
			session = ownerAAL1Session
		}
		return auth.AuthenticatedContext{SubjectID: p.subject, ProfileID: p.profile, SessionID: session, AAL: aal}
	}
	ownerActor := actor(owner, auth.AAL2)
	request := func(p auth.AuthenticatedContext, athlete bool, organization uuid.UUID, method string, id uuid.UUID, body string) *httptest.ResponseRecorder {
		t.Helper()
		var handler http.Handler = NewGeneralNoticesAdminHandler(pool)
		if athlete {
			handler = NewGeneralNoticesAthleteHandler(pool)
		}
		handler = auth.Middleware(testVerifier{}, testResolver{actor: p})(handler)
		r := httptest.NewRequest(method, "/general-notices", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer fixture")
		r.Header.Set("X-Organization-ID", organization.String())
		r.SetPathValue("organization_id", organization.String())
		if id != uuid.Nil {
			r.SetPathValue("notice_id", id.String())
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	write := func(id uuid.UUID, group *uuid.UUID, status string) generalNotice {
		t.Helper()
		input := generalNoticeInput{GroupID: group, Title: "Fictional notice", Body: "Fictional text", Status: status}
		body, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		method, want := http.MethodPut, http.StatusOK
		if id == uuid.Nil {
			method, want = http.MethodPost, http.StatusCreated
		}
		response := request(ownerActor, false, org, method, id, string(body))
		if response.Code != want {
			t.Fatalf("%s %s: HTTP %d, want %d", method, status, response.Code, want)
		}
		var notice generalNotice
		if err := json.Unmarshal(response.Body.Bytes(), &notice); err != nil || notice.ID == uuid.Nil || notice.Status != status {
			t.Fatalf("invalid notice response for %s", status)
		}
		return notice
	}
	global := write(uuid.Nil, nil, "draft")
	global = write(global.ID, nil, "published")
	groupNotice := write(uuid.Nil, &groupA, "draft")
	groupNotice = write(groupNotice.ID, &groupA, "published")
	draft := write(uuid.Nil, nil, "draft")
	archived := write(uuid.Nil, nil, "draft")
	archived = write(archived.ID, nil, "published")
	archived = write(archived.ID, nil, "archived")
	historical := write(uuid.Nil, &groupHistory, "draft")
	_ = write(historical.ID, nil, "draft")
	if action, err := (groupService{pool: pool}).remove(ctx, ownerActor, org.String(), groupHistory); err != nil || action != "archived" {
		t.Fatalf("group referenced by notice history: action=%s err=%v", action, err)
	}

	rows, err := admin.Query(ctx, `select status,changed_by_profile_id from app.general_notices_history where organization_id=$1 and notice_id=$2 order by id`, org, archived.ID)
	if err != nil {
		t.Fatalf("cannot read notice history: %v", err)
	}
	var history []string
	for rows.Next() {
		var status string
		var changedBy uuid.UUID
		if err := rows.Scan(&status, &changedBy); err != nil {
			rows.Close()
			t.Fatal("invalid history row")
		}
		if changedBy != owner.profile {
			rows.Close()
			t.Fatal("incorrect history author")
		}
		history = append(history, status)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		t.Fatal("history read failed")
	}
	rows.Close()
	if !reflect.DeepEqual(history, []string{"draft", "published", "archived"}) {
		t.Fatalf("unexpected history: %v", history)
	}

	listIDs := func(p person, organization uuid.UUID) []string {
		t.Helper()
		response := request(actor(p, auth.AAL1), true, organization, http.MethodGet, uuid.Nil, "")
		if response.Code != http.StatusOK {
			t.Fatalf("athlete list HTTP %d", response.Code)
		}
		var result struct {
			Items []generalNotice `json:"items"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatal("invalid list response")
		}
		ids := make([]string, 0, len(result.Items))
		for _, n := range result.Items {
			ids = append(ids, n.ID.String())
		}
		sort.Strings(ids)
		return ids
	}
	assertIDs := func(got []string, expected ...uuid.UUID) {
		t.Helper()
		want := make([]string, 0, len(expected))
		for _, id := range expected {
			want = append(want, id.String())
		}
		sort.Strings(want)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("visible IDs %v, want %v", got, want)
		}
	}
	assertIDs(listIDs(athleteA, org), global.ID, groupNotice.ID)
	assertIDs(listIDs(athleteB, org), global.ID)
	assertIDs(listIDs(otherAthlete, otherOrg))
	// Query by IDs without an organization predicate to exercise the database
	// policy directly under the other athlete's authenticated tenant context.
	otherIdentity := database.AuthenticatedContext{SubjectID: pgtype.UUID{Bytes: otherAthlete.subject, Valid: true}, SessionID: pgtype.UUID{Bytes: sessions[otherAthlete.profile], Valid: true}}
	if err := authorization.WithMembershipContext(ctx, pool, otherIdentity, otherOrg.String(), otherAthlete.profile.String(), func(tx pgx.Tx, _ authorization.Membership) error {
		var visible int
		if err := tx.QueryRow(ctx, `select count(*) from app.general_notices where id=any($1::uuid[])`, []uuid.UUID{global.ID, groupNotice.ID, draft.ID, archived.ID}).Scan(&visible); err != nil {
			return err
		}
		if visible != 0 {
			return fmt.Errorf("RLS exposed %d notices across organizations", visible)
		}
		return nil
	}); err != nil {
		t.Fatalf("cross-organization RLS check failed: %v", err)
	}
	if response := request(actor(otherAthlete, auth.AAL1), true, org, http.MethodGet, uuid.Nil, ""); response.Code != http.StatusForbidden {
		t.Fatalf("cross-organization HTTP %d, want 403", response.Code)
	}

	// Deliberately bypass HTTP and request the protected IDs directly. Successful
	// positive controls prevent a missing fixture from masquerading as isolation.
	direct := func(p person, session uuid.UUID, operation func(pgx.Tx) error) error {
		identity := database.AuthenticatedContext{SubjectID: pgtype.UUID{Bytes: p.subject, Valid: true}, SessionID: pgtype.UUID{Bytes: session, Valid: true}}
		return authorization.WithMembershipContext(ctx, pool, identity, p.org.String(), p.profile.String(), func(tx pgx.Tx, _ authorization.Membership) error { return operation(tx) })
	}
	checkVisible := func(p person, session uuid.UUID, id uuid.UUID, want int) {
		t.Helper()
		err := direct(p, session, func(tx pgx.Tx) error {
			var count int
			if err := tx.QueryRow(ctx, `select count(*) from app.general_notices where id=$1`, id).Scan(&count); err != nil {
				return err
			}
			if count != want {
				return fmt.Errorf("visible count %d, want %d", count, want)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("direct notice visibility: %v", err)
		}
	}
	checkVisible(owner, sessions[owner.profile], groupNotice.ID, 1)
	if err := direct(owner, sessions[owner.profile], func(tx pgx.Tx) error {
		var count int
		if err := tx.QueryRow(ctx, `select count(*) from app.general_notices_history where notice_id=$1`, archived.ID).Scan(&count); err != nil {
			return err
		}
		if count != 3 {
			return fmt.Errorf("owner sees %d history entries, want 3", count)
		}
		return nil
	}); err != nil {
		t.Fatalf("owner history positive control: %v", err)
	}
	checkVisible(athleteA, sessions[athleteA.profile], groupNotice.ID, 1)
	checkVisible(athleteB, sessions[athleteB.profile], groupNotice.ID, 0)
	checkVisible(otherAthlete, sessions[otherAthlete.profile], groupNotice.ID, 0)
	checkVisible(owner, ownerAAL1Session, global.ID, 0)
	checkVisible(owner, ownerRevokedSession, global.ID, 0)
	checkVisible(athleteA, athleteRevokedSession, global.ID, 0)
	for _, session := range []uuid.UUID{ownerAAL1Session, ownerRevokedSession} {
		err := direct(owner, session, func(tx pgx.Tx) error {
			var count int
			if err := tx.QueryRow(ctx, `select count(*) from app.general_notices_history where notice_id=$1`, archived.ID).Scan(&count); err != nil {
				return err
			}
			if count != 0 {
				return fmt.Errorf("history visible without valid AAL2")
			}
			tag, err := tx.Exec(ctx, `update app.general_notices set title='unauthorized' where id=$1`, global.ID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 0 {
				return fmt.Errorf("unauthorized update succeeded")
			}
			return nil
		})
		if err != nil {
			t.Fatalf("invalid owner session could read or update: %v", err)
		}
		err = direct(owner, session, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `insert into app.general_notices(organization_id,title,body,status,changed_by_profile_id) values($1,'Denied','Denied','draft',$2)`, org, owner.profile)
			return err
		})
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
			t.Fatalf("invalid owner session insert error = %v, want RLS denial", err)
		}
		err = direct(owner, session, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `insert into app.general_notices_history(notice_id,organization_id,title,body,status,changed_by_profile_id) values($1,$2,'Denied','Denied','draft',$3)`, global.ID, org, owner.profile)
			return err
		})
		pgErr = nil
		if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
			t.Fatalf("invalid owner session history insert error = %v, want RLS denial", err)
		}
	}
	if _, err := admin.Exec(ctx, `update app.mfa_factors set status='disabled',disabled_at=now() where profile_id=$1`, owner.profile); err != nil {
		t.Fatal("cannot disable fixture factor")
	}
	checkVisible(owner, sessions[owner.profile], global.ID, 0)
	if _, err := admin.Exec(ctx, `update app.mfa_factors set status='verified',disabled_at=null where profile_id=$1`, owner.profile); err != nil {
		t.Fatal("cannot restore fixture factor")
	}
	checkVisible(owner, sessions[owner.profile], global.ID, 1)

	input := `{"title":"Fictional notice","body":"Fictional text","training_group_id":null,"status":"draft"}`
	for _, p := range []struct {
		name  string
		actor auth.AuthenticatedContext
	}{{"owner AAL1", actor(owner, auth.AAL1)}, {"trainer AAL2", actor(trainer, auth.AAL2)}, {"athlete", actor(athleteA, auth.AAL1)}} {
		for _, op := range []struct {
			method string
			id     uuid.UUID
			body   string
		}{{http.MethodGet, uuid.Nil, ""}, {http.MethodPost, uuid.Nil, input}, {http.MethodPut, global.ID, input}} {
			response := request(p.actor, false, org, op.method, op.id, op.body)
			if response.Code != http.StatusForbidden {
				t.Errorf("%s %s: HTTP %d, want 403", p.name, op.method, response.Code)
			}
		}
	}
}
