package provider_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/takeokunn/terraform-provider-tally/internal/provider"
	"github.com/takeokunn/terraform-provider-tally/internal/testharness"
)

func TestAuditMeSchema(t *testing.T) {
	s := testharness.Server(nil, nil, []func() datasource.DataSource{provider.NewMeDataSource})
	schemas, err := s.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := schemas.DataSourceSchemas["tally_me"].ValueType().(tftypes.Object).AttributeTypes["timezone"]; exists {
		t.Fatal("timezone must not be accepted by the data source schema")
	}
}

func TestAuditBlockNumber(t *testing.T) {
	block := strings.Replace(formResourceTestTitleWithReference, `"title":"Field"}}]`, `"title":"Field"},"defaultValue":{"n":9007199254740993}}]`, 1)
	s := testharness.Server(formDataSourceTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"id":"form","blocks":[` + block + `]}`)), Request: r}, nil
	}), nil, []func() datasource.DataSource{provider.NewFormBlocksDataSource})
	read := datasourceTestRead(t, s, "tally_form_blocks", map[string]any{"form_id": "form"})
	if len(read.Diagnostics) != 0 || read.State == nil || !strings.Contains(string(read.State.MsgPack), "9007199254740993") {
		t.Fatalf("large integer was not preserved: diagnostics=%v", read.Diagnostics)
	}
}

func TestAuditPageValidation(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		valid      bool
	}{
		{"duplicate", `{"submissions":[{"id":"a"},{"id":"a"}],"page":1,"limit":2,"totalNumberOfSubmissionsPerFilter":{"all":3},"hasMore":true}`, false},
		{"empty_more", `{"submissions":[],"page":1,"limit":2,"totalNumberOfSubmissionsPerFilter":{"all":3},"hasMore":true}`, false},
		{"valid_more", `{"submissions":[{"id":"a"}],"page":1,"limit":2,"totalNumberOfSubmissionsPerFilter":{"all":3},"hasMore":true}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := testharness.Server(formDataSourceTransport(func(r *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(tc.body)), Request: r}, nil
			}), nil, []func() datasource.DataSource{provider.NewSubmissionsDataSource})
			read := datasourceTestRead(t, s, "tally_submissions", map[string]any{"form_id": "form", "page": int64(1), "after_id": "previous"})
			if datasourceTestHasError(read.Diagnostics) == tc.valid {
				t.Fatalf("diagnostics=%v", read.Diagnostics)
			}
		})
	}
}

func TestAuditWorkspaceID(t *testing.T) {
	for _, tc := range []struct {
		name, field string
		valid       bool
	}{
		{"missing", "", false}, {"null", `,"workspaceId":null`, false}, {"empty", `,"workspaceId":""`, false}, {"valid", `,"workspaceId":"ws"`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := testharness.Server(formDataSourceTransport(func(r *http.Request) (*http.Response, error) {
				body := fmt.Sprintf(`{"items":[{"id":"a"%s}],"page":1,"limit":1,"total":1,"hasMore":false}`, tc.field)
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
			}), nil, []func() datasource.DataSource{provider.NewFormsDataSource})
			read := datasourceTestRead(t, s, "tally_forms", map[string]any{"page": int64(1), "workspace_ids": []tftypes.Value{tftypes.NewValue(tftypes.String, "ws")}})
			if datasourceTestHasError(read.Diagnostics) == tc.valid {
				t.Fatalf("diagnostics=%v", read.Diagnostics)
			}
		})
	}
}

func TestAuditEmptyList(t *testing.T) {
	s := testharness.Server(formDataSourceTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"items":[],"page":1,"limit":1,"total":0,"hasMore":false}`)), Request: r}, nil
	}), nil, []func() datasource.DataSource{provider.NewFormsDataSource})
	read := datasourceTestRead(t, s, "tally_forms", nil)
	if len(read.Diagnostics) != 0 {
		t.Fatal(read.Diagnostics)
	}
	schema, err := s.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	state, err := read.State.Unmarshal(schema.DataSourceSchemas["tally_forms"].ValueType())
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]tftypes.Value
	if err := state.As(&fields); err != nil {
		t.Fatal(err)
	}
	if fields["forms"].IsNull() {
		t.Fatal("empty list became null")
	}
	var forms []tftypes.Value
	if err := fields["forms"].As(&forms); err != nil || len(forms) != 0 {
		t.Fatalf("forms=%v error=%v", forms, err)
	}
}

func TestAuditUnknownInput(t *testing.T) {
	for _, tc := range []struct {
		name        string
		factory     func() datasource.DataSource
		input       map[string]any
		wantSummary string
	}{
		{"forms", provider.NewFormsDataSource, map[string]any{"page": tftypes.UnknownValue}, "Invalid input"},
		{"forms", provider.NewFormsDataSource, map[string]any{"workspace_ids": []tftypes.Value{tftypes.NewValue(tftypes.String, tftypes.UnknownValue)}}, ""},
		{"submissions", provider.NewSubmissionsDataSource, map[string]any{"form_id": "form", "after_id": tftypes.UnknownValue}, "Invalid input"},
	} {
		calls := 0
		s := testharness.Server(formDataSourceTransport(func(*http.Request) (*http.Response, error) { calls++; return nil, fmt.Errorf("unexpected request") }), nil, []func() datasource.DataSource{tc.factory})
		read := datasourceTestRead(t, s, "tally_"+tc.name, tc.input)
		if calls != 0 || !datasourceTestHasError(read.Diagnostics) {
			t.Fatalf("calls=%d diagnostics=%v", calls, read.Diagnostics)
		}
		if tc.wantSummary != "" && read.Diagnostics[0].Summary != tc.wantSummary {
			t.Fatalf("wrong diagnostic: %v", read.Diagnostics)
		}
	}
}
