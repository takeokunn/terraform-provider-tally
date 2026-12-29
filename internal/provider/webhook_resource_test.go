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

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/hashicorp/terraform-plugin-log/tflogtest"
	"github.com/takeokunn/terraform-provider-tally/internal/provider"
	"github.com/takeokunn/terraform-provider-tally/internal/testharness"
)

type webhookResourceTransport struct {
	exists                  bool
	url                     string
	enabled                 bool
	secret                  string
	subscriber              *string
	headers                 map[string]string
	forbidden               bool
	twoPages                bool
	omitHeaders             bool
	nullHeaders             bool
	losePostResponse        bool
	badPostResponse         bool
	malformedOther          bool
	wrongID                 bool
	forbidAfterPost         bool
	forbidAfterPatch        bool
	mismatchAfterWrite      bool
	ignoreSecretResult      bool
	ignoreHeadersResult     bool
	faultMethod             string
	faultStatus             int
	attempts                map[string]int
	afterDelete             string
	posts, patches, deletes int
	calls                   int
}

func (m *webhookResourceTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	m.calls++
	if m.attempts == nil {
		m.attempts = map[string]int{}
	}
	m.attempts[req.Method]++
	if m.faultMethod == req.Method {
		if m.faultStatus == 0 {
			return nil, fmt.Errorf("temporary transport failure")
		}
		return &http.Response{StatusCode: m.faultStatus, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{}`)), Request: req}, nil
	}
	status, body := 200, ""
	if m.forbidden {
		status = 403
	} else {
		switch req.Method {
		case "GET":
			if req.URL.Path == "/forms/form1" {
				if !m.exists && m.afterDelete == "parent404" {
					status = 404
					break
				}
				body = `{"id":"form1"}`
				break
			}
			items := []any{}
			if !m.exists && m.afterDelete == "malformed" {
				items = append(items, map[string]any{})
			}
			if !m.exists && ((m.afterDelete == "remaining_filtered" && req.URL.Query().Get("formId") != "") || (m.afterDelete == "remaining_all" && req.URL.Query().Get("formId") == "")) {
				items = append(items, map[string]any{"id": "hook1"})
			}
			if m.exists {
				item := map[string]any{"id": "hook1", "formId": "form1", "url": m.url, "eventTypes": []string{"FORM_RESPONSE"}, "isEnabled": m.enabled}
				item["signingSecret"] = nil
				if m.secret != "" {
					item["signingSecret"] = "********"
				}
				if m.ignoreSecretResult && (m.posts > 0 || m.patches > 0) {
					item["signingSecret"] = nil
				}
				if m.subscriber != nil {
					item["externalSubscriber"] = *m.subscriber
				}
				if m.wrongID {
					item["id"] = "other"
				}
				if m.mismatchAfterWrite && (m.posts > 0 || m.patches > 0) {
					item["url"] = "https://example.invalid/unexpected"
				}
				if !m.omitHeaders {
					headers := []map[string]string{}
					for name := range m.headers {
						headers = append(headers, map[string]string{"name": name, "value": "********"})
					}
					if m.ignoreHeadersResult && (m.posts > 0 || m.patches > 0) {
						headers = nil
					}
					if m.nullHeaders {
						item["httpHeaders"] = nil
					} else {
						item["httpHeaders"] = headers
					}
				}
				items = append(items, item)
				if m.malformedOther {
					items = append(items, map[string]any{"id": "other", "formId": "wrong"})
				}
			}
			page, limit, total, hasMore := 1, 25, len(items), false
			if m.twoPages && m.exists {
				limit, total = 1, 2
				if req.URL.Query().Get("page") == "2" {
					page = 2
				} else {
					hasMore = true
					items = []any{map[string]any{"id": "other", "formId": "form1", "url": "https://example.invalid/other", "eventTypes": []string{"FORM_RESPONSE"}, "isEnabled": true}}
				}
			}
			b, _ := json.Marshal(map[string]any{"webhooks": items, "page": page, "limit": limit, "hasMore": hasMore, "totalCount": total})
			body = string(b)
		case "POST":
			m.posts++
			var b map[string]json.RawMessage
			_ = json.NewDecoder(req.Body).Decode(&b)
			_ = json.Unmarshal(b["url"], &m.url)
			_ = json.Unmarshal(b["signingSecret"], &m.secret)
			m.subscriber = nil
			if raw, ok := b["externalSubscriber"]; ok {
				_ = json.Unmarshal(raw, &m.subscriber)
			}
			m.exists = true
			m.enabled = true
			m.headers = map[string]string{}
			var headers []struct {
				Name  string `json:"name"`
				Value string `json:"value"`
			}
			_ = json.Unmarshal(b["httpHeaders"], &headers)
			for _, h := range headers {
				m.headers[h.Name] = h.Value
			}
			if m.losePostResponse {
				return nil, fmt.Errorf("response lost")
			}
			status = 201
			body = `{"id":"hook1"}`
			if m.badPostResponse {
				body = `{"error":"unexpected"}`
			}
			if m.forbidAfterPost {
				m.forbidden = true
			}
		case "PATCH":
			m.patches++
			var b struct {
				URL     string  `json:"url"`
				Enabled bool    `json:"isEnabled"`
				Secret  *string `json:"signingSecret"`
				Headers []struct {
					Name  string `json:"name"`
					Value string `json:"value"`
				} `json:"httpHeaders"`
			}
			_ = json.NewDecoder(req.Body).Decode(&b)
			m.url = b.URL
			m.enabled = b.Enabled
			if b.Secret == nil {
				m.secret = ""
			} else if *b.Secret != "********" {
				m.secret = *b.Secret
			}
			next := map[string]string{}
			for _, h := range b.Headers {
				if h.Value == "********" {
					next[h.Name] = m.headers[h.Name]
				} else {
					next[h.Name] = h.Value
				}
			}
			m.headers = next
			if m.forbidAfterPatch {
				m.forbidden = true
			}
			status = 204
		case "DELETE":
			m.deletes++
			m.exists = false
			if m.afterDelete == "forbidden" {
				m.forbidden = true
			}
			status = 204
		default:
			status = 500
		}
	}
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
}

func webhookResourceDynamic(v any) *tfprotov6.DynamicValue {
	b, _ := json.Marshal(v)
	return &tfprotov6.DynamicValue{JSON: b}
}

func webhookResourceDiagnostics(ds []*tfprotov6.Diagnostic) string {
	result := ""
	for _, d := range ds {
		result += fmt.Sprintf("%s: %s; ", d.Summary, d.Detail)
	}
	return result
}

func webhookResourceContainsSecret(value *tfprotov6.DynamicValue) bool {
	if value == nil {
		return false
	}
	return webhookResourceSecretBytes(value.JSON) || webhookResourceSecretBytes(value.MsgPack)
}

func webhookResourceSecretBytes(value []byte) bool {
	for _, secret := range []string{"signing-value", "header-value", "rotated-value", "rotated-header", "test-key"} {
		if bytes.Contains(value, []byte(secret)) {
			return true
		}
	}
	return false
}

func webhookResourceSubscriberPlans(t *testing.T) {
	ctx := context.Background()
	subscriber := "subscriber"
	mock := &webhookResourceTransport{exists: true, url: "https://example.invalid/hook", enabled: true, subscriber: &subscriber}
	server := testharness.Server(mock, []func() resource.Resource{provider.NewWebhookResource}, nil)
	sch, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil || len(sch.Diagnostics) != 0 {
		t.Fatalf("schema: %v %v", sch, err)
	}
	configured, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: webhookResourceDynamic(map[string]any{})})
	if err != nil || len(configured.Diagnostics) != 0 {
		t.Fatalf("configure: %v %v", configured, err)
	}
	imported, err := server.ImportResourceState(ctx, &tfprotov6.ImportResourceStateRequest{TypeName: "tally_webhook", ID: "form1/hook1"})
	if err != nil || len(imported.Diagnostics) != 0 || len(imported.ImportedResources) != 1 {
		t.Fatalf("import: %v %v", imported, err)
	}
	read, err := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: "tally_webhook", CurrentState: imported.ImportedResources[0].State})
	if err != nil || len(read.Diagnostics) != 0 {
		t.Fatalf("read: %v %v", read, err)
	}
	config := map[string]any{"id": nil, "form_id": "form1", "url": "https://example.invalid/hook", "event_types": []string{"FORM_RESPONSE"}, "enabled": true, "external_subscriber": nil, "signing_secret_wo": nil, "signing_secret_clear_wo": nil, "signing_secret_version": nil, "headers_wo": nil, "headers_clear_wo": nil, "headers_version": nil}
	proposed := map[string]any{}
	for k, v := range config {
		proposed[k] = v
	}
	proposed["id"] = "hook1"
	plan, err := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_webhook", PriorState: read.NewState, ProposedNewState: webhookResourceDynamic(proposed), Config: webhookResourceDynamic(config)})
	if err != nil || len(plan.Diagnostics) != 0 {
		t.Fatalf("removed subscriber plan: %v %v", plan, err)
	}
	found := false
	for _, p := range plan.RequiresReplace {
		if p.Equal(tftypes.NewAttributePath().WithAttributeName("external_subscriber")) {
			found = true
		}
	}
	if !found {
		t.Fatal("removing subscriber did not require replacement")
	}
	config["external_subscriber"] = subscriber
	proposed["external_subscriber"] = subscriber
	plan, err = server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_webhook", PriorState: read.NewState, ProposedNewState: webhookResourceDynamic(proposed), Config: webhookResourceDynamic(config)})
	if err != nil || len(plan.Diagnostics) != 0 || len(plan.RequiresReplace) != 0 {
		t.Fatalf("unchanged subscriber plan: %v %v", plan, err)
	}
	typ := sch.ResourceSchemas["tally_webhook"].ValueType()
	unknown := func(input map[string]any) *tfprotov6.DynamicValue {
		value, e := webhookResourceDynamic(input).Unmarshal(typ)
		if e != nil {
			t.Fatal(e)
		}
		var fields map[string]tftypes.Value
		if e = value.As(&fields); e != nil {
			t.Fatal(e)
		}
		fields["external_subscriber"] = tftypes.NewValue(tftypes.String, tftypes.UnknownValue)
		result, e := tfprotov6.NewDynamicValue(typ, tftypes.NewValue(typ, fields))
		if e != nil {
			t.Fatal(e)
		}
		return &result
	}
	plan, err = server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_webhook", PriorState: read.NewState, ProposedNewState: unknown(proposed), Config: unknown(config)})
	if err != nil || len(plan.Diagnostics) != 0 {
		t.Fatalf("unknown subscriber plan: %v %v", plan, err)
	}
	value, err := plan.PlannedState.Unmarshal(typ)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]tftypes.Value
	if err = value.As(&fields); err != nil {
		t.Fatal(err)
	}
	if fields["external_subscriber"].IsKnown() {
		t.Fatal("unknown subscriber was silently replaced with state")
	}
}

func webhookResourceReplacementCreationConditions(t *testing.T) {
	ctx := context.Background()
	subscriber := "subscriber"
	mock := &webhookResourceTransport{exists: true, url: "https://example.invalid/hook", enabled: true, subscriber: &subscriber, headers: map[string]string{}}
	server := testharness.Server(mock, []func() resource.Resource{provider.NewWebhookResource}, nil)
	sch, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil || len(sch.Diagnostics) != 0 {
		t.Fatalf("schema: %v %v", sch, err)
	}
	configured, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: webhookResourceDynamic(map[string]any{})})
	if err != nil || len(configured.Diagnostics) != 0 {
		t.Fatalf("configure: %v %v", configured, err)
	}
	imported, err := server.ImportResourceState(ctx, &tfprotov6.ImportResourceStateRequest{TypeName: "tally_webhook", ID: "form1/hook1"})
	if err != nil || len(imported.Diagnostics) != 0 || len(imported.ImportedResources) != 1 {
		t.Fatalf("import: %v %v", imported, err)
	}
	read, err := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: "tally_webhook", CurrentState: imported.ImportedResources[0].State})
	if err != nil || len(read.Diagnostics) != 0 {
		t.Fatalf("read: %v %v", read, err)
	}

	typ := sch.ResourceSchemas["tally_webhook"].ValueType()
	base := map[string]any{"id": nil, "form_id": "form1", "url": "https://example.invalid/hook", "event_types": []string{"FORM_RESPONSE"}, "enabled": true, "external_subscriber": subscriber, "signing_secret_wo": nil, "signing_secret_clear_wo": nil, "signing_secret_version": nil, "headers_wo": nil, "headers_clear_wo": nil, "headers_version": nil}
	value := func(input map[string]any, overrides map[string]tftypes.Value) *tfprotov6.DynamicValue {
		decoded, e := webhookResourceDynamic(input).Unmarshal(typ)
		if e != nil {
			t.Fatal(e)
		}
		var fields map[string]tftypes.Value
		if e = decoded.As(&fields); e != nil {
			t.Fatal(e)
		}
		for name, override := range overrides {
			fields[name] = override
		}
		result, e := tfprotov6.NewDynamicValue(typ, tftypes.NewValue(typ, fields))
		if e != nil {
			t.Fatal(e)
		}
		return &result
	}
	// Core replans a replacement with a null prior and without write-only values in the proposed state.
	planNew := func(changes map[string]any, unknowns map[string]tftypes.Value) *tfprotov6.PlanResourceChangeResponse {
		config, proposed, proposedUnknowns := map[string]any{}, map[string]any{}, map[string]tftypes.Value{}
		for k, v := range base {
			config[k] = v
		}
		for k, v := range changes {
			config[k] = v
		}
		for k, v := range config {
			proposed[k] = v
		}
		for k, v := range unknowns {
			proposedUnknowns[k] = v
		}
		for _, name := range []string{"signing_secret_wo", "signing_secret_clear_wo", "headers_wo", "headers_clear_wo"} {
			proposed[name] = nil
			delete(proposedUnknowns, name)
		}
		plan, e := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_webhook", PriorState: webhookResourceDynamic(nil), ProposedNewState: value(proposed, proposedUnknowns), Config: value(config, unknowns)})
		if e != nil {
			t.Fatal(e)
		}
		return plan
	}
	unknownString := tftypes.NewValue(tftypes.String, tftypes.UnknownValue)
	unknownNumber := tftypes.NewValue(tftypes.Number, tftypes.UnknownValue)
	headers := func(values map[string]tftypes.Value) tftypes.Value {
		return tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, values)
	}

	calls := mock.calls
	for name, tc := range map[string]struct {
		changes  map[string]any
		unknowns map[string]tftypes.Value
	}{
		"disabled_with_unknown_form":   {map[string]any{"enabled": false}, map[string]tftypes.Value{"form_id": unknownString}},
		"secret_version_without_value": {map[string]any{"signing_secret_version": 1}, nil},
		"header_version_without_value": {map[string]any{"headers_version": 1}, nil},
		"invalid_event_with_unknown": {nil, map[string]tftypes.Value{"event_types": tftypes.NewValue(tftypes.Set{ElementType: tftypes.String}, []tftypes.Value{
			tftypes.NewValue(tftypes.String, "INVALID"),
			unknownString,
		})}},
		"duplicate_name_with_unknown_value": {map[string]any{"headers_version": 1}, map[string]tftypes.Value{"headers_wo": headers(map[string]tftypes.Value{
			"X-Token": unknownString,
			"x-token": tftypes.NewValue(tftypes.String, "header-value"),
		})}},
	} {
		plan := planNew(tc.changes, tc.unknowns)
		if len(plan.Diagnostics) != 1 || plan.Diagnostics[0].Summary != "Invalid new webhook" {
			t.Errorf("%s was not rejected: %s", name, webhookResourceDiagnostics(plan.Diagnostics))
		}
	}
	for name, tc := range map[string]struct {
		changes  map[string]any
		unknowns map[string]tftypes.Value
	}{
		"form_id":       {nil, map[string]tftypes.Value{"form_id": unknownString}},
		"url":           {nil, map[string]tftypes.Value{"url": unknownString}},
		"enabled":       {nil, map[string]tftypes.Value{"enabled": tftypes.NewValue(tftypes.Bool, tftypes.UnknownValue)}},
		"event_element": {nil, map[string]tftypes.Value{"event_types": tftypes.NewValue(tftypes.Set{ElementType: tftypes.String}, []tftypes.Value{unknownString})}},
		"required_event_with_unknown": {nil, map[string]tftypes.Value{"event_types": tftypes.NewValue(tftypes.Set{ElementType: tftypes.String}, []tftypes.Value{
			tftypes.NewValue(tftypes.String, "FORM_RESPONSE"),
			unknownString,
		})}},
		"secret":         {map[string]any{"signing_secret_version": 1}, map[string]tftypes.Value{"signing_secret_wo": unknownString}},
		"secret_version": {nil, map[string]tftypes.Value{"signing_secret_version": unknownNumber}},
		"header_element": {map[string]any{"headers_version": 1}, map[string]tftypes.Value{"headers_wo": headers(map[string]tftypes.Value{"X-Token": unknownString})}},
		"header_map":     {map[string]any{"headers_version": 1}, map[string]tftypes.Value{"headers_wo": tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, tftypes.UnknownValue)}},
	} {
		plan := planNew(tc.changes, tc.unknowns)
		if len(plan.Diagnostics) != 0 {
			t.Errorf("unknown %s was rejected: %s", name, webhookResourceDiagnostics(plan.Diagnostics))
		}
	}
	t.Run("replacement_with_state_and_unknowns", func(t *testing.T) {
		config, proposed := map[string]any{}, map[string]any{}
		for k, v := range base {
			config[k] = v
			proposed[k] = v
		}
		config["headers_version"], proposed["headers_version"] = 1, 1
		proposed["id"] = "hook1"
		unknowns := map[string]tftypes.Value{"form_id": unknownString, "url": unknownString}
		configUnknowns := map[string]tftypes.Value{"form_id": unknownString, "url": unknownString, "headers_wo": headers(map[string]tftypes.Value{"X-Token": unknownString})}
		plan, e := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_webhook", PriorState: read.NewState, ProposedNewState: value(proposed, unknowns), Config: value(config, configUnknowns)})
		if e != nil || len(plan.Diagnostics) != 0 {
			t.Fatalf("replacement plan with state: %v %v", plan, e)
		}
		if len(plan.RequiresReplace) == 0 {
			t.Fatal("unknown form_id did not require replacement")
		}
	})
	if mock.calls != calls {
		t.Fatal("planning sent a request")
	}

	plan := planNew(map[string]any{"signing_secret_clear_wo": true, "signing_secret_version": 1, "headers_clear_wo": true, "headers_version": 1}, nil)
	if len(plan.Diagnostics) != 0 {
		t.Fatalf("clear replacement plan: %s", webhookResourceDiagnostics(plan.Diagnostics))
	}
	config := map[string]any{}
	for k, v := range base {
		config[k] = v
	}
	config["signing_secret_clear_wo"], config["signing_secret_version"] = true, 1
	config["headers_clear_wo"], config["headers_version"] = true, 1
	deleted, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_webhook", PriorState: read.NewState, PlannedState: webhookResourceDynamic(nil), Config: webhookResourceDynamic(nil)})
	if err != nil || len(deleted.Diagnostics) != 0 || mock.deletes != 1 {
		t.Fatalf("delete: %v %v", deleted, err)
	}
	created, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_webhook", PriorState: webhookResourceDynamic(nil), PlannedState: plan.PlannedState, Config: webhookResourceDynamic(config)})
	if err != nil || len(created.Diagnostics) != 0 || mock.posts != 1 || mock.secret != "" || len(mock.headers) != 0 {
		t.Fatalf("clear replacement create: %v %v", created, err)
	}
}

func TestWebhook(t *testing.T) {
	t.Run("replacement_creation_conditions", webhookResourceReplacementCreationConditions)
	t.Run("operation_sequences", webhookResourceSequences)
	t.Run("delete_verification_failure", webhookResourceDeleteFailure)
	t.Run("write_verification_failure", webhookResourceWriteFailure)
	t.Run("request_failures", webhookResourceRequestFailures)
	t.Run("subscriber_plans", webhookResourceSubscriberPlans)
	var logs bytes.Buffer
	ctx := tflogtest.RootLogger(context.Background(), &logs)
	tflog.Info(ctx, "webhook test logging marker")
	defer func() {
		if !strings.Contains(logs.String(), "webhook test logging marker") || webhookResourceSecretBytes(logs.Bytes()) {
			t.Error("logs were not captured or contained a secret")
		}
	}()
	mock := &webhookResourceTransport{}
	server := testharness.Server(mock, []func() resource.Resource{provider.NewWebhookResource}, nil)
	sch, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil || len(sch.Diagnostics) > 0 {
		t.Fatalf("schema: %v %v", sch, err)
	}
	configured, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: webhookResourceDynamic(map[string]any{})})
	if err != nil || len(configured.Diagnostics) > 0 {
		t.Fatalf("configure: %v %v", configured, err)
	}
	invalidImport, err := server.ImportResourceState(ctx, &tfprotov6.ImportResourceStateRequest{TypeName: "tally_webhook", ID: "form1/hook1/extra"})
	if err != nil || len(invalidImport.Diagnostics) == 0 || mock.calls != 0 {
		t.Fatal("invalid import ID was accepted or sent")
	}
	typ := sch.ResourceSchemas["tally_webhook"].ValueType()
	config := map[string]any{"id": nil, "form_id": "form1", "url": "https://example.invalid/hook", "event_types": []string{"FORM_RESPONSE"}, "enabled": true, "external_subscriber": nil, "signing_secret_wo": "signing-value", "signing_secret_clear_wo": nil, "signing_secret_version": 1, "headers_wo": map[string]string{"X-Token": "header-value"}, "headers_clear_wo": nil, "headers_version": 1}
	unsupported, err := server.ValidateResourceConfig(ctx, &tfprotov6.ValidateResourceConfigRequest{TypeName: "tally_webhook", Config: webhookResourceDynamic(config)})
	if err != nil || len(unsupported.Diagnostics) == 0 || webhookResourceSecretBytes([]byte(webhookResourceDiagnostics(unsupported.Diagnostics))) {
		t.Fatal("unsupported write-only configuration was accepted or leaked")
	}
	validated, err := server.ValidateResourceConfig(ctx, &tfprotov6.ValidateResourceConfigRequest{TypeName: "tally_webhook", Config: webhookResourceDynamic(config), ClientCapabilities: &tfprotov6.ValidateResourceConfigClientCapabilities{WriteOnlyAttributesAllowed: true}})
	if err != nil || len(validated.Diagnostics) > 0 {
		t.Fatalf("configuration: %v %v", validated, err)
	}
	proposed := map[string]any{}
	for k, v := range config {
		proposed[k] = v
	}
	proposed["signing_secret_wo"] = nil
	proposed["headers_wo"] = nil
	plan, err := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_webhook", PriorState: webhookResourceDynamic(nil), ProposedNewState: webhookResourceDynamic(proposed), Config: webhookResourceDynamic(config)})
	if err != nil || len(plan.Diagnostics) > 0 {
		t.Fatalf("plan: %v %v", plan, err)
	}
	if webhookResourceContainsSecret(plan.PlannedState) || webhookResourceSecretBytes([]byte(webhookResourceDiagnostics(plan.Diagnostics))) {
		t.Fatal("secret was returned in the plan or diagnostics")
	}
	created, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_webhook", PriorState: webhookResourceDynamic(nil), PlannedState: plan.PlannedState, Config: webhookResourceDynamic(config)})
	if err != nil || len(created.Diagnostics) > 0 {
		t.Fatalf("create: %v %v", created, err)
	}
	state, err := created.NewState.Unmarshal(typ)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]tftypes.Value
	if err = state.As(&fields); err != nil {
		t.Fatal(err)
	}
	if !fields["signing_secret_wo"].IsNull() || !fields["headers_wo"].IsNull() || mock.posts != 1 {
		t.Fatal("secret was stored or creation count is wrong")
	}
	if webhookResourceContainsSecret(created.NewState) || webhookResourceSecretBytes([]byte(webhookResourceDiagnostics(created.Diagnostics))) {
		t.Fatal("secret was returned in state or diagnostics")
	}
	mock.wrongID = true
	wrongRead, err := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: "tally_webhook", CurrentState: created.NewState})
	if err != nil || len(wrongRead.Diagnostics) == 0 {
		t.Fatal("another webhook ID was accepted")
	}
	wrongDelete, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_webhook", PriorState: created.NewState, PlannedState: webhookResourceDynamic(nil), Config: webhookResourceDynamic(nil)})
	if err != nil || len(wrongDelete.Diagnostics) == 0 || mock.attempts["DELETE"] != 0 {
		t.Fatal("another webhook ID permitted deletion")
	}
	mock.wrongID = false
	invalidConfig := map[string]any{}
	for k, v := range config {
		invalidConfig[k] = v
	}
	invalidConfig["enabled"] = false
	invalidPlan := map[string]any{}
	for k, v := range proposed {
		invalidPlan[k] = v
	}
	invalidPlan["enabled"] = false
	before := mock.calls
	invalid, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_webhook", PriorState: webhookResourceDynamic(nil), PlannedState: webhookResourceDynamic(invalidPlan), Config: webhookResourceDynamic(invalidConfig)})
	if err != nil || len(invalid.Diagnostics) == 0 || mock.posts != 1 || mock.calls != before {
		t.Fatal("disabled creation was not rejected before sending")
	}
	for _, change := range []map[string]any{
		{"url": "https://user@example.invalid/hook"},
		{"event_types": []string{"UNKNOWN"}},
		{"headers_wo": map[string]string{"X-Token": "header-value", "x-token": "header-value"}},
		{"headers_wo": map[string]string{"X-Token": "bad\x00value"}},
	} {
		badConfig := map[string]any{}
		badPlan := map[string]any{}
		for k, v := range config {
			badConfig[k] = v
		}
		for k, v := range proposed {
			badPlan[k] = v
		}
		for k, v := range change {
			badConfig[k] = v
			if k != "headers_wo" {
				badPlan[k] = v
			}
		}
		result, e := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_webhook", PriorState: webhookResourceDynamic(nil), PlannedState: webhookResourceDynamic(badPlan), Config: webhookResourceDynamic(badConfig)})
		if e != nil || len(result.Diagnostics) == 0 || mock.calls != before {
			t.Fatal("invalid webhook input was not rejected before sending")
		}
	}
	mock.malformedOther = true
	badRead, err := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: "tally_webhook", CurrentState: created.NewState})
	if err != nil || len(badRead.Diagnostics) == 0 {
		t.Fatal("inconsistent webhook parent was accepted")
	}
	mock.malformedOther = false
	mock.twoPages = true
	read, err := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: "tally_webhook", CurrentState: created.NewState})
	if err != nil || len(read.Diagnostics) > 0 {
		t.Fatalf("read: %v %v", read, err)
	}
	config["url"] = "https://example.invalid/changed"
	config["enabled"] = false
	proposed["url"] = config["url"]
	proposed["enabled"] = false
	proposed["id"] = "hook1"
	plan, err = server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_webhook", PriorState: read.NewState, ProposedNewState: webhookResourceDynamic(proposed), Config: webhookResourceDynamic(config)})
	if err != nil || len(plan.Diagnostics) > 0 {
		t.Fatalf("update plan: %v %v", plan, err)
	}
	if len(plan.RequiresReplace) > 0 {
		t.Fatal("ordinary webhook update requires replacement")
	}
	for _, change := range []struct{ field, value string }{{"form_id", "otherform"}, {"external_subscriber", "subscriber"}} {
		changedConfig := map[string]any{}
		changedPlan := map[string]any{}
		for k, v := range config {
			changedConfig[k] = v
		}
		for k, v := range proposed {
			changedPlan[k] = v
		}
		changedConfig["enabled"] = true
		changedPlan["enabled"] = true
		changedConfig[change.field] = change.value
		changedPlan[change.field] = change.value
		replacement, e := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_webhook", PriorState: read.NewState, ProposedNewState: webhookResourceDynamic(changedPlan), Config: webhookResourceDynamic(changedConfig)})
		if e != nil || len(replacement.Diagnostics) > 0 {
			t.Fatalf("replacement plan: %v %v", replacement, e)
		}
		found := false
		for _, p := range replacement.RequiresReplace {
			if p.Equal(tftypes.NewAttributePath().WithAttributeName(change.field)) {
				found = true
			}
		}
		if !found {
			t.Fatalf("changing %s did not require replacement", change.field)
		}
	}
	configValue, err := webhookResourceDynamic(config).Unmarshal(typ)
	if err != nil {
		t.Fatal(err)
	}
	var unknownFields map[string]tftypes.Value
	if err = configValue.As(&unknownFields); err != nil {
		t.Fatal(err)
	}
	unknownFields["headers_wo"] = tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, map[string]tftypes.Value{"X-Token": tftypes.NewValue(tftypes.String, tftypes.UnknownValue)})
	unknownConfig, err := tfprotov6.NewDynamicValue(typ, tftypes.NewValue(typ, unknownFields))
	if err != nil {
		t.Fatal(err)
	}
	before = mock.calls
	unknown, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_webhook", PriorState: read.NewState, PlannedState: plan.PlannedState, Config: &unknownConfig})
	if err != nil || len(unknown.Diagnostics) == 0 || mock.calls != before {
		t.Fatal("unknown header value was sent")
	}
	updated, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_webhook", PriorState: read.NewState, PlannedState: plan.PlannedState, Config: webhookResourceDynamic(config)})
	if err != nil || len(updated.Diagnostics) > 0 {
		t.Fatalf("update: %s %v", webhookResourceDiagnostics(updated.Diagnostics), err)
	}
	if mock.secret != "signing-value" || mock.headers["X-Token"] != "header-value" || mock.enabled || mock.patches != 1 {
		t.Fatal("ordinary update did not preserve the saved values")
	}
	mock.exists = false
	missing, err := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: "tally_webhook", CurrentState: updated.NewState})
	if err != nil || len(missing.Diagnostics) == 0 || missing.NewState == nil {
		t.Fatal("missing webhook was treated as deleted")
	}
	missingDelete, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_webhook", PriorState: updated.NewState, PlannedState: webhookResourceDynamic(nil), Config: webhookResourceDynamic(nil)})
	if err != nil || len(missingDelete.Diagnostics) == 0 || mock.deletes != 0 {
		t.Fatal("missing webhook was deleted")
	}
	missingUpdate, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_webhook", PriorState: updated.NewState, PlannedState: plan.PlannedState, Config: webhookResourceDynamic(config)})
	if err != nil || len(missingUpdate.Diagnostics) == 0 || mock.posts != 1 || mock.patches != 1 {
		t.Fatal("missing webhook was changed")
	}
	mock.exists = true
	mock.forbidden = true
	failed, err := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: "tally_webhook", CurrentState: updated.NewState})
	if err != nil || len(failed.Diagnostics) == 0 {
		t.Fatalf("permission failure was not diagnosed: %v %v", failed, err)
	}
	if failed.NewState == nil {
		t.Fatal("permission failure removed the state")
	}
	if isNull, e := failed.NewState.IsNull(); e != nil || isNull {
		t.Fatal("permission failure removed the state")
	}
	beforeDelete, beforePatch := mock.attempts["DELETE"], mock.attempts["PATCH"]
	blockedDelete, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_webhook", PriorState: updated.NewState, PlannedState: webhookResourceDynamic(nil), Config: webhookResourceDynamic(nil)})
	if err != nil || len(blockedDelete.Diagnostics) == 0 || mock.attempts["DELETE"] != beforeDelete {
		t.Fatal("delete continued after lookup failure")
	}
	blockedUpdate, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_webhook", PriorState: updated.NewState, PlannedState: plan.PlannedState, Config: webhookResourceDynamic(config)})
	if err != nil || len(blockedUpdate.Diagnostics) == 0 || mock.attempts["PATCH"] != beforePatch {
		t.Fatal("update continued after lookup failure")
	}
	mock.forbidden = false
	imported, err := server.ImportResourceState(ctx, &tfprotov6.ImportResourceStateRequest{TypeName: "tally_webhook", ID: "form1/hook1"})
	if err != nil || len(imported.Diagnostics) > 0 || len(imported.ImportedResources) != 1 {
		t.Fatalf("import: %v %v", imported, err)
	}
	refreshed, err := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: "tally_webhook", CurrentState: imported.ImportedResources[0].State})
	if err != nil || len(refreshed.Diagnostics) > 0 {
		t.Fatalf("import read: %v %v", refreshed, err)
	}
	config["signing_secret_wo"] = nil
	config["headers_wo"] = nil
	plan, err = server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_webhook", PriorState: refreshed.NewState, ProposedNewState: webhookResourceDynamic(proposed), Config: webhookResourceDynamic(config)})
	if err != nil || len(plan.Diagnostics) > 0 {
		t.Fatalf("import update plan: %v %v", plan, err)
	}
	blocked, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_webhook", PriorState: refreshed.NewState, PlannedState: plan.PlannedState, Config: webhookResourceDynamic(config)})
	if err != nil || len(blocked.Diagnostics) == 0 || mock.patches != 1 || mock.secret != "signing-value" {
		t.Fatal("missing import secret was not rejected")
	}
	config["signing_secret_version"] = nil
	config["headers_version"] = nil
	proposed["signing_secret_version"] = nil
	proposed["headers_version"] = nil
	plan, err = server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_webhook", PriorState: refreshed.NewState, ProposedNewState: webhookResourceDynamic(proposed), Config: webhookResourceDynamic(config)})
	if err != nil || len(plan.Diagnostics) > 0 {
		t.Fatalf("import preservation plan: %v %v", plan, err)
	}
	importState, err := refreshed.NewState.Unmarshal(typ)
	if err != nil {
		t.Fatal(err)
	}
	importPlan, err := plan.PlannedState.Unmarshal(typ)
	if err != nil || !importState.Equal(importPlan) {
		t.Fatal("matching imported webhook has a plan difference")
	}
	mock.omitHeaders = true
	blocked, err = server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_webhook", PriorState: refreshed.NewState, PlannedState: plan.PlannedState, Config: webhookResourceDynamic(config)})
	if err != nil || len(blocked.Diagnostics) == 0 || mock.patches != 1 {
		t.Fatal("unknown header state was not rejected")
	}
	mock.omitHeaders = false
	preserved, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_webhook", PriorState: refreshed.NewState, PlannedState: plan.PlannedState, Config: webhookResourceDynamic(config)})
	if err != nil || len(preserved.Diagnostics) > 0 || mock.secret != "signing-value" || mock.headers["X-Token"] != "header-value" {
		t.Fatalf("import preservation: %s %v", webhookResourceDiagnostics(preserved.Diagnostics), err)
	}
	config["signing_secret_wo"] = "rotated-value"
	config["signing_secret_version"] = 2
	config["headers_wo"] = map[string]string{"X-Token": "rotated-header"}
	config["headers_version"] = 2
	config["enabled"] = true
	proposed["signing_secret_version"] = 2
	proposed["headers_version"] = 2
	proposed["enabled"] = true
	plan, err = server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_webhook", PriorState: preserved.NewState, ProposedNewState: webhookResourceDynamic(proposed), Config: webhookResourceDynamic(config)})
	if err != nil || len(plan.Diagnostics) > 0 {
		t.Fatalf("rotation plan: %v %v", plan, err)
	}
	rotated, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_webhook", PriorState: preserved.NewState, PlannedState: plan.PlannedState, Config: webhookResourceDynamic(config)})
	if err != nil || len(rotated.Diagnostics) > 0 || mock.secret != "rotated-value" || mock.headers["X-Token"] != "rotated-header" || !mock.enabled {
		t.Fatalf("rotation: %s %v", webhookResourceDiagnostics(rotated.Diagnostics), err)
	}
	if webhookResourceContainsSecret(rotated.NewState) || webhookResourceSecretBytes([]byte(webhookResourceDiagnostics(rotated.Diagnostics))) {
		t.Fatal("rotated secret was returned in state or diagnostics")
	}
	config["signing_secret_wo"] = nil
	config["signing_secret_clear_wo"] = true
	config["signing_secret_version"] = 3
	config["headers_wo"] = nil
	config["headers_clear_wo"] = true
	config["headers_version"] = 3
	proposed["signing_secret_version"] = 3
	proposed["headers_version"] = 3
	plan, err = server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_webhook", PriorState: rotated.NewState, ProposedNewState: webhookResourceDynamic(proposed), Config: webhookResourceDynamic(config)})
	if err != nil || len(plan.Diagnostics) > 0 {
		t.Fatalf("clear plan: %v %v", plan, err)
	}
	cleared, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_webhook", PriorState: rotated.NewState, PlannedState: plan.PlannedState, Config: webhookResourceDynamic(config)})
	if err != nil || len(cleared.Diagnostics) > 0 || mock.secret != "" || len(mock.headers) != 0 {
		t.Fatalf("clear: %s %v", webhookResourceDiagnostics(cleared.Diagnostics), err)
	}
	mock.nullHeaders = true
	config["url"] = "https://example.invalid/after-clear"
	proposed["url"] = config["url"]
	plan, err = server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_webhook", PriorState: cleared.NewState, ProposedNewState: webhookResourceDynamic(proposed), Config: webhookResourceDynamic(config)})
	if err != nil || len(plan.Diagnostics) > 0 {
		t.Fatalf("null headers plan: %v %v", plan, err)
	}
	afterClear, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_webhook", PriorState: cleared.NewState, PlannedState: plan.PlannedState, Config: webhookResourceDynamic(config)})
	if err != nil || len(afterClear.Diagnostics) > 0 || len(mock.headers) != 0 || mock.secret != "" {
		t.Fatalf("null headers: %s %v", webhookResourceDiagnostics(afterClear.Diagnostics), err)
	}
	cleared = afterClear
	deleted, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_webhook", PriorState: cleared.NewState, PlannedState: webhookResourceDynamic(nil), Config: webhookResourceDynamic(nil)})
	if err != nil || len(deleted.Diagnostics) > 0 || mock.deletes != 1 || mock.exists {
		t.Fatalf("delete: %v %v calls=%d", deleted, err, mock.deletes)
	}
	config["signing_secret_wo"] = "signing-value"
	config["signing_secret_clear_wo"] = nil
	config["signing_secret_version"] = 1
	config["headers_wo"] = map[string]string{"X-Token": "header-value"}
	config["headers_clear_wo"] = nil
	config["headers_version"] = 1
	proposed["id"] = nil
	proposed["signing_secret_version"] = 1
	proposed["headers_version"] = 1
	mock.badPostResponse = true
	beforePosts := mock.posts
	malformed, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_webhook", PriorState: webhookResourceDynamic(nil), PlannedState: webhookResourceDynamic(proposed), Config: webhookResourceDynamic(config)})
	if err != nil || len(malformed.Diagnostics) == 0 || mock.posts != beforePosts+1 {
		t.Fatal("malformed creation response was accepted")
	}
	mock.badPostResponse = false
	mock.exists = false
	mock.losePostResponse = true
	beforePosts = mock.posts
	lost, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_webhook", PriorState: webhookResourceDynamic(nil), PlannedState: webhookResourceDynamic(proposed), Config: webhookResourceDynamic(config)})
	if err != nil || len(lost.Diagnostics) == 0 || mock.posts != beforePosts+1 || webhookResourceSecretBytes([]byte(webhookResourceDiagnostics(lost.Diagnostics))) {
		t.Fatal("lost create response was retried or leaked")
	}
}

func webhookResourceRequestFailures(t *testing.T) {
	ctx := context.Background()
	for _, method := range []string{"POST", "PATCH", "DELETE"} {
		for _, status := range []int{0, 429, 500} {
			t.Run(fmt.Sprintf("%s_%d", method, status), func(t *testing.T) {
				mock := &webhookResourceTransport{url: "https://example.invalid/hook", enabled: true, headers: map[string]string{}}
				server := testharness.Server(mock, []func() resource.Resource{provider.NewWebhookResource}, nil)
				sch, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
				if err != nil || len(sch.Diagnostics) > 0 {
					t.Fatalf("schema: %v %v", sch, err)
				}
				configured, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: webhookResourceDynamic(map[string]any{})})
				if err != nil || len(configured.Diagnostics) > 0 {
					t.Fatalf("configure: %v %v", configured, err)
				}
				config := map[string]any{"id": nil, "form_id": "form1", "url": "https://example.invalid/changed", "event_types": []string{"FORM_RESPONSE"}, "enabled": true, "external_subscriber": nil, "signing_secret_wo": nil, "signing_secret_clear_wo": nil, "signing_secret_version": nil, "headers_wo": nil, "headers_clear_wo": nil, "headers_version": nil}
				if method == "PATCH" {
					config["signing_secret_wo"] = "signing-value"
					config["signing_secret_version"] = 1
					config["headers_wo"] = map[string]string{"X-Token": "header-value"}
					config["headers_version"] = 1
				}
				prior := webhookResourceDynamic(nil)
				proposed := map[string]any{}
				for k, v := range config {
					proposed[k] = v
				}
				proposed["signing_secret_wo"] = nil
				proposed["headers_wo"] = nil
				if method != "POST" {
					mock.exists = true
					imported, e := server.ImportResourceState(ctx, &tfprotov6.ImportResourceStateRequest{TypeName: "tally_webhook", ID: "form1/hook1"})
					if e != nil || len(imported.Diagnostics) > 0 || len(imported.ImportedResources) != 1 {
						t.Fatalf("import: %v %v", imported, e)
					}
					read, e := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: "tally_webhook", CurrentState: imported.ImportedResources[0].State})
					if e != nil || len(read.Diagnostics) > 0 {
						t.Fatalf("read: %v %v", read, e)
					}
					prior = read.NewState
					proposed["id"] = "hook1"
				}
				planned := webhookResourceDynamic(nil)
				if method != "DELETE" {
					plan, e := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_webhook", PriorState: prior, ProposedNewState: webhookResourceDynamic(proposed), Config: webhookResourceDynamic(config)})
					if e != nil || len(plan.Diagnostics) > 0 {
						t.Fatalf("plan: %v %v", plan, e)
					}
					planned = plan.PlannedState
				}
				mock.faultMethod = method
				mock.faultStatus = status
				requestConfig := webhookResourceDynamic(config)
				if method == "DELETE" {
					requestConfig = webhookResourceDynamic(nil)
				}
				result, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_webhook", PriorState: prior, PlannedState: planned, Config: requestConfig})
				if err != nil || len(result.Diagnostics) == 0 || mock.attempts[method] != 1 {
					t.Fatal("failed request was retried or not diagnosed")
				}
				if webhookResourceSecretBytes([]byte(webhookResourceDiagnostics(result.Diagnostics))) {
					t.Fatal("failed request exposed a secret in diagnostics")
				}
				if method != "POST" {
					if result.NewState == nil {
						t.Fatal("known state was lost")
					}
					value, e := result.NewState.Unmarshal(sch.ResourceSchemas["tally_webhook"].ValueType())
					if e != nil {
						t.Fatal(e)
					}
					var fields map[string]tftypes.Value
					if e = value.As(&fields); e != nil {
						t.Fatal(e)
					}
					var id string
					if e = fields["id"].As(&id); e != nil || id != "hook1" {
						t.Fatal("known ID was not retained")
					}
				}
			})
		}
	}
}

func webhookResourceWriteFailure(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name             string
		create, mismatch bool
	}{{"create_read_error", true, false}, {"update_read_error", false, false}, {"create_mismatch", true, true}, {"update_mismatch", false, true}} {
		t.Run(tc.name, func(t *testing.T) {
			mock := &webhookResourceTransport{url: "https://example.invalid/hook", enabled: true, headers: map[string]string{"X-Token": "header-value"}, secret: "signing-value"}
			mock.mismatchAfterWrite = tc.mismatch
			if tc.create {
				mock.forbidAfterPost = !tc.mismatch
			} else {
				mock.exists = true
				mock.forbidAfterPatch = !tc.mismatch
			}
			server := testharness.Server(mock, []func() resource.Resource{provider.NewWebhookResource}, nil)
			sch, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
			if err != nil || len(sch.Diagnostics) > 0 {
				t.Fatalf("schema: %v %v", sch, err)
			}
			configured, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: webhookResourceDynamic(map[string]any{})})
			if err != nil || len(configured.Diagnostics) > 0 {
				t.Fatalf("configure: %v %v", configured, err)
			}
			config := map[string]any{"id": nil, "form_id": "form1", "url": "https://example.invalid/changed", "event_types": []string{"FORM_RESPONSE"}, "enabled": true, "external_subscriber": nil, "signing_secret_wo": nil, "signing_secret_clear_wo": nil, "signing_secret_version": nil, "headers_wo": nil, "headers_clear_wo": nil, "headers_version": nil}
			prior := webhookResourceDynamic(nil)
			if !tc.create {
				imported, e := server.ImportResourceState(ctx, &tfprotov6.ImportResourceStateRequest{TypeName: "tally_webhook", ID: "form1/hook1"})
				if e != nil || len(imported.Diagnostics) > 0 || len(imported.ImportedResources) != 1 {
					t.Fatalf("import: %v %v", imported, e)
				}
				read, e := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: "tally_webhook", CurrentState: imported.ImportedResources[0].State})
				if e != nil || len(read.Diagnostics) > 0 {
					t.Fatalf("read: %v %v", read, e)
				}
				prior = read.NewState
			}
			proposed := map[string]any{}
			for k, v := range config {
				proposed[k] = v
			}
			if !tc.create {
				proposed["id"] = "hook1"
			}
			plan, err := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_webhook", PriorState: prior, ProposedNewState: webhookResourceDynamic(proposed), Config: webhookResourceDynamic(config)})
			if err != nil || len(plan.Diagnostics) > 0 {
				t.Fatalf("plan: %v %v", plan, err)
			}
			result, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_webhook", PriorState: prior, PlannedState: plan.PlannedState, Config: webhookResourceDynamic(config)})
			if err != nil || len(result.Diagnostics) == 0 || result.NewState == nil {
				t.Fatalf("unverified write: %v %v", result, err)
			}
			value, e := result.NewState.Unmarshal(sch.ResourceSchemas["tally_webhook"].ValueType())
			if e != nil {
				t.Fatal(e)
			}
			var fields map[string]tftypes.Value
			if e = value.As(&fields); e != nil {
				t.Fatal(e)
			}
			var id string
			if e = fields["id"].As(&id); e != nil || id != "hook1" {
				t.Fatal("known ID was not retained")
			}
			if (tc.create && (mock.posts != 1 || mock.patches != 0)) || (!tc.create && (mock.posts != 0 || mock.patches != 1)) {
				t.Fatal("write was retried")
			}
			mock.forbidden = false
			mock.mismatchAfterWrite = false
			read, err := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: "tally_webhook", CurrentState: result.NewState})
			if tc.create {
				// A creation that was never verified stays refused after the service recovers.
				if err != nil || !strings.Contains(webhookResourceDiagnostics(read.Diagnostics), "is not read") {
					t.Fatalf("unverified creation was read: %v %v", read, err)
				}
			} else if err != nil || len(read.Diagnostics) > 0 {
				t.Fatalf("recovery read: %v %v", read, err)
			}
		})
	}
}

func webhookResourceDeleteFailure(t *testing.T) {
	ctx := context.Background()
	for _, failure := range []string{"forbidden", "malformed", "parent404", "remaining_filtered", "remaining_all"} {
		t.Run(failure, func(t *testing.T) {
			mock := &webhookResourceTransport{exists: true, url: "https://example.invalid/hook", enabled: true, headers: map[string]string{}, afterDelete: failure}
			server := testharness.Server(mock, []func() resource.Resource{provider.NewWebhookResource}, nil)
			sch, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
			if err != nil || len(sch.Diagnostics) > 0 {
				t.Fatalf("schema: %v %v", sch, err)
			}
			configured, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: webhookResourceDynamic(map[string]any{})})
			if err != nil || len(configured.Diagnostics) > 0 {
				t.Fatalf("configure: %v %v", configured, err)
			}
			imported, err := server.ImportResourceState(ctx, &tfprotov6.ImportResourceStateRequest{TypeName: "tally_webhook", ID: "form1/hook1"})
			if err != nil || len(imported.Diagnostics) > 0 || len(imported.ImportedResources) != 1 {
				t.Fatalf("import: %v %v", imported, err)
			}
			read, err := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: "tally_webhook", CurrentState: imported.ImportedResources[0].State})
			if err != nil || len(read.Diagnostics) > 0 {
				t.Fatalf("read: %v %v", read, err)
			}
			result, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_webhook", PriorState: read.NewState, PlannedState: webhookResourceDynamic(nil), Config: webhookResourceDynamic(nil)})
			if err != nil || len(result.Diagnostics) == 0 || result.NewState == nil || mock.deletes != 1 {
				t.Fatalf("delete failure: %v %v", result, err)
			}
			if isNull, e := result.NewState.IsNull(); e != nil || isNull {
				t.Fatal("state was removed after unconfirmed deletion")
			}
			value, e := result.NewState.Unmarshal(sch.ResourceSchemas["tally_webhook"].ValueType())
			if e != nil {
				t.Fatal(e)
			}
			var fields map[string]tftypes.Value
			if e = value.As(&fields); e != nil {
				t.Fatal(e)
			}
			var id string
			if e = fields["id"].As(&id); e != nil || id != "hook1" {
				t.Fatal("known ID was not retained")
			}
			mock.forbidden = false
			mock.afterDelete = ""
			retry, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_webhook", PriorState: result.NewState, PlannedState: webhookResourceDynamic(nil), Config: webhookResourceDynamic(nil)})
			if err != nil || len(retry.Diagnostics) == 0 || mock.deletes != 1 {
				t.Fatal("unverified deletion was retried")
			}
		})
	}
}

func webhookResourceSequences(t *testing.T) {
	ctx := context.Background()
	for sequence := 0; sequence < 625; sequence++ {
		mock := &webhookResourceTransport{}
		server := testharness.Server(mock, []func() resource.Resource{provider.NewWebhookResource}, nil)
		sch, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
		if err != nil || len(sch.Diagnostics) > 0 {
			t.Fatalf("sequence %d schema: %v", sequence, err)
		}
		configured, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: webhookResourceDynamic(map[string]any{})})
		if err != nil || len(configured.Diagnostics) > 0 {
			t.Fatalf("sequence %d configure: %v", sequence, err)
		}
		var state *tfprotov6.DynamicValue
		managed, enabled := false, true
		posts, patches, deletes := 0, 0, 0
		digits := sequence
		config := map[string]any{"id": nil, "form_id": "form1", "url": "https://example.invalid/hook", "event_types": []string{"FORM_RESPONSE"}, "enabled": true, "external_subscriber": nil, "signing_secret_wo": "signing-value", "signing_secret_clear_wo": nil, "signing_secret_version": 1, "headers_wo": map[string]string{"X-Token": "header-value"}, "headers_clear_wo": nil, "headers_version": 1}
		for step := 0; step < 4; step++ {
			action := digits % 5
			digits /= 5
			switch action {
			case 0:
				if managed {
					continue
				}
				config["enabled"] = true
				proposed := map[string]any{}
				for k, v := range config {
					proposed[k] = v
				}
				proposed["signing_secret_wo"] = nil
				proposed["headers_wo"] = nil
				plan, e := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_webhook", PriorState: webhookResourceDynamic(nil), ProposedNewState: webhookResourceDynamic(proposed), Config: webhookResourceDynamic(config)})
				if e != nil || len(plan.Diagnostics) > 0 {
					t.Fatalf("sequence %d create plan: %v %v", sequence, plan, e)
				}
				result, e := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_webhook", PriorState: webhookResourceDynamic(nil), PlannedState: plan.PlannedState, Config: webhookResourceDynamic(config)})
				if e != nil || len(result.Diagnostics) > 0 {
					t.Fatalf("sequence %d create: %v %v", sequence, result, e)
				}
				state = result.NewState
				managed = true
				enabled = true
				posts++
			case 1:
				if !managed {
					continue
				}
				result, e := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: "tally_webhook", CurrentState: state})
				if e != nil || len(result.Diagnostics) > 0 {
					t.Fatalf("sequence %d read: %v %v", sequence, result, e)
				}
				state = result.NewState
			case 2:
				if !managed {
					continue
				}
				enabled = !enabled
				config["enabled"] = enabled
				proposed := map[string]any{}
				for k, v := range config {
					proposed[k] = v
				}
				proposed["id"] = "hook1"
				proposed["signing_secret_wo"] = nil
				proposed["headers_wo"] = nil
				plan, e := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_webhook", PriorState: state, ProposedNewState: webhookResourceDynamic(proposed), Config: webhookResourceDynamic(config)})
				if e != nil || len(plan.Diagnostics) > 0 {
					t.Fatalf("sequence %d update plan: %v %v", sequence, plan, e)
				}
				result, e := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_webhook", PriorState: state, PlannedState: plan.PlannedState, Config: webhookResourceDynamic(config)})
				if e != nil || len(result.Diagnostics) > 0 {
					t.Fatalf("sequence %d update: %s %v", sequence, webhookResourceDiagnostics(result.Diagnostics), e)
				}
				state = result.NewState
				patches++
			case 3:
				if !managed {
					continue
				}
				result, e := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_webhook", PriorState: state, PlannedState: webhookResourceDynamic(nil), Config: webhookResourceDynamic(nil)})
				if e != nil || len(result.Diagnostics) > 0 {
					t.Fatalf("sequence %d delete: %v %v", sequence, result, e)
				}
				state = nil
				managed = false
				deletes++
			case 4:
				result, e := server.ImportResourceState(ctx, &tfprotov6.ImportResourceStateRequest{TypeName: "tally_webhook", ID: "form1/hook1"})
				if e != nil || len(result.Diagnostics) > 0 || len(result.ImportedResources) != 1 {
					t.Fatalf("sequence %d import: %v %v", sequence, result, e)
				}
				read, e := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: "tally_webhook", CurrentState: result.ImportedResources[0].State})
				if e != nil {
					t.Fatal(e)
				}
				if !managed {
					if len(read.Diagnostics) == 0 {
						t.Fatalf("sequence %d imported missing webhook", sequence)
					}
					continue
				}
				if len(read.Diagnostics) > 0 {
					t.Fatalf("sequence %d import read: %v", sequence, read.Diagnostics)
				}
				state = read.NewState
			}
			if mock.exists != managed || mock.posts != posts || mock.patches != patches || mock.deletes != deletes || (managed && (mock.enabled != enabled || mock.secret != "signing-value" || mock.headers["X-Token"] != "header-value")) {
				t.Fatalf("sequence %d step %d diverged from model", sequence, step)
			}
			if managed {
				value, e := state.Unmarshal(sch.ResourceSchemas["tally_webhook"].ValueType())
				if e != nil {
					t.Fatal(e)
				}
				var fields map[string]tftypes.Value
				if e = value.As(&fields); e != nil {
					t.Fatal(e)
				}
				if !fields["signing_secret_wo"].IsNull() || !fields["headers_wo"].IsNull() {
					t.Fatalf("sequence %d stored a secret", sequence)
				}
				var id string
				var stateEnabled bool
				if e = fields["id"].As(&id); e != nil || id != "hook1" {
					t.Fatalf("sequence %d has the wrong state identity", sequence)
				}
				if e = fields["enabled"].As(&stateEnabled); e != nil || stateEnabled != enabled {
					t.Fatalf("sequence %d has the wrong enabled state", sequence)
				}
			}
		}
	}
}
