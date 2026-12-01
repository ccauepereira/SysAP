package academy

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ccauepereira/SysAP/apps/api/internal/platform/auth"
	"github.com/google/uuid"
)

type financeTestVerifier struct{}

func (financeTestVerifier) Verify(context.Context, string) (auth.VerifiedToken, error) {
	return auth.VerifiedToken{}, nil
}

type financeTestResolver struct{}

func (financeTestResolver) Resolve(context.Context, auth.VerifiedToken, string) (auth.AuthenticatedContext, error) {
	return auth.AuthenticatedContext{ProfileID: uuid.New(), SubjectID: uuid.New(), SessionID: uuid.New(), AAL: auth.AAL2}, nil
}

func TestFinanceHandlerRejectsInvalidRequestsWithoutDatabase(t *testing.T) {
	org, athlete := uuid.NewString(), uuid.NewString()
	for _, tc := range []struct {
		name, method, body string
		authenticated      bool
		want               int
	}{
		{"missing session", http.MethodPut, `{}`, false, http.StatusUnauthorized},
		{"missing fields", http.MethodPut, `{}`, true, http.StatusUnprocessableEntity},
		{"float cents", http.MethodPut, `{"amount_cents":1.5,"due_day":1}`, true, http.StatusUnprocessableEntity},
		{"unknown field", http.MethodPut, `{"amount_cents":100,"due_day":1,"waived":true}`, true, http.StatusUnprocessableEntity},
		{"multiple documents", http.MethodPut, `{"amount_cents":100,"due_day":1} {}`, true, http.StatusUnprocessableEntity},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, "/", strings.NewReader(tc.body))
			req.Header.Set("X-Organization-ID", org)
			req.SetPathValue("organization_id", org)
			req.SetPathValue("athlete_id", athlete)
			if tc.authenticated {
				req.Header.Set("Authorization", "Bearer fixture")
			}
			response := httptest.NewRecorder()
			auth.Middleware(financeTestVerifier{}, financeTestResolver{})(NewFinanceSettingsHandler(nil)).ServeHTTP(response, req)
			if response.Code != tc.want {
				t.Fatalf("got HTTP %d, want %d", response.Code, tc.want)
			}
		})
	}
}
