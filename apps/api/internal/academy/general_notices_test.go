package academy

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestGeneralNoticeValidation(t *testing.T) {
	zero := uuid.Nil
	cases := []struct {
		name  string
		input generalNoticeInput
		valid bool
	}{
		{"trim valid", generalNoticeInput{Title: " aviso ", Body: " texto ", Status: "draft"}, true},
		{"published", generalNoticeInput{Title: "x", Body: "y", Status: "published"}, true},
		{"archived", generalNoticeInput{Title: "x", Body: "y", Status: "archived"}, true},
		{"empty title", generalNoticeInput{Title: " ", Body: "y", Status: "draft"}, false},
		{"long title", generalNoticeInput{Title: strings.Repeat("á", 121), Body: "y", Status: "draft"}, false},
		{"long body", generalNoticeInput{Title: "x", Body: strings.Repeat("a", 4001), Status: "draft"}, false},
		{"invalid status", generalNoticeInput{Title: "x", Body: "y", Status: "sent"}, false},
		{"nil group", generalNoticeInput{Title: "x", Body: "y", Status: "draft", GroupID: &zero}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateGeneralNotice(&tc.input)
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v, error=%v", tc.valid, err)
			}
			if tc.name == "trim valid" && (tc.input.Title != "aviso" || tc.input.Body != "texto") {
				t.Fatal("whitespace not trimmed")
			}
		})
	}
}
func TestGeneralNoticesRequireAuthentication(t *testing.T) {
	for _, handler := range []http.Handler{NewGeneralNoticesAdminHandler(nil), NewGeneralNoticesAthleteHandler(nil)} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/", nil))
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("got %d", response.Code)
		}
	}
}
