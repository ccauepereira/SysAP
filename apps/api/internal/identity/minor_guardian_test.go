package identity

import (
	"testing"
	"time"
)

func TestIsUnderFifteenUsesCivilBirthdayInFortaleza(t *testing.T) {
	birthDate := time.Date(2011, time.November, 15, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name string
		now  time.Time
		want bool
	}{
		{"day before fifteenth birthday", time.Date(2026, time.November, 14, 23, 59, 0, 0, fortalezaLocation), true},
		{"fifteenth birthday", time.Date(2026, time.November, 15, 0, 0, 0, 0, fortalezaLocation), false},
		{"UTC midnight is still prior civil day in Fortaleza", time.Date(2026, time.November, 15, 2, 0, 0, 0, time.UTC), true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := isUnderFifteen(birthDate, test.now); got != test.want {
				t.Fatalf("isUnderFifteen() = %v, want %v", got, test.want)
			}
		})
	}
}

func TestValidateGuardianLinkRequestsRequiresExplicitDistinctIdentities(t *testing.T) {
	tests := []struct {
		name      string
		guardians []guardianLinkRequest
		wantErr   bool
	}{
		{name: "new guardian with unique email", guardians: []guardianLinkRequest{{FullName: "Responsible Example", Email: "guardian@example.test", RelationshipLabel: "parent"}}},
		{name: "existing account", guardians: []guardianLinkRequest{{ExistingProfileID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", RelationshipLabel: "parent"}}},
		{name: "partial new account data", guardians: []guardianLinkRequest{{FullName: "Responsible Example", RelationshipLabel: "parent"}}, wantErr: true},
		{name: "existing plus new account data", guardians: []guardianLinkRequest{{ExistingProfileID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", Email: "guardian@example.test", RelationshipLabel: "parent"}}, wantErr: true},
		{name: "duplicate normalized existing account", guardians: []guardianLinkRequest{
			{ExistingProfileID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", RelationshipLabel: "parent"},
			{ExistingProfileID: "AAAAAAAA-AAAA-4AAA-8AAA-AAAAAAAAAAAA", RelationshipLabel: "guardian"},
		}, wantErr: true},
		{name: "duplicate case-insensitive email", guardians: []guardianLinkRequest{
			{FullName: "First Guardian", Email: "guardian@example.test", RelationshipLabel: "parent"},
			{FullName: "Second Guardian", Email: "GUARDIAN@example.test", RelationshipLabel: "parent"},
		}, wantErr: true},
		{name: "missing relationship", guardians: []guardianLinkRequest{{FullName: "Responsible Example", Email: "guardian@example.test"}}, wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateGuardianLinkRequests(test.guardians)
			if (err != nil) != test.wantErr {
				t.Fatalf("validateGuardianLinkRequests() error = %v, wantErr %v", err, test.wantErr)
			}
		})
	}
}
