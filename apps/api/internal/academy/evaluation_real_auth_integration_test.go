package academy

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/ccauepereira/SysAP/apps/api/internal/identity"
	"github.com/ccauepereira/SysAP/apps/api/internal/platform/auth"
	"github.com/ccauepereira/SysAP/apps/api/internal/platform/config"
	"github.com/ccauepereira/SysAP/apps/api/internal/platform/database"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SYSAP-ACADEMY-903: opt-in only for the designated disposable stack.
// Auth users are provisioned via GoTrue; application rows are synthetic seed
// data, not evidence of the activation or administrative evaluation flows.
func TestEvaluationListWithRealIsolatedAuth(t *testing.T) {
	if os.Getenv("SYSAP_TEST_REAL_ISOLATED_AUTH") != "1" {
		t.Skip("real isolated Auth test not enabled")
	}
	authURL, err := url.Parse(os.Getenv("SYSAP_SUPABASE_AUTH_URL"))
	if err != nil || authURL.Scheme != "http" || authURL.Hostname() != "127.0.0.1" || authURL.Port() != "57141" || authURL.Path != "/auth/v1" || authURL.User != nil || authURL.RawQuery != "" || authURL.Fragment != "" {
		t.Fatal("Auth endpoint is not the designated isolated gateway")
	}
	dbURL := os.Getenv("SYSAP_TEST_DATABASE_URL")
	dbAddress, err := url.Parse(dbURL)
	if err != nil || (dbAddress.Scheme != "postgres" && dbAddress.Scheme != "postgresql") || dbAddress.Hostname() != "127.0.0.1" || dbAddress.Port() != "57142" || dbAddress.Fragment != "" {
		t.Fatal("database URL is not the designated isolated instance")
	}
	// Reject connection parameters that could override the validated address.
	for key, values := range dbAddress.Query() {
		if key != "sslmode" || len(values) != 1 || values[0] != "disable" {
			t.Fatal("unsupported database connection parameter")
		}
	}
	if os.Getenv("SYSAP_SUPABASE_SERVICE_ROLE_KEY") == "" {
		t.Fatal("isolated Auth service role credential missing")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal("cannot configure isolated fixture pool")
	}
	t.Cleanup(admin.Close)
	pool, err := database.NewPool(ctx, dbURL)
	if err != nil {
		t.Fatal("cannot configure isolated application pool")
	}
	t.Cleanup(pool.Close)

	type athleteFixture struct {
		profile, subject, organization uuid.UUID
		email, enrollment              string
		fingerprint                    []byte
	}
	org, otherOrg, group, occurrence := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	firstEvaluation, secondEvaluation := uuid.New(), uuid.New()
	people := []athleteFixture{{profile: uuid.New(), organization: org}, {profile: uuid.New(), organization: org}, {profile: uuid.New(), organization: otherOrg}}
	pepper := uuid.NewString() + uuid.NewString()
	for i := range people {
		people[i].email = "evaluation-" + uuid.NewString() + "@example.test"
		people[i].enrollment = fmt.Sprintf("%010d", binary.BigEndian.Uint32(people[i].profile[:4]))
		mac := hmac.New(sha256.New, []byte(pepper))
		_, _ = mac.Write([]byte("v4:127.0.0.1\x00" + people[i].enrollment))
		people[i].fingerprint = mac.Sum(nil)
	}
	authAdmin := identity.NewSupabaseAuthAdmin()
	// Registered before provisioning: cleanup also runs on partial setup. The
	// transaction deletes only rows identified by generated IDs/fingerprints.
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		tx, e := admin.Begin(cleanupCtx)
		if e != nil {
			t.Error("cannot begin fixture cleanup")
			return
		}
		defer func() { _ = tx.Rollback(cleanupCtx) }()
		queries := []struct {
			sql  string
			args []any
		}{
			{`delete from app.evaluation_revisions where organization_id=$1 and evaluation_id=any($2::uuid[])`, []any{org, []uuid.UUID{firstEvaluation, secondEvaluation}}},
			{`delete from app.evaluations where organization_id=$1 and id=any($2::uuid[])`, []any{org, []uuid.UUID{firstEvaluation, secondEvaluation}}},
			{`delete from app.evaluation_occurrences where organization_id=$1 and id=$2`, []any{org, occurrence}},
			{`delete from app.training_groups where organization_id=$1 and id=$2`, []any{org, group}},
		}
		for _, p := range people {
			queries = append(queries,
				struct {
					sql  string
					args []any
				}{`delete from app.security_audit_events where organization_id=$1 and target_profile_id=$2`, []any{p.organization, p.profile}},
				struct {
					sql  string
					args []any
				}{`delete from app.security_rate_limits where key_fingerprint=$1`, []any{p.fingerprint}},
				struct {
					sql  string
					args []any
				}{`delete from app.auth_sessions where organization_id=$1 and profile_id=$2`, []any{p.organization, p.profile}},
				struct {
					sql  string
					args []any
				}{`delete from app.login_enrollments where organization_id=$1 and profile_id=$2`, []any{p.organization, p.profile}},
				struct {
					sql  string
					args []any
				}{`delete from app.organization_memberships where organization_id=$1 and profile_id=$2`, []any{p.organization, p.profile}},
				struct {
					sql  string
					args []any
				}{`delete from app.athlete_profiles where organization_id=$1 and id=$2`, []any{p.organization, p.profile}},
				struct {
					sql  string
					args []any
				}{`delete from app.profiles where id=$1`, []any{p.profile}},
			)
		}
		queries = append(queries, struct {
			sql  string
			args []any
		}{`delete from app.organizations where id=any($1::uuid[])`, []any{[]uuid.UUID{org, otherOrg}}})
		for _, q := range queries {
			if _, e = tx.Exec(cleanupCtx, q.sql, q.args...); e != nil {
				t.Error("fixture database cleanup failed")
				return
			}
		}
		if e = tx.Commit(cleanupCtx); e != nil {
			t.Error("fixture cleanup commit failed")
			return
		}
		for _, p := range people {
			subject := p.subject
			if subject == uuid.Nil {
				continue // Never delete an Auth user whose ID was not returned by creation.
			}
			if e = authAdmin.DeleteUser(cleanupCtx, subject); e != nil {
				t.Error("fixture Auth cleanup failed")
			}
		}
	})
	password := "Test-" + uuid.NewString() + "-9a!"
	for i := range people {
		subject, e := authAdmin.CreateUserWithEmail(ctx, people[i].email, "", password)
		if e != nil || subject == uuid.Nil {
			t.Fatal("cannot provision synthetic Auth identity; an ambiguous provider failure may require isolated-instance inspection")
		}
		people[i].subject = subject
	}

	fixture, err := admin.Begin(ctx)
	if err != nil {
		t.Fatal("cannot begin fixture transaction")
	}
	defer func() { _ = fixture.Rollback(ctx) }()
	// Evaluation rows are seed data for a listing test; a local trigger bypass
	// avoids impersonating an owner. All relationships are explicitly supplied.
	if _, err = fixture.Exec(ctx, `set local session_replication_role = replica`); err != nil {
		t.Fatal("fixture setup requires isolated privileged role")
	}
	execFixture := func(sql string, args ...any) {
		t.Helper()
		if _, err := fixture.Exec(ctx, sql, args...); err != nil {
			t.Fatal("synthetic fixture insert failed")
		}
	}
	execFixture(`insert into app.organizations(id,name,timezone,status) values($1,'Fictional evaluations','America/Fortaleza','active'),($2,'Fictional other','America/Fortaleza','active')`, org, otherOrg)
	for _, p := range people {
		execFixture(`insert into app.profiles(id,auth_user_id,full_name) values($1,$2,'Fictional athlete')`, p.profile, p.subject)
		execFixture(`insert into app.athlete_profiles(id,organization_id,enrollment_number,display_name,phone_e164,status) values($1,$2,$3,'Fictional athlete','+15555550123','activated')`, p.profile, p.organization, p.enrollment)
		execFixture(`insert into app.organization_memberships(organization_id,profile_id,role,status) values($1,$2,'athlete','active')`, p.organization, p.profile)
		execFixture(`insert into app.login_enrollments(enrollment_number,profile_id,organization_id) values($1,$2,$3)`, p.enrollment, p.profile, p.organization)
	}
	execFixture(`insert into app.training_groups(id,organization_id,name) values($1,$2,'Fictional group')`, group, org)
	execFixture(`insert into app.evaluation_occurrences(id,organization_id,training_group_id,session_date,original_starts_at) values($1,$2,$3,'2020-01-01','2020-01-01 10:00:00-03')`, occurrence, org, group)
	for i, id := range []uuid.UUID{firstEvaluation, secondEvaluation} {
		execFixture(`insert into app.evaluations(id,organization_id,occurrence_id,athlete_profile_id) values($1,$2,$3,$4)`, id, org, occurrence, people[i].profile)
		execFixture(`insert into app.evaluation_revisions(organization_id,evaluation_id,version,grades_tenths,feedback,changed_by_profile_id) values($1,$2,1,array[70,70,70,70,70,70,70,70,70,70]::smallint[],'Fictional feedback',$3)`, org, id, people[i].profile)
	}
	if err = fixture.Commit(ctx); err != nil {
		t.Fatal("fixture commit failed")
	}

	verifier, err := auth.NewTokenVerifier(config.AuthConfig{Issuer: "http://127.0.0.1:57141/auth/v1", Audience: "authenticated", JWKSURL: "http://127.0.0.1:57141/auth/v1/.well-known/jwks.json", JWKSQueryTimeout: 3 * time.Second, JWKSCacheTTL: time.Minute, JWKSMaxBodyLength: 1 << 20, JWKSMaxKeys: 10})
	if err != nil {
		t.Fatal("cannot configure JWT verifier")
	}
	resolver, err := auth.NewPostgresSessionResolver(pool)
	if err != nil {
		t.Fatal("cannot configure session resolver")
	}
	type session struct {
		AccessToken string    `json:"access_token"`
		SessionID   uuid.UUID `json:"session_id"`
	}
	sessions := make([]session, len(people))
	for i, p := range people {
		body, _ := json.Marshal(map[string]string{"enrollment_number": p.enrollment, "password": password})
		r := httptest.NewRequest(http.MethodPost, "/v1/auth/login", bytes.NewReader(body))
		r.RemoteAddr = "127.0.0.1:54321"
		w := httptest.NewRecorder()
		identity.NewLoginHandler(pool, pepper).ServeHTTP(w, r)
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &sessions[i]) != nil || sessions[i].AccessToken == "" || sessions[i].SessionID == uuid.Nil {
			t.Fatalf("synthetic login failed: HTTP %d", w.Code)
		}
	}
	handler := auth.Middleware(verifier, resolver)(NewEvaluationsAthleteHandler(pool))
	list := func(token string, organization uuid.UUID, query string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/v1/me/athlete/evaluations"+query, nil)
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("X-Organization-ID", organization.String())
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	for i, expected := range []uuid.UUID{firstEvaluation, secondEvaluation, uuid.Nil} {
		w := list(sessions[i].AccessToken, people[i].organization, "")
		var result evaluationList
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Items == nil || result.HasMore {
			t.Fatalf("list response invalid: HTTP %d", w.Code)
		}
		if expected == uuid.Nil {
			if len(result.Items) != 0 {
				t.Fatal("other organization received evaluations")
			}
			continue
		}
		if len(result.Items) != 1 || result.Items[0].ID != expected || string(result.Items[0].Average) != "7.0" {
			t.Fatal("list did not contain exactly the athlete's evaluation")
		}
	}
	if w := list(sessions[0].AccessToken, org, "?athlete_id="+people[1].profile.String()); w.Code != http.StatusBadRequest {
		t.Fatalf("athlete_id query: HTTP %d", w.Code)
	}
	if w := list(sessions[0].AccessToken, otherOrg, ""); w.Code != http.StatusForbidden {
		t.Fatalf("other organization: HTTP %d", w.Code)
	}
	if w := list(sessions[0].AccessToken, org, "?offset=1"); w.Code != http.StatusOK {
		t.Fatalf("empty page: HTTP %d", w.Code)
	} else {
		var result evaluationList
		if json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Items == nil || len(result.Items) != 0 || result.HasMore {
			t.Fatal("invalid empty page")
		}
	}
	if _, err = admin.Exec(ctx, `update app.auth_sessions set revoked_at=now(),revocation_reason='test' where session_id=$1 and profile_id=$2 and organization_id=$3`, sessions[0].SessionID, people[0].profile, org); err != nil {
		t.Fatal("cannot revoke synthetic session")
	}
	if w := list(sessions[0].AccessToken, org, ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("revoked session: HTTP %d", w.Code)
	}
}
