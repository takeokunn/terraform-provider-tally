package tally

import (
	"encoding/json"
	"testing"
)

func TestUtilityFieldReference(t *testing.T) {
	const id = "22222222-2222-4222-8222-222222222222"
	for _, tc := range []struct {
		name, reference string
		valid           bool
	}{
		{"utility", `{"uuid":"utility::today()","blockGroupUuid":"utility::today()","type":"UTILITY","questionType":"INPUT_DATE","title":"today"}`, true},
		{"uuid", `{"uuid":"` + id + `","blockGroupUuid":"` + id + `","type":"INPUT_FIELD","questionType":"INPUT_DATE","title":"date"}`, true},
	} {
		block := `{"uuid":"` + id + `","type":"INPUT_DATE","groupUuid":"` + id + `","groupType":"INPUT_DATE","payload":{"hasDefaultAnswer":true,"defaultAnswer":` + tc.reference + `}}`
		var value any
		if err := json.Unmarshal([]byte(block), &value); err != nil {
			t.Fatal(err)
		}
		t.Run(tc.name, func(t *testing.T) {
			body := map[string]any{"workspaceId": "work", "status": "DRAFT", "blocks": []any{value}}
			if got := ValidateRequestBody(CreateForm, body); got != tc.valid {
				t.Errorf("request valid = %v, want %v", got, tc.valid)
			}
			if _, err := FilterBlock(json.RawMessage(block)); (err == nil) != tc.valid {
				t.Errorf("filter error = %v, want valid %v", err, tc.valid)
			}
		})
	}
}
