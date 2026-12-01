package academy

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	errFinanceInvalid         = errors.New("invalid finance input")
	errFinanceFuture          = errors.New("future charges are not available pending product policy")
	errFinanceRetroactive     = errors.New("retroactive charges require an approved effective-date policy")
	errFinancePaymentFuture   = errors.New("payment date cannot be in the future")
	errFinanceDuePolicy       = errors.New("due date policy for this day is pending")
	errFinancePaymentConflict = errors.New("payment must be confirmed, integral and not previously recorded")
)

// Finance supports only days 1-28. Days 29-31 and short-month rules await product decisions.
func financeDueDate(competence string, dueDay int, reference time.Time) (string, error) {
	month, err := time.Parse("2006-01", competence)
	if err != nil || month.Format("2006-01") != competence || month.Year() < 1 {
		return "", errFinanceInvalid
	}
	if dueDay < 1 || dueDay > 28 {
		return "", errFinanceDuePolicy
	}
	if competence > reference.Format("2006-01") {
		return "", errFinanceFuture
	}
	if competence < reference.Format("2006-01") {
		return "", errFinanceRetroactive
	}
	return fmt.Sprintf("%s-%02d", competence, dueDay), nil
}

func validateFinanceSettings(amount int64, day int) error {
	if amount <= 0 {
		return errFinanceInvalid
	}
	if day < 1 || day > 28 {
		return errFinanceDuePolicy
	}
	return nil
}

func validateFinancePayment(amount int64, paidOn, method, note string, confirmed bool, reference time.Time) error {
	date, err := time.Parse(time.DateOnly, paidOn)
	if amount <= 0 || !confirmed || err != nil || date.Format(time.DateOnly) != paidOn || date.Year() < 1 || strings.TrimSpace(method) == "" || len([]rune(method)) > 80 || len([]rune(note)) > 500 {
		return errFinanceInvalid
	}
	location, err := time.LoadLocation("America/Fortaleza")
	if err != nil {
		return err
	}
	if paidOn > reference.In(location).Format(time.DateOnly) {
		return errFinancePaymentFuture
	}
	return nil
}

func validateFinanceSettlement(expected, received int64) error {
	if received != expected {
		return errFinancePaymentConflict
	}
	return nil
}
