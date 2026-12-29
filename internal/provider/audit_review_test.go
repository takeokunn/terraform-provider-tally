package provider_test

import (
	"bytes"
	"context"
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

func TestReviewBlankPlanValidation(t *testing.T) {
	badReference := specBlocks(specBlockLogic(`"type":"SHOW_BLOCKS","payload":{"showBlocks":["bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"]}`))
	for _, tc := range []struct{ name, blocks string }{
		{"reference", badReference},
		{"missing_title", "[" + formResourceTestText + "]"},
		{"duplicate", "[" + formResourceTestTitle + "," + formResourceTestTitle + "]"},
		{"invalid_json", "["},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := &formResourceTestAPI{}
			p := formResourceTestNew(t, api)
			p.apply("["+formResourceTestTitle+"]", "BLANK")
			before := len(api.calls)
			plan, _ := formResourceTestPlanChange(t, p, formResourceTestChange{blocks: &tc.blocks, omitStatus: true})
			if !formResourceTestHasErrors(plan.Diagnostics) || len(api.calls) != before {
				t.Fatalf("invalid blocks planned or sent a request: %v", plan.Diagnostics)
			}
		})
	}
}

func TestReviewFolderUnreadableAfterUpdate(t *testing.T) {
	mock := &workspaceFolderTransport{folder: true, exists: true, name: "initial", denyAfterWrite: true}
	server, typ, kind := workspaceFolderSetup(t, mock)
	prior := specValue(t, typ, map[string]any{"id": "f", "workspace_id": "w", "name": "initial"})
	plan := specValue(t, typ, map[string]any{"id": "f", "workspace_id": "w", "name": "changed"})
	result, err := server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{TypeName: kind, PriorState: prior, PlannedState: plan, Config: plan})
	if err != nil || !formResourceTestHasErrors(result.Diagnostics) || mock.patchBody == nil {
		t.Fatalf("update was not sent or read failure was not reported: %v %v", result.Diagnostics, err)
	}
	var name string
	if err := specAttribute(t, typ, result.NewState, "name").As(&name); err != nil || name != "initial" {
		t.Fatalf("unverified state name=%q error=%v", name, err)
	}
}

func TestReviewWebhookUpdateSecrets(t *testing.T) {
	for _, tc := range []struct {
		name, version string
		secret        bool
	}{
		{"secret", "signing_secret_version", true}, {"headers", "headers_version", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := &webhookResourceTransport{exists: true, url: "https://example.invalid/hook", enabled: true, headers: map[string]string{}, ignoreSecretResult: tc.secret, ignoreHeadersResult: !tc.secret}
			server := testharness.Server(mock, []func() resource.Resource{provider.NewWebhookResource}, nil)
			ctx := context.Background()
			schemas, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
			if err != nil {
				t.Fatal(err)
			}
			configured, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: webhookResourceDynamic(map[string]any{})})
			if err != nil || formResourceTestHasErrors(configured.Diagnostics) {
				t.Fatalf("configure: %v %v", configured.Diagnostics, err)
			}
			prior := map[string]any{"id": "hook1", "form_id": "form1", "url": mock.url, "event_types": []string{"FORM_RESPONSE"}, "enabled": true, "signing_secret_version": 1, "headers_version": 1}
			config := map[string]any{}
			proposed := map[string]any{}
			for k, v := range prior {
				config[k] = v
				proposed[k] = v
			}
			config["id"] = nil
			config[tc.version], proposed[tc.version] = 2, 2
			if tc.secret {
				config["signing_secret_wo"] = "dummy-signing"
			} else {
				config["headers_wo"] = map[string]string{"X-Test": "dummy-header"}
			}
			plan, err := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_webhook", PriorState: webhookResourceDynamic(prior), ProposedNewState: webhookResourceDynamic(proposed), Config: webhookResourceDynamic(config)})
			if err != nil || formResourceTestHasErrors(plan.Diagnostics) {
				t.Fatalf("plan: %v %v", plan.Diagnostics, err)
			}
			result, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_webhook", PriorState: webhookResourceDynamic(prior), PlannedState: plan.PlannedState, Config: webhookResourceDynamic(config)})
			if err != nil || !formResourceTestHasErrors(result.Diagnostics) || mock.patches != 1 {
				t.Fatalf("update: %v %v patches=%d", result.Diagnostics, err, mock.patches)
			}
			got := specAttribute(t, schemas.ResourceSchemas["tally_webhook"].ValueType(), result.NewState, tc.version)
			if !got.Equal(tftypes.NewValue(tftypes.Number, 1)) {
				t.Fatalf("unverified version changed: %v", got)
			}
		})
	}
}

func TestReviewFormPasswordLogs(t *testing.T) {
	const dummy = "dummy-form-response-password"
	var logs bytes.Buffer
	ctx := tflogtest.RootLogger(context.Background(), &logs)
	tflog.Info(ctx, "form log capture marker")
	api := &formResourceTestAPI{readPassword: dummy}
	p := formResourceTestNew(t, api)
	blocks := "[" + formResourceTestTitle + "]"
	config := p.values(blocks, "DRAFT", nil, nil)
	proposal := p.values(blocks, "DRAFT", tftypes.UnknownValue, tftypes.UnknownValue)
	plan, err := p.server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, ProposedNewState: proposal, Config: config})
	if err != nil || formResourceTestHasErrors(plan.Diagnostics) {
		t.Fatalf("create plan: %v %v", plan.Diagnostics, err)
	}
	created, err := p.server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, PlannedState: plan.PlannedState, Config: config, PlannedPrivate: plan.PlannedPrivate})
	if err != nil || formResourceTestHasErrors(created.Diagnostics) || api.passwordReads < 1 {
		t.Fatalf("create: %v %v reads=%d", created.Diagnostics, err, api.passwordReads)
	}
	p.state = created.NewState
	before := api.passwordReads
	updatePlan, updateConfig := formResourceTestPlanChange(t, p, formResourceTestChange{status: "PUBLISHED"})
	if formResourceTestHasErrors(updatePlan.Diagnostics) {
		t.Fatal(updatePlan.Diagnostics)
	}
	updated, err := p.server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, PlannedState: updatePlan.PlannedState, Config: updateConfig, PlannedPrivate: updatePlan.PlannedPrivate})
	if err != nil || formResourceTestHasErrors(updated.Diagnostics) || api.passwordReads <= before {
		t.Fatalf("update: %v %v reads=%d", updated.Diagnostics, err, api.passwordReads)
	}
	if !strings.Contains(logs.String(), "form log capture marker") || strings.Contains(logs.String(), dummy) {
		t.Fatal("logs were not captured or contained the form password")
	}
}
