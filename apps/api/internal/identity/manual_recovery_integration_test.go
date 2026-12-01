package identity

import (
	"bytes"
	"context"
	"crypto/hmac"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ccauepereira/SysAP/apps/api/internal/platform/auth"
	"github.com/ccauepereira/SysAP/apps/api/internal/platform/database"
)

func TestManualPasswordRecoveryWorkflow(t *testing.T) {
	databaseURL := os.Getenv("SYSAP_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("SYSAP_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	pool, err := database.NewPool(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	// 1. Fixture: an active athlete
	athleteFixture := createLoginFixture(t, admin, ctx, "athlete", "active", "active", false)
	defer func() {
		_, _ = admin.Exec(ctx, "delete from app.password_recovery_challenges where profile_id = $1", athleteFixture.profileID)
		_, _ = admin.Exec(ctx, "delete from app.athlete_profiles where id = $1", athleteFixture.profileID)
		athleteFixture.remove(t, admin, ctx)
	}()
	// Ensure athlete_profiles entry exists with status='activated'
	if _, err := admin.Exec(ctx, `
		insert into app.athlete_profiles (id, organization_id, enrollment_number, display_name, phone_e164, email, status)
		values ($1, $2, $3, 'Test Athlete Recovery', '+5585999990001', 'recovery-athlete@example.test', 'activated')
		on conflict (id) do update set status = 'activated'`,
		athleteFixture.profileID, athleteFixture.organizationID, athleteFixture.enrollment); err != nil {
		t.Fatal(err)
	}

	// 2. Fixture: an active owner with MFA
	ownerFixture := createLoginFixture(t, admin, ctx, "owner", "active", "active", false)
	defer func() {
		_, _ = admin.Exec(ctx, "delete from app.mfa_factors where profile_id = $1", ownerFixture.profileID)
		ownerFixture.remove(t, admin, ctx)
	}()
	// Ensure owner is in the same organization
	if _, err := admin.Exec(ctx, `
		update app.organization_memberships set organization_id = $1 where profile_id = $2`,
		athleteFixture.organizationID, ownerFixture.profileID); err != nil {
		t.Fatal(err)
	}
	var ownerSubjectID uuid.UUID
	if err := admin.QueryRow(ctx, "select auth_user_id from app.profiles where id = $1", ownerFixture.profileID).Scan(&ownerSubjectID); err != nil {
		t.Fatal(err)
	}
	ownerSessionID := uuid.New()
	if _, err := admin.Exec(ctx, "insert into app.auth_sessions (session_id, profile_id, organization_id, assurance_level) values ($1, $2, $3, 'aal2')",
		ownerSessionID, ownerFixture.profileID, athleteFixture.organizationID); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, "insert into app.mfa_factors (profile_id, provider_factor_id, status, verified_at) values ($1, $2, 'verified', now())",
		ownerFixture.profileID, uuid.New()); err != nil {
		t.Fatal(err)
	}

	// Active session for the athlete to verify revocation after recovery
	athleteSessionID := uuid.New()
	if _, err := admin.Exec(ctx, "insert into app.auth_sessions (session_id, profile_id, organization_id, assurance_level) values ($1, $2, $3, 'aal1')",
		athleteSessionID, athleteFixture.profileID, athleteFixture.organizationID); err != nil {
		t.Fatal(err)
	}

	pepper := []byte("0123456789abcdef0123456789abcdef")
	recoveryProvider := &recoveryProviderStub{}
	handler := newPasswordRecoveryHandler(pool, recoveryProvider, pepper, time.Now)

	ownerAAL2 := auth.AuthenticatedContext{
		SubjectID: ownerSubjectID,
		ProfileID: ownerFixture.profileID,
		SessionID: ownerSessionID,
		AAL:       auth.AAL2,
	}
	ownerAAL1 := ownerAAL2
	ownerAAL1.AAL = auth.AAL1

	issueRequest := func(actor auth.AuthenticatedContext, orgID, profileID string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/manual-recovery", nil)
		req.SetPathValue("organization_id", orgID)
		req.SetPathValue("athlete_profile_id", profileID)
		req.Header.Set("X-Organization-ID", orgID)
		req.Header.Set("Authorization", "Bearer token")
		w := httptest.NewRecorder()
		auth.Middleware(manualVerifier{}, manualResolver{actor})(handler).ServeHTTP(w, req)
		return w
	}

	// AAL1 owner rejected
	if got := issueRequest(ownerAAL1, athleteFixture.organizationID.String(), athleteFixture.profileID.String()).Code; got != http.StatusForbidden {
		t.Fatalf("AAL1 owner should be rejected, got %d", got)
	}

	// Other organization rejected
	otherOrgID := uuid.New().String()
	if got := issueRequest(ownerAAL2, otherOrgID, athleteFixture.profileID.String()).Code; got != http.StatusForbidden {
		t.Fatalf("mismatched organization should be rejected, got %d", got)
	}

	// Unknown athlete 404
	if got := issueRequest(ownerAAL2, athleteFixture.organizationID.String(), uuid.NewString()).Code; got != http.StatusNotFound {
		t.Fatalf("nonexistent athlete should return 404, got %d", got)
	}

	// Valid issuance
	res1 := issueRequest(ownerAAL2, athleteFixture.organizationID.String(), athleteFixture.profileID.String())
	if res1.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created on manual recovery issue, got %d: %s", res1.Code, res1.Body.String())
	}
	var issued1 struct {
		Enrollment string    `json:"enrollment_number"`
		Code       string    `json:"code"`
		ExpiresAt  time.Time `json:"expires_at"`
	}
	if err := json.Unmarshal(res1.Body.Bytes(), &issued1); err != nil || len(issued1.Code) != 6 || issued1.Enrollment != athleteFixture.enrollment {
		t.Fatalf("invalid issued response: %+v", issued1)
	}

	// Replacement issuance invalidates the first code
	res2 := issueRequest(ownerAAL2, athleteFixture.organizationID.String(), athleteFixture.profileID.String())
	if res2.Code != http.StatusCreated {
		t.Fatalf("expected 201 on replacement, got %d", res2.Code)
	}
	var issued2 struct {
		Enrollment string    `json:"enrollment_number"`
		Code       string    `json:"code"`
		ExpiresAt  time.Time `json:"expires_at"`
	}
	if err := json.Unmarshal(res2.Body.Bytes(), &issued2); err != nil || len(issued2.Code) != 6 {
		t.Fatalf("invalid second issued response: %+v", issued2)
	}
	if issued1.Code == issued2.Code {
		t.Fatal("replacement code must be distinct")
	}

	verifyManual := func(enrollment, code string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]string{"enrollment_number": enrollment, "code": code})
		req := httptest.NewRequest(http.MethodPost, "/v1/auth/password-recovery/manual/verify", bytes.NewReader(body))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w
	}

	// Old code is rejected
	if got := verifyManual(issued1.Enrollment, issued1.Code).Code; got != http.StatusUnauthorized {
		t.Fatalf("old replaced code should be rejected with 401, got %d", got)
	}

	// Wrong enrollment rejected
	if got := verifyManual("0000000000", issued2.Code).Code; got != http.StatusUnauthorized {
		t.Fatalf("wrong enrollment should be rejected with 401, got %d", got)
	}

	// Current code succeeds
	verRes := verifyManual(issued2.Enrollment, issued2.Code)
	if verRes.Code != http.StatusOK {
		t.Fatalf("expected 200 OK on manual verify, got %d: %s", verRes.Code, verRes.Body.String())
	}
	var proofData struct {
		Proof string `json:"proof"`
	}
	if err := json.Unmarshal(verRes.Body.Bytes(), &proofData); err != nil || proofData.Proof == "" {
		t.Fatal("missing proof in manual verification")
	}

	// Reusing the same verified code fails
	if got := verifyManual(issued2.Enrollment, issued2.Code).Code; got != http.StatusUnauthorized {
		t.Fatalf("reused code should be rejected with 401, got %d", got)
	}

	// Complete password recovery with proof
	newPassword := "NewSyntheticPass1234!!"
	completeReq := func(proof, password string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]string{"proof": proof, "password": password})
		req := httptest.NewRequest(http.MethodPost, "/v1/auth/password-recovery/complete", bytes.NewReader(body))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w
	}

	// Concurrent completion test
	start := make(chan struct{})
	statuses := make(chan int, 2)
	var wait sync.WaitGroup
	for range 2 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			<-start
			statuses <- completeReq(proofData.Proof, newPassword).Code
		}()
	}
	close(start)
	wait.Wait()
	close(statuses)
	successes := 0
	for status := range statuses {
		if status == http.StatusNoContent {
			successes++
		}
	}
	if successes != 1 || recoveryProvider.passwordCalls != 1 {
		t.Fatalf("concurrent completion winners=%d provider_calls=%d, expected exactly 1", successes, recoveryProvider.passwordCalls)
	}

	// Sessions for the athlete must now be revoked
	var athleteRevoked bool
	if err := admin.QueryRow(ctx, "select revoked_at is not null from app.auth_sessions where session_id = $1", athleteSessionID).Scan(&athleteRevoked); err != nil || !athleteRevoked {
		t.Fatalf("athlete session was not revoked after manual password recovery: %v", err)
	}

	// Proof replay rejected
	if got := completeReq(proofData.Proof, newPassword).Code; got != http.StatusUnauthorized {
		t.Fatalf("reused proof should be rejected, got %d", got)
	}
}

func TestManualRecoveryCrossPurposesAndBruteForce(t *testing.T) {
	databaseURL := os.Getenv("SYSAP_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("SYSAP_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	pool, err := database.NewPool(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	athleteFixture := createLoginFixture(t, admin, ctx, "athlete", "active", "active", false)
	defer func() {
		_, _ = admin.Exec(ctx, "delete from app.password_recovery_challenges where profile_id = $1", athleteFixture.profileID)
		_, _ = admin.Exec(ctx, "delete from app.athlete_profiles where id = $1", athleteFixture.profileID)
		athleteFixture.remove(t, admin, ctx)
	}()
	if _, err := admin.Exec(ctx, `
		insert into app.athlete_profiles (id, organization_id, enrollment_number, display_name, phone_e164, email, status)
		values ($1, $2, $3, 'Test Athlete Recovery Cross', '+5585999990002', 'cross-athlete@example.test', 'activated')
		on conflict (id) do update set status = 'activated'`,
		athleteFixture.profileID, athleteFixture.organizationID, athleteFixture.enrollment); err != nil {
		t.Fatal(err)
	}

	ownerFixture := createLoginFixture(t, admin, ctx, "owner", "active", "active", false)
	defer func() {
		_, _ = admin.Exec(ctx, "delete from app.mfa_factors where profile_id = $1", ownerFixture.profileID)
		ownerFixture.remove(t, admin, ctx)
	}()
	if _, err := admin.Exec(ctx, `update app.organization_memberships set organization_id = $1 where profile_id = $2`,
		athleteFixture.organizationID, ownerFixture.profileID); err != nil {
		t.Fatal(err)
	}
	var ownerSubjectID uuid.UUID
	if err := admin.QueryRow(ctx, "select auth_user_id from app.profiles where id = $1", ownerFixture.profileID).Scan(&ownerSubjectID); err != nil {
		t.Fatal(err)
	}
	ownerSessionID := uuid.New()
	if _, err := admin.Exec(ctx, "insert into app.auth_sessions (session_id, profile_id, organization_id, assurance_level) values ($1, $2, $3, 'aal2')",
		ownerSessionID, ownerFixture.profileID, athleteFixture.organizationID); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, "insert into app.mfa_factors (profile_id, provider_factor_id, status, verified_at) values ($1, $2, 'verified', now())",
		ownerFixture.profileID, uuid.New()); err != nil {
		t.Fatal(err)
	}

	pepper := []byte("0123456789abcdef0123456789abcdef")
	recoveryProvider := &recoveryProviderStub{}
	recoveryHandler := newPasswordRecoveryHandler(pool, recoveryProvider, pepper, time.Now)
	activationHandler := newActivationHandler(pool, pepper, unavailableOTPProvider{}, &mockAuthAdmin{}, nil, time.Now)

	ownerAAL2 := auth.AuthenticatedContext{
		SubjectID: ownerSubjectID,
		ProfileID: ownerFixture.profileID,
		SessionID: ownerSessionID,
		AAL:       auth.AAL2,
	}

	// 1. Issue recovery code
	req := httptest.NewRequest(http.MethodPost, "/manual-recovery", nil)
	req.SetPathValue("organization_id", athleteFixture.organizationID.String())
	req.SetPathValue("athlete_profile_id", athleteFixture.profileID.String())
	req.Header.Set("X-Organization-ID", athleteFixture.organizationID.String())
	req.Header.Set("Authorization", "Bearer token")
	w := httptest.NewRecorder()
	auth.Middleware(manualVerifier{}, manualResolver{ownerAAL2})(recoveryHandler).ServeHTTP(w, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("issue status = %d", w.Code)
	}
	var recCode struct {
		Enrollment string `json:"enrollment_number"`
		Code       string `json:"code"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &recCode)

	// 2. Recovery code cannot be used to verify activation
	actVerifyBody, _ := json.Marshal(map[string]string{"enrollment_number": recCode.Enrollment, "code": recCode.Code})
	actW := httptest.NewRecorder()
	activationHandler.ServeHTTP(actW, httptest.NewRequest(http.MethodPost, "/v1/activation/manual/verify", bytes.NewReader(actVerifyBody)))
	if actW.Code != http.StatusUnauthorized {
		t.Fatalf("activation must reject recovery code, got status %d", actW.Code)
	}

	// 3. Brute force protection on manual recovery: 5 wrong attempts lock the challenge
	for i := 0; i < 5; i++ {
		wrongBody, _ := json.Marshal(map[string]string{"enrollment_number": recCode.Enrollment, "code": "000000"})
		wWrong := httptest.NewRecorder()
		recoveryHandler.ServeHTTP(wWrong, httptest.NewRequest(http.MethodPost, "/v1/auth/password-recovery/manual/verify", bytes.NewReader(wrongBody)))
		if wWrong.Code != http.StatusUnauthorized {
			t.Fatalf("wrong attempt %d should be 401, got %d", i, wWrong.Code)
		}
	}
	// Even the correct code is now rejected because attempt_count >= 5
	correctBody, _ := json.Marshal(map[string]string{"enrollment_number": recCode.Enrollment, "code": recCode.Code})
	wLocked := httptest.NewRecorder()
	recoveryHandler.ServeHTTP(wLocked, httptest.NewRequest(http.MethodPost, "/v1/auth/password-recovery/manual/verify", bytes.NewReader(correctBody)))
	if wLocked.Code != http.StatusUnauthorized {
		t.Fatalf("challenge should be exhausted after 5 attempts, got %d", wLocked.Code)
	}
}

func TestManualPasswordRecoveryWorkflowSupportsGuardianRole(t *testing.T) {
	databaseURL := os.Getenv("SYSAP_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("SYSAP_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	pool, err := database.NewPool(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	guardian := createLoginFixture(t, admin, ctx, "guardian", "active", "active", false)
	defer func() {
		_, _ = admin.Exec(ctx, "delete from app.password_recovery_challenges where profile_id = $1", guardian.profileID)
		_, _ = admin.Exec(ctx, "delete from app.guardian_profiles where profile_id = $1", guardian.profileID)
		guardian.remove(t, admin, ctx)
	}()
	if _, err := admin.Exec(ctx, `insert into app.guardian_profiles(organization_id,profile_id,access_identifier,email) values($1,$2,$3,$4)`, guardian.organizationID, guardian.profileID, guardian.enrollment, "guardian-recovery@example.test"); err != nil {
		t.Fatal(err)
	}
	owner := createLoginFixture(t, admin, ctx, "owner", "active", "active", false)
	defer func() {
		_, _ = admin.Exec(ctx, "delete from app.mfa_factors where profile_id = $1", owner.profileID)
		owner.remove(t, admin, ctx)
	}()
	if _, err := admin.Exec(ctx, `update app.organization_memberships set organization_id=$1 where profile_id=$2`, guardian.organizationID, owner.profileID); err != nil {
		t.Fatal(err)
	}
	var ownerSubject uuid.UUID
	if err := admin.QueryRow(ctx, `select auth_user_id from app.profiles where id=$1`, owner.profileID).Scan(&ownerSubject); err != nil {
		t.Fatal(err)
	}
	ownerSession := uuid.New()
	if _, err := admin.Exec(ctx, `insert into app.auth_sessions(session_id,profile_id,organization_id,assurance_level) values($1,$2,$3,'aal2')`, ownerSession, owner.profileID, guardian.organizationID); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `insert into app.mfa_factors(profile_id,provider_factor_id,status,verified_at) values($1,$2,'verified',now())`, owner.profileID, uuid.New()); err != nil {
		t.Fatal(err)
	}

	pepper := []byte("0123456789abcdef0123456789abcdef")
	provider := &recoveryProviderStub{}
	handler := newPasswordRecoveryHandler(pool, provider, pepper, time.Now)
	actor := auth.AuthenticatedContext{SubjectID: ownerSubject, ProfileID: owner.profileID, SessionID: ownerSession, AAL: auth.AAL2}
	issue := httptest.NewRequest(http.MethodPost, "/manual-recovery", nil)
	issue.SetPathValue("organization_id", guardian.organizationID.String())
	issue.SetPathValue("guardian_profile_id", guardian.profileID.String())
	issue.Header.Set("X-Organization-ID", guardian.organizationID.String())
	issue.Header.Set("Authorization", "Bearer token")
	issued := httptest.NewRecorder()
	auth.Middleware(manualVerifier{}, manualResolver{actor})(handler).ServeHTTP(issued, issue)
	if issued.Code != http.StatusCreated {
		t.Fatalf("guardian issuance returned %d: %s", issued.Code, issued.Body.String())
	}
	var challenge struct{ Enrollment, Code string }
	var payload struct {
		Enrollment string `json:"enrollment_number"`
		Code       string `json:"code"`
	}
	if err := json.Unmarshal(issued.Body.Bytes(), &payload); err != nil || payload.Enrollment != guardian.enrollment || len(payload.Code) != 6 {
		t.Fatal("guardian recovery response did not match its account")
	}
	challenge.Enrollment, challenge.Code = payload.Enrollment, payload.Code
	verifyBody, _ := json.Marshal(map[string]string{"enrollment_number": challenge.Enrollment, "code": challenge.Code})
	verify := httptest.NewRecorder()
	handler.ServeHTTP(verify, httptest.NewRequest(http.MethodPost, "/v1/auth/password-recovery/manual/verify", bytes.NewReader(verifyBody)))
	if verify.Code != http.StatusOK {
		t.Fatalf("guardian verification returned %d", verify.Code)
	}
	var proof struct {
		Value string `json:"proof"`
	}
	if err := json.Unmarshal(verify.Body.Bytes(), &proof); err != nil || proof.Value == "" {
		t.Fatal("guardian recovery proof missing")
	}
	var usable bool
	if err := admin.QueryRow(ctx, `select channel='manual' and proof_digest is not null and verified_at is not null and used_at is null and expires_at>now() and completing_at is null from app.password_recovery_challenges where profile_id=$1`, guardian.profileID).Scan(&usable); err != nil || !usable {
		t.Fatal("guardian recovery proof was not persisted in a usable state")
	}
	var persistedDigest []byte
	if err := admin.QueryRow(ctx, `select proof_digest from app.password_recovery_challenges where profile_id=$1`, guardian.profileID).Scan(&persistedDigest); err != nil || !hmac.Equal(persistedDigest, recoveryDigest(pepper, proof.Value)) {
		t.Fatal("guardian proof response did not match the stored proof digest")
	}
	completeBody, _ := json.Marshal(map[string]string{"proof": proof.Value, "password": "SyntheticGuardianPass1234!!"})
	var completionPayload recoveryCompleteRequest
	if err := json.Unmarshal(completeBody, &completionPayload); err != nil || completionPayload.Proof == "" || !IsValidPassword(completionPayload.Password) {
		t.Fatal("synthetic guardian completion payload did not meet request validation")
	}
	complete := httptest.NewRecorder()
	handler.ServeHTTP(complete, httptest.NewRequest(http.MethodPost, "/v1/auth/password-recovery/complete", bytes.NewReader(completeBody)))
	if complete.Code != http.StatusNoContent || provider.passwordCalls != 1 {
		t.Fatalf("guardian recovery completion status=%d provider_calls=%d body=%s", complete.Code, provider.passwordCalls, complete.Body.String())
	}
}

func TestGuardianActivationAndManualRecoveryWithRealIsolatedAuth(t *testing.T) {
	if os.Getenv("SYSAP_TEST_REAL_ISOLATED_AUTH") != "1" {
		t.Skip("explicit isolated Auth test not enabled")
	}
	databaseURL := os.Getenv("SYSAP_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("SYSAP_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal("isolated database unavailable")
	}
	defer admin.Close()
	pool, err := database.NewPool(ctx, databaseURL)
	if err != nil {
		t.Fatal("isolated database unavailable")
	}
	defer pool.Close()
	_, cleanup, _, athleteID, athleteInvitationID := setupActivationIntegrationTest(t)
	defer cleanup()
	var orgID, ownerID uuid.UUID
	var ownerSubject uuid.UUID
	if err := admin.QueryRow(ctx, `select i.organization_id,i.invited_by_profile_id,p.auth_user_id from app.activation_invitations i join app.profiles p on p.id=i.invited_by_profile_id where i.id=$1`, athleteInvitationID).Scan(&orgID, &ownerID, &ownerSubject); err != nil {
		t.Fatal("isolated owner fixture unavailable")
	}
	profileID, guardianRecordID, invitationID, otherProfileID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	identifier := numericIdentifier()
	email := "guardian-" + uuid.NewString() + "@example.test"
	if _, err := admin.Exec(ctx, `insert into app.profiles(id,full_name) values($1,'Responsible synthetic')`, profileID); err != nil {
		t.Fatal("could not prepare synthetic profile")
	}
	if _, err := admin.Exec(ctx, `insert into app.organization_memberships(organization_id,profile_id,role,status) values($1,$2,'guardian','pending_activation')`, orgID, profileID); err != nil {
		t.Fatal("could not prepare synthetic membership")
	}
	if _, err := admin.Exec(ctx, `insert into app.profiles(id,full_name) values($1,'Unrelated synthetic guardian')`, otherProfileID); err != nil {
		t.Fatal("could not prepare unrelated synthetic profile")
	}
	if _, err := admin.Exec(ctx, `insert into app.organization_memberships(organization_id,profile_id,role,status) values($1,$2,'guardian','pending_activation')`, orgID, otherProfileID); err != nil {
		t.Fatal("could not prepare unrelated synthetic membership")
	}
	if _, err := admin.Exec(ctx, `insert into app.guardian_profiles(id,organization_id,profile_id,access_identifier,email) values($1,$2,$3,$4,$5)`, guardianRecordID, orgID, profileID, identifier, email); err != nil {
		t.Fatal("could not prepare synthetic guardian record")
	}
	if _, err := admin.Exec(ctx, `insert into app.guardian_invitations(id,organization_id,guardian_profile_id,invited_by_profile_id,expires_at) values($1,$2,$3,$4,now()+interval '1 day')`, invitationID, orgID, guardianRecordID, ownerID); err != nil {
		t.Fatal("could not prepare synthetic invitation")
	}
	ownerSession := uuid.New()
	if _, err := admin.Exec(ctx, `insert into app.auth_sessions(session_id,profile_id,organization_id,assurance_level) values($1,$2,$3,'aal2')`, ownerSession, ownerID, orgID); err != nil {
		t.Fatal("could not prepare synthetic owner session")
	}
	if _, err := admin.Exec(ctx, `insert into app.mfa_factors(profile_id,provider_factor_id,status,verified_at) values($1,$2,'verified',now())`, ownerID, uuid.New()); err != nil {
		t.Fatal("could not prepare synthetic MFA record")
	}
	var authSubject uuid.UUID
	defer func() {
		if authSubject != uuid.Nil {
			_ = NewSupabaseAuthAdmin().DeleteUser(context.Background(), authSubject)
		}
		_, _ = admin.Exec(ctx, `delete from app.password_recovery_challenges where profile_id=$1`, profileID)
		_, _ = admin.Exec(ctx, `delete from app.auth_sessions where profile_id in ($1,$2)`, profileID, ownerID)
		_, _ = admin.Exec(ctx, `delete from app.mfa_factors where profile_id=$1`, ownerID)
		_, _ = admin.Exec(ctx, `delete from app.guardian_invitations where id=$1`, invitationID)
		_, _ = admin.Exec(ctx, `delete from app.guardian_activation_challenges where invitation_id=$1`, invitationID)
		_, _ = admin.Exec(ctx, `delete from app.guardian_activation_proofs where invitation_id=$1`, invitationID)
		_, _ = admin.Exec(ctx, `delete from app.login_enrollments where profile_id=$1`, profileID)
		_, _ = admin.Exec(ctx, `delete from app.guardian_profiles where id=$1`, guardianRecordID)
		_, _ = admin.Exec(ctx, `delete from app.organization_memberships where profile_id in ($1,$2)`, profileID, otherProfileID)
		_, _ = admin.Exec(ctx, `delete from app.profiles where id in ($1,$2)`, profileID, otherProfileID)
		_, _ = admin.Exec(ctx, `update app.athlete_profiles set status='pending_activation' where id=$1`, athleteID)
	}()
	actor := auth.AuthenticatedContext{SubjectID: ownerSubject, ProfileID: ownerID, SessionID: ownerSession, AAL: auth.AAL2}
	queryErr := pool.WithTransaction(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `set local sysap.guardian_activation_flow='true'`); err != nil {
			return err
		}
		var resolvedProfileID uuid.UUID
		if err := tx.QueryRow(ctx, `select gp.profile_id from app.guardian_invitations i join app.guardian_profiles gp on gp.organization_id=i.organization_id and gp.id=i.guardian_profile_id where i.id=$1 and i.organization_id=$2 and i.status='pending' and i.expires_at>$3`, invitationID, orgID, time.Now()).Scan(&resolvedProfileID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `select set_config('sysap.guardian_activation_profile_id',$1,true)`, resolvedProfileID.String()); err != nil {
			return err
		}
		var visible int
		if err := tx.QueryRow(ctx, `select count(*) from app.organization_memberships where organization_id=$1 and role='guardian' and status='pending_activation'`, orgID).Scan(&visible); err != nil {
			return err
		}
		if visible != 1 {
			return fmt.Errorf("guardian activation membership scope exposed %d records", visible)
		}
		return nil
	})
	if queryErr != nil {
		t.Fatalf("isolated owner-scope invitation query failed: %s", queryErr.Error())
	}
	ownerMiddleware := auth.Middleware(manualVerifier{}, manualResolver{actor})
	var activationDiagnostics bytes.Buffer
	activation := &guardianHandler{db: pool, pepper: []byte("isolated-guardian-recovery-pepper-32bytes"), admin: NewSupabaseAuthAdmin(), logger: slog.New(slog.NewTextHandler(&activationDiagnostics, nil)), clock: time.Now, codeSource: func() (string, error) { return "654321", nil }}
	issue := httptest.NewRequest(http.MethodPost, "/manual", nil)
	issue.SetPathValue("organization_id", orgID.String())
	issue.SetPathValue("invitation_id", invitationID.String())
	issue.Header.Set("X-Organization-ID", orgID.String())
	issue.Header.Set("Authorization", "Bearer fixture-owner-session")
	issued := httptest.NewRecorder()
	ownerMiddleware(activation).ServeHTTP(issued, issue)
	if issued.Code != http.StatusCreated {
		var persisted int
		_ = admin.QueryRow(ctx, `select count(*) from app.guardian_activation_challenges where invitation_id=$1`, invitationID).Scan(&persisted)
		t.Fatalf("guardian activation issue status=%d challenge_rows=%d diagnostics=%s", issued.Code, persisted, activationDiagnostics.String())
	}
	var code struct {
		Code string `json:"code"`
	}
	if json.Unmarshal(issued.Body.Bytes(), &code) != nil || len(code.Code) != 6 {
		t.Fatal("activation challenge missing")
	}
	verifyBody, _ := json.Marshal(map[string]string{"access_identifier": identifier, "code": code.Code})
	var challengePersisted bool
	if err := admin.QueryRow(ctx, `select exists(select 1 from app.guardian_activation_challenges c join app.guardian_invitations i on i.id=c.invitation_id join app.guardian_profiles gp on gp.id=i.guardian_profile_id join app.organization_memberships m on m.organization_id=gp.organization_id and m.profile_id=gp.profile_id where gp.access_identifier=$1 and c.code_hmac=$2 and c.invalidated_at is null and c.consumed_at is null and c.expires_at>now() and i.status='pending' and i.expires_at>now() and m.status='pending_activation')`, identifier, activation.mac(code.Code)).Scan(&challengePersisted); err != nil {
		t.Fatal("could not validate the persisted challenge fixture")
	}
	var visibleInActivationFlow bool
	flowErr := pool.WithTransaction(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `set local sysap.guardian_activation_flow='true'`); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `select exists(select 1 from app.guardian_activation_challenges c join app.guardian_invitations i on i.id=c.invitation_id join app.guardian_profiles gp on gp.id=i.guardian_profile_id join app.organization_memberships m on m.organization_id=gp.organization_id and m.profile_id=gp.profile_id where gp.access_identifier=$1 and c.invalidated_at is null and c.consumed_at is null and c.expires_at>$2 and c.attempts<5 and i.status='pending' and i.expires_at>$2 and m.status='pending_activation')`, identifier, time.Now()).Scan(&visibleInActivationFlow)
	})
	if flowErr != nil {
		t.Fatalf("activation flow query error=%T", flowErr)
	}
	verified := httptest.NewRecorder()
	activation.ServeHTTP(verified, httptest.NewRequest(http.MethodPost, "/v1/guardian-activation/verify", bytes.NewReader(verifyBody)))
	var proof struct {
		Value string `json:"activation_proof"`
	}
	if verified.Code != http.StatusOK || json.Unmarshal(verified.Body.Bytes(), &proof) != nil || proof.Value == "" {
		t.Fatalf("guardian code verification status=%d challenge_persisted=%t visible_in_flow=%t response=%s", verified.Code, challengePersisted, visibleInActivationFlow, verified.Body.String())
	}
	probeAuthID, err := activation.admin.CreateUserWithEmail(ctx, "guardian-policy-probe-"+uuid.NewString()+"@example.test", "", "SyntheticGuardianPolicy1234!!")
	if err != nil {
		t.Fatal("could not prepare isolated policy probe identity")
	}
	defer func() { _ = activation.admin.DeleteUser(context.Background(), probeAuthID) }()
	rollbackProbe := errors.New("rollback profile update policy probe")
	var probeRole string
	var probeFlow, probeTarget, probeVisible, probeWithCheck bool
	probeErr := pool.WithTransaction(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `set local sysap.guardian_activation_flow='true'`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `select set_config('sysap.guardian_activation_profile_id',$1,true)`, profileID.String()); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `select current_user, current_setting('sysap.guardian_activation_flow',true)='true', current_setting('sysap.guardian_activation_profile_id',true)=$1, exists(select 1 from app.profiles where id=$2 and auth_user_id is null), current_setting('sysap.guardian_activation_flow',true)='true' and $3::uuid is not null and $2::text=current_setting('sysap.guardian_activation_profile_id',true)`, profileID.String(), profileID, probeAuthID).Scan(&probeRole, &probeFlow, &probeTarget, &probeVisible, &probeWithCheck); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `update app.profiles set auth_user_id=$2 where id=$1 and auth_user_id is null`, profileID, probeAuthID); err != nil {
			return err
		}
		return rollbackProbe
	})
	if !errors.Is(probeErr, rollbackProbe) {
		var postgresError *pgconn.PgError
		postgresCode := ""
		postgresMessage := ""
		if errors.As(probeErr, &postgresError) {
			postgresCode = postgresError.Code
			postgresMessage = postgresError.Message
		}
		t.Fatalf("guardian profile RLS policy probe failed, error_type=%T postgres_code=%s postgres_message=%q role=%s flow=%t target=%t visible=%t with_check=%t", probeErr, postgresCode, postgresMessage, probeRole, probeFlow, probeTarget, probeVisible, probeWithCheck)
	}
	firstPassword := "SyntheticGuardianInitial1234!!"
	completeBody, _ := json.Marshal(map[string]string{"activation_proof": proof.Value, "password": firstPassword})
	completed := httptest.NewRecorder()
	activation.ServeHTTP(completed, httptest.NewRequest(http.MethodPost, "/v1/guardian-activation/complete", bytes.NewReader(completeBody)))
	if completed.Code != http.StatusNoContent {
		t.Fatalf("guardian activation completion status=%d diagnostics=%s", completed.Code, activationDiagnostics.String())
	}
	if err := admin.QueryRow(ctx, `select auth_user_id from app.profiles where id=$1`, profileID).Scan(&authSubject); err != nil || authSubject == uuid.Nil {
		t.Fatal("activated guardian identity not persisted")
	}
	var active, enrollmentExists bool
	if err := admin.QueryRow(ctx, `select m.status='active',exists(select 1 from app.login_enrollments where profile_id=$1 and enrollment_number=$2) from app.organization_memberships m where m.profile_id=$1 and m.organization_id=$3 and m.role='guardian'`, profileID, identifier, orgID).Scan(&active, &enrollmentExists); err != nil || !active || !enrollmentExists {
		t.Fatal("guardian activation did not persist account state")
	}
	login := func(password string) int {
		payload, _ := json.Marshal(map[string]string{"enrollment_number": identifier, "password": password})
		response := httptest.NewRecorder()
		NewLoginHandler(pool, "isolated-guardian-login-pepper-32-byte-minimum").ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/v1/auth/login", bytes.NewReader(payload)))
		return response.Code
	}
	if got := login(firstPassword); got != http.StatusOK {
		t.Fatalf("guardian initial login status=%d", got)
	}
	recovery := newPasswordRecoveryHandler(pool, NewSupabaseRecoveryProvider(), []byte("0123456789abcdef0123456789abcdef"), time.Now)
	recoveryIssue := httptest.NewRequest(http.MethodPost, "/manual-recovery", nil)
	recoveryIssue.SetPathValue("organization_id", orgID.String())
	recoveryIssue.SetPathValue("guardian_profile_id", profileID.String())
	recoveryIssue.Header.Set("X-Organization-ID", orgID.String())
	recoveryIssue.Header.Set("Authorization", "Bearer fixture-owner-session")
	recoveryIssued := httptest.NewRecorder()
	ownerMiddleware(recovery).ServeHTTP(recoveryIssued, recoveryIssue)
	var recoveryCode struct {
		Code string `json:"code"`
	}
	if recoveryIssued.Code != http.StatusCreated || json.Unmarshal(recoveryIssued.Body.Bytes(), &recoveryCode) != nil || len(recoveryCode.Code) != 6 {
		t.Fatalf("guardian manual recovery issue status=%d", recoveryIssued.Code)
	}
	recoveryVerifyBody, _ := json.Marshal(map[string]string{"enrollment_number": identifier, "code": recoveryCode.Code})
	recoveryVerified := httptest.NewRecorder()
	recovery.ServeHTTP(recoveryVerified, httptest.NewRequest(http.MethodPost, "/v1/auth/password-recovery/manual/verify", bytes.NewReader(recoveryVerifyBody)))
	var recoveryProof struct {
		Proof string `json:"proof"`
	}
	if recoveryVerified.Code != http.StatusOK || json.Unmarshal(recoveryVerified.Body.Bytes(), &recoveryProof) != nil || recoveryProof.Proof == "" {
		t.Fatalf("guardian manual recovery verification status=%d", recoveryVerified.Code)
	}
	newPassword := "SyntheticGuardianChanged5678!!"
	recoveryCompleteBody, _ := json.Marshal(recoveryCompleteRequest{Proof: recoveryProof.Proof, Password: newPassword})
	recoveryCompleted := httptest.NewRecorder()
	recovery.ServeHTTP(recoveryCompleted, httptest.NewRequest(http.MethodPost, "/v1/auth/password-recovery/complete", bytes.NewReader(recoveryCompleteBody)))
	if recoveryCompleted.Code != http.StatusNoContent {
		t.Fatalf("guardian manual recovery completion status=%d", recoveryCompleted.Code)
	}
	if got := login(firstPassword); got != http.StatusUnauthorized {
		t.Fatalf("old guardian password should be rejected, status=%d", got)
	}
	if got := login(newPassword); got != http.StatusOK {
		t.Fatalf("new guardian password login status=%d", got)
	}
}
