package academy

import (
	"errors"
	"time"
)

var errInvalidFinanceDate = errors.New("finance date must be a valid ISO 8601 civil date")

type financeStatus string

const (
	financeStatusPending financeStatus = "pending"
	financeStatusPaid    financeStatus = "paid"
	financeStatusOverdue financeStatus = "overdue"
)

// financeCharge holds an amount in cents and an already established civil due date.
type financeCharge struct {
	amountCents int64
	dueDate     string
}

// status requires a civil reference date and an actual payment confirmation.
// It does not infer payment from the amount or establish a due-date policy.
func (charge financeCharge) status(referenceDate string, paymentConfirmed bool) (financeStatus, error) {
	due, err := time.Parse(time.DateOnly, charge.dueDate)
	if err != nil || due.Format(time.DateOnly) != charge.dueDate {
		return "", errInvalidFinanceDate
	}
	reference, err := time.Parse(time.DateOnly, referenceDate)
	if err != nil || reference.Format(time.DateOnly) != referenceDate {
		return "", errInvalidFinanceDate
	}
	if paymentConfirmed {
		return financeStatusPaid, nil
	}
	if reference.After(due) {
		return financeStatusOverdue, nil
	}
	return financeStatusPending, nil
}
