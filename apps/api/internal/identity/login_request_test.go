package identity

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDecodeLoginRequestSupportsSeparateGuardianIdentifier(t *testing.T) {
	for _, body := range []string{
		`{"enrollment_number":"2026112345","password":"not-logged"}`,
		`{"access_identifier":"2026123456","password":"not-logged"}`,
	} {
		r := httptest.NewRequest("POST", "/v1/auth/login", strings.NewReader(body))
		w := httptest.NewRecorder()
		request, ok := decodeLoginRequest(w, r)
		if !ok || request.identifier() == "" {
			t.Fatalf("valid login identifier rejected; accepted=%v", ok)
		}
	}
}

func TestDecodeLoginRequestRejectsAmbiguousIdentifiers(t *testing.T) {
	for _, body := range []string{
		`{"password":"not-logged"}`,
		`{"enrollment_number":"2026112345","access_identifier":"2026123456","password":"not-logged"}`,
		`{"access_identifier":"not-ten-digits","password":"not-logged"}`,
	} {
		r := httptest.NewRequest("POST", "/v1/auth/login", strings.NewReader(body))
		w := httptest.NewRecorder()
		if _, ok := decodeLoginRequest(w, r); ok {
			t.Fatal("ambiguous or malformed login request accepted")
		}
	}
}
