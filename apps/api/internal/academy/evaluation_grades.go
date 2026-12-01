package academy

import (
	"bytes"
	"errors"
)

var errInvalidEvaluationGrade = errors.New("evaluation grade must be between 0 and 100 tenths")
var errInvalidEvaluationGradeJSON = errors.New("invalid evaluation grade JSON")

// The API and stored array use this fixed attribute order.
const (
	evaluationPassing = iota
	evaluationBallControl
	evaluationFinishing
	evaluationDribbling
	evaluationPositioning
	evaluationDecisionMaking
	evaluationSpeedAndAgility
	evaluationEndurance
	evaluationFocusAndReactionToMistakes
	evaluationTeamwork
	evaluationGradeCount
)

// evaluationGrade stores a grade from 0 to 10 as an integer number of tenths.
type evaluationGrade struct {
	tenths int
}

func newEvaluationGrade(tenths int) (evaluationGrade, error) {
	if tenths < 0 || tenths > 100 {
		return evaluationGrade{}, errInvalidEvaluationGrade
	}
	return evaluationGrade{tenths: tenths}, nil
}

// parseEvaluationGradeJSON accepts null or a nonnegative decimal with at most
// one fractional digit. Exponents and signed numbers are not supported.
func parseEvaluationGradeJSON(data []byte) (*evaluationGrade, error) {
	data = bytes.Trim(data, " \t\r\n")
	if bytes.Equal(data, []byte("null")) {
		return nil, nil
	}

	// The only valid integer parts in range are a single digit and 10.
	if len(data) == 0 || data[0] < '0' || data[0] > '9' {
		return nil, errInvalidEvaluationGradeJSON
	}
	whole, position := int(data[0]-'0'), 1
	if len(data) > 1 && data[1] == '0' && data[0] == '1' {
		whole, position = 10, 2
	}
	tenths := whole * 10
	if position < len(data) {
		if len(data) != position+2 || data[position] != '.' || data[position+1] < '0' || data[position+1] > '9' {
			return nil, errInvalidEvaluationGradeJSON
		}
		tenths += int(data[position+1] - '0')
	}
	grade, err := newEvaluationGrade(tenths)
	if err != nil {
		return nil, errInvalidEvaluationGradeJSON
	}
	return &grade, nil
}

type evaluationGradeClass string

const (
	evaluationGradeRed        evaluationGradeClass = "red"
	evaluationGradeYellow     evaluationGradeClass = "yellow"
	evaluationGradeDarkGreen  evaluationGradeClass = "dark_green"
	evaluationGradeLightGreen evaluationGradeClass = "light_green"
	evaluationGradeSpecial    evaluationGradeClass = "special"
)

func (grade evaluationGrade) class() evaluationGradeClass {
	switch {
	case grade.tenths <= 45:
		return evaluationGradeRed
	case grade.tenths <= 69:
		return evaluationGradeYellow
	case grade.tenths <= 84:
		return evaluationGradeDarkGreen
	case grade.tenths <= 99:
		return evaluationGradeLightGreen
	default:
		return evaluationGradeSpecial
	}
}

// averageEvaluationGrades ignores absent grades and rounds half up to a tenth.
func averageEvaluationGrades(grades []*evaluationGrade) *evaluationGrade {
	sum, count := 0, 0
	for _, grade := range grades {
		if grade != nil {
			sum += grade.tenths
			count++
		}
	}
	if count == 0 {
		return nil
	}
	average := sum / count
	if sum%count >= (count/2 + count%2) {
		average++
	}
	return &evaluationGrade{tenths: average}
}
