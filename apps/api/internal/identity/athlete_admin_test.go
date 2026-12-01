package identity

import (
	"encoding/json"
	"testing"
)

func TestAthleteAdminRecordIncludesEmptyEditableFields(t *testing.T) {
	data, err := json.Marshal(athleteAdminRecord{
		ID:             "athlete-id",
		Name:           "Atleta fictício",
		Enrollment:     "AP-2026-0001",
		TrainingGroups: []athleteAdminGroup{},
		Guardians:      []athleteAdminGuardian{},
	})
	if err != nil {
		t.Fatal("could not marshal athlete record")
	}
	var record map[string]json.RawMessage
	if err := json.Unmarshal(data, &record); err != nil {
		t.Fatal("could not read marshaled athlete record")
	}
	for _, field := range []string{"birth_date", "locality", "football_position", "training_groups", "guardians"} {
		if _, ok := record[field]; !ok {
			t.Errorf("editable field %q is missing from the response", field)
		}
	}
}
