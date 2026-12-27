package provider_test

import (
	"context"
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

type formDataSourceTransport func(*http.Request) (*http.Response, error)

func (f formDataSourceTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestFormDataSource(t *testing.T) {
	for _, tc := range []struct {
		name, input, body string
		status            int
		wantError         bool
		wantCalls         int
	}{
		{"success", "abc", `{"id":"abc","workspaceId":"ws","name":"Form","status":"DRAFT","blocks":[{"secret":"discard"}],"settings":{"password":"discard"}}`, 200, false, 1},
		{"mismatch", "abc", `{"id":"other","workspaceId":"ws","name":"Form","status":"DRAFT"}`, 200, true, 1},
		{"missing", "abc", `{"id":"abc"}`, 200, true, 1},
		{"not found", "abc", `{}`, 404, true, 1},
		{"invalid ID", "bad/id", `{}`, 200, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			server := testharness.Server(formDataSourceTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Method != http.MethodGet || r.URL.String() != "https://api.tally.so/forms/abc" {
					t.Fatalf("unexpected request: %s %s", r.Method, r.URL)
				}
				return &http.Response{StatusCode: tc.status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(tc.body)), Request: r}, nil
			}), nil, []func() datasource.DataSource{provider.NewFormDataSource})
			ctx := context.Background()
			schemas, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
			if err != nil || len(schemas.Diagnostics) != 0 {
				t.Fatalf("schema: %v %v", schemas, err)
			}
			providerType := schemas.Provider.ValueType()
			providerConfig, err := tfprotov6.NewDynamicValue(providerType, tftypes.NewValue(providerType, map[string]tftypes.Value{}))
			if err != nil {
				t.Fatal(err)
			}
			configured, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: &providerConfig})
			if err != nil || len(configured.Diagnostics) != 0 {
				t.Fatalf("configure: %v %v", configured, err)
			}
			dataType := schemas.DataSourceSchemas["tally_form"].ValueType()
			dataConfig, err := tfprotov6.NewDynamicValue(dataType, tftypes.NewValue(dataType, map[string]tftypes.Value{
				"id": tftypes.NewValue(tftypes.String, tc.input), "workspace_id": tftypes.NewValue(tftypes.String, nil), "name": tftypes.NewValue(tftypes.String, nil), "status": tftypes.NewValue(tftypes.String, nil),
			}))
			if err != nil {
				t.Fatal(err)
			}
			read, err := server.ReadDataSource(ctx, &tfprotov6.ReadDataSourceRequest{TypeName: "tally_form", Config: &dataConfig})
			if err != nil || (len(read.Diagnostics) != 0) != tc.wantError || calls != tc.wantCalls {
				t.Fatalf("read=%v error=%v calls=%d", read, err, calls)
			}
			if tc.wantError {
				return
			}
			state, err := read.State.Unmarshal(dataType)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]tftypes.Value
			if err := state.As(&fields); err != nil {
				t.Fatal(err)
			}
			for key, want := range map[string]string{"id": "abc", "workspace_id": "ws", "name": "Form", "status": "DRAFT"} {
				var got string
				if err := fields[key].As(&got); err != nil || got != want {
					t.Fatalf("%s=%q, want %q: %v", key, got, want, err)
				}
			}
		})
	}
}
