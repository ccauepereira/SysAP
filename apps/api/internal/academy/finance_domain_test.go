package academy

import (
	"errors"
	"math"
	"testing"
	"time"
)

func TestFinanceSettingsValidation(t *testing.T) {
	for _, tc := range []struct {
		amount int64
		day    int
		want   error
	}{
		{1, 1, nil}, {math.MaxInt64, 28, nil}, {0, 1, errFinanceInvalid}, {-1, 1, errFinanceInvalid}, {1, 0, errFinanceDuePolicy}, {1, 29, errFinanceDuePolicy}, {1, 31, errFinanceDuePolicy},
	} {
		if got := validateFinanceSettings(tc.amount, tc.day); !errors.Is(got, tc.want) {
			t.Errorf("amount=%d day=%d: got %v want %v", tc.amount, tc.day, got, tc.want)
		}
	}
}

func TestFinanceDueDate(t *testing.T) {
	reference := time.Date(2028, 3, 1, 0, 0, 0, 0, time.FixedZone("Fortaleza", -3*60*60))
	for _, tc := range []struct {
		competence string
		day        int
		want       string
		err        error
	}{
		{"2028-02", 28, "", errFinanceRetroactive}, {"2028-03", 1, "2028-03-01", nil},
		{"2028-04", 1, "", errFinanceFuture}, {"2028-02", 29, "", errFinanceDuePolicy},
		{"2027-02", 31, "", errFinanceDuePolicy}, {"2028-2", 1, "", errFinanceInvalid},
		{"2028-13", 1, "", errFinanceInvalid}, {"0000-01", 1, "", errFinanceInvalid},
	} {
		got, err := financeDueDate(tc.competence, tc.day, reference)
		if got != tc.want || !errors.Is(err, tc.err) {
			t.Errorf("%s day=%d: got %q, %v", tc.competence, tc.day, got, err)
		}
	}
}

func TestFinancePaymentValidation(t *testing.T) {
	for _, tc := range []struct {
		amount             int64
		date, method, note string
		confirmed, valid   bool
	}{
		{100, "2028-02-29", "Pix", "", true, true}, {1, "2028-02-29", "cash", "", false, false},
		{0, "2028-02-29", "cash", "", true, false}, {100, "2027-02-29", "cash", "", true, false},
		{100, "2028-02-29", "  ", "", true, false}, {100, "2028-02-29T00:00:00Z", "Pix", "", true, false},
	} {
		err := validateFinancePayment(tc.amount, tc.date, tc.method, tc.note, tc.confirmed, time.Date(2028, 3, 1, 12, 0, 0, 0, time.UTC))
		if (err == nil) != tc.valid {
			t.Errorf("payment %+v: %v", tc, err)
		}
	}
}

func TestFinancePaymentFortalezaCivilBoundary(t *testing.T) {
	reference := time.Date(2028, 3, 1, 2, 59, 0, 0, time.UTC)
	if err := validateFinancePayment(100, "2028-02-29", "cash", "", true, reference); err != nil {
		t.Fatal(err)
	}
	if err := validateFinancePayment(100, "2028-03-01", "cash", "", true, reference); !errors.Is(err, errFinancePaymentFuture) {
		t.Fatalf("future date: %v", err)
	}
	if err := validateFinancePayment(100, "2028-03-01", "cash", "", true, reference.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
}

func TestFinanceSettlementRejectsNonIntegralAmounts(t *testing.T) {
	for _, tc := range []struct {
		expected, received int64
		want               error
	}{
		{12345, 12345, nil}, {12345, 12344, errFinancePaymentConflict},
		{12345, 12346, errFinancePaymentConflict}, {math.MaxInt64, math.MaxInt64, nil},
	} {
		if err := validateFinanceSettlement(tc.expected, tc.received); !errors.Is(err, tc.want) {
			t.Errorf("expected=%d received=%d: %v", tc.expected, tc.received, err)
		}
	}
}
