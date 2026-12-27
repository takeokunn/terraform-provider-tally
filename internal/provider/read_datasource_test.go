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

func TestDataSources(t *testing.T) {
	cases := []struct {
		name                    string
		factory                 func() datasource.DataSource
		inputs                  map[string]any
		path, query, body, want string
	}{
		{"me", provider.NewMeDataSource, nil, "/users/me", "", `{"id":"a"}`, `{"id":"a"}`},
		{"organization_users", provider.NewOrganizationUsersDataSource, map[string]any{"organization_id": "org"}, "/organizations/org/users", "", `[{"id":"b"},{"id":"a"}]`, `[{"id":"a"},{"id":"b"}]`},
		{"invites", provider.NewInvitesDataSource, map[string]any{"organization_id": "org"}, "/organizations/org/invites", "", `[{"id":"a"}]`, `[{"id":"a"}]`},
		{"workspaces", provider.NewWorkspacesDataSource, map[string]any{"page": int64(1)}, "/workspaces", "page=1", `{"items":[{"id":"a"}],"page":1,"limit":1,"total":1,"hasMore":false}`, `[{"id":"a"}]`},
		{"workspace", provider.NewWorkspaceDataSource, map[string]any{"workspace_id": "ws"}, "/workspaces/ws", "", `{"id":"ws"}`, `{"id":"ws"}`},
		{"folders", provider.NewFoldersDataSource, map[string]any{"workspace_id": "ws"}, "/workspaces/ws/folders", "", `[{"id":"a"}]`, `[{"id":"a"}]`},
		{"forms", provider.NewFormsDataSource, map[string]any{"page": int64(1)}, "/forms", "page=1", `{"items":[{"id":"a"}],"page":1,"limit":1,"total":1,"hasMore":false}`, `[{"id":"a"}]`},
		{"form", provider.NewFormDataSource, map[string]any{"id": "form"}, "/forms/form", "", `{"id":"form","workspaceId":"ws","name":"Form","status":"DRAFT"}`, ""},
		{"form_blocks", provider.NewFormBlocksDataSource, map[string]any{"form_id": "form"}, "/forms/form/blocks", "", `{"id":"form","blocks":[{"id":"b"},{"id":"a"}]}`, `{"id":"form","blocks":[{"id":"b"},{"id":"a"}]}`},
		{"form_questions", provider.NewFormQuestionsDataSource, map[string]any{"form_id": "form"}, "/forms/form/questions", "", `{"questions":[{"id":"b"},{"id":"a"}]}`, `{"questions":[{"id":"b"},{"id":"a"}]}`},
		{"submissions", provider.NewSubmissionsDataSource, map[string]any{"form_id": "form", "page": int64(1)}, "/forms/form/submissions", "page=1", `{"submissions":[{"id":"s","responses":[{"answer":"secret"}],"pdfUrl":"secret"}],"page":1,"limit":1,"hasMore":false,"totalNumberOfSubmissionsPerFilter":{"all":1}}`, `[{"id":"s"}]`},
		{"submission", provider.NewSubmissionDataSource, map[string]any{"form_id": "form", "submission_id": "s"}, "/forms/form/submissions/s", "", `{"submission":{"id":"s","responses":[{"answer":"secret"}],"previewUrl":"secret"}}`, `{"submission":{"id":"s"}}`},
		{"analytics_metrics", provider.NewAnalyticsMetricsDataSource, map[string]any{"form_id": "form", "period": "7d"}, "/forms/form/analytics/metrics", "period=7d", `{"visits":2}`, `{"visits":2}`},
		{"analytics_visits", provider.NewAnalyticsVisitsDataSource, map[string]any{"form_id": "form", "period": "7d"}, "/forms/form/analytics/visits", "period=7d", `{"interval":1}`, `{"interval":1}`},
		{"analytics_submissions", provider.NewAnalyticsSubmissionsDataSource, map[string]any{"form_id": "form", "period": "7d"}, "/forms/form/analytics/submissions", "period=7d", `{"interval":1}`, `{"interval":1}`},
		{"analytics_dimensions", provider.NewAnalyticsDimensionsDataSource, map[string]any{"form_id": "form", "period": "7d"}, "/forms/form/analytics/dimensions", "period=7d", `{"browser":{}}`, `{"browser":{}}`},
		{"analytics_drop_off", provider.NewAnalyticsDropOffDataSource, map[string]any{"form_id": "form", "period": "7d"}, "/forms/form/analytics/drop-off", "period=7d", `null`, `null`},
		{"webhooks", provider.NewWebhooksDataSource, map[string]any{"page": int64(1)}, "/webhooks", "page=1", `{"webhooks":[{"id":"w","signingSecret":"secret"}],"page":1,"limit":1,"hasMore":false,"totalCount":1}`, `[{"id":"w"}]`},
		{"webhook_events", provider.NewWebhookEventsDataSource, map[string]any{"webhook_id": "w", "page": int64(1)}, "/webhooks/w/events", "page=1", `{"events":[{"id":"e","payload":{"answer":"secret"},"response":"secret"}],"page":1,"limit":1,"hasMore":false,"totalNumberOfEvents":1}`, `[{"id":"e"}]`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			server := testharness.Server(formDataSourceTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Method != "GET" || r.URL.Path != tc.path || r.URL.RawQuery != tc.query {
					t.Fatalf("unexpected request: %s %s", r.Method, r.URL)
				}
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(tc.body)), Request: r}, nil
			}), nil, []func() datasource.DataSource{tc.factory})
			read := datasourceTestRead(t, server, "tally_"+tc.name, tc.inputs)
			if len(read.Diagnostics) != 0 || calls != 1 {
				t.Fatalf("diagnostics=%v calls=%d", read.Diagnostics, calls)
			}
			if tc.want != "" {
				schemas, _ := server.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
				state, err := read.State.Unmarshal(schemas.DataSourceSchemas["tally_"+tc.name].ValueType())
				if err != nil {
					t.Fatal(err)
				}
				var fields map[string]tftypes.Value
				if err := state.As(&fields); err != nil {
					t.Fatal(err)
				}
				var got string
				if err := fields["result_json"].As(&got); err != nil || got != tc.want {
					t.Fatalf("result=%s want=%s error=%v", got, tc.want, err)
				}
			}
		})
	}
	t.Run("later page failure", func(t *testing.T) {
		calls := 0
		server := testharness.Server(formDataSourceTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			if calls == 1 {
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"items":[{"id":"a"}],"page":1,"limit":1,"total":2,"hasMore":true}`)), Request: r}, nil
			}
			return &http.Response{StatusCode: 500, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{}`)), Request: r}, nil
		}), nil, []func() datasource.DataSource{provider.NewFormsDataSource})
		read := datasourceTestRead(t, server, "tally_forms", nil)
		if calls != 2 || len(read.Diagnostics) == 0 {
			t.Fatalf("calls=%d diagnostics=%v", calls, read.Diagnostics)
		}
	})
	t.Run("all pages", func(t *testing.T) {
		calls := 0
		server := testharness.Server(formDataSourceTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.Method != "GET" || r.URL.Path != "/forms" || r.URL.Query().Get("page") != fmt.Sprint(calls) {
				t.Fatalf("unexpected request: %s %s", r.Method, r.URL)
			}
			body := `{"items":[{"id":"b"}],"page":1,"limit":1,"total":2,"hasMore":true}`
			if calls == 2 {
				body = `{"items":[{"id":"a"}],"page":2,"limit":1,"total":2,"hasMore":false}`
			}
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
		}), nil, []func() datasource.DataSource{provider.NewFormsDataSource})
		read := datasourceTestRead(t, server, "tally_forms", nil)
		if calls != 2 || len(read.Diagnostics) != 0 {
			t.Fatalf("calls=%d diagnostics=%v", calls, read.Diagnostics)
		}
		schemas, _ := server.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
		state, err := read.State.Unmarshal(schemas.DataSourceSchemas["tally_forms"].ValueType())
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]tftypes.Value
		if err := state.As(&fields); err != nil {
			t.Fatal(err)
		}
		var got string
		if err := fields["result_json"].As(&got); err != nil || got != `[{"id":"a"},{"id":"b"}]` {
			t.Fatalf("result=%s error=%v", got, err)
		}
	})
	t.Run("after ID without page rejected", func(t *testing.T) {
		calls := 0
		server := testharness.Server(formDataSourceTransport(func(*http.Request) (*http.Response, error) { calls++; return nil, fmt.Errorf("unexpected request") }), nil, []func() datasource.DataSource{provider.NewSubmissionsDataSource})
		read := datasourceTestRead(t, server, "tally_submissions", map[string]any{"form_id": "form", "after_id": "previous"})
		if calls != 0 || len(read.Diagnostics) == 0 {
			t.Fatalf("calls=%d diagnostics=%v", calls, read.Diagnostics)
		}
	})
	t.Run("empty list", func(t *testing.T) {
		server := testharness.Server(formDataSourceTransport(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"items":[],"page":1,"limit":50,"total":0,"hasMore":false}`)), Request: r}, nil
		}), nil, []func() datasource.DataSource{provider.NewFormsDataSource})
		read := datasourceTestRead(t, server, "tally_forms", nil)
		if len(read.Diagnostics) != 0 {
			t.Fatalf("diagnostics=%v", read.Diagnostics)
		}
		schemas, _ := server.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
		state, err := read.State.Unmarshal(schemas.DataSourceSchemas["tally_forms"].ValueType())
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]tftypes.Value
		if err := state.As(&fields); err != nil {
			t.Fatal(err)
		}
		var got string
		if err := fields["result_json"].As(&got); err != nil || got != `[]` {
			t.Fatalf("result=%s error=%v", got, err)
		}
	})
	t.Run("wrong page rejected", func(t *testing.T) {
		server := testharness.Server(formDataSourceTransport(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"items":[],"page":2,"limit":50,"total":0,"hasMore":false}`)), Request: r}, nil
		}), nil, []func() datasource.DataSource{provider.NewFormsDataSource})
		read := datasourceTestRead(t, server, "tally_forms", map[string]any{"page": int64(1)})
		if len(read.Diagnostics) == 0 {
			t.Fatal("wrong page accepted")
		}
	})
	t.Run("inconsistent page total rejected", func(t *testing.T) {
		server := testharness.Server(formDataSourceTransport(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"items":[],"page":1,"limit":50,"total":1,"hasMore":false}`)), Request: r}, nil
		}), nil, []func() datasource.DataSource{provider.NewFormsDataSource})
		read := datasourceTestRead(t, server, "tally_forms", map[string]any{"page": int64(1)})
		if len(read.Diagnostics) == 0 {
			t.Fatal("inconsistent total accepted")
		}
	})
	for _, tc := range []struct {
		name    string
		factory func() datasource.DataSource
		inputs  map[string]any
		body    string
	}{
		{"me", provider.NewMeDataSource, nil, `{}`},
		{"form_blocks", provider.NewFormBlocksDataSource, map[string]any{"form_id": "form"}, `{"id":"other","blocks":[]}`},
		{"submission", provider.NewSubmissionDataSource, map[string]any{"form_id": "form", "submission_id": "s"}, `{"submission":{"id":"s","formId":"other"}}`},
	} {
		t.Run(tc.name+" invalid identity", func(t *testing.T) {
			server := testharness.Server(formDataSourceTransport(func(r *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(tc.body)), Request: r}, nil
			}), nil, []func() datasource.DataSource{tc.factory})
			read := datasourceTestRead(t, server, "tally_"+tc.name, tc.inputs)
			if len(read.Diagnostics) == 0 {
				t.Fatal("invalid identity accepted")
			}
		})
	}
}

func datasourceTestRead(t *testing.T, server tfprotov6.ProviderServer, name string, inputs map[string]any) *tfprotov6.ReadDataSourceResponse {
	t.Helper()
	ctx := context.Background()
	schemas, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil || len(schemas.Diagnostics) != 0 {
		t.Fatalf("schema: %v %v", schemas, err)
	}
	providerType := schemas.Provider.ValueType()
	config, err := tfprotov6.NewDynamicValue(providerType, tftypes.NewValue(providerType, map[string]tftypes.Value{}))
	if err != nil {
		t.Fatal(err)
	}
	configured, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: &config})
	if err != nil || len(configured.Diagnostics) != 0 {
		t.Fatalf("configure: %v %v", configured, err)
	}
	dataType := schemas.DataSourceSchemas[name].ValueType()
	object, ok := dataType.(tftypes.Object)
	if !ok {
		t.Fatal("expected object schema")
	}
	fields := map[string]tftypes.Value{}
	for key, typ := range object.AttributeTypes {
		fields[key] = tftypes.NewValue(typ, inputs[key])
	}
	data, err := tfprotov6.NewDynamicValue(dataType, tftypes.NewValue(dataType, fields))
	if err != nil {
		t.Fatal(err)
	}
	read, err := server.ReadDataSource(ctx, &tfprotov6.ReadDataSourceRequest{TypeName: name, Config: &data})
	if err != nil {
		t.Fatal(fmt.Errorf("read: %w", err))
	}
	return read
}
