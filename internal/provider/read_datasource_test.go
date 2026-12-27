package provider_test

import (
	"bytes"
	"context"
	"encoding/json"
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
		{"invites", provider.NewInvitesDataSource, map[string]any{"organization_id": "org"}, "/organizations/org/invites", "", `[{"id":"a","workspaceIds":["marker-secret"]}]`, `[{"id":"a"}]`},
		{"workspaces", provider.NewWorkspacesDataSource, map[string]any{"page": int64(1)}, "/workspaces", "page=1", `{"items":[{"id":"a"}],"page":1,"limit":1,"total":1,"hasMore":false}`, `[{"id":"a"}]`},
		{"workspace", provider.NewWorkspaceDataSource, map[string]any{"workspace_id": "ws"}, "/workspaces/ws", "", `{"id":"ws","invites":[{"id":"i","email":"x@example.invalid","workspaceIds":["ws"],"organizationId":"marker-secret","createdAt":"marker-secret"}]}`, `{"id":"ws"}`},
		{"folders", provider.NewFoldersDataSource, map[string]any{"workspace_id": "ws"}, "/workspaces/ws/folders", "", `[{"id":"a"}]`, `[{"id":"a"}]`},
		{"forms", provider.NewFormsDataSource, map[string]any{"page": int64(1)}, "/forms", "page=1", `{"items":[{"id":"a"}],"page":1,"limit":1,"total":1,"hasMore":false}`, `[{"id":"a"}]`},
		{"form", provider.NewFormDataSource, map[string]any{"id": "form"}, "/forms/form", "", `{"id":"form","workspaceId":"ws","name":"Form","status":"DRAFT"}`, ""},
		{"form_blocks", provider.NewFormBlocksDataSource, map[string]any{"form_id": "form"}, "/forms/form/blocks", "", `{"id":"form","blocks":[{"uuid":"00000000-0000-4000-8000-000000000002","type":"DIVIDER","groupUuid":"00000000-0000-4000-8000-000000000002","groupType":"DIVIDER","payload":{}},{"uuid":"00000000-0000-4000-8000-000000000001","type":"DIVIDER","groupUuid":"00000000-0000-4000-8000-000000000001","groupType":"DIVIDER","payload":{}}]}`, `DIVIDER`},
		{"form_questions", provider.NewFormQuestionsDataSource, map[string]any{"form_id": "form"}, "/forms/form/questions", "", `{"questions":[{"id":"b","fields":[{"uuid":"u","type":"TEXT","title":"Option"}]},{"id":"a"}]}`, `{"questions":[{"id":"b"},{"id":"a"}]}`},
		{"submissions", provider.NewSubmissionsDataSource, map[string]any{"form_id": "form", "page": int64(1)}, "/forms/form/submissions", "page=1", `{"submissions":[{"id":"s","locale":"en","responses":[{"answer":"secret","formattedAnswer":"secret"}],"pdfUrl":"secret","previewUrl":"secret"}],"questions":[{"id":"q","type":"TEXT","title":"Title"}],"page":1,"limit":1,"hasMore":false,"totalNumberOfSubmissionsPerFilter":{"all":1}}`, `[{"id":"s"}]`},
		{"submission", provider.NewSubmissionDataSource, map[string]any{"form_id": "form", "submission_id": "s"}, "/forms/form/submissions/s", "", `{"submission":{"id":"s","locale":"en","responses":[{"answer":"secret","formattedAnswer":"secret"}],"pdfUrl":"secret","previewUrl":"secret"},"questions":[{"id":"q","type":"TEXT","title":"Title"}]}`, `{"submission":{"id":"s"}}`},
		{"analytics_metrics", provider.NewAnalyticsMetricsDataSource, map[string]any{"form_id": "form", "period": "7d"}, "/forms/form/analytics/metrics", "period=7d", `{"visits":2}`, `{"visits":2}`},
		{"analytics_visits", provider.NewAnalyticsVisitsDataSource, map[string]any{"form_id": "form", "period": "7d"}, "/forms/form/analytics/visits", "period=7d", `{"interval":1}`, `{"interval":1}`},
		{"analytics_submissions", provider.NewAnalyticsSubmissionsDataSource, map[string]any{"form_id": "form", "period": "7d"}, "/forms/form/analytics/submissions", "period=7d", `{"interval":1}`, `{"interval":1}`},
		{"analytics_dimensions", provider.NewAnalyticsDimensionsDataSource, map[string]any{"form_id": "form", "period": "7d"}, "/forms/form/analytics/dimensions", "period=7d", `{"browser":{}}`, `{"browser":{}}`},
		{"analytics_drop_off", provider.NewAnalyticsDropOffDataSource, map[string]any{"form_id": "form", "period": "7d"}, "/forms/form/analytics/drop-off", "period=7d", `null`, `null`},
		{"webhooks", provider.NewWebhooksDataSource, map[string]any{"page": int64(1)}, "/webhooks", "page=1", `{"webhooks":[{"id":"w","signingSecret":"marker-secret","httpHeaders":[{"name":"h","value":"secret"}]}],"page":1,"limit":1,"hasMore":false,"totalCount":1}`, `[{"id":"w"}]`},
		{"webhook_events", provider.NewWebhookEventsDataSource, map[string]any{"webhook_id": "w", "page": int64(1)}, "/webhooks/w/events", "page=1", `{"events":[{"id":"e","webhookId":"w","payload":{"answer":"secret"},"response":"secret"}],"page":1,"limit":1,"hasMore":false,"totalNumberOfEvents":1}`, `[{"id":"e"}]`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			server := testharness.Server(formDataSourceTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Method != "GET" || r.URL.Path != tc.path || r.URL.RawQuery != tc.query {
					t.Fatalf("unexpected request: %s %s", r.Method, r.URL)
				}
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(datasourceTestMark(t, tc.body))), Request: r}, nil
			}), nil, []func() datasource.DataSource{tc.factory})
			read := datasourceTestRead(t, server, "tally_"+tc.name, tc.inputs)
			if len(read.Diagnostics) != 0 || calls != 1 {
				t.Fatalf("diagnostics=%v calls=%d", read.Diagnostics, calls)
			}
			{
				schemas, _ := server.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
				state, err := read.State.Unmarshal(schemas.DataSourceSchemas["tally_"+tc.name].ValueType())
				if err != nil {
					t.Fatal(err)
				}
				var fields map[string]tftypes.Value
				if err := state.As(&fields); err != nil {
					t.Fatal(err)
				}
				if _, exists := fields["result_json"]; exists {
					t.Fatal("untyped output remains")
				}
				if bytes.Contains(read.State.MsgPack, []byte("marker-secret")) || strings.Contains(fmt.Sprint(read.Diagnostics), "marker-secret") {
					t.Fatal("marker value leaked into state or diagnostics")
				}
				if bytes.Contains(read.State.MsgPack, []byte("secret")) {
					t.Fatal("unexpected data in state or diagnostics")
				}
				output := map[string]string{"me": "user", "organization_users": "users", "invites": "invites", "workspaces": "workspaces", "workspace": "workspace", "folders": "folders", "forms": "forms", "form": "id", "form_blocks": "blocks", "form_questions": "questions", "submissions": "submissions", "submission": "submission", "analytics_metrics": "visits", "analytics_visits": "interval", "analytics_submissions": "interval", "analytics_dimensions": "browser", "analytics_drop_off": "stats", "webhooks": "webhooks", "webhook_events": "events"}[tc.name]
				if _, exists := fields[output]; !exists {
					t.Fatalf("missing typed output %s", output)
				}
				want := map[string]string{"me": "a", "organization_users": "a", "invites": "a", "workspaces": "a", "workspace": "ws", "folders": "a", "forms": "a", "form": "form", "form_blocks": "DIVIDER", "form_questions": "b", "submissions": "s", "submission": "s", "analytics_metrics": "2", "analytics_visits": "1", "analytics_submissions": "1", "webhooks": "w", "webhook_events": "e"}[tc.name]
				if want != "" && !strings.Contains(fields[output].String(), want) {
					t.Fatalf("unexpected %s: %s", output, fields[output].String())
				}
				identity := map[string]string{"me": "a", "organization_users": "a", "invites": "a", "workspaces": "a", "workspace": "ws", "folders": "a", "forms": "a", "form_questions": "b", "submissions": "s", "submission": "s", "webhooks": "w", "webhook_events": "e"}[tc.name]
				if identity != "" {
					value := fields[output]
					switch tc.name {
					case "organization_users", "invites", "workspaces", "folders", "forms", "form_questions", "submissions", "webhooks", "webhook_events":
						var list []tftypes.Value
						if err := value.As(&list); err != nil || len(list) == 0 {
							t.Fatal("list is empty")
						}
						value = list[0]
					}
					var object map[string]tftypes.Value
					if err := value.As(&object); err != nil {
						t.Fatal(err)
					}
					var id string
					if err := object["id"].As(&id); err != nil || id != identity {
						t.Fatalf("id=%q want=%q error=%v", id, identity, err)
					}
				}
				if tc.name == "submission" || tc.name == "submissions" {
					item := fields[output]
					if tc.name == "submissions" {
						var list []tftypes.Value
						if err := item.As(&list); err != nil || len(list) != 1 {
							t.Fatal("submissions missing")
						}
						item = list[0]
					}
					var submission map[string]tftypes.Value
					if err := item.As(&submission); err != nil {
						t.Fatal(err)
					}
					var locale string
					if err := submission["locale"].As(&locale); err != nil || locale != "en" {
						t.Fatal("locale missing")
					}
					var list []tftypes.Value
					if err := fields["questions"].As(&list); err != nil || len(list) != 1 {
						t.Fatal("questions missing")
					}
					var question map[string]tftypes.Value
					if err := list[0].As(&question); err != nil {
						t.Fatal(err)
					}
					var title string
					if err := question["title"].As(&title); err != nil || title != "Title" {
						t.Fatal("question title missing")
					}
				}
				if tc.name == "webhook_events" {
					var list []tftypes.Value
					if err := fields["events"].As(&list); err != nil || len(list) != 1 {
						t.Fatal("events missing")
					}
					var event map[string]tftypes.Value
					if err := list[0].As(&event); err != nil {
						t.Fatal(err)
					}
					var id string
					if err := event["webhook_id"].As(&id); err != nil || id != "w" {
						t.Fatal("webhook ID missing")
					}
				}
				if tc.name == "form_questions" && !strings.Contains(fields["questions"].String(), "Option") {
					t.Fatal("question fields missing")
				}
				if tc.name == "workspace" {
					var workspace map[string]tftypes.Value
					if err := fields["workspace"].As(&workspace); err != nil {
						t.Fatal(err)
					}
					var invites []tftypes.Value
					if err := workspace["invites"].As(&invites); err != nil || len(invites) != 1 {
						t.Fatal("workspace invites missing")
					}
					var invite map[string]tftypes.Value
					if err := invites[0].As(&invite); err != nil {
						t.Fatal(err)
					}
					var ids []tftypes.Value
					if err := invite["workspace_ids"].As(&ids); err != nil || len(ids) != 1 {
						t.Fatal("workspace IDs missing")
					}
					var id string
					if err := ids[0].As(&id); err != nil || id != "ws" {
						t.Fatal("workspace ID changed")
					}
				}
				if tc.name == "form_blocks" {
					var blocks []tftypes.Value
					if err := fields["blocks"].As(&blocks); err != nil || len(blocks) != 2 {
						t.Fatalf("blocks=%v error=%v", blocks, err)
					}
					var first, second string
					if blocks[0].As(&first) != nil || blocks[1].As(&second) != nil || !strings.Contains(first, "000000000002") || !strings.Contains(second, "000000000001") {
						t.Fatal("block order changed")
					}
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
		var got []tftypes.Value
		if err := fields["forms"].As(&got); err != nil || len(got) != 2 {
			t.Fatalf("forms=%v error=%v", got, err)
		}
		for i, want := range []string{"a", "b"} {
			var object map[string]tftypes.Value
			var id string
			if err := got[i].As(&object); err != nil {
				t.Fatal(err)
			}
			if err := object["id"].As(&id); err != nil || id != want {
				t.Fatalf("id=%s error=%v", id, err)
			}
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
	t.Run("all submissions preserve questions", func(t *testing.T) {
		calls := 0
		server := testharness.Server(formDataSourceTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			body := `{"page":1,"limit":1,"hasMore":true,"totalNumberOfSubmissionsPerFilter":{"all":2,"completed":1,"partial":1},"questions":[{"id":"q","title":"Title"}],"submissions":[{"id":"a","locale":"en","responses":[{"answer":"secret"}]}]}`
			if calls == 2 {
				body = `{"page":2,"limit":1,"hasMore":false,"totalNumberOfSubmissionsPerFilter":{"all":2,"completed":1,"partial":1},"questions":[{"id":"q","title":"Title"}],"submissions":[{"id":"b"}]}`
			}
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
		}), nil, []func() datasource.DataSource{provider.NewSubmissionsDataSource})
		read := datasourceTestRead(t, server, "tally_submissions", map[string]any{"form_id": "form"})
		if calls != 2 || len(read.Diagnostics) != 0 || bytes.Contains(read.State.MsgPack, []byte("secret")) {
			t.Fatalf("calls=%d diagnostics=%v", calls, read.Diagnostics)
		}
		schemas, _ := server.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
		state, err := read.State.Unmarshal(schemas.DataSourceSchemas["tally_submissions"].ValueType())
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]tftypes.Value
		if err := state.As(&fields); err != nil {
			t.Fatal(err)
		}
		var questions []tftypes.Value
		if err := fields["questions"].As(&questions); err != nil || len(questions) != 1 {
			t.Fatal("questions missing")
		}
		var question map[string]tftypes.Value
		if err := questions[0].As(&question); err != nil {
			t.Fatal(err)
		}
		var title string
		if err := question["title"].As(&title); err != nil || title != "Title" {
			t.Fatal("question title missing")
		}
		var submissions []tftypes.Value
		if err := fields["submissions"].As(&submissions); err != nil || len(submissions) != 2 {
			t.Fatal("submissions missing")
		}
		if !strings.Contains(fields["all_count"].String(), "2") || !strings.Contains(fields["partial_count"].String(), "1") {
			t.Fatal("submission counts missing")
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
		var got []tftypes.Value
		if err := fields["forms"].As(&got); err != nil || len(got) != 0 {
			t.Fatalf("forms=%v error=%v", got, err)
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
	t.Run("invalid field diagnostic excludes response", func(t *testing.T) {
		server := testharness.Server(formDataSourceTransport(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"visits":"marker-secret","unknown":"marker-secret"}`)), Request: r}, nil
		}), nil, []func() datasource.DataSource{provider.NewAnalyticsMetricsDataSource})
		read := datasourceTestRead(t, server, "tally_analytics_metrics", map[string]any{"form_id": "form", "period": "7d"})
		if len(read.Diagnostics) == 0 || strings.Contains(fmt.Sprint(read.Diagnostics), "marker-secret") {
			t.Fatal("invalid field leaked or was accepted")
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

func datasourceTestMark(t *testing.T, body string) string {
	t.Helper()
	var value any
	if err := json.Unmarshal([]byte(body), &value); err != nil {
		t.Fatal(err)
	}
	var mark func(any, string)
	mark = func(value any, parent string) {
		switch v := value.(type) {
		case map[string]any:
			switch parent {
			case "browser", "source", "os", "device", "country", "city", "language":
				return
			}
			v["unknown_marker"] = "marker-secret"
			for key, child := range v {
				if key != "unknown_marker" {
					mark(child, key)
				}
			}
		case []any:
			for _, child := range v {
				mark(child, parent)
			}
		}
	}
	mark(value, "")
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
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
