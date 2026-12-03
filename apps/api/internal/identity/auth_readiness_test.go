package identity

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAuthReadinessIsReadOnlyCachedAndSanitized(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		ready  bool
	}{
		{"accepted", 200, `{"users":[{"email":"private@example.test"}]}`, true},
		{"key_rejected", 401, `{"message":"private-key"}`, false},
		{"anon_key", 403, `{"message":"private-token"}`, false},
		{"provider_unavailable", 503, `private-password`, false},
		{"unexpected_response", 200, `{"private":"data"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.Method != "GET" || r.URL.Path != "/auth/v1/admin/users" || r.URL.Query().Get("per_page") != "1" {
					t.Error("probe must only list one identity")
				}
				if r.Header.Get("apikey") != "synthetic-key" || r.Header.Get("Authorization") != "Bearer synthetic-key" {
					t.Error("probe must use the configured administrative credentials")
				}
				w.WriteHeader(tc.status)
				w.Write([]byte(tc.body))
			}))
			defer server.Close()
			admin, err := newSupabaseAuthAdmin(server.URL+"/auth/v1", "synthetic-key", "test", server.Client())
			if err != nil {
				t.Fatal(err)
			}
			var logs bytes.Buffer
			now := time.Now()
			handler := &AuthReadinessHandler{probe: admin.probeAdministrativeAccess, logger: slog.New(slog.NewJSONHandler(&logs, nil)), now: func() time.Time { return now }}
			for i := 0; i < 2; i++ {
				response := httptest.NewRecorder()
				handler.ServeHTTP(response, httptest.NewRequest("GET", "/internal/auth-readiness", nil))
				expected := 503
				if tc.ready {
					expected = 200
				}
				if response.Code != expected {
					t.Fatal("wrong readiness response")
				}
				if strings.Contains(response.Body.String(), "private") {
					t.Fatal("probe response leaked private data")
				}
			}
			if calls != 1 {
				t.Fatal("uncached administrative requests")
			}
			now = now.Add(time.Minute)
			handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/internal/auth-readiness", nil))
			if calls != 2 {
				t.Fatal("probe did not expire")
			}
			if strings.Contains(logs.String(), "private") {
				t.Fatal("probe log leaked provider content")
			}
		})
	}
}
func TestAuthReadinessMissingConfigurationFailsClosed(t *testing.T) {
	t.Setenv("SYSAP_SUPABASE_AUTH_URL", "")
	t.Setenv("SYSAP_SUPABASE_SERVICE_ROLE_KEY", "")
	handler := NewAuthReadinessHandler(slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest("GET", "/", nil))
	if response.Code != 503 {
		t.Fatal("missing Auth configuration reported ready")
	}
}
func TestAuthProbeCancelledContextDoesNotExposeTransportErrors(t *testing.T) {
	admin, err := newSupabaseAuthAdmin("https://fixture.example.test/auth/v1", "synthetic-key", "production", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err = admin.probeAdministrativeAccess(ctx)
	if err == nil || strings.Contains(err.Error(), "fixture") || strings.Contains(err.Error(), "synthetic-key") {
		t.Fatal("probe did not sanitize transport failure")
	}
}
