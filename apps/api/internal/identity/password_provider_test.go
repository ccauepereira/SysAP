package identity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestPasswordProviderSeparatesRejectionFromOperationalFailure(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		adminStatus, tokenStatus int
		body                     string
		denied                   bool
	}{
		{"bad_password", 200, 400, `{"error_code":"invalid_credentials"}`, true},
		{"unconfirmed_email", 200, 400, `{"error_code":"email_not_confirmed"}`, true},
		{"admin_key_rejected", 401, 0, `{"message":"private service key"}`, false},
		{"admin_not_privileged", 403, 0, `{"message":"private key"}`, false},
		{"admin_server_error", 500, 0, `{"message":"private database"}`, false},
		{"token_server_error", 200, 500, `{"error_code":"unexpected_failure","message":"private password"}`, false},
		{"token_rate_limited", 200, 429, `{"error_code":"over_request_rate_limit"}`, false},
		{"token_key_rejected", 200, 401, `{"message":"private service key"}`, false},
		{"token_unknown_error", 200, 400, `{"error_code":"private-error-value"}`, false},
		{"malformed_success", 200, 200, `{"access_token":"private token"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			subject := uuid.New()
			tokenCalls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("apikey") != "synthetic-key" || r.Header.Get("Authorization") != "Bearer synthetic-key" {
					t.Error("provider authentication headers missing")
				}
				if strings.Contains(r.URL.Path, "admin/users") {
					if tc.adminStatus == 200 {
						json.NewEncoder(w).Encode(map[string]string{"id": subject.String(), "email": "synthetic@example.test"})
						return
					}
					w.WriteHeader(tc.adminStatus)
					w.Write([]byte(tc.body))
					return
				}
				tokenCalls++
				if r.URL.Query().Get("grant_type") != "password" {
					t.Error("wrong grant")
				}
				w.WriteHeader(tc.tokenStatus)
				w.Write([]byte(tc.body))
			}))
			defer server.Close()
			admin, err := newSupabaseAuthAdmin(server.URL+"/auth/v1", "synthetic-key", "test", server.Client())
			if err != nil {
				t.Fatal(err)
			}
			_, err = (&supabasePasswordIdentityProvider{auth: admin}).Authenticate(context.Background(), subject, "synthetic-password")
			expected := errAuthUnavailable
			if tc.denied {
				expected = errLoginDenied
			}
			if !errors.Is(err, expected) {
				t.Fatalf("expected %v, got %v", expected, err)
			}
			if tc.adminStatus != 200 && tokenCalls != 0 {
				t.Fatal("token requested after admin check failed")
			}
			if err != nil && strings.Contains(err.Error(), "private") {
				t.Fatal("provider payload leaked")
			}
		})
	}
}

func TestPasswordProviderUnavailableConfigurationAndTransport(t *testing.T) {
	if _, err := (unavailablePasswordIdentityProvider{}).Authenticate(context.Background(), uuid.New(), "synthetic-password"); !errors.Is(err, errAuthUnavailable) {
		t.Fatal("missing configuration masked as invalid credentials")
	}
	admin, _ := newSupabaseAuthAdmin("https://fixture.example.test/auth/v1", "synthetic-key", "production", &http.Client{Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) { return nil, errors.New("private URL and key") })})
	if _, err := (&supabasePasswordIdentityProvider{auth: admin}).Authenticate(context.Background(), uuid.New(), "synthetic-password"); !errors.Is(err, errAuthUnavailable) {
		t.Fatal("transport error masked as invalid credentials")
	}
}

func TestLoginUnavailableSanitizesLogsAndResponse(t *testing.T) {
	var logs bytes.Buffer
	original := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	defer slog.SetDefault(original)
	request := httptest.NewRequest("POST", "/v1/auth/login", nil)
	response := httptest.NewRecorder()
	(&loginHandler{}).writeUnavailable(response, request, "provider", errors.New("private-password service-key access-token refresh-token user@example.test"))
	if response.Code != 503 {
		t.Fatal("dependency failure did not return 503")
	}
	for _, secret := range []string{"private-password", "service-key", "access-token", "refresh-token", "user@example.test"} {
		if strings.Contains(logs.String(), secret) || strings.Contains(response.Body.String(), secret) {
			t.Fatal("dependency diagnostic leaked a secret")
		}
	}
	if !strings.Contains(logs.String(), "login dependency unavailable") {
		t.Fatal("missing sanitized diagnostic")
	}
}

func TestPasswordProviderRefusesBrokenAccountResponse(t *testing.T) {
	for _, body := range []string{"not-json", `{"id":"00000000-0000-0000-0000-000000000001","email":"synthetic@example.test"}`} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(body)) }))
		admin, err := newSupabaseAuthAdmin(server.URL+"/auth/v1", "synthetic-key", "test", server.Client())
		if err != nil {
			t.Fatal(err)
		}
		_, err = (&supabasePasswordIdentityProvider{auth: admin}).Authenticate(context.Background(), uuid.New(), "synthetic-password")
		server.Close()
		if !errors.Is(err, errAuthUnavailable) {
			t.Fatal("broken provider account masked as a bad password")
		}
	}
}
