package identity

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestBirthdaysRequiresAuthentication(t *testing.T) {
	h := &meHandler{}
	response := httptest.NewRecorder()
	h.BirthdayHandler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/v1/organizations/fixture/birthdays", nil))
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", response.Code)
	}
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("birthday response must not be cached")
	}
}
