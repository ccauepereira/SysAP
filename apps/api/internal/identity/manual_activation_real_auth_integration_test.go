package identity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/ccauepereira/SysAP/apps/api/internal/platform/auth"
	"github.com/ccauepereira/SysAP/apps/api/internal/platform/config"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestManualActivationWithRealIsolatedAuth(t *testing.T) {
	if os.Getenv("SYSAP_TEST_REAL_ISOLATED_AUTH") != "1" {
		t.Skip("explicit isolated Auth test not enabled")
	}
	authURL, err := url.Parse(os.Getenv("SYSAP_SUPABASE_AUTH_URL"))
	expectedAuthPort := os.Getenv("SYSAP_TEST_ISOLATED_AUTH_PORT")
	if err != nil || authURL.Scheme != "http" || authURL.Hostname() != "127.0.0.1" || expectedAuthPort == "" || authURL.Port() != expectedAuthPort || authURL.Path != "/auth/v1" {
		t.Fatal("Auth is not the designated isolated instance")
	}
	dbURL, err := url.Parse(os.Getenv("SYSAP_TEST_DATABASE_URL"))
	expectedDBPort := os.Getenv("SYSAP_TEST_ISOLATED_DB_PORT")
	if err != nil || dbURL.Hostname() != "127.0.0.1" || expectedDBPort == "" || dbURL.Port() != expectedDBPort {
		t.Fatal("database is not the designated isolated instance")
	}
	anonKey := os.Getenv("SYSAP_TEST_ANON_KEY")
	if anonKey == "" {
		t.Fatal("isolated anonymous key missing")
	}
	signupBody, _ := json.Marshal(map[string]string{"email": "signup-" + uuid.NewString() + "@example.test", "password": "SyntheticPassword1234!!"})
	signupRequest, err := http.NewRequestWithContext(context.Background(), http.MethodPost, authURL.String()+"/signup", bytes.NewReader(signupBody))
	if err != nil {
		t.Fatal("signup check unavailable")
	}
	signupRequest.Header.Set("Content-Type", "application/json")
	signupRequest.Header.Set("apikey", anonKey)
	signupRequest.Header.Set("Authorization", "Bearer "+anonKey)
	signupResponse, err := http.DefaultClient.Do(signupRequest)
	if err != nil {
		t.Fatal("signup check unavailable")
	}
	defer signupResponse.Body.Close()
	var signupError struct {
		Code string `json:"error_code"`
	}
	if err := json.NewDecoder(signupResponse.Body).Decode(&signupError); err != nil || signupError.Code != "signup_disabled" {
		t.Fatalf("public signup was not confirmed disabled: HTTP %d", signupResponse.StatusCode)
	}
	pool, cleanup, _, _, invitationID := setupActivationIntegrationTest(t)
	defer cleanup()
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, os.Getenv("SYSAP_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal("isolated database unavailable")
	}
	defer admin.Close()
	authAdmin := NewSupabaseAuthAdmin()
	var org, owner, subject uuid.UUID
	if err := admin.QueryRow(ctx, `select i.organization_id,i.invited_by_profile_id,p.auth_user_id from app.activation_invitations i join app.profiles p on p.id=i.invited_by_profile_id where i.id=$1`, invitationID).Scan(&org, &owner, &subject); err != nil {
		t.Fatal("fixture unavailable")
	}
	groupID := uuid.New()
	if _, err := admin.Exec(ctx, `insert into app.training_groups(id,organization_id,name) values($1,$2,'Turma sintética')`, groupID, org); err != nil {
		t.Fatal("could not prepare synthetic training group")
	}
	defer func() { _, _ = admin.Exec(ctx, `delete from app.training_groups where id=$1`, groupID) }()
	// A different account may legitimately share a parent's phone number.
	// Supabase Auth phone numbers are unique identities, while the athlete's
	// confirmed email is the credential used by SysAP for this account.
	sharedContactPhone := "+15555550101"
	phoneOwnerID, err := authAdmin.CreateUser(ctx, sharedContactPhone, "SyntheticPhoneOwner1234!!")
	if err != nil {
		var providerFailure *authProviderFailure
		if errors.As(err, &providerFailure) {
			t.Fatalf("could not prepare synthetic shared-contact fixture: HTTP %d/code %s", providerFailure.status, providerFailure.code)
		}
		if errors.Is(err, errAuthIdentityConflict) {
			t.Fatal("could not prepare synthetic shared-contact fixture: identity conflict")
		}
		t.Fatalf("could not prepare synthetic shared-contact fixture: provider category %T", err)
	}
	defer func() { _ = authAdmin.DeleteUser(context.Background(), phoneOwnerID) }()
	testEmail := "fixture-" + uuid.NewString() + "@example.test"
	session := uuid.New()
	if _, err := admin.Exec(ctx, `insert into app.auth_sessions(session_id,profile_id,organization_id,assurance_level) values($1,$2,$3,'aal2')`, session, owner, org); err != nil {
		t.Fatal("fixture session unavailable")
	}
	if _, err := admin.Exec(ctx, `insert into app.mfa_factors(profile_id,provider_factor_id,status,verified_at) values($1,$2,'verified',now())`, owner, uuid.New()); err != nil {
		t.Fatal("fixture MFA unavailable")
	}
	defer func() { _, _ = admin.Exec(ctx, `delete from app.mfa_factors where profile_id=$1`, owner) }()
	actor := auth.AuthenticatedContext{SubjectID: subject, ProfileID: owner, SessionID: session, AAL: auth.AAL2}
	ownerSession := auth.Middleware(manualVerifier{}, manualResolver{actor})
	invitationPayload, _ := json.Marshal(map[string]string{
		"full_name": "Atleta Sintético", "phone_e164": sharedContactPhone, "email": testEmail,
		"birth_date": "2010-01-15", "locality": "Cidade Sintética", "team_id": groupID.String(),
		"football_position": "midfielder", "enrollment_delivery_channel": "manual",
	})
	invitations := NewInvitationHandler(pool, slog.Default(), time.Now, nil)
	createRequest := httptest.NewRequest(http.MethodPost, "/v1/organizations/"+org.String()+"/athlete-invitations", bytes.NewReader(invitationPayload))
	createRequest.SetPathValue("organization_id", org.String())
	createRequest.Header.Set("X-Organization-ID", org.String())
	createRequest.Header.Set("Idempotency-Key", uuid.NewString())
	createRequest.Header.Set("Authorization", "Bearer fixture-admin-session")
	created := httptest.NewRecorder()
	ownerSession(invitations).ServeHTTP(created, createRequest)
	if created.Code != http.StatusCreated {
		t.Fatalf("synthetic administrator invitation status = %d", created.Code)
	}
	var invite athleteInvitationResponse
	if err := json.Unmarshal(created.Body.Bytes(), &invite); err != nil || invite.InvitationID == uuid.Nil || invite.ProfileID == uuid.Nil || invite.EnrollmentNumber == "" || invite.Status != "pending_activation" {
		t.Fatal("API did not return a pending invitation with a generated enrollment")
	}
	handler := newActivationHandler(pool, []byte("manual-isolated-test-pepper"), unavailableOTPProvider{}, NewSupabaseAuthAdmin(), slog.Default(), time.Now)
	req := httptest.NewRequest(http.MethodPost, "/manual", nil)
	req.SetPathValue("organization_id", org.String())
	req.SetPathValue("invitation_id", invite.InvitationID.String())
	req.Header.Set("X-Organization-ID", org.String())
	req.Header.Set("Authorization", "Bearer fixture")
	issued := httptest.NewRecorder()
	ownerSession(handler).ServeHTTP(issued, req)
	if issued.Code != http.StatusCreated {
		t.Fatalf("issue status = %d", issued.Code)
	}
	var code struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(issued.Body.Bytes(), &code); err != nil || len(code.Code) != 6 {
		t.Fatal("missing code")
	}
	verifyBody, _ := json.Marshal(map[string]string{"enrollment_number": invite.EnrollmentNumber, "code": code.Code})
	verified := httptest.NewRecorder()
	handler.ServeHTTP(verified, httptest.NewRequest(http.MethodPost, "/v1/activation/manual/verify", bytes.NewReader(verifyBody)))
	if verified.Code != http.StatusOK {
		t.Fatalf("verify status = %d", verified.Code)
	}
	var proof struct {
		Value string `json:"activation_proof"`
	}
	if err := json.Unmarshal(verified.Body.Bytes(), &proof); err != nil || proof.Value == "" {
		t.Fatal("missing proof")
	}
	password := "SyntheticPassword1234!!"
	completeBody, _ := json.Marshal(map[string]string{"activation_proof": proof.Value, "password": password})
	completed := httptest.NewRecorder()
	handler.ServeHTTP(completed, httptest.NewRequest(http.MethodPost, "/v1/activation/complete", bytes.NewReader(completeBody)))
	if completed.Code != http.StatusNoContent {
		t.Fatalf("complete status = %d", completed.Code)
	}
	if _, err := authAdmin.CreateUserWithEmail(ctx, testEmail, sharedContactPhone, "SyntheticPassword1234!!"); !errors.Is(err, errAuthIdentityConflict) {
		var providerFailure *authProviderFailure
		if errors.As(err, &providerFailure) {
			t.Fatalf("duplicate Auth email classification = HTTP %d/code %s, want identity conflict", providerFailure.status, providerFailure.code)
		}
		t.Fatalf("duplicate Auth email classification = %T, want identity conflict", err)
	}
	var athleteSubject uuid.UUID
	if err := admin.QueryRow(ctx, `select auth_user_id from app.profiles where id=$1`, invite.ProfileID).Scan(&athleteSubject); err != nil {
		t.Fatal("activated subject missing")
	}
	defer func() { _ = authAdmin.DeleteUser(context.Background(), athleteSubject) }()
	var authPhone string
	if err := admin.QueryRow(ctx, `select coalesce(phone,'') from auth.users where id=$1`, athleteSubject).Scan(&authPhone); err != nil || authPhone != "" {
		t.Fatal("email-backed athlete account unexpectedly claimed a shared phone identity")
	}
	loginBody, _ := json.Marshal(map[string]string{"enrollment_number": invite.EnrollmentNumber, "password": password})
	login := httptest.NewRecorder()
	NewLoginHandler(pool, "manual-isolated-login-pepper-with-32-byte-minimum").ServeHTTP(login, httptest.NewRequest(http.MethodPost, "/v1/auth/login", bytes.NewReader(loginBody)))
	if login.Code != http.StatusOK {
		t.Fatalf("API login status = %d", login.Code)
	}
	var sessionResponse struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(login.Body.Bytes(), &sessionResponse); err != nil || sessionResponse.AccessToken == "" {
		t.Fatal("API login did not create an athlete session")
	}
	apiOrigin := authURL.Scheme + "://" + authURL.Host
	verifier, err := auth.NewTokenVerifier(config.AuthConfig{
		Issuer: apiOrigin + "/auth/v1", Audience: "authenticated", JWKSURL: apiOrigin + "/auth/v1/.well-known/jwks.json",
		JWKSQueryTimeout: 3 * time.Second, JWKSCacheTTL: time.Minute, JWKSMaxBodyLength: 1 << 20, JWKSMaxKeys: 10,
	})
	if err != nil {
		t.Fatal("could not configure local Auth token verification")
	}
	resolver, err := auth.NewPostgresSessionResolver(pool)
	if err != nil {
		t.Fatal("could not configure isolated SysAP session validation")
	}
	selfRequest := httptest.NewRequest(http.MethodGet, "/v1/me/athlete", nil)
	selfRequest.Header.Set("Authorization", "Bearer "+sessionResponse.AccessToken)
	selfRequest.Header.Set("X-Organization-ID", org.String())
	self := httptest.NewRecorder()
	auth.Middleware(verifier, resolver)(NewMeHandler(pool, slog.Default())).ServeHTTP(self, selfRequest)
	if self.Code != http.StatusOK {
		t.Fatalf("athlete self-service status = %d", self.Code)
	}
	var selfBody struct {
		Name       string   `json:"name"`
		Enrollment string   `json:"enrollment_number"`
		Groups     []string `json:"groups"`
	}
	if err := json.Unmarshal(self.Body.Bytes(), &selfBody); err != nil || selfBody.Name != "Atleta Sintético" || selfBody.Enrollment != invite.EnrollmentNumber || len(selfBody.Groups) != 1 || selfBody.Groups[0] != "Turma sintética" {
		t.Fatal("authenticated athlete did not receive their persisted name, enrollment, and group")
	}
	otherOrganization := httptest.NewRequest(http.MethodGet, "/v1/me/athlete", nil)
	otherOrganization.Header.Set("Authorization", "Bearer "+sessionResponse.AccessToken)
	otherOrganization.Header.Set("X-Organization-ID", uuid.NewString())
	denied := httptest.NewRecorder()
	auth.Middleware(verifier, resolver)(NewMeHandler(pool, slog.Default())).ServeHTTP(denied, otherOrganization)
	if denied.Code != http.StatusForbidden {
		t.Fatalf("cross-organization athlete access status = %d", denied.Code)
	}
}
