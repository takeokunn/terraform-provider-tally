package provider_test

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/takeokunn/terraform-provider-tally/internal/provider"
	"github.com/takeokunn/terraform-provider-tally/internal/testharness"
)

func TestAuditBlankStatus(t *testing.T) {
	for _, tc := range []struct{ block, status string }{{formResourceTestInput, "DRAFT"}, {formResourceTestText, "BLANK"}} {
		t.Run(tc.status, func(t *testing.T) {
			api := &formResourceTestAPI{}
			p := formResourceTestNew(t, api)
			p.apply("["+formResourceTestTitle+"]", "BLANK")
			blocks := "[" + formResourceTestTitle + "," + tc.block + "]"
			plan, config := formResourceTestPlanChange(t, p, formResourceTestChange{blocks: &blocks, omitStatus: true})
			if formResourceTestHasErrors(plan.Diagnostics) {
				t.Fatal(plan.Diagnostics)
			}
			fields := formResourceTestStateFields(t, p, plan.PlannedState)
			if fields["status"].IsKnown() {
				t.Fatal("status must be unknown")
			}
			result, err := p.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, PlannedState: plan.PlannedState, Config: config, PlannedPrivate: plan.PlannedPrivate})
			if err != nil || formResourceTestHasErrors(result.Diagnostics) {
				t.Fatalf("apply: %v %v", result.Diagnostics, err)
			}
			var status string
			if err := formResourceTestStateFields(t, p, result.NewState)["status"].As(&status); err != nil || status != tc.status {
				t.Fatalf("status=%s error=%v", status, err)
			}
		})
	}
}

func TestAuditActionTargetsAtApply(t *testing.T) {
	for _, update := range []bool{false, true} {
		t.Run(map[bool]string{false: "create", true: "update"}[update], func(t *testing.T) {
			api := &formResourceTestAPI{}
			p := formResourceTestNew(t, api)
			if update {
				p.apply("["+formResourceTestTitle+"]", "DRAFT")
			}
			before := len(api.calls)
			invalid := `[` + formResourceTestTitle + `,{"uuid":"55555555-5555-4555-8555-555555555555","type":"CONDITIONAL_LOGIC","groupUuid":"55555555-5555-4555-8555-555555555555","groupType":"CONDITIONAL_LOGIC","payload":{"conditionals":[],"logicalOperator":"AND","actions":[{"uuid":"66666666-6666-4666-8666-666666666666","type":"SHOW_BLOCKS","payload":{"showBlocks":["33333333-3333-4333-8333-333333333333"]}}]}}]`
			config := p.values("["+formResourceTestTitle+"]", "DRAFT", nil, nil)
			value, err := config.Unmarshal(p.typ)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]tftypes.Value
			if err := value.As(&fields); err != nil {
				t.Fatal(err)
			}
			fields["blocks_json"] = tftypes.NewValue(tftypes.String, tftypes.UnknownValue)
			unknown, err := tfprotov6.NewDynamicValue(p.typ, tftypes.NewValue(p.typ, fields))
			if err != nil {
				t.Fatal(err)
			}
			var id any = tftypes.UnknownValue
			if update {
				id = "form1"
			}
			proposal := p.values("["+formResourceTestTitle+"]", "DRAFT", id, tftypes.UnknownValue)
			proposalValue, err := proposal.Unmarshal(p.typ)
			if err != nil {
				t.Fatal(err)
			}
			var proposalFields map[string]tftypes.Value
			if err := proposalValue.As(&proposalFields); err != nil {
				t.Fatal(err)
			}
			proposalFields["blocks_json"] = tftypes.NewValue(tftypes.String, tftypes.UnknownValue)
			unknownProposal, err := tfprotov6.NewDynamicValue(p.typ, tftypes.NewValue(p.typ, proposalFields))
			if err != nil {
				t.Fatal(err)
			}
			plan, err := p.server.PlanResourceChange(context.Background(), &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, ProposedNewState: &unknownProposal, Config: &unknown})
			if err != nil || formResourceTestHasErrors(plan.Diagnostics) {
				t.Fatalf("plan: %v %v", plan.Diagnostics, err)
			}
			planned, err := plan.PlannedState.Unmarshal(p.typ)
			if err != nil {
				t.Fatal(err)
			}
			var plannedFields map[string]tftypes.Value
			if err := planned.As(&plannedFields); err != nil {
				t.Fatal(err)
			}
			plannedFields["blocks_json"] = tftypes.NewValue(tftypes.String, invalid)
			resolvedPlan, err := tfprotov6.NewDynamicValue(p.typ, tftypes.NewValue(p.typ, plannedFields))
			if err != nil {
				t.Fatal(err)
			}
			fields["blocks_json"] = tftypes.NewValue(tftypes.String, invalid)
			resolvedConfig, err := tfprotov6.NewDynamicValue(p.typ, tftypes.NewValue(p.typ, fields))
			if err != nil {
				t.Fatal(err)
			}
			result, err := p.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, PlannedState: &resolvedPlan, Config: &resolvedConfig, PlannedPrivate: plan.PlannedPrivate})
			if err != nil || !strings.Contains(formResourceTestDiagnosticText(result.Diagnostics), "showBlocks must refer") || len(api.calls) != before {
				t.Fatalf("apply: %v %v calls=%v", result.Diagnostics, err, api.calls)
			}
		})
	}
}

func TestAuditFolderObservedState(t *testing.T) {
	for _, tc := range []struct {
		name, workspace, nameValue string
		parent                     any
	}{
		{"rename", "w", "changed", nil},
		{"parent", "w", "initial", "p"},
		{"move", "x", "initial", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := &workspaceFolderTransport{folder: true, exists: true, name: "initial", withParent: true, ignorePatch: true}
			server, typ, kind := workspaceFolderSetup(t, mock)
			prior := specValue(t, typ, map[string]any{"id": "f", "workspace_id": "w", "name": "initial"})
			plan := specValue(t, typ, map[string]any{"id": "f", "workspace_id": tc.workspace, "name": tc.nameValue, "parent_id": tc.parent})
			result, err := server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{TypeName: kind, PriorState: prior, PlannedState: plan, Config: plan})
			if err != nil || !formResourceTestHasErrors(result.Diagnostics) {
				t.Fatalf("apply: %v %v", result.Diagnostics, err)
			}
			var workspace, name string
			if err := specAttribute(t, typ, result.NewState, "workspace_id").As(&workspace); err != nil {
				t.Fatal(err)
			}
			if err := specAttribute(t, typ, result.NewState, "name").As(&name); err != nil {
				t.Fatal(err)
			}
			if workspace != "w" || name != "initial" || !specAttribute(t, typ, result.NewState, "parent_id").IsNull() {
				t.Fatalf("observed state: workspace=%s name=%s", workspace, name)
			}
		})
	}
}

func TestAuditWebhookUnreflectedSecrets(t *testing.T) {
	for _, secret := range []bool{true, false} {
		t.Run(map[bool]string{true: "secret", false: "headers"}[secret], func(t *testing.T) {
			mock := &webhookResourceTransport{ignoreSecretResult: secret, ignoreHeadersResult: !secret}
			server := testharness.Server(mock, []func() resource.Resource{provider.NewWebhookResource}, nil)
			ctx := context.Background()
			schemas, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
			if err != nil {
				t.Fatal(err)
			}
			_, err = server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: webhookResourceDynamic(map[string]any{})})
			if err != nil {
				t.Fatal(err)
			}
			config := map[string]any{"form_id": "form1", "url": "https://example.invalid/hook", "event_types": []string{"FORM_RESPONSE"}, "enabled": true}
			version := "headers_version"
			if secret {
				version = "signing_secret_version"
				config["signing_secret_wo"] = "dummy-signing"
			} else {
				config["headers_wo"] = map[string]string{"X-Test": "dummy-header"}
			}
			config[version] = 1
			proposed := map[string]any{}
			for k, v := range config {
				proposed[k] = v
			}
			proposed["id"] = nil
			delete(proposed, "signing_secret_wo")
			delete(proposed, "headers_wo")
			plan, err := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_webhook", PriorState: webhookResourceDynamic(nil), ProposedNewState: webhookResourceDynamic(proposed), Config: webhookResourceDynamic(config)})
			if err != nil || formResourceTestHasErrors(plan.Diagnostics) {
				t.Fatalf("plan: %v %v", plan.Diagnostics, err)
			}
			result, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_webhook", PriorState: webhookResourceDynamic(nil), PlannedState: plan.PlannedState, Config: webhookResourceDynamic(config)})
			if err != nil || !formResourceTestHasErrors(result.Diagnostics) || result.NewState == nil {
				t.Fatalf("apply: %v %v", result.Diagnostics, err)
			}
			if !specAttribute(t, schemas.ResourceSchemas["tally_webhook"].ValueType(), result.NewState, version).IsNull() {
				t.Fatal("unverified version was retained")
			}
		})
	}
}
