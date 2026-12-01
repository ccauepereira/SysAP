package academy

import "testing"

func TestParseEvaluationGradeJSON(t *testing.T) {
	for _, test := range []struct {
		input  string
		tenths int
		absent bool
		valid  bool
	}{
		{"null", 0, true, true}, {" \t null\r\n", 0, true, true},
		{"0", 0, false, true}, {"0.0", 0, false, true},
		{"0.1", 1, false, true}, {"4.5", 45, false, true},
		{"9", 90, false, true}, {"9.9", 99, false, true},
		{"10", 100, false, true}, {" 10.0\n", 100, false, true},
		{"", 0, false, false}, {" ", 0, false, false},
		{"-0", 0, false, false}, {"-0.1", 0, false, false}, {"-1", 0, false, false},
		{"10.1", 0, false, false}, {"11", 0, false, false}, {"100", 0, false, false},
		{"0.00", 0, false, false}, {"1.20", 0, false, false}, {"10.00", 0, false, false},
		{"1e0", 0, false, false}, {"1E+0", 0, false, false}, {"+1", 0, false, false},
		{"\"1\"", 0, false, false}, {"true", 0, false, false}, {"[]", 0, false, false},
		{"{}", 0, false, false}, {"NULL", 0, false, false}, {"01", 0, false, false},
		{"1.", 0, false, false}, {".1", 0, false, false}, {"1 2", 0, false, false},
		{"null null", 0, false, false}, {"1\u00a0", 0, false, false},
	} {
		t.Run(test.input, func(t *testing.T) {
			grade, err := parseEvaluationGradeJSON([]byte(test.input))
			if (err == nil) != test.valid {
				t.Fatalf("error = %v, valid = %v", err, test.valid)
			}
			if !test.valid {
				if grade != nil {
					t.Fatalf("invalid input returned grade %v", grade)
				}
				return
			}
			if test.absent {
				if grade != nil {
					t.Fatalf("got %v, want absence", grade)
				}
				return
			}
			if grade == nil || grade.tenths != test.tenths {
				t.Fatalf("got %v, want %d tenths", grade, test.tenths)
			}
		})
	}
}

func TestParsedEvaluationGradeAverage(t *testing.T) {
	for _, test := range []struct {
		inputs []string
		want   int
		class  evaluationGradeClass
	}{
		{[]string{"0", "null", "0.1"}, 1, evaluationGradeRed},
		{[]string{"4.5", "4.6"}, 46, evaluationGradeYellow},
		{[]string{"9.9", "10"}, 100, evaluationGradeSpecial},
	} {
		var grades []*evaluationGrade
		for _, input := range test.inputs {
			grade, err := parseEvaluationGradeJSON([]byte(input))
			if err != nil {
				t.Fatal(err)
			}
			grades = append(grades, grade)
		}
		got := averageEvaluationGrades(grades)
		if got == nil || got.tenths != test.want || got.class() != test.class {
			t.Errorf("inputs %v: got %v, want %d tenths and class %s", test.inputs, got, test.want, test.class)
		}
	}
}

func TestEvaluationGradeValidation(t *testing.T) {
	for _, test := range []struct {
		tenths int
		valid  bool
	}{
		{-1, false}, {0, true}, {1, true}, {99, true}, {100, true}, {101, false},
	} {
		grade, err := newEvaluationGrade(test.tenths)
		if (err == nil) != test.valid {
			t.Fatalf("tenths=%d: unexpected error %v", test.tenths, err)
		}
		if test.valid && grade.tenths != test.tenths {
			t.Fatalf("tenths=%d: got %d", test.tenths, grade.tenths)
		}
	}
}

func TestEvaluationGradeClass(t *testing.T) {
	for _, test := range []struct {
		tenths int
		want   evaluationGradeClass
	}{
		{0, evaluationGradeRed}, {45, evaluationGradeRed},
		{46, evaluationGradeYellow}, {69, evaluationGradeYellow},
		{70, evaluationGradeDarkGreen}, {84, evaluationGradeDarkGreen},
		{85, evaluationGradeLightGreen}, {99, evaluationGradeLightGreen},
		{100, evaluationGradeSpecial},
	} {
		grade, err := newEvaluationGrade(test.tenths)
		if err != nil {
			t.Fatal(err)
		}
		if got := grade.class(); got != test.want {
			t.Errorf("tenths=%d: got %q, want %q", test.tenths, got, test.want)
		}
	}
}

func TestAverageEvaluationGrades(t *testing.T) {
	grade := func(tenths int) *evaluationGrade {
		t.Helper()
		value, err := newEvaluationGrade(tenths)
		if err != nil {
			t.Fatal(err)
		}
		return &value
	}
	for _, test := range []struct {
		name   string
		grades []*evaluationGrade
		want   *evaluationGrade
	}{
		{"empty", nil, nil},
		{"all absent", []*evaluationGrade{nil, nil}, nil},
		{"zero is present", []*evaluationGrade{nil, grade(0)}, grade(0)},
		{"ignore absent", []*evaluationGrade{grade(0), nil, grade(100)}, grade(50)},
		{"half rounds up", []*evaluationGrade{grade(44), grade(45)}, grade(45)},
		{"below half rounds down", []*evaluationGrade{grade(40), grade(40), grade(41)}, grade(40)},
		{"above half rounds up", []*evaluationGrade{grade(40), grade(41), grade(41)}, grade(41)},
		{"rounding crosses class boundary", []*evaluationGrade{grade(45), grade(46)}, grade(46)},
		{"rounding reaches special", []*evaluationGrade{grade(99), grade(100)}, grade(100)},
	} {
		t.Run(test.name, func(t *testing.T) {
			got := averageEvaluationGrades(test.grades)
			if got == nil || test.want == nil {
				if got != nil || test.want != nil {
					t.Fatalf("got %v, want %v", got, test.want)
				}
				return
			}
			if *got != *test.want {
				t.Fatalf("got %d tenths, want %d", got.tenths, test.want.tenths)
			}
		})
	}
}
