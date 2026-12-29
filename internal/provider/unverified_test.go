package provider_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/takeokunn/terraform-provider-tally/internal/provider"
	"github.com/takeokunn/terraform-provider-tally/internal/testharness"
)

func TestUnverifiedCreationRefusesOperations(t *testing.T) {
	for _, tc := range []struct {
		kind     string
		resource func() resource.Resource
		values   map[string]any
	}{
		{"tally_workspace", provider.NewWorkspaceResource, map[string]any{"id": "w", "name": "space"}},
		{"tally_folder", provider.NewFolderResource, map[string]any{"id": "f", "workspace_id": "w", "name": "folder"}},
		{"tally_webhook", provider.NewWebhookResource, map[string]any{"id": "h", "form_id": "form", "url": "https://example.invalid/hook", "enabled": true}},
		{"tally_invite", provider.NewInviteResource, map[string]any{"id": "invite1", "organization_id": "org1", "email": "person@example.invalid"}},
		{"tally_form", provider.NewFormResource, map[string]any{"id": "form1", "workspace_id": "work1"}},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			requests := 0
			srv := testharness.Server(formDataSourceTransport(func(r *http.Request) (*http.Response, error) {
				requests++
				return &http.Response{StatusCode: 500, Header: make(http.Header), Body: http.NoBody, Request: r}, nil
			}), []func() resource.Resource{tc.resource}, nil)
			typ := specResourceType(t, srv, tc.kind)
			values := map[string]any{"creation_unverified": true}
			for name, value := range tc.values {
				values[name] = value
			}
			marked, none := specValue(t, typ, values), specValue(t, typ, nil)
			if tc.kind == "tally_workspace" {
				proposedValues := map[string]any{"creation_unverified": tftypes.UnknownValue}
				configValues := map[string]any{}
				for name, value := range tc.values {
					proposedValues[name] = value
					configValues[name] = value
				}
				plan, err := srv.PlanResourceChange(context.Background(), &tfprotov6.PlanResourceChangeRequest{TypeName: tc.kind, PriorState: marked, ProposedNewState: specValue(t, typ, proposedValues), Config: specValue(t, typ, configValues)})
				if err != nil || datasourceTestHasError(plan.Diagnostics) {
					t.Fatalf("plan: %v %v", plan.Diagnostics, err)
				}
				var plannedMark bool
				if err := specAttribute(t, typ, plan.PlannedState, "creation_unverified").As(&plannedMark); err != nil || !plannedMark {
					t.Fatalf("unverified mark not retained: %v %v", plannedMark, err)
				}
			}
			check := func(operation, title string, diagnostics []*tfprotov6.Diagnostic, err error) {
				t.Helper()
				text := formResourceTestDiagnosticText(diagnostics)
				if err != nil || !strings.Contains(text, title) || !strings.Contains(text, "terraform state rm") || !strings.Contains(text, "terraform import") || strings.Contains(text, "untaint") {
					t.Fatalf("%s: diagnostics=%v %v", operation, text, err)
				}
				if requests != 0 {
					t.Fatalf("%s sent %d API requests", operation, requests)
				}
			}
			ctx := context.Background()
			read, err := srv.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: tc.kind, CurrentState: marked})
			check("read", "is not read", read.Diagnostics, err)
			updated, err := srv.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: tc.kind, PriorState: marked, PlannedState: marked, Config: marked})
			check("update", "is not updated", updated.Diagnostics, err)
			deleted, err := srv.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: tc.kind, PriorState: marked, PlannedState: none, Config: none})
			check("delete", "is not deleted", deleted.Diagnostics, err)
		})
	}
}
