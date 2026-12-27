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
