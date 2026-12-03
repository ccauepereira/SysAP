package identity

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"
)

// AuthReadinessHandler tests the same administrative connection used before a
// password grant, without sending a password or changing an identity. The API
// binds to loopback on Render; its BFF exposes only coarse availability states.
type AuthReadinessHandler struct {
	mu      sync.Mutex
	probe   func(context.Context) error
	logger  *slog.Logger
	now     func() time.Time
	expires time.Time
	ready   bool
}

func NewAuthReadinessHandler(logger *slog.Logger) *AuthReadinessHandler {
	provider := NewSupabasePasswordIdentityProvider()
	probe := func(context.Context) error { return passwordProviderError("configuration", "invalid_configuration", 0) }
	if p, ok := provider.(*supabasePasswordIdentityProvider); ok {
		probe = p.auth.probeAdministrativeAccess
	}
	return &AuthReadinessHandler{probe: probe, logger: logger, now: time.Now}
}
func (h *AuthReadinessHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.now().Before(h.expires) {
		// The caller cannot poison the cache by cancelling an HTTP request. A fixed
		// timeout and one probe per minute bound external requests, including failures.
		ctx, cancel := context.WithTimeout(context.Background(), authAdminTimeout)
		err := h.probe(ctx)
		cancel()
		h.ready = err == nil
		h.expires = h.now().Add(time.Minute)
		stage, reason, status := "admin_probe", "accepted", http.StatusOK
		var details *passwordProviderFailure
		if err != nil {
			reason = "unavailable"
			status = 0
		}
		if errors.As(err, &details) {
			stage, reason, status = details.stage, details.reason, details.status
		}
		h.logger.Info("auth provider readiness", "ready", h.ready, "stage", stage, "reason", reason, "provider_status", status)
	}
	status := http.StatusServiceUnavailable
	state := "unavailable"
	if h.ready {
		status = http.StatusOK
		state = "ready"
	}
	writeJSON(w, status, map[string]string{"status": state})
}
func (s *supabaseAuthAdmin) probeAdministrativeAccess(ctx context.Context) error {
	endpoint := s.baseURL.JoinPath(authAdminEndpoint)
	q := endpoint.Query()
	q.Set("page", "1")
	q.Set("per_page", "1")
	endpoint.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return passwordProviderError("admin_probe", "invalid_request", 0)
	}
	req.Header.Set("apikey", s.roleKey)
	req.Header.Set("Authorization", "Bearer "+s.roleKey)
	response, err := s.client.Do(req)
	if err != nil {
		return passwordProviderError("admin_probe", "network_or_timeout", 0)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return passwordProviderError("admin_probe", "request_rejected", response.StatusCode)
	}
	body, err := readBounded(response.Body)
	var result struct {
		Users *[]json.RawMessage `json:"users"`
	}
	if err != nil || json.Unmarshal(body, &result) != nil || result.Users == nil {
		return passwordProviderError("admin_probe", "invalid_response", response.StatusCode)
	}
	return nil
}
