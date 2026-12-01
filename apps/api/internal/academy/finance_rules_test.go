package academy

import (
	"errors"
	"math"
	"testing"
)

func TestFinanceChargeStatus(t *testing.T) {
	for _, test := range []struct {
		name      string
		due       string
		reference string
		confirmed bool
		want      financeStatus
	}{
		{"before due date", "2026-03-01", "2026-02-28", false, financeStatusPending},
		{"on due date", "2026-03-01", "2026-03-01", false, financeStatusPending},
		{"after due date", "2026-03-01", "2026-03-02", false, financeStatusOverdue},
		{"year boundary", "2026-12-31", "2027-01-01", false, financeStatusOverdue},
		{"leap day", "2028-02-29", "2028-02-29", false, financeStatusPending},
		{"paid before due date", "2026-03-01", "2026-02-28", true, financeStatusPaid},
		{"paid on due date", "2026-03-01", "2026-03-01", true, financeStatusPaid},
		{"paid after due date", "2026-03-01", "2026-03-02", true, financeStatusPaid},
	} {
		t.Run(test.name, func(t *testing.T) {
			charge := financeCharge{amountCents: 12345, dueDate: test.due}
			got, err := charge.status(test.reference, test.confirmed)
			if err != nil || got != test.want {
				t.Fatalf("status = %q, %v; want %q", got, err, test.want)
			}
		})
	}
}

func TestFinanceChargeInvalidDates(t *testing.T) {
	for _, test := range []struct{ due, reference string }{
		{"", "2026-03-01"},
		{"2026-02-29", "2026-03-01"},
		{"2026-3-01", "2026-03-01"},
		{"2026-03-01", ""},
		{"2026-03-01", "2026-04-31"},
		{"2026-03-01", "2026-03-01T00:00:00Z"},
	} {
		for _, confirmed := range []bool{false, true} {
			charge := financeCharge{dueDate: test.due}
			got, err := charge.status(test.reference, confirmed)
			if got != "" || !errors.Is(err, errInvalidFinanceDate) {
				t.Errorf("due=%q reference=%q confirmed=%t: got %q, %v", test.due, test.reference, confirmed, got, err)
			}
		}
	}
}

func TestFinanceChargeAmountCents(t *testing.T) {
	for _, cents := range []int64{0, 1, 99, 100, 101, 12345, math.MaxInt64} {
		charge := financeCharge{amountCents: cents, dueDate: "2026-03-01"}
		if charge.amountCents != cents {
			t.Fatalf("amount = %d cents; want %d", charge.amountCents, cents)
		}
		got, err := charge.status("2026-03-02", false)
		if err != nil || got != financeStatusOverdue {
			t.Errorf("amount=%d cents: status = %q, %v; want overdue", cents, got, err)
		}
	}
}
