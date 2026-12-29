package provider_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/takeokunn/terraform-provider-tally/internal/provider"
	"github.com/takeokunn/terraform-provider-tally/internal/tally"
	"github.com/takeokunn/terraform-provider-tally/internal/testharness"
)

func TestDataSources(t *testing.T) {
	cases := []struct {
		name                    string
		factory                 func() datasource.DataSource
		inputs                  map[string]any
		path, query, body, want string
	}{
		{"me", provider.NewMeDataSource, nil, "/users/me", "", `{"id":"a","firstName":"First","lastName":"Last","fullName":"First Last","email":"user@example.invalid","organizationId":"org","avatarUrl":"marker-avatar"}`, `{"user":{"id":"a","first_name":"First","last_name":"Last","full_name":"First Last","email":"user@example.invalid","organization_id":"org"}}`},
		{"organization_users", provider.NewOrganizationUsersDataSource, map[string]any{"organization_id": "org"}, "/organizations/org/users", "", `[{"id":"b","firstName":"First","lastName":"Last","fullName":"First Last","email":"user@example.invalid","organizationId":"org"},{"id":"a"}]`, `{"organization_id":"org","users":[{"id":"a","first_name":null,"last_name":null,"full_name":null,"email":null,"organization_id":null},{"id":"b","first_name":"First","last_name":"Last","full_name":"First Last","email":"user@example.invalid","organization_id":"org"}]}`},
		{"invites", provider.NewInvitesDataSource, map[string]any{"organization_id": "org"}, "/organizations/org/invites", "", `[{"id":"a","organizationId":"org","email":"invite@example.invalid","createdAt":"2026-01-02T00:00:00Z","updatedAt":"2026-01-03T00:00:00Z","workspaceIds":["marker-secret"]}]`, `{"organization_id":"org","invites":[{"id":"a","organization_id":"org","email":"invite@example.invalid","created_at":"2026-01-02T00:00:00Z","updated_at":"2026-01-03T00:00:00Z"}]}`},
		{"workspaces", provider.NewWorkspacesDataSource, map[string]any{"page": int64(2)}, "/workspaces", "page=2", `{"items":[{"id":"a","name":"Workspace","createdByUserId":"creator","createdAt":"2026-01-04T00:00:00Z","updatedAt":"2026-01-05T00:00:00Z","index":7,"members":[{"id":"u","firstName":"First","lastName":"Last","fullName":"First Last","email":"user@example.invalid","organizationId":"org"}],"invites":[{"id":"i","email":"invite@example.invalid","workspaceIds":["ws"],"organizationId":"marker-secret","createdAt":"marker-secret"}],"folders":[{"id":"d","name":"Folder","workspaceId":"ws","parentId":"parent","createdByUserId":"creator","createdAt":"2026-01-02T00:00:00Z","updatedAt":"2026-01-03T00:00:00Z"}]}],"page":2,"limit":3,"hasMore":true,"total":5}`, `{"page":2,"result_page":2,"page_size":3,"total_count":5,"has_more":true,"workspaces":[{"id":"a","name":"Workspace","created_by_user_id":"creator","created_at":"2026-01-04T00:00:00Z","updated_at":"2026-01-05T00:00:00Z","index":7,"members":[{"id":"u","first_name":"First","last_name":"Last","full_name":"First Last","email":"user@example.invalid","organization_id":"org"}],"invites":[{"id":"i","email":"invite@example.invalid","workspace_ids":["ws"]}],"folders":[{"id":"d","name":"Folder","workspace_id":"ws","parent_id":"parent","created_by_user_id":"creator","created_at":"2026-01-02T00:00:00Z","updated_at":"2026-01-03T00:00:00Z"}]}]}`},
		{"workspace", provider.NewWorkspaceDataSource, map[string]any{"workspace_id": "ws"}, "/workspaces/ws", "", `{"id":"ws","name":"Workspace","createdByUserId":"creator","createdAt":"2026-01-04T00:00:00Z","updatedAt":"2026-01-05T00:00:00Z","index":7,"members":[{"id":"u","firstName":"First","lastName":"Last","fullName":"First Last","email":"user@example.invalid","organizationId":"org"}],"invites":[{"id":"i","email":"invite@example.invalid","workspaceIds":["ws"],"organizationId":"marker-secret","createdAt":"marker-secret"}],"folders":[{"id":"d","name":"Folder","workspaceId":"ws","parentId":"parent","createdByUserId":"creator","createdAt":"2026-01-02T00:00:00Z","updatedAt":"2026-01-03T00:00:00Z"}]}`, `{"workspace_id":"ws","workspace":{"id":"ws","name":"Workspace","created_by_user_id":"creator","created_at":"2026-01-04T00:00:00Z","updated_at":"2026-01-05T00:00:00Z","index":7,"members":[{"id":"u","first_name":"First","last_name":"Last","full_name":"First Last","email":"user@example.invalid","organization_id":"org"}],"invites":[{"id":"i","email":"invite@example.invalid","workspace_ids":["ws"]}],"folders":[{"id":"d","name":"Folder","workspace_id":"ws","parent_id":"parent","created_by_user_id":"creator","created_at":"2026-01-02T00:00:00Z","updated_at":"2026-01-03T00:00:00Z"}]}}`},
		{"folders", provider.NewFoldersDataSource, map[string]any{"workspace_id": "ws"}, "/workspaces/ws/folders", "", `[{"id":"d","name":"Folder","workspaceId":"ws","parentId":"parent","createdByUserId":"creator","createdAt":"2026-01-02T00:00:00Z","updatedAt":"2026-01-03T00:00:00Z"}]`, `{"workspace_id":"ws","folders":[{"id":"d","name":"Folder","workspace_id":"ws","parent_id":"parent","created_by_user_id":"creator","created_at":"2026-01-02T00:00:00Z","updated_at":"2026-01-03T00:00:00Z"}]}`},
		{"forms", provider.NewFormsDataSource, map[string]any{"page": int64(2), "workspace_ids": []tftypes.Value{tftypes.NewValue(tftypes.String, "ws")}}, "/forms", "page=2&workspaceIds=ws", `{"items":[{"id":"a","name":"Expected form","workspaceId":"ws","status":"DRAFT","createdAt":"2026-01-02T00:00:00Z","updatedAt":"2026-01-03T00:00:00Z","numberOfSubmissions":4,"isClosed":true,"payments":[{"amount":12.5,"currency":"JPY"}]}],"page":2,"limit":3,"hasMore":true,"total":5}`, `{"limit":null,"workspace_ids":["ws"],"page":2,"result_page":2,"page_size":3,"total_count":5,"has_more":true,"forms":[{"id":"a","name":"Expected form","workspace_id":"ws","status":"DRAFT","created_at":"2026-01-02T00:00:00Z","updated_at":"2026-01-03T00:00:00Z","number_of_submissions":4,"is_closed":true,"payments":[{"amount":12.5,"currency":"JPY"}]}]}`},
		{"form", provider.NewFormDataSource, map[string]any{"id": "form"}, "/forms/form", "", `{"id":"form","workspaceId":"ws","name":"Form","status":"DRAFT"}`, `{"id":"form","workspace_id":"ws","name":"Form","status":"DRAFT"}`},
		{"form_blocks", provider.NewFormBlocksDataSource, map[string]any{"form_id": "form"}, "/forms/form", "", `{"id":"form","name":"Block form","blocks":[{"groupType":"DIVIDER","groupUuid":"00000000-0000-4000-8000-000000000002","payload":{},"type":"DIVIDER","uuid":"00000000-0000-4000-8000-000000000002"},{"groupType":"DIVIDER","groupUuid":"00000000-0000-4000-8000-000000000001","payload":{},"type":"DIVIDER","uuid":"00000000-0000-4000-8000-000000000001"}]}`, `{"form_id":"form","name":"Block form","blocks":["{\"groupType\":\"DIVIDER\",\"groupUuid\":\"00000000-0000-4000-8000-000000000002\",\"payload\":{},\"type\":\"DIVIDER\",\"uuid\":\"00000000-0000-4000-8000-000000000002\"}","{\"groupType\":\"DIVIDER\",\"groupUuid\":\"00000000-0000-4000-8000-000000000001\",\"payload\":{},\"type\":\"DIVIDER\",\"uuid\":\"00000000-0000-4000-8000-000000000001\"}"]}`},
		{"form_questions", provider.NewFormQuestionsDataSource, map[string]any{"form_id": "form"}, "/forms/form/questions", "", `{"hasResponses":true,"questions":[{"id":"b","type":"INPUT_TEXT","title":"Question","formId":"form","createdAt":"2026-01-02T00:00:00Z","updatedAt":"2026-01-03T00:00:00Z","isDeleted":true,"isTitleModifiedByUser":false,"numberOfResponses":6,"fields":[{"uuid":"u","type":"TEXT","blockGroupUuid":"g","title":"Option"}]},{"id":"a"}]}`, `{"form_id":"form","has_responses":true,"questions":[{"id":"b","type":"INPUT_TEXT","title":"Question","form_id":"form","created_at":"2026-01-02T00:00:00Z","updated_at":"2026-01-03T00:00:00Z","is_deleted":true,"is_title_modified_by_user":false,"number_of_responses":6,"fields":[{"uuid":"u","type":"TEXT","block_group_uuid":"g","title":"Option"}]},{"id":"a","type":null,"title":null,"form_id":null,"created_at":null,"updated_at":null,"is_deleted":null,"is_title_modified_by_user":null,"number_of_responses":null,"fields":null}]}`},
		{"submissions", provider.NewSubmissionsDataSource, map[string]any{"form_id": "form", "page": int64(1)}, "/forms/form/submissions", "page=1", `{"submissions":[{"id":"s","formId":"form","isCompleted":true,"submittedAt":"2026-01-01T00:00:00Z","locale":"marker-locale","responses":[{"answer":"secret","formattedAnswer":"secret"}],"pdfUrl":"secret","previewUrl":"secret"}],"questions":[{"id":"q","type":"TEXT","title":"marker-title"}],"page":1,"limit":1,"hasMore":false,"totalNumberOfSubmissionsPerFilter":{"all":1}}`, `{"form_id":"form","page":1,"limit":null,"filter":null,"start_date":null,"end_date":null,"after_id":null,"submissions":[{"id":"s","form_id":"form","is_completed":true,"submitted_at":"2026-01-01T00:00:00Z"}]}`},
		{"submission", provider.NewSubmissionDataSource, map[string]any{"form_id": "form", "submission_id": "s"}, "/forms/form/submissions/s", "", `{"submission":{"id":"s","formId":"form","isCompleted":true,"submittedAt":"2026-01-01T00:00:00Z","locale":"marker-locale","responses":[{"answer":"secret","formattedAnswer":"secret"}],"pdfUrl":"secret","previewUrl":"secret"},"questions":[{"id":"q","type":"TEXT","title":"marker-title"}]}`, `{"form_id":"form","submission_id":"s","submission":{"id":"s","form_id":"form","is_completed":true,"submitted_at":"2026-01-01T00:00:00Z"}}`},
		{"analytics_metrics", provider.NewAnalyticsMetricsDataSource, map[string]any{"form_id": "form", "period": "7d"}, "/forms/form/analytics/metrics", "period=7d", `{"visits":1,"visitDuration":2,"submissions":3,"uniqueRespondents":4,"totalViews":5,"starts":6,"completions":7,"completionDuration":8,"completionRate":0.5}`, `{"form_id":"form","period":"7d","visits":1,"visit_duration":2,"submissions":3,"unique_respondents":4,"total_views":5,"starts":6,"completions":7,"completion_duration":8,"completion_rate":0.5}`},
		{"analytics_visits", provider.NewAnalyticsVisitsDataSource, map[string]any{"form_id": "form", "period": "7d"}, "/forms/form/analytics/visits", "period=7d", `{"interval":1,"data":{"2026-01-01":{"totalVisits":2}}}`, `{"form_id":"form","period":"7d","interval":1,"data":{"2026-01-01":{"total_visits":2}}}`},
		{"analytics_submissions", provider.NewAnalyticsSubmissionsDataSource, map[string]any{"form_id": "form", "period": "7d"}, "/forms/form/analytics/submissions", "period=7d", `{"interval":1,"data":{"2026-01-01":{"completed":2,"partial":3}}}`, `{"form_id":"form","period":"7d","interval":1,"data":{"2026-01-01":{"completed":2,"partial":3}}}`},
		{"analytics_dimensions", provider.NewAnalyticsDimensionsDataSource, map[string]any{"form_id": "form", "period": "7d"}, "/forms/form/analytics/dimensions", "period=7d", `{"source":{"source-key":1},"browser":{"browser-key":2},"os":{"os-key":3},"device":{"device-key":4},"country":{"country-key":5},"city":{"city-key":6},"language":{"language-key":7}}`, `{"form_id":"form","period":"7d","source":{"source-key":1},"browser":{"browser-key":2},"os":{"os-key":3},"device":{"device-key":4},"country":{"country-key":5},"city":{"city-key":6},"language":{"language-key":7}}`},
		{"analytics_drop_off", provider.NewAnalyticsDropOffDataSource, map[string]any{"form_id": "form", "period": "7d"}, "/forms/form/analytics/drop-off", "period=7d", `{"stats":{"totalVisitors":1,"formStarts":2,"formCompletes":3,"completionRate":4,"completionTimeInSeconds":5,"visitDurationInSeconds":6},"data":[{"blockGroupUuid":"g","title":"Step","type":"INPUT_TEXT","views":7,"startedViews":8,"answers":9,"drops":10,"answerRate":11,"dropRate":12,"isRequired":true}],"dataAvailableSince":"2026-01-01","shouldShowDataCutoffNotice":true,"hasConditionalLogic":false}`, `{"form_id":"form","period":"7d","stats":{"total_visitors":1,"form_starts":2,"form_completes":3,"completion_rate":4,"completion_time_in_seconds":5,"visit_duration_in_seconds":6},"data":[{"block_group_uuid":"g","title":"Step","type":"INPUT_TEXT","views":7,"started_views":8,"answers":9,"drops":10,"answer_rate":11,"drop_rate":12,"is_required":true}],"data_available_since":"2026-01-01","should_show_data_cutoff_notice":true,"has_conditional_logic":false}`},
		{"webhooks", provider.NewWebhooksDataSource, map[string]any{"page": int64(2)}, "/webhooks", "page=2", `{"webhooks":[{"id":"w","formId":"form","url":"https://example.invalid/hook","createdAt":"2026-01-02T00:00:00Z","updatedAt":"2026-01-03T00:00:00Z","lastSyncedAt":"2026-01-04T00:00:00Z","isEnabled":true,"eventTypes":["FORM_RESPONSE"],"signingSecret":"marker-secret","httpHeaders":[{"name":"h","value":"secret"}]}],"page":2,"limit":3,"hasMore":true,"totalCount":5}`, `{"limit":null,"form_id":null,"page":2,"result_page":2,"page_size":3,"total_count":5,"has_more":true,"webhooks":[{"id":"w","form_id":"form","url":"https://example.invalid/hook","created_at":"2026-01-02T00:00:00Z","updated_at":"2026-01-03T00:00:00Z","last_synced_at":"2026-01-04T00:00:00Z","is_enabled":true,"event_types":["FORM_RESPONSE"]}]}`},
		{"webhook_events", provider.NewWebhookEventsDataSource, map[string]any{"webhook_id": "w", "page": int64(2)}, "/webhooks/w/events", "page=2", `{"events":[{"id":"e","webhookId":"w","createdAt":"2026-01-02T00:00:00Z","eventType":"FORM_RESPONSE","deliveryStatus":"SUCCEEDED","statusCode":204,"payload":{"answer":"secret"},"response":"secret"}],"page":2,"limit":3,"hasMore":true,"totalNumberOfEvents":5}`, `{"webhook_id":"w","page":2,"result_page":2,"page_size":3,"total_count":5,"has_more":true,"events":[{"id":"e","webhook_id":"w","created_at":"2026-01-02T00:00:00Z","event_type":"FORM_RESPONSE","delivery_status":"SUCCEEDED","status_code":204}]}`},
	}
	t.Run("client redaction", func(t *testing.T) {
		for _, tc := range []struct {
			op   tally.Operation
			ids  map[string]string
			body string
		}{
			{tally.GetSubmission, map[string]string{"formId": "form", "submissionId": "s"}, `{"submission":{"id":"s","responses":[{"answer":"marker-secret"}],"pdfUrl":"marker-secret","locale":"marker-secret"},"questions":[{"title":"marker-secret"}]}`},
			{tally.ListSubmissions, map[string]string{"formId": "form"}, `{"submissions":[{"id":"s","responses":[{"formattedAnswer":"marker-secret"}],"previewUrl":"marker-secret"}],"questions":[{"title":"marker-secret"}]}`},
			{tally.ListWebhooks, nil, `{"webhooks":[{"id":"w","signingSecret":"marker-secret","httpHeaders":[{"name":"h","value":"marker-secret"}]}]}`},
			{tally.ListWebhookEvents, map[string]string{"webhookId": "w"}, `{"events":[{"id":"e","payload":"marker-secret","response":"marker-secret"}]}`},
			{tally.GetForm, map[string]string{"formId": "form"}, `{"id":"form","settings":{"password":"marker-secret"}}`},
		} {
			client, err := tally.NewWithTransport("test-key", formDataSourceTransport(func(r *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(tc.body)), Request: r}, nil
			}))
			if err != nil {
				t.Fatal(err)
			}
			var raw json.RawMessage
			if err := client.Do(context.Background(), tally.Request{Operation: tc.op, IDs: tc.ids}, &raw); err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(raw, []byte("marker-secret")) {
				t.Fatalf("operation %v returned secret", tc.op)
			}
		}
	})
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
			if (read.State != nil && bytes.Contains(read.State.MsgPack, []byte("marker-"))) || strings.Contains(formResourceTestDiagnosticText(read.Diagnostics), "marker-") {
				t.Fatal("marker value leaked into state or diagnostics")
			}
			if len(read.Diagnostics) != 0 || calls != 1 {
				t.Fatalf("diagnostics=%v calls=%d", read.Diagnostics, calls)
			}
			if tc.name == "submission" || tc.name == "submissions" {
				schemas, err := server.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
				if err != nil {
					t.Fatal(err)
				}
				datasourceTestSubmissionSchema(t, tc.name, schemas.DataSourceSchemas["tally_"+tc.name].ValueType())
			}
			if bytes.Contains(read.State.MsgPack, []byte("secret")) {
				t.Fatal("unexpected data in state or diagnostics")
			}
			datasourceTestState(t, server, "tally_"+tc.name, read, tc.want)
		})
	}
	for _, tc := range []struct {
		name    string
		factory func() datasource.DataSource
		inputs  map[string]any
	}{
		{"form", provider.NewFormDataSource, map[string]any{"id": "form"}},
		{"workspace", provider.NewWorkspaceDataSource, map[string]any{"workspace_id": "ws"}},
		{"submission", provider.NewSubmissionDataSource, map[string]any{"form_id": "form", "submission_id": "s"}},
	} {
		for _, status := range []int{http.StatusForbidden, http.StatusNotFound} {
			t.Run(fmt.Sprintf("%s HTTP %d", tc.name, status), func(t *testing.T) {
				server := testharness.Server(formDataSourceTransport(func(r *http.Request) (*http.Response, error) {
					return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{}`)), Request: r}, nil
				}), nil, []func() datasource.DataSource{tc.factory})
				read := datasourceTestRead(t, server, "tally_"+tc.name, tc.inputs)
				if !datasourceTestHasError(read.Diagnostics) {
					t.Fatalf("HTTP %d accepted: %v", status, read.Diagnostics)
				}
			})
		}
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
		if calls != 2 || !datasourceTestHasError(read.Diagnostics) {
			t.Fatalf("calls=%d diagnostics=%v", calls, read.Diagnostics)
		}
		if read.State != nil {
			schemas, err := server.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
			if err != nil {
				t.Fatal(err)
			}
			state, err := read.State.Unmarshal(schemas.DataSourceSchemas["tally_forms"].ValueType())
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]tftypes.Value
			if err := state.As(&fields); err != nil {
				t.Fatal(err)
			}
			if !fields["forms"].IsNull() {
				t.Fatal("partial result was returned after a later page failed")
			}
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
	t.Run("empty workspace IDs rejected", func(t *testing.T) {
		calls := 0
		server := testharness.Server(formDataSourceTransport(func(*http.Request) (*http.Response, error) { calls++; return nil, fmt.Errorf("unexpected request") }), nil, []func() datasource.DataSource{provider.NewFormsDataSource})
		read := datasourceTestRead(t, server, "tally_forms", map[string]any{"workspace_ids": []tftypes.Value{}})
		if calls != 0 || !datasourceTestHasError(read.Diagnostics) || read.Diagnostics[0].Summary != "Invalid input" {
			t.Fatalf("calls=%d diagnostics=%v", calls, read.Diagnostics)
		}
	})
	t.Run("null drop-off", func(t *testing.T) {
		server := testharness.Server(formDataSourceTransport(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`null`)), Request: r}, nil
		}), nil, []func() datasource.DataSource{provider.NewAnalyticsDropOffDataSource})
		read := datasourceTestRead(t, server, "tally_analytics_drop_off", map[string]any{"form_id": "form", "period": "7d"})
		if len(read.Diagnostics) != 0 {
			t.Fatalf("diagnostics=%v", read.Diagnostics)
		}
		datasourceTestState(t, server, "tally_analytics_drop_off", read, `{"form_id":"form","period":"7d","stats":null,"data":null,"data_available_since":null,"should_show_data_cutoff_notice":null,"has_conditional_logic":null}`)
	})
	t.Run("after ID without page reads every page", func(t *testing.T) {
		calls := 0
		server := testharness.Server(formDataSourceTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.URL.Query().Get("afterId") != "previous" || r.URL.Query().Get("page") != fmt.Sprint(calls) {
				t.Fatalf("unexpected query: %s", r.URL.RawQuery)
			}
			body := fmt.Sprintf(`{"submissions":[{"id":"s%d"}],"page":%d,"limit":1,"totalNumberOfSubmissionsPerFilter":{"all":10},"hasMore":%t}`, calls, calls, calls < 2)
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
		}), nil, []func() datasource.DataSource{provider.NewSubmissionsDataSource})
		read := datasourceTestRead(t, server, "tally_submissions", map[string]any{"form_id": "form", "after_id": "previous"})
		if calls != 2 || datasourceTestHasError(read.Diagnostics) {
			t.Fatalf("calls=%d diagnostics=%v", calls, read.Diagnostics)
		}
	})
	t.Run("all submissions preserve only metadata", func(t *testing.T) {
		calls := 0
		server := testharness.Server(formDataSourceTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			body := `{"page":1,"limit":1,"hasMore":true,"totalNumberOfSubmissionsPerFilter":{"all":2,"completed":1,"partial":1},"questions":[{"id":"q","title":"marker-title"}],"submissions":[{"id":"a","locale":"marker-locale","responses":[{"answer":"secret"}]}]}`
			if calls == 2 {
				body = `{"page":2,"limit":1,"hasMore":false,"totalNumberOfSubmissionsPerFilter":{"all":2,"completed":1,"partial":1},"questions":[{"id":"q","title":"marker-title"}],"submissions":[{"id":"b"}]}`
			}
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
		}), nil, []func() datasource.DataSource{provider.NewSubmissionsDataSource})
		read := datasourceTestRead(t, server, "tally_submissions", map[string]any{"form_id": "form"})
		if calls != 2 || len(read.Diagnostics) != 0 || bytes.Contains(read.State.MsgPack, []byte("secret")) || bytes.Contains(read.State.MsgPack, []byte("marker-")) {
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
		var submissions []tftypes.Value
		if err := fields["submissions"].As(&submissions); err != nil || len(submissions) != 2 {
			t.Fatal("submissions missing")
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
		if !datasourceTestHasError(read.Diagnostics) {
			t.Fatal("wrong page accepted")
		}
	})
	t.Run("inconsistent page total rejected", func(t *testing.T) {
		server := testharness.Server(formDataSourceTransport(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"items":[],"page":1,"limit":50,"total":1,"hasMore":false}`)), Request: r}, nil
		}), nil, []func() datasource.DataSource{provider.NewFormsDataSource})
		read := datasourceTestRead(t, server, "tally_forms", map[string]any{"page": int64(1)})
		if !datasourceTestHasError(read.Diagnostics) {
			t.Fatal("inconsistent total accepted")
		}
	})
	t.Run("invalid field diagnostic excludes response", func(t *testing.T) {
		server := testharness.Server(formDataSourceTransport(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"visits":"marker-secret","unknown":"marker-secret"}`)), Request: r}, nil
		}), nil, []func() datasource.DataSource{provider.NewAnalyticsMetricsDataSource})
		read := datasourceTestRead(t, server, "tally_analytics_metrics", map[string]any{"form_id": "form", "period": "7d"})
		if !datasourceTestHasError(read.Diagnostics) || strings.Contains(formResourceTestDiagnosticText(read.Diagnostics), "marker-secret") {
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
		{"form", provider.NewFormDataSource, map[string]any{"id": "form"}, `{"id":"other","workspaceId":"ws","name":"Form","status":"DRAFT"}`},
		{"workspace", provider.NewWorkspaceDataSource, map[string]any{"workspace_id": "ws"}, `{"id":"other"}`},
		{"form_blocks", provider.NewFormBlocksDataSource, map[string]any{"form_id": "form"}, `{"id":"other","blocks":[]}`},
		{"form_blocks", provider.NewFormBlocksDataSource, map[string]any{"form_id": "form"}, `{"id":"form"}`},
		{"form_blocks", provider.NewFormBlocksDataSource, map[string]any{"form_id": "form"}, `{"id":"form","blocks":null}`},
		{"form_questions", provider.NewFormQuestionsDataSource, map[string]any{"form_id": "form"}, `{"questions":[{"id":""}]}`},
		{"form_questions", provider.NewFormQuestionsDataSource, map[string]any{"form_id": "form"}, `{"questions":[{"id":"q"},{"id":"q"}]}`},
		{"form_questions", provider.NewFormQuestionsDataSource, map[string]any{"form_id": "form"}, `{"questions":[{"id":"q","formId":"other"}]}`},
		{"folders", provider.NewFoldersDataSource, map[string]any{"workspace_id": "ws"}, `[{"id":"f","workspaceId":"other"}]`},
		{"folders", provider.NewFoldersDataSource, map[string]any{"workspace_id": "ws"}, `[{"id":"f"},{"id":"f"}]`},
		{"submission", provider.NewSubmissionDataSource, map[string]any{"form_id": "form", "submission_id": "s"}, `{"submission":{"id":"s","formId":"other"}}`},
		{"submission", provider.NewSubmissionDataSource, map[string]any{"form_id": "form", "submission_id": "s"}, `{"submission":{"id":"other","formId":"form"}}`},
		{"submissions", provider.NewSubmissionsDataSource, map[string]any{"form_id": "form", "page": int64(1)}, `{"submissions":[{"id":"a","formId":"form"},{"id":"b","formId":"other"}],"page":1,"limit":2,"hasMore":false,"totalNumberOfSubmissionsPerFilter":{"all":2}}`},
	} {
		t.Run(tc.name+" invalid identity", func(t *testing.T) {
			server := testharness.Server(formDataSourceTransport(func(r *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(tc.body)), Request: r}, nil
			}), nil, []func() datasource.DataSource{tc.factory})
			read := datasourceTestRead(t, server, "tally_"+tc.name, tc.inputs)
			if !datasourceTestHasError(read.Diagnostics) {
				t.Fatal("invalid identity accepted")
			}
		})
	}
}

func TestDataSourceParentIdentity(t *testing.T) {
	page := func(key, items, totalKey string) string {
		return fmt.Sprintf(`{%q:%s,"page":1,"limit":50,"hasMore":false,%q:1}`, key, items, totalKey)
	}
	workspaces := []tftypes.Value{tftypes.NewValue(tftypes.String, "ws"), tftypes.NewValue(tftypes.String, "ws2")}
	for _, tc := range []struct {
		name    string
		factory func() datasource.DataSource
		inputs  map[string]any
		body    func(parent string) string
		parent  string
	}{
		{"organization_users", provider.NewOrganizationUsersDataSource, map[string]any{"organization_id": "org"}, func(p string) string { return `[{"id":"u","organizationId":"` + p + `"}]` }, "org"},
		{"invites", provider.NewInvitesDataSource, map[string]any{"organization_id": "org"}, func(p string) string { return `[{"id":"i","organizationId":"` + p + `"}]` }, "org"},
		{"forms", provider.NewFormsDataSource, map[string]any{"workspace_ids": workspaces}, func(p string) string { return page("items", `[{"id":"a","workspaceId":"`+p+`"}]`, "total") }, "ws2"},
		{"forms", provider.NewFormsDataSource, map[string]any{"workspace_ids": workspaces, "page": int64(1)}, func(p string) string { return page("items", `[{"id":"a","workspaceId":"`+p+`"}]`, "total") }, "ws"},
		{"webhooks", provider.NewWebhooksDataSource, map[string]any{"form_id": "form"}, func(p string) string { return page("webhooks", `[{"id":"w","formId":"`+p+`"}]`, "totalCount") }, "form"},
		{"webhook_events", provider.NewWebhookEventsDataSource, map[string]any{"webhook_id": "w"}, func(p string) string {
			return page("events", `[{"id":"e","webhookId":"`+p+`"}]`, "totalNumberOfEvents")
		}, "w"},
	} {
		for _, parent := range []string{tc.parent, "other"} {
			t.Run(tc.name+" "+parent, func(t *testing.T) {
				server := testharness.Server(formDataSourceTransport(func(r *http.Request) (*http.Response, error) {
					return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(tc.body(parent))), Request: r}, nil
				}), nil, []func() datasource.DataSource{tc.factory})
				read := datasourceTestRead(t, server, "tally_"+tc.name, tc.inputs)
				if parent != "other" {
					if datasourceTestHasError(read.Diagnostics) {
						t.Fatalf("matching parent rejected: %v", formResourceTestDiagnosticText(read.Diagnostics))
					}
					return
				}
				if !strings.Contains(formResourceTestDiagnosticText(read.Diagnostics), "Item parent ID does not match.") {
					t.Fatalf("another parent accepted: %v", formResourceTestDiagnosticText(read.Diagnostics))
				}
			})
		}
	}
}

func datasourceTestHasError(diagnostics []*tfprotov6.Diagnostic) bool {
	for _, diagnostic := range diagnostics {
		if diagnostic.Severity == tfprotov6.DiagnosticSeverityError {
			return true
		}
	}
	return false
}

func datasourceTestSubmissionSchema(t *testing.T, name string, typ tftypes.Type) {
	t.Helper()
	object, ok := typ.(tftypes.Object)
	if !ok {
		t.Fatal("expected data source object")
	}
	expected := map[string]bool{"form_id": true, name: true}
	if name == "submission" {
		expected["submission_id"] = true
	} else {
		for _, key := range []string{"page", "limit", "filter", "start_date", "end_date", "after_id"} {
			expected[key] = true
		}
	}
	if len(object.AttributeTypes) != len(expected) {
		t.Fatalf("unexpected attributes: %v", object.AttributeTypes)
	}
	for key := range object.AttributeTypes {
		if !expected[key] {
			t.Fatalf("unexpected attribute: %s", key)
		}
	}
	item := object.AttributeTypes[name]
	if name == "submissions" {
		list, ok := item.(tftypes.List)
		if !ok {
			t.Fatal("expected submissions list")
		}
		item = list.ElementType
	}
	metadata, ok := item.(tftypes.Object)
	if !ok {
		t.Fatal("expected submission object")
	}
	allowed := map[string]bool{"id": true, "form_id": true, "is_completed": true, "submitted_at": true}
	if len(metadata.AttributeTypes) != len(allowed) {
		t.Fatalf("unexpected submission attributes: %v", metadata.AttributeTypes)
	}
	for key := range metadata.AttributeTypes {
		if !allowed[key] {
			t.Fatalf("unexpected submission attribute: %s", key)
		}
	}
}

func datasourceTestPlain(t *testing.T, value tftypes.Value) any {
	t.Helper()
	if !value.IsKnown() {
		t.Fatal("unknown value in state")
	}
	if value.IsNull() {
		return nil
	}
	switch typ := value.Type(); {
	case typ.Is(tftypes.String):
		var out string
		if err := value.As(&out); err != nil {
			t.Fatal(err)
		}
		return out
	case typ.Is(tftypes.Bool):
		var out bool
		if err := value.As(&out); err != nil {
			t.Fatal(err)
		}
		return out
	case typ.Is(tftypes.Number):
		out := new(big.Float)
		if err := value.As(&out); err != nil {
			t.Fatal(err)
		}
		number, _ := out.Float64()
		return number
	case typ.Is(tftypes.List{}):
		var items []tftypes.Value
		if err := value.As(&items); err != nil {
			t.Fatal(err)
		}
		out := make([]any, len(items))
		for i, item := range items {
			out[i] = datasourceTestPlain(t, item)
		}
		return out
	case typ.Is(tftypes.Map{}), typ.Is(tftypes.Object{}):
		var fields map[string]tftypes.Value
		if err := value.As(&fields); err != nil {
			t.Fatal(err)
		}
		out := make(map[string]any, len(fields))
		for name, field := range fields {
			out[name] = datasourceTestPlain(t, field)
		}
		return out
	}
	t.Fatalf("unsupported state type: %s", value.Type())
	return nil
}

func datasourceTestState(t *testing.T, server tfprotov6.ProviderServer, name string, read *tfprotov6.ReadDataSourceResponse, want string) {
	t.Helper()
	schemas, err := server.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	state, err := read.State.Unmarshal(schemas.DataSourceSchemas[name].ValueType())
	if err != nil {
		t.Fatal(err)
	}
	var expected any
	if err := json.Unmarshal([]byte(want), &expected); err != nil {
		t.Fatal(err)
	}
	wantJSON, err := json.Marshal(expected)
	if err != nil {
		t.Fatal(err)
	}
	gotJSON, err := json.Marshal(datasourceTestPlain(t, state))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotJSON, wantJSON) {
		t.Fatalf("state mismatch\n got: %s\nwant: %s", gotJSON, wantJSON)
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
			// A "data" object is keyed by date, so an added key would become an entry.
			if parent != "data" {
				v["unknown_marker"] = "marker-secret"
			}
			for key, child := range v {
				if key != "unknown_marker" {
					mark(child, key)
				}
			}
		case []any:
			if parent == "data" {
				parent = ""
			}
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
