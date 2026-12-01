package identity

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestSupabaseAuthAdmin_CreateUserWithEmail(t *testing.T) {
	expectedAPIKey := "test-service-role-key"
	expectedID := uuid.New()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/auth/v1/admin/users" {
			t.Errorf("Unexpected path: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Header.Get("apikey") != expectedAPIKey {
			t.Errorf("Missing or incorrect apikey header: %s", r.Header.Get("apikey"))
		}
		if r.Header.Get("Authorization") != "Bearer "+expectedAPIKey {
			t.Errorf("Missing or incorrect Authorization header: %s", r.Header.Get("Authorization"))
		}
		if r.Method != http.MethodPost {
			t.Errorf("Unexpected method: %s", r.Method)
		}
		action := r.Header.Get("X-Test-Action")
		if action == "" {
			var payload map[string]any
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Errorf("Could not decode user payload: %v", err)
			} else if _, hasPhone := payload["phone"]; hasPhone {
				t.Errorf("email identity must not bind the athlete contact phone to Supabase Auth")
			}
		}

		if action == "timeout" {
			time.Sleep(50 * time.Millisecond)
			return
		}

		if action == "invalid-json" {
			w.WriteHeader(http.StatusOK)
			w.Write([]byte("{invalid-json"))
			return
		}

		if action == "403" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if action == "phone-conflict" {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = json.NewEncoder(w).Encode(map[string]string{"code": "phone_exists", "message": "redacted provider text"})
			return
		}
		if action == "email-conflict" {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": http.StatusBadRequest, "error_code": "email_exists", "msg": "redacted provider text"})
			return
		}
		if action == "email-conflict-with-malformed-code" {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": []string{"unexpected"}, "error_code": "email_exists", "msg": "redacted provider text"})
			return
		}
		if action == "phone-conflict-with-malformed-error-code" {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": "phone_exists", "error_code": 409, "msg": "redacted provider text"})
			return
		}
		if action == "weak-password" {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = json.NewEncoder(w).Encode(map[string]string{"error_code": "weak_password", "msg": "password details must not escape"})
			return
		}
		if action == "unclassified" {
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]string{"error_code": "internal_error", "msg": "private detail test@example.test"})
			return
		}
		if action == "missing-error-code" {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": http.StatusUnprocessableEntity, "msg": "private provider message"})
			return
		}
		if action == "typed-error-code" {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": []string{"email_exists"}, "error_code": 409, "msg": "private provider message"})
			return
		}

		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(map[string]any{"id": expectedID})
	}))
	defer server.Close()

	createAuthAdmin := func(action string, timeout time.Duration) SupabaseAuthAdmin {
		client := server.Client()
		client.Timeout = timeout

		// Create a completely new transport for this client
		client.Transport = roundTripperFunc(func(req *http.Request) (*http.Response, error) {
			if action != "" {
				req.Header.Set("X-Test-Action", action)
			}
			return http.DefaultTransport.RoundTrip(req)
		})

		authAdmin, err := newSupabaseAuthAdmin(server.URL+"/auth/v1", expectedAPIKey, "development", client)
		if err != nil {
			t.Fatalf("Failed to create auth admin: %v", err)
		}
		return authAdmin
	}

	ctx := context.Background()

	t.Run("Valid creation", func(t *testing.T) {
		authAdmin := createAuthAdmin("", 1*time.Second)
		id, err := authAdmin.CreateUserWithEmail(ctx, "test@example.com", "+5511999999999", "password123")
		if err != nil {
			t.Fatalf("Unexpected error: %v", err)
		}
		if id != expectedID {
			t.Errorf("Expected ID %s, got %s", expectedID, id)
		}
	})

	t.Run("403 response", func(t *testing.T) {
		authAdmin := createAuthAdmin("403", 1*time.Second)
		_, err := authAdmin.CreateUserWithEmail(ctx, "test@example.com", "+5511999999999", "password123")
		if err == nil {
			t.Fatal("Expected error, got nil")
		}
		if !errors.Is(err, errAuthUnavailable) {
			t.Errorf("Expected errAuthUnavailable, got %v", err)
		}
		if strings.Contains(err.Error(), expectedAPIKey) {
			t.Errorf("Error message leaks secret key: %v", err)
		}
	})

	t.Run("existing Auth identity is a conflict", func(t *testing.T) {
		authAdmin := createAuthAdmin("phone-conflict", 1*time.Second)
		_, err := authAdmin.CreateUserWithEmail(ctx, "test@example.com", "+5511999999999", "password123")
		if !errors.Is(err, errAuthIdentityConflict) {
			t.Fatalf("error category = %v, want identity conflict", err)
		}
		if strings.Contains(err.Error(), "redacted provider text") || strings.Contains(err.Error(), expectedAPIKey) {
			t.Fatal("Auth provider response leaked through the adapter")
		}
	})

	t.Run("email conflict is classified regardless of provider status field shape", func(t *testing.T) {
		authAdmin := createAuthAdmin("email-conflict", time.Second)
		_, err := authAdmin.CreateUserWithEmail(ctx, "test@example.com", "+5511999999999", "password123")
		if !errors.Is(err, errAuthIdentityConflict) {
			t.Fatalf("error category = %v, want identity conflict", err)
		}
		if strings.Contains(err.Error(), "redacted provider text") || strings.Contains(err.Error(), "test@example.com") {
			t.Fatal("provider response leaked through the adapter")
		}
	})

	for _, action := range []string{"email-conflict-with-malformed-code", "phone-conflict-with-malformed-error-code"} {
		t.Run("valid conflict evidence survives malformed sibling field: "+action, func(t *testing.T) {
			authAdmin := createAuthAdmin(action, time.Second)
			_, err := authAdmin.CreateUserWithEmail(ctx, "test@example.com", "+5511999999999", "password123")
			if !errors.Is(err, errAuthIdentityConflict) {
				t.Fatalf("error category = %v, want identity conflict", err)
			}
			if strings.Contains(err.Error(), "redacted provider text") || strings.Contains(err.Error(), "test@example.com") {
				t.Fatal("provider response leaked through the adapter")
			}
		})
	}

	t.Run("weak password remains a safe validation category", func(t *testing.T) {
		authAdmin := createAuthAdmin("weak-password", time.Second)
		_, err := authAdmin.CreateUserWithEmail(ctx, "test@example.com", "+5511999999999", "password123")
		if !errors.Is(err, errAuthWeakPassword) {
			t.Fatalf("error category = %v, want weak password", err)
		}
		if strings.Contains(err.Error(), "password details") || strings.Contains(err.Error(), "password123") {
			t.Fatal("provider response or password leaked through the adapter")
		}
	})

	t.Run("provider diagnostics retain only safe status and allowlisted code", func(t *testing.T) {
		authAdmin := createAuthAdmin("unclassified", time.Second)
		_, err := authAdmin.CreateUserWithEmail(ctx, "test@example.com", "+5511999999999", "password123")
		var providerFailure *authProviderFailure
		if !errors.As(err, &providerFailure) {
			t.Fatalf("error category = %T, want safe provider failure", err)
		}
		if providerFailure.status != http.StatusServiceUnavailable || providerFailure.code != "unclassified" {
			t.Fatalf("safe provider diagnostic = %d/%q", providerFailure.status, providerFailure.code)
		}
		if strings.Contains(err.Error(), "private detail") || strings.Contains(err.Error(), "test@example.test") || strings.Contains(err.Error(), "password123") {
			t.Fatal("provider details leaked through the adapter")
		}
	})

	for _, action := range []string{"missing-error-code", "typed-error-code"} {
		t.Run("unrecognized provider error shape remains unavailable: "+action, func(t *testing.T) {
			authAdmin := createAuthAdmin(action, time.Second)
			_, err := authAdmin.CreateUserWithEmail(ctx, "test@example.com", "+5511999999999", "password123")
			var providerFailure *authProviderFailure
			if !errors.As(err, &providerFailure) || !errors.Is(err, errAuthUnavailable) || providerFailure.code != "unclassified" {
				t.Fatalf("provider error was not safely classified as unavailable: %T", err)
			}
			if strings.Contains(err.Error(), "private provider message") || strings.Contains(err.Error(), "email_exists") {
				t.Fatal("unrecognized provider response details leaked through adapter")
			}
		})
	}

	t.Run("Timeout", func(t *testing.T) {
		authAdmin := createAuthAdmin("timeout", 10*time.Millisecond)
		_, err := authAdmin.CreateUserWithEmail(ctx, "test@example.com", "+5511999999999", "password123")
		if err == nil {
			t.Fatal("Expected error, got nil")
		}
		if !errors.Is(err, errAuthUnavailable) {
			t.Errorf("Expected errAuthUnavailable, got %v", err)
		}
		if strings.Contains(err.Error(), expectedAPIKey) {
			t.Errorf("Error message leaks secret key: %v", err)
		}
	})

	t.Run("Invalid JSON", func(t *testing.T) {
		authAdmin := createAuthAdmin("invalid-json", 1*time.Second)
		_, err := authAdmin.CreateUserWithEmail(ctx, "test@example.com", "+5511999999999", "password123")
		if err == nil {
			t.Fatal("Expected error, got nil")
		}
		if !errors.Is(err, errAuthUnavailable) {
			t.Errorf("Expected errAuthUnavailable, got: %v", err)
		}
	})
}

func TestSupabaseAuthAdmin_EmailIdentityDoesNotBindSharedContactPhone(t *testing.T) {
	var received map[string]any
	expectedID := uuid.New()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
			t.Errorf("Could not decode user payload: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"id": expectedID.String()})
	}))
	defer server.Close()

	admin, err := newSupabaseAuthAdmin(server.URL+"/auth/v1", "fixture-key", "test", server.Client())
	if err != nil {
		t.Fatal("could not configure isolated Auth adapter")
	}
	if _, err := admin.CreateUserWithEmail(context.Background(), "athlete@example.test", "+15555550101", "fixture-password"); err != nil {
		t.Fatal("email identity creation failed")
	}
	if received["email"] != "athlete@example.test" || received["email_confirm"] != true {
		t.Fatalf("email identity payload is incomplete: keys=%v", sortedPayloadKeys(received))
	}
	if _, hasPhone := received["phone"]; hasPhone {
		t.Fatalf("email identity payload must omit the contact phone: keys=%v", sortedPayloadKeys(received))
	}
}

func sortedPayloadKeys(payload map[string]any) []string {
	keys := make([]string, 0, len(payload))
	for key := range payload {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func TestProviders_MissingConfigFallback(t *testing.T) {
	t.Setenv("SYSAP_SUPABASE_AUTH_URL", "")
	t.Setenv("SYSAP_SUPABASE_SERVICE_ROLE_KEY", "")

	pwdProvider := NewSupabasePasswordIdentityProvider()
	if _, ok := pwdProvider.(unavailablePasswordIdentityProvider); !ok {
		t.Errorf("Expected unavailablePasswordIdentityProvider when config is missing, got %T", pwdProvider)
	}

	sessionProvider := NewSupabaseSessionIdentityProvider()
	if _, ok := sessionProvider.(unavailableSessionIdentityProvider); !ok {
		t.Errorf("Expected unavailableSessionIdentityProvider when config is missing, got %T", sessionProvider)
	}
}

func TestProviders_ValidConfig(t *testing.T) {
	t.Setenv("SYSAP_ENV", "development")
	t.Setenv("SYSAP_SUPABASE_AUTH_URL", "http://127.0.0.1:54321/auth/v1")
	t.Setenv("SYSAP_SUPABASE_SERVICE_ROLE_KEY", "dummy-key")

	pwdProvider := NewSupabasePasswordIdentityProvider()
	if _, ok := pwdProvider.(*supabasePasswordIdentityProvider); !ok {
		t.Errorf("Expected *supabasePasswordIdentityProvider when config is present, got %T", pwdProvider)
	}

	sessionProvider := NewSupabaseSessionIdentityProvider()
	if _, ok := sessionProvider.(*supabaseSessionIdentityProvider); !ok {
		t.Errorf("Expected *supabaseSessionIdentityProvider when config is present, got %T", sessionProvider)
	}
}

func TestSupabaseMFAProvider_EnrollTOTPWithLargeSVGQRCode(t *testing.T) {
	expectedFactorID := uuid.New()
	expectedURI := "otpauth://totp/SysAP:owner@example.test?secret=JBSWY3DPEHPK3PXP&issuer=SysAP"

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/auth/v1/factors" || r.Method != http.MethodPost {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":   expectedFactorID,
			"type": "totp",
			"totp": map[string]any{
				"qr_code": strings.Repeat("data:image/svg+xml;utf8,svg-data-", 11000),
				"secret":  "JBSWY3DPEHPK3PXP",
				"uri":     expectedURI,
			},
		})
	}))
	defer server.Close()

	authAdmin, err := newSupabaseAuthAdmin(server.URL+"/auth/v1", "test-role-key", "development", server.Client())
	if err != nil {
		t.Fatalf("newSupabaseAuthAdmin failed: %v", err)
	}
	provider := &supabaseMFAProvider{auth: authAdmin}

	enrollment, err := provider.EnrollTOTP(context.Background(), "bearer-token")
	if err != nil {
		t.Fatalf("EnrollTOTP failed for large SVG QR response: %v", err)
	}
	if enrollment.FactorID != expectedFactorID || enrollment.ProvisioningURI != expectedURI {
		t.Fatalf("unexpected enrollment: %+v", enrollment)
	}
}
