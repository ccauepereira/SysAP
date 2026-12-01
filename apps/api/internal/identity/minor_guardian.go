package identity

import "time"

// isUnderFifteen uses the organization's established civil timezone. A person
// is treated as 15 starting on the calendar anniversary of their birth date.
func isUnderFifteen(birthDate time.Time, now time.Time) bool {
	localBirth := time.Date(birthDate.Year(), birthDate.Month(), birthDate.Day(), 0, 0, 0, 0, fortalezaLocation)
	localToday := now.In(fortalezaLocation)
	anniversary := localBirth.AddDate(15, 0, 0)
	today := time.Date(localToday.Year(), localToday.Month(), localToday.Day(), 0, 0, 0, 0, fortalezaLocation)
	return today.Before(anniversary)
}
