package tally

import "testing"

func TestSchemaValidation(t *testing.T) {
	if !validBody(CreateWorkspace, []byte(`{"name":"example"}`)) {
		t.Fatalf("valid workspace rejected; schema initialization error: %v", schemas.err)
	}
	if validBody(CreateWorkspace, []byte(`{"name":42}`)) {
		t.Fatal("wrong property type accepted")
	}
	if validBody(UpdateWebhook, []byte(`{"url":"https://example.invalid","eventTypes":["FORM_RESPONSE"],"isEnabled":"true"}`)) {
		t.Fatal("wrong nested input type accepted")
	}
}

func TestValidateRequestBody(t *testing.T) {
	for _, tc := range []struct {
		name string
		op   Operation
		body any
		want bool
	}{
		{"valid", CreateWorkspace, map[string]any{"name": "example"}, true},
		{"invalid", CreateWorkspace, map[string]any{"name": 1}, false},
		{"nil", CreateWorkspace, nil, false},
		{"unknown", Operation("unknown"), map[string]any{}, false},
		{"excluded", DeleteSubmission, map[string]any{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ValidateRequestBody(tc.op, tc.body); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}
