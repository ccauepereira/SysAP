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
	"sync"
	"testing"
	"time"

	"github.com/ccauepereira/SysAP/apps/api/internal/identity"
	"github.com/ccauepereira/SysAP/apps/api/internal/platform/auth"
	"github.com/ccauepereira/SysAP/apps/api/internal/platform/authorization"
	"github.com/ccauepereira/SysAP/apps/api/internal/platform/database"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type financeIntegrationVerifier struct{}

func (financeIntegrationVerifier) Verify(context.Context, string) (auth.VerifiedToken, error) {
	return auth.VerifiedToken{}, nil
}

type financeIntegrationResolver struct{ actor auth.AuthenticatedContext }

func (r financeIntegrationResolver) Resolve(context.Context, auth.VerifiedToken, string) (auth.AuthenticatedContext, error) {
	return r.actor, nil
}

// Run only on a verified disposable, migrated PostgreSQL instance. The fixture
// connection must bypass RLS, be able to SET ROLE sysap_api, and temporarily
// set session_replication_role locally for last-owner fixture cleanup. This
// exercises real database policies, not JWT verification or Supabase Auth.
func TestFinancePostgresIntegration(t *testing.T) {
	dbURL := os.Getenv("SYSAP_TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("SYSAP_TEST_DATABASE_URL is not set; isolated PostgreSQL integration not run")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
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

	type person struct {
		profile, subject, session, membership, org uuid.UUID
		role                                       string
		aal                                        auth.AssuranceLevel
	}
	org, otherOrg := uuid.New(), uuid.New()
	newPerson := func(organization uuid.UUID, role string, aal auth.AssuranceLevel) person {
		return person{uuid.New(), uuid.New(), uuid.New(), uuid.New(), organization, role, aal}
	}
	owner := newPerson(org, "owner", auth.AAL2)
	otherOwner := newPerson(otherOrg, "owner", auth.AAL2)
	athlete := newPerson(org, "athlete", auth.AAL1)
	peer := newPerson(org, "athlete", auth.AAL1)
	otherAthlete := newPerson(otherOrg, "athlete", auth.AAL1)
	people := []person{owner, otherOwner, athlete, peer, otherAthlete}
	ownerAAL1Session := uuid.New()
	profiles, subjects, sessions, memberships := []uuid.UUID{}, []uuid.UUID{}, []uuid.UUID{ownerAAL1Session}, []uuid.UUID{}
	for _, p := range people {
		profiles, subjects = append(profiles, p.profile), append(subjects, p.subject)
		sessions, memberships = append(sessions, p.session), append(memberships, p.membership)
	}
	orgs := []uuid.UUID{org, otherOrg}
	athleteIDs := []uuid.UUID{athlete.profile, peer.profile, otherAthlete.profile}

	tx, err := admin.Begin(ctx)
	if err != nil {
		t.Fatal("cannot start fixture transaction")
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	execFixture := func(query string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, query, args...); err != nil {
			t.Fatalf("fixture setup failed: %v", err)
		}
	}
	for _, p := range people {
		execFixture(`insert into auth.users(id,aud,role,email,raw_app_meta_data,raw_user_meta_data,created_at,updated_at) values($1,'authenticated','authenticated',$2,'{}','{}',now(),now())`, p.subject, p.subject.String()+"@example.test")
	}
	execFixture(`insert into app.organizations(id,name,timezone,status) values($1,'Fictional finance A','America/Fortaleza','active'),($2,'Fictional finance B','America/Fortaleza','active')`, org, otherOrg)
	for _, p := range people {
		execFixture(`insert into app.profiles(id,auth_user_id,full_name) values($1,$2,'Fictional finance participant')`, p.profile, p.subject)
		execFixture(`insert into app.organization_memberships(id,organization_id,profile_id,role,status) values($1,$2,$3,$4,'active')`, p.membership, p.org, p.profile, p.role)
		if p.role == "athlete" {
			enrollment := fmt.Sprintf("%010d", binary.BigEndian.Uint32(p.profile[:4]))
			execFixture(`insert into app.athlete_profiles(id,organization_id,enrollment_number,display_name,phone_e164,status) values($1,$2,$3,'Fictional athlete','+15555550123','activated')`, p.profile, p.org, enrollment)
		}
		execFixture(`insert into app.auth_sessions(session_id,profile_id,organization_id,assurance_level) values($1,$2,$3,$4)`, p.session, p.profile, p.org, string(p.aal))
		if p.role == "owner" {
			execFixture(`insert into app.mfa_factors(profile_id,provider_factor_id,status,verified_at) values($1,$2,'verified',now())`, p.profile, uuid.New())
		}
	}
	execFixture(`insert into app.auth_sessions(session_id,profile_id,organization_id,assurance_level) values($1,$2,$3,'aal1')`, ownerAAL1Session, owner.profile, org)
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("fixture commit failed: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cleanupCancel()
		cleanup, err := admin.Begin(cleanupCtx)
		if err != nil {
			t.Errorf("cannot start fixture cleanup: %v", err)
			return
		}
		defer func() { _ = cleanup.Rollback(cleanupCtx) }()
		// All deletes are limited to generated organization and participant IDs.
		// Trigger bypass is local to the cleanup transaction and needed only for
		// the final-owner guard; never use this on a shared database.
		queries := []struct {
			sql  string
			args []any
		}{
			{`delete from app.finance_payments where organization_id=any($1::uuid[]) and charge_id in (select id from app.finance_charges where organization_id=any($1::uuid[]) and athlete_profile_id=any($2::uuid[]))`, []any{orgs, athleteIDs}},
			{`delete from app.finance_charges where organization_id=any($1::uuid[]) and athlete_profile_id=any($2::uuid[])`, []any{orgs, athleteIDs}},
			{`delete from app.finance_settings_history where organization_id=any($1::uuid[]) and athlete_profile_id=any($2::uuid[])`, []any{orgs, athleteIDs}},
			{`delete from app.finance_settings where organization_id=any($1::uuid[]) and athlete_profile_id=any($2::uuid[])`, []any{orgs, athleteIDs}},
			{`delete from app.auth_sessions where session_id=any($1::uuid[]) and profile_id=any($2::uuid[])`, []any{sessions, profiles}},
			{`delete from app.mfa_factors where profile_id=any($1::uuid[])`, []any{profiles}},
			{`delete from app.athlete_profiles where id=any($1::uuid[]) and organization_id=any($2::uuid[])`, []any{athleteIDs, orgs}},
			{`set local session_replication_role = replica`, nil},
			{`delete from app.organization_memberships where id=any($1::uuid[]) and organization_id=any($2::uuid[])`, []any{memberships, orgs}},
			{`set local session_replication_role = origin`, nil},
			{`delete from app.profiles where id=any($1::uuid[])`, []any{profiles}},
			{`delete from auth.users where id=any($1::uuid[])`, []any{subjects}},
			{`delete from app.organizations where id=any($1::uuid[])`, []any{orgs}},
		}
		for _, q := range queries {
			if _, err := cleanup.Exec(cleanupCtx, q.sql, q.args...); err != nil {
				t.Errorf("fixture cleanup failed: %v", err)
				return
			}
		}
		if err := cleanup.Commit(cleanupCtx); err != nil {
			t.Errorf("fixture cleanup commit failed: %v", err)
		}
	})

	actor := func(p person) auth.AuthenticatedContext {
		return auth.AuthenticatedContext{SubjectID: p.subject, ProfileID: p.profile, SessionID: p.session, AAL: p.aal}
	}
	ownerActor, athleteActor := actor(owner), actor(athlete)
	ownerAAL1 := ownerActor
	ownerAAL1.SessionID, ownerAAL1.AAL = ownerAAL1Session, auth.AAL1
	service := financeService{pool: pool}
	reference := time.Date(2026, 11, 15, 12, 0, 0, 0, time.FixedZone("Fortaleza", -3*60*60))
	const amount int64 = 12345
	if err := service.configure(ctx, ownerActor, org.String(), athlete.profile, 10000, 5); err != nil {
		t.Fatalf("owner AAL2 configuration: %v", err)
	}
	if err := service.configure(ctx, ownerActor, org.String(), athlete.profile, amount, 10); err != nil {
		t.Fatalf("owner AAL2 configuration update: %v", err)
	}
	if _, err := service.generate(ctx, ownerActor, org.String(), athlete.profile, "2026-10", reference); !errors.Is(err, errFinanceRetroactive) {
		t.Fatalf("retroactive generation: %v", err)
	}
	var rejectedCount int
	if err := admin.QueryRow(ctx, `select count(*) from app.finance_charges where organization_id=$1 and athlete_profile_id=$2 and competence='2026-10-01'`, org, athlete.profile).Scan(&rejectedCount); err != nil || rejectedCount != 0 {
		t.Fatalf("retroactive charge was persisted: count=%d error=%v", rejectedCount, err)
	}
	if err := service.configure(ctx, ownerAAL1, org.String(), athlete.profile, 1, 1); !errors.Is(err, authorization.ErrUnauthorized) {
		t.Fatalf("AAL1 configuration: %v", err)
	}
	if err := service.configure(ctx, athleteActor, org.String(), athlete.profile, 1, 1); !errors.Is(err, authorization.ErrUnauthorized) {
		t.Fatalf("athlete configuration: %v", err)
	}
	if err := service.configure(ctx, ownerActor, otherOrg.String(), otherAthlete.profile, 1, 1); !errors.Is(err, authorization.ErrUnauthorized) {
		t.Fatalf("cross-organization configuration: %v", err)
	}

	// Synchronize start and collect all results before asserting in this goroutine.
	const workers = 4
	type generation struct {
		invoice financeInvoice
		err     error
	}
	start := make(chan struct{})
	results := make(chan generation, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			invoice, err := service.generate(ctx, ownerActor, org.String(), athlete.profile, "2026-11", reference)
			results <- generation{invoice, err}
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	var invoice financeInvoice
	success, duplicates := 0, 0
	for result := range results {
		if result.err == nil {
			success++
			invoice = result.invoice
		} else if errors.Is(result.err, errFinanceDuplicate) {
			duplicates++
		} else {
			t.Errorf("concurrent generation: %v", result.err)
		}
	}
	if success != 1 || duplicates != workers-1 || invoice.ID == uuid.Nil || invoice.AmountCents != amount || invoice.DueDate != "2026-11-10" || invoice.Status != financeStatusOverdue {
		t.Fatalf("generation outcomes: success=%d duplicates=%d invoice=%+v", success, duplicates, invoice)
	}
	var count int
	if err := admin.QueryRow(ctx, `select count(*) from app.finance_charges where organization_id=$1 and athlete_profile_id=$2 and competence='2026-11-01'`, org, athlete.profile).Scan(&count); err != nil || count != 1 {
		t.Fatalf("charge count=%d error=%v", count, err)
	}
	if _, err := service.generate(ctx, ownerAAL1, org.String(), athlete.profile, "2026-10", reference); !errors.Is(err, authorization.ErrUnauthorized) {
		t.Fatalf("AAL1 generation: %v", err)
	}
	if err := service.pay(ctx, ownerActor, org.String(), invoice.ID, amount-1, "2026-11-15", "pix", "fictional", true, reference); !errors.Is(err, errFinancePaymentConflict) {
		t.Fatalf("partial payment: %v", err)
	}
	if err := service.pay(ctx, ownerActor, org.String(), invoice.ID, amount, "2026-11-15", "pix", "fictional", false, reference); !errors.Is(err, errFinanceInvalid) {
		t.Fatalf("unconfirmed payment: %v", err)
	}
	if err := service.pay(ctx, ownerActor, org.String(), invoice.ID, amount, "2026-11-16", "pix", "fictional", true, reference); !errors.Is(err, errFinancePaymentFuture) {
		t.Fatalf("future payment: %v", err)
	}
	if err := admin.QueryRow(ctx, `select count(*) from app.finance_payments where organization_id=$1 and charge_id=$2`, org, invoice.ID).Scan(&rejectedCount); err != nil || rejectedCount != 0 {
		t.Fatalf("future payment was persisted: count=%d error=%v", rejectedCount, err)
	}
	unpaid, err := service.list(ctx, ownerActor, org.String(), athlete.profile, true, reference)
	if err != nil || len(unpaid) != 1 || unpaid[0].ID != invoice.ID || unpaid[0].Status != financeStatusOverdue || unpaid[0].PaidOn != nil {
		t.Fatalf("future payment changed charge state: items=%+v error=%v", unpaid, err)
	}
	if err := service.pay(ctx, ownerAAL1, org.String(), invoice.ID, amount, "2026-11-15", "pix", "fictional", true, reference); !errors.Is(err, authorization.ErrUnauthorized) {
		t.Fatalf("AAL1 payment: %v", err)
	}
	if err := service.pay(ctx, actor(otherOwner), otherOrg.String(), invoice.ID, amount, "2026-11-15", "pix", "fictional", true, reference); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("cross-organization payment: %v", err)
	}

	startPay := make(chan struct{})
	payments := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-startPay
			payments <- service.pay(ctx, ownerActor, org.String(), invoice.ID, amount, "2026-11-15", "pix", "fictional", true, reference)
		}()
	}
	close(startPay)
	wg.Wait()
	close(payments)
	success, duplicates = 0, 0
	for err := range payments {
		if err == nil {
			success++
		} else if errors.Is(err, errFinancePaymentConflict) {
			duplicates++
		} else {
			t.Errorf("concurrent payment: %v", err)
		}
	}
	if success != 1 || duplicates != workers-1 {
		t.Fatalf("payment outcomes: success=%d conflicts=%d", success, duplicates)
	}
	var paidAmount int64
	var paidBy uuid.UUID
	var paidOn string
	var recordedAt time.Time
	if err := admin.QueryRow(ctx, `select amount_cents,recorded_by_membership_id,to_char(paid_on,'YYYY-MM-DD'),recorded_at from app.finance_payments where organization_id=$1 and charge_id=$2`, org, invoice.ID).Scan(&paidAmount, &paidBy, &paidOn, &recordedAt); err != nil || paidAmount != amount || paidBy != owner.membership || paidOn != "2026-11-15" || recordedAt.IsZero() {
		t.Fatalf("payment history invalid: %v", err)
	}
	if err := admin.QueryRow(ctx, `select count(*) from app.finance_payments where organization_id=$1 and charge_id=$2`, org, invoice.ID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("payment count=%d error=%v", count, err)
	}
	var versions, authors int
	if err := admin.QueryRow(ctx, `select count(*), count(*) filter (where operator_membership_id=$3 and recorded_at is not null) from app.finance_settings_history where organization_id=$1 and athlete_profile_id=$2`, org, athlete.profile, owner.membership).Scan(&versions, &authors); err != nil || versions != 2 || authors != 2 {
		t.Fatalf("settings history versions=%d authors=%d error=%v", versions, authors, err)
	}
	var createdBy uuid.UUID
	var createdAt time.Time
	if err := admin.QueryRow(ctx, `select created_by_membership_id,created_at from app.finance_charges where organization_id=$1 and id=$2`, org, invoice.ID).Scan(&createdBy, &createdAt); err != nil || createdBy != owner.membership || createdAt.IsZero() {
		t.Fatalf("charge history invalid: %v", err)
	}

	items, err := service.list(ctx, athleteActor, org.String(), peer.profile, false, reference)
	if err != nil || len(items) != 1 || items[0].ID != invoice.ID || items[0].AthleteID != athlete.profile || items[0].Status != financeStatusPaid || items[0].PaidOn == nil || *items[0].PaidOn != "2026-11-15" || items[0].PaidByMembershipID != nil {
		t.Fatalf("own charges: items=%+v error=%v", items, err)
	}
	items, err = service.list(ctx, ownerActor, org.String(), athlete.profile, true, reference)
	if err != nil || len(items) != 1 || items[0].PaidByMembershipID == nil || *items[0].PaidByMembershipID != owner.membership {
		t.Fatalf("owner payment operator unavailable: error=%v", err)
	}
	items, err = service.list(ctx, actor(peer), org.String(), athlete.profile, false, reference)
	if err != nil || len(items) != 0 {
		t.Fatalf("peer charges leaked: items=%+v error=%v", items, err)
	}
	if _, err := service.list(ctx, athleteActor, otherOrg.String(), uuid.Nil, false, reference); !errors.Is(err, authorization.ErrUnauthorized) {
		t.Fatalf("cross-organization list: %v", err)
	}
	if _, err := service.list(ctx, ownerAAL1, org.String(), athlete.profile, true, reference); !errors.Is(err, authorization.ErrUnauthorized) {
		t.Fatalf("AAL1 owner list: %v", err)
	}
	ownerIdentity := database.AuthenticatedContext{SubjectID: pgtype.UUID{Bytes: owner.subject, Valid: true}, SessionID: pgtype.UUID{Bytes: owner.session, Valid: true}}
	remove := func(id uuid.UUID) error {
		return authorization.WithMembershipContext(ctx, pool, ownerIdentity, org.String(), owner.profile.String(), func(tx pgx.Tx, _ authorization.Membership) error {
			var action, reason string
			return tx.QueryRow(ctx, `select action,reason from app.remove_athlete_safely($1,$2)`, org, id).Scan(&action, &reason)
		})
	}
	var removalError *pgconn.PgError
	if err := remove(athlete.profile); !errors.As(err, &removalError) || removalError.Code != "23514" || !strings.Contains(removalError.Message, "financial records") {
		t.Fatalf("financial athlete removal was not blocked: %v", err)
	}
	request := httptest.NewRequest(http.MethodDelete, "/", nil)
	request.Header.Set("Authorization", "Bearer fixture")
	request.Header.Set("X-Organization-ID", org.String())
	request.SetPathValue("organization_id", org.String())
	request.SetPathValue("athlete_profile_id", athlete.profile.String())
	response := httptest.NewRecorder()
	auth.Middleware(financeIntegrationVerifier{}, financeIntegrationResolver{actor: ownerActor})(identity.NewAthleteAdminHandler(pool)).ServeHTTP(response, request)
	var removalResponse struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if response.Code != http.StatusConflict || json.Unmarshal(response.Body.Bytes(), &removalResponse) != nil || removalResponse.Error.Code != "financial_history_blocks_removal" || removalResponse.Error.Message == "" {
		t.Fatalf("financial athlete removal HTTP: status=%d response=%s", response.Code, response.Body.String())
	}
	var profileStatus, membershipStatus string
	if err := admin.QueryRow(ctx, `select ap.status,m.status from app.athlete_profiles ap join app.organization_memberships m on m.profile_id=ap.id and m.organization_id=ap.organization_id where ap.organization_id=$1 and ap.id=$2`, org, athlete.profile).Scan(&profileStatus, &membershipStatus); err != nil || profileStatus != "activated" || membershipStatus != "active" {
		t.Fatalf("blocked removal altered athlete: %q %q %v", profileStatus, membershipStatus, err)
	}

	// Exercise RLS directly without a tenant or athlete predicate in the query.
	ownerWithoutMFA := owner
	ownerWithoutMFA.session, ownerWithoutMFA.aal = ownerAAL1Session, auth.AAL1
	for _, check := range []struct {
		person person
		want   int
	}{{athlete, 1}, {peer, 0}, {otherAthlete, 0}, {owner, 1}, {ownerWithoutMFA, 0}} {
		dbID := database.AuthenticatedContext{SubjectID: pgtype.UUID{Bytes: check.person.subject, Valid: true}, SessionID: pgtype.UUID{Bytes: check.person.session, Valid: true}}
		err := authorization.WithMembershipContext(ctx, pool, dbID, check.person.org.String(), check.person.profile.String(), func(tx pgx.Tx, _ authorization.Membership) error {
			var charges, payments int
			if err := tx.QueryRow(ctx, `select count(*) from app.finance_charges where id=$1`, invoice.ID).Scan(&charges); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `select count(*) from app.finance_payments where charge_id=$1`, invoice.ID).Scan(&payments); err != nil {
				return err
			}
			if charges != check.want || payments != check.want {
				return fmt.Errorf("visible charges=%d payments=%d want=%d", charges, payments, check.want)
			}
			return nil
		})
		if err != nil {
			t.Errorf("RLS %s: %v", check.person.role, err)
		}
	}
	// Model a legacy athlete archived before the new guard was installed.
	legacy, err := admin.Begin(ctx)
	if err != nil {
		t.Fatal("cannot start legacy fixture transaction")
	}
	defer func() { _ = legacy.Rollback(context.Background()) }()
	if _, err := legacy.Exec(ctx, `set local session_replication_role = replica`); err != nil {
		t.Fatal("cannot prepare legacy fixture")
	}
	if _, err := legacy.Exec(ctx, `update app.athlete_profiles set status='archived' where id=$1 and organization_id=$2`, athlete.profile, org); err != nil {
		t.Fatal("cannot prepare archived athlete")
	}
	if _, err := legacy.Exec(ctx, `update app.organization_memberships set status='closed',closed_at=now() where id=$1 and organization_id=$2`, athlete.membership, org); err != nil {
		t.Fatal("cannot prepare closed membership")
	}
	if err := legacy.Commit(ctx); err != nil {
		t.Fatal("cannot commit legacy fixture")
	}
	items, err = service.list(ctx, ownerActor, org.String(), athlete.profile, true, reference)
	if err != nil || len(items) != 1 || items[0].ID != invoice.ID || items[0].Status != financeStatusPaid || items[0].AmountCents != amount || items[0].PaidOn == nil || *items[0].PaidOn != "2026-11-15" || items[0].PaidByMembershipID == nil || *items[0].PaidByMembershipID != owner.membership {
		t.Fatalf("owner cannot read archived athlete history: %v", err)
	}
	if _, err := service.list(ctx, athleteActor, org.String(), athlete.profile, false, reference); !errors.Is(err, authorization.ErrUnauthorized) {
		t.Fatalf("closed athlete retained access: %v", err)
	}
	// Competing settings creation and removal must not both succeed. If removal
	// wins, the trigger on settings must recheck the athlete after obtaining its lock.
	raceStart := make(chan struct{})
	configureResult, removalResult := make(chan error, 1), make(chan error, 1)
	go func() {
		<-raceStart
		configureResult <- service.configure(ctx, ownerActor, org.String(), peer.profile, 5000, 10)
	}()
	go func() { <-raceStart; removalResult <- remove(peer.profile) }()
	close(raceStart)
	configErr, removeErr := <-configureResult, <-removalResult
	if configErr == nil && removeErr == nil {
		t.Fatal("settings and removal both succeeded")
	}
	if configErr != nil && removeErr != nil {
		t.Fatalf("both settings and removal failed: %v / %v", configErr, removeErr)
	}
	if configErr == nil {
		var p *pgconn.PgError
		if !errors.As(removeErr, &p) || p.Code != "23514" {
			t.Fatalf("removal did not report finance guard: %v", removeErr)
		}
	} else if !errors.Is(configErr, pgx.ErrNoRows) {
		var p *pgconn.PgError
		if !errors.As(configErr, &p) || p.Code != "23514" {
			t.Fatalf("settings after removal was not rejected: %v", configErr)
		}
	}
}
