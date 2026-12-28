package provider_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/takeokunn/terraform-provider-tally/internal/provider"
	"github.com/takeokunn/terraform-provider-tally/internal/testharness"
)

type inviteResourceTransport struct {
	inviteID, email                                     string
	workspaces                                          []string
	posts, deletes                                      int
	calls                                               int
	forbidden, member, omitWorkspaceInvites             bool
	hideOrganizationInvite, duplicateFirstAndOmitSecond bool
	losePostResponse                                    bool
	afterDelete                                         string
	createFault                                         string
	faultMethod                                         string
	faultStatus                                         int
	lowercaseEmail                                      bool
	hideWorkspaceInvite                                 bool
	attempts                                            map[string]int
	listsAfterPost                                      int
	// hideAfterPost omits the sent invitation from both lists.
	hideAfterPost bool
}

// reportedEmail answers with another recipient for the sent invitation when the fault covers this list.
func (m *inviteResourceTransport) reportedEmail(faults ...string) string {
	if m.attempts["POST"] > 0 && slices.Contains(faults, m.createFault) {
		return "other@example.invalid"
	}
	return m.email
}

func (m *inviteResourceTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	m.calls++
	if m.attempts == nil {
		m.attempts = map[string]int{}
	}
	m.attempts[req.Method]++
	if m.faultMethod == req.Method {
		if m.faultStatus == 0 {
			return nil, errors.New("temporary transport failure")
		}
		return &http.Response{StatusCode: m.faultStatus, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{}`)), Request: req}, nil
	}
	status, body := 200, ""
	if m.forbidden || (m.createFault == "workspaces_forbidden_after_post" && m.attempts["POST"] > 0 && req.URL.Path == "/workspaces") {
		status = 403
	} else {
		switch {
		case req.Method == "GET" && strings.HasSuffix(req.URL.Path, "/users"):
			users := []any{}
			if m.member {
				users = append(users, map[string]string{"email": "person@example.invalid"})
			}
			b, _ := json.Marshal(users)
			body = string(b)
		case req.Method == "GET" && strings.HasSuffix(req.URL.Path, "/invites"):
			invites := []any{}
			if m.inviteID == "" && m.createFault == "reused_organization" {
				invites = append(invites, map[string]any{"id": "invite1", "organizationId": "org1", "email": "other@example.invalid"})
			}
			if m.inviteID == "" && m.afterDelete == "remaining_organization" {
				invites = append(invites, map[string]any{"id": "invite1", "organizationId": "org1", "email": "person@example.invalid"})
			}
			if m.inviteID != "" && !m.hideOrganizationInvite {
				email := m.email
				if m.attempts["POST"] > 0 {
					// The first list after sending identifies the invitation; only later lists change.
					if m.listsAfterPost++; m.listsAfterPost > 1 {
						email = m.reportedEmail("moved_organization", "moved_both")
					}
				}
				invites = append(invites, map[string]string{"id": m.inviteID, "organizationId": "org1", "email": email})
			}
			b, _ := json.Marshal(invites)
			body = string(b)
		case req.Method == "GET" && req.URL.Path == "/workspaces":
			items := []any{}
			for _, id := range []string{"ws1", "ws2"} {
				w := map[string]any{"id": id}
				if !m.omitWorkspaceInvites {
					invites := []any{}
					if m.inviteID == "" && m.createFault == "reused_workspace" && id == "ws1" {
						invites = append(invites, map[string]any{"id": "invite1", "email": "other@example.invalid", "workspaceIds": []string{"ws1"}})
					}
					if m.inviteID != "" && m.createFault == "conflicting_workspace" && id == "ws1" {
						invites = append(invites, map[string]any{"id": "extra", "email": m.email, "workspaceIds": []string{"ws1"}})
					}
					if m.afterDelete == "malformed" && m.inviteID == "" && id == "ws1" {
						invites = append(invites, map[string]any{"id": "other", "email": "other@example.invalid"})
					}
					if m.afterDelete == "remaining_workspace" && m.inviteID == "" && id == "ws1" {
						invites = append(invites, map[string]any{"id": "invite1", "email": "person@example.invalid", "workspaceIds": []string{"ws1"}})
					}
					for _, workspace := range m.workspaces {
						if workspace == id && m.inviteID != "" && !m.hideWorkspaceInvite && !(m.duplicateFirstAndOmitSecond && id == "ws2") {
							invites = append(invites, map[string]any{"id": m.inviteID, "email": m.reportedEmail("moved_workspace", "moved_both"), "workspaceIds": m.workspaces})
							if m.duplicateFirstAndOmitSecond && id == "ws1" {
								invites = append(invites, map[string]any{"id": m.inviteID, "email": m.email, "workspaceIds": m.workspaces})
							}
						}
					}
					w["invites"] = invites
				}
				items = append(items, w)
			}
			b, _ := json.Marshal(map[string]any{"items": items, "page": 1, "limit": 50, "total": 2, "hasMore": false})
			body = string(b)
		case req.Method == "POST" && strings.HasSuffix(req.URL.Path, "/invites"):
			m.posts++
			if m.hideAfterPost {
				m.hideOrganizationInvite, m.hideWorkspaceInvite = true, true
			}
			var input struct {
				Email        string   `json:"emails"`
				WorkspaceIDs []string `json:"workspaceIds"`
			}
			_ = json.NewDecoder(req.Body).Decode(&input)
			m.email = input.Email
			if m.lowercaseEmail {
				m.email = strings.ToLower(m.email)
			}
			m.workspaces = input.WorkspaceIDs
			if m.createFault == "wrong_workspaces" {
				m.workspaces = []string{"ws2"}
			}
			if m.posts == 1 {
				m.inviteID = "invite1"
			} else {
				m.inviteID = "invite2"
			}
			if m.losePostResponse {
				return nil, errors.New("response lost")
			}
			if m.createFault == "forbidden_after_post" {
				m.forbidden = true
			}
			status = 204
		case req.Method == "DELETE" && strings.Contains(req.URL.Path, "/invites/"):
			m.deletes++
			m.inviteID = ""
			m.workspaces = nil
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

func inviteResourceNormalizedEmailPlan(t *testing.T) {
	ctx := context.Background()
	mock := &inviteResourceTransport{lowercaseEmail: true}
	server := testharness.Server(mock, []func() resource.Resource{provider.NewInviteResource}, nil)
	sch, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil || len(sch.Diagnostics) != 0 {
		t.Fatalf("schema: %v %v", sch, err)
	}
	configured, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: webhookResourceDynamic(map[string]any{})})
	if err != nil || len(configured.Diagnostics) != 0 {
		t.Fatalf("configure: %v %v", configured, err)
	}
	config := map[string]any{"id": nil, "organization_id": "org1", "email": "Person@example.invalid", "workspace_ids": []string{"ws1"}}
	plan, err := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_invite", PriorState: webhookResourceDynamic(nil), ProposedNewState: webhookResourceDynamic(config), Config: webhookResourceDynamic(config)})
	if err != nil || len(plan.Diagnostics) != 0 {
		t.Fatalf("plan: %v %v", plan, err)
	}
	created, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_invite", PriorState: webhookResourceDynamic(nil), PlannedState: plan.PlannedState, Config: webhookResourceDynamic(config)})
	if err != nil || len(created.Diagnostics) != 0 {
		t.Fatalf("create: %v %v", created, err)
	}
	read, err := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: "tally_invite", CurrentState: created.NewState})
	if err != nil || len(read.Diagnostics) != 0 {
		t.Fatalf("read: %v %v", read, err)
	}
	proposed := map[string]any{}
	for k, v := range config {
		proposed[k] = v
	}
	proposed["id"] = "invite1"
	plan, err = server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_invite", PriorState: read.NewState, ProposedNewState: webhookResourceDynamic(proposed), Config: webhookResourceDynamic(config)})
	if err != nil || len(plan.Diagnostics) != 0 {
		t.Fatalf("second plan: %v %v", plan, err)
	}
	typ := sch.ResourceSchemas["tally_invite"].ValueType()
	stateValue, err := read.NewState.Unmarshal(typ)
	if err != nil {
		t.Fatal(err)
	}
	planValue, err := plan.PlannedState.Unmarshal(typ)
	if err != nil || !stateValue.Equal(planValue) || mock.posts != 1 || mock.deletes != 0 {
		t.Fatal("normalized email caused a plan difference or another invitation")
	}
}

func inviteResourceOrganizationOnlyDuplicate(t *testing.T) {
	ctx := context.Background()
	mock := &inviteResourceTransport{inviteID: "invite1", email: "person@example.invalid", workspaces: []string{"ws1"}, hideWorkspaceInvite: true}
	server := testharness.Server(mock, []func() resource.Resource{provider.NewInviteResource}, nil)
	sch, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil || len(sch.Diagnostics) != 0 {
		t.Fatalf("schema: %v %v", sch, err)
	}
	configured, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: webhookResourceDynamic(map[string]any{})})
	if err != nil || len(configured.Diagnostics) != 0 {
		t.Fatalf("configure: %v %v", configured, err)
	}
	config := map[string]any{"id": nil, "organization_id": "org1", "email": "person@example.invalid", "workspace_ids": []string{"ws1"}}
	plan, err := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_invite", PriorState: webhookResourceDynamic(nil), ProposedNewState: webhookResourceDynamic(config), Config: webhookResourceDynamic(config)})
	if err != nil || len(plan.Diagnostics) != 0 {
		t.Fatalf("plan: %v %v", plan, err)
	}
	result, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_invite", PriorState: webhookResourceDynamic(nil), PlannedState: plan.PlannedState, Config: webhookResourceDynamic(config)})
	if err != nil || len(result.Diagnostics) == 0 || mock.attempts["POST"] != 0 {
		t.Fatal("organization-only duplicate permitted an invitation")
	}
}

func inviteResourceChangedBeforeUpdate(t *testing.T) {
	ctx := context.Background()
	mock := &inviteResourceTransport{inviteID: "invite1", email: "person@example.invalid", workspaces: []string{"ws1"}}
	server := testharness.Server(mock, []func() resource.Resource{provider.NewInviteResource}, nil)
	sch, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil || len(sch.Diagnostics) != 0 {
		t.Fatalf("schema: %v %v", sch, err)
	}
	configured, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: webhookResourceDynamic(map[string]any{})})
	if err != nil || len(configured.Diagnostics) != 0 {
		t.Fatalf("configure: %v %v", configured, err)
	}
	imported, err := server.ImportResourceState(ctx, &tfprotov6.ImportResourceStateRequest{TypeName: "tally_invite", ID: "org1/invite1"})
	if err != nil || len(imported.Diagnostics) != 0 || len(imported.ImportedResources) != 1 {
		t.Fatalf("import: %v %v", imported, err)
	}
	read, err := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: "tally_invite", CurrentState: imported.ImportedResources[0].State})
	if err != nil || len(read.Diagnostics) != 0 {
		t.Fatalf("read: %v %v", read, err)
	}
	config := map[string]any{"id": nil, "organization_id": "org1", "email": "person@example.invalid", "workspace_ids": []string{"ws1", "ws2"}}
	proposed := map[string]any{"id": "invite1", "organization_id": "org1", "email": "person@example.invalid", "workspace_ids": []string{"ws1", "ws2"}}
	plan, err := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_invite", PriorState: read.NewState, ProposedNewState: webhookResourceDynamic(proposed), Config: webhookResourceDynamic(config)})
	if err != nil || len(plan.Diagnostics) != 0 {
		t.Fatalf("plan: %v %v", plan, err)
	}
	mock.workspaces = []string{"ws2"}
	result, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_invite", PriorState: read.NewState, PlannedState: plan.PlannedState, Config: webhookResourceDynamic(config)})
	if err != nil || len(result.Diagnostics) == 0 || mock.attempts["DELETE"] != 0 || mock.attempts["POST"] != 0 {
		t.Fatal("changed old invitation permitted cancellation or reinvitation")
	}
}

func inviteResourceImportedEmailCasePlan(t *testing.T) {
	ctx := context.Background()
	mock := &inviteResourceTransport{inviteID: "invite1", email: "person@example.invalid", workspaces: []string{"ws1"}}
	server := testharness.Server(mock, []func() resource.Resource{provider.NewInviteResource}, nil)
	sch, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil || len(sch.Diagnostics) != 0 {
		t.Fatalf("schema: %v %v", sch, err)
	}
	configured, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: webhookResourceDynamic(map[string]any{})})
	if err != nil || len(configured.Diagnostics) != 0 {
		t.Fatalf("configure: %v %v", configured, err)
	}
	imported, err := server.ImportResourceState(ctx, &tfprotov6.ImportResourceStateRequest{TypeName: "tally_invite", ID: "org1/invite1"})
	if err != nil || len(imported.Diagnostics) != 0 || len(imported.ImportedResources) != 1 {
		t.Fatalf("import: %v %v", imported, err)
	}
	read, err := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: "tally_invite", CurrentState: imported.ImportedResources[0].State})
	if err != nil || len(read.Diagnostics) != 0 {
		t.Fatalf("read: %v %v", read, err)
	}
	config := map[string]any{"id": nil, "organization_id": "org1", "email": "Person@Example.invalid", "workspace_ids": []string{"ws1"}}
	proposed := map[string]any{"id": "invite1", "organization_id": "org1", "email": "Person@Example.invalid", "workspace_ids": []string{"ws1"}}
	plan, err := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_invite", PriorState: read.NewState, ProposedNewState: webhookResourceDynamic(proposed), Config: webhookResourceDynamic(config)})
	if err != nil || len(plan.Diagnostics) != 0 || len(plan.RequiresReplace) != 0 {
		t.Fatalf("plan: %v %v", plan, err)
	}
	typ := sch.ResourceSchemas["tally_invite"].ValueType()
	stateValue, err := read.NewState.Unmarshal(typ)
	if err != nil {
		t.Fatal(err)
	}
	planValue, err := plan.PlannedState.Unmarshal(typ)
	if err != nil || !stateValue.Equal(planValue) {
		t.Fatal("email case caused a plan difference")
	}
	if mock.attempts["DELETE"] != 0 || mock.attempts["POST"] != 0 {
		t.Fatal("email case sent the invitation again")
	}
}

func TestInvite(t *testing.T) {
	t.Run("imported_email_case_plan", inviteResourceImportedEmailCasePlan)
	t.Run("normalized_email_plan", inviteResourceNormalizedEmailPlan)
	t.Run("organization_only_duplicate", inviteResourceOrganizationOnlyDuplicate)
	t.Run("changed_before_update", inviteResourceChangedBeforeUpdate)
	t.Run("operation_sequences", inviteResourceSequences)
	t.Run("delete_verification_failure", inviteResourceDeleteFailure)
	t.Run("creation_ambiguity", inviteResourceCreationAmbiguity)
	t.Run("request_failures", inviteResourceRequestFailures)
	ctx := context.Background()
	mock := &inviteResourceTransport{}
	server := testharness.Server(mock, []func() resource.Resource{provider.NewInviteResource}, nil)
	sch, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil || len(sch.Diagnostics) > 0 {
		t.Fatalf("schema: %v %v", sch, err)
	}
	configured, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: webhookResourceDynamic(map[string]any{})})
	if err != nil || len(configured.Diagnostics) > 0 {
		t.Fatalf("configure: %v %v", configured, err)
	}
	invalidImport, err := server.ImportResourceState(ctx, &tfprotov6.ImportResourceStateRequest{TypeName: "tally_invite", ID: "org1/invite1/extra"})
	if err != nil || len(invalidImport.Diagnostics) == 0 || mock.calls != 0 {
		t.Fatal("invalid import ID was accepted or sent")
	}
	config := map[string]any{"id": nil, "organization_id": "org1", "email": "person@example.invalid", "workspace_ids": []string{"ws1"}}
	validated, err := server.ValidateResourceConfig(ctx, &tfprotov6.ValidateResourceConfigRequest{TypeName: "tally_invite", Config: webhookResourceDynamic(config)})
	if err != nil || len(validated.Diagnostics) > 0 {
		t.Fatalf("configuration: %v %v", validated, err)
	}
	plan, err := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_invite", PriorState: webhookResourceDynamic(nil), ProposedNewState: webhookResourceDynamic(config), Config: webhookResourceDynamic(config)})
	if err != nil || len(plan.Diagnostics) > 0 {
		t.Fatalf("plan: %v %v", plan, err)
	}
	created, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_invite", PriorState: webhookResourceDynamic(nil), PlannedState: plan.PlannedState, Config: webhookResourceDynamic(config)})
	if err != nil || len(created.Diagnostics) > 0 {
		t.Fatalf("create: %v %v", created, err)
	}
	state, err := created.NewState.Unmarshal(sch.ResourceSchemas["tally_invite"].ValueType())
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]tftypes.Value
	_ = state.As(&fields)
	var id string
	_ = fields["id"].As(&id)
	if id != "invite1" || mock.posts != 1 {
		t.Fatalf("wrong invite identity or post count: %q %d", id, mock.posts)
	}
	mock.inviteID = "other"
	wrongRead, err := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: "tally_invite", CurrentState: created.NewState})
	if err != nil || len(wrongRead.Diagnostics) == 0 {
		t.Fatal("another invitation ID was accepted")
	}
	wrongDelete, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_invite", PriorState: created.NewState, PlannedState: webhookResourceDynamic(nil), Config: webhookResourceDynamic(nil)})
	if err != nil || len(wrongDelete.Diagnostics) == 0 || mock.attempts["DELETE"] != 0 {
		t.Fatal("another invitation ID permitted cancellation")
	}
	mock.inviteID = "invite1"
	read, err := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: "tally_invite", CurrentState: created.NewState})
	if err != nil || len(read.Diagnostics) > 0 {
		t.Fatalf("read: %v %v", read, err)
	}
	imported, err := server.ImportResourceState(ctx, &tfprotov6.ImportResourceStateRequest{TypeName: "tally_invite", ID: "org1/invite1"})
	if err != nil || len(imported.Diagnostics) > 0 || len(imported.ImportedResources) != 1 {
		t.Fatalf("import: %v %v", imported, err)
	}
	refreshed, err := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: "tally_invite", CurrentState: imported.ImportedResources[0].State})
	if err != nil || len(refreshed.Diagnostics) > 0 {
		t.Fatalf("import read: %v %v", refreshed, err)
	}
	mock.member = true
	memberRead, err := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: "tally_invite", CurrentState: refreshed.NewState})
	if err != nil || len(memberRead.Diagnostics) == 0 || mock.posts != 1 || mock.deletes != 0 {
		t.Fatal("member with a stale invitation was treated as pending")
	}
	if !strings.Contains(webhookResourceDiagnostics(memberRead.Diagnostics), "terraform state rm") {
		t.Fatal("member diagnostic omitted state removal guidance")
	}
	if strings.Contains(webhookResourceDiagnostics(memberRead.Diagnostics), config["email"].(string)) {
		t.Fatal("member diagnostic exposed the recipient")
	}
	if memberRead.NewState == nil {
		t.Fatal("member conflict removed state")
	}
	memberState, e := memberRead.NewState.Unmarshal(sch.ResourceSchemas["tally_invite"].ValueType())
	if e != nil {
		t.Fatal(e)
	}
	var memberFields map[string]tftypes.Value
	if e = memberState.As(&memberFields); e != nil {
		t.Fatal(e)
	}
	var memberID string
	if e = memberFields["id"].As(&memberID); e != nil || memberID != "invite1" {
		t.Fatal("member conflict lost ID")
	}
	staleImport, err := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: "tally_invite", CurrentState: imported.ImportedResources[0].State})
	if err != nil || len(staleImport.Diagnostics) == 0 {
		t.Fatal("member with stale invitation was imported")
	}
	staleDelete, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_invite", PriorState: refreshed.NewState, PlannedState: webhookResourceDynamic(nil), Config: webhookResourceDynamic(nil)})
	if err != nil || len(staleDelete.Diagnostics) == 0 || mock.deletes != 0 {
		t.Fatal("member invitation was cancelled")
	}
	mock.member = false
	same := map[string]any{}
	for k, v := range config {
		same[k] = v
	}
	same["id"] = "invite1"
	samePlan, err := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_invite", PriorState: refreshed.NewState, ProposedNewState: webhookResourceDynamic(same), Config: webhookResourceDynamic(config)})
	if err != nil || len(samePlan.Diagnostics) > 0 {
		t.Fatalf("import plan: %v %v", samePlan, err)
	}
	resourceType := sch.ResourceSchemas["tally_invite"].ValueType()
	importState, err := refreshed.NewState.Unmarshal(resourceType)
	if err != nil {
		t.Fatal(err)
	}
	importPlan, err := samePlan.PlannedState.Unmarshal(resourceType)
	if err != nil || !importState.Equal(importPlan) {
		t.Fatal("matching imported invitation has a plan difference")
	}
	config["workspace_ids"] = []string{"ws1", "ws2"}
	proposed := map[string]any{}
	for k, v := range config {
		proposed[k] = v
	}
	proposed["id"] = "invite1"
	plan, err = server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_invite", PriorState: read.NewState, ProposedNewState: webhookResourceDynamic(proposed), Config: webhookResourceDynamic(config)})
	if err != nil || len(plan.Diagnostics) > 0 {
		t.Fatalf("update plan: %v %v", plan, err)
	}
	if len(plan.RequiresReplace) > 0 {
		t.Fatal("invitation update requires implicit replacement")
	}
	mock.member = true
	blockedUpdate, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_invite", PriorState: read.NewState, PlannedState: plan.PlannedState, Config: webhookResourceDynamic(config)})
	if err != nil || len(blockedUpdate.Diagnostics) == 0 || mock.deletes != 0 || mock.posts != 1 {
		t.Fatal("member conflict cancelled the existing invitation")
	}
	mock.member = false
	updated, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_invite", PriorState: read.NewState, PlannedState: plan.PlannedState, Config: webhookResourceDynamic(config)})
	if err != nil || len(updated.Diagnostics) > 0 || mock.posts != 2 || mock.deletes != 1 {
		t.Fatalf("update: %v %v", updated, err)
	}
	mock.duplicateFirstAndOmitSecond = true
	ambiguous, err := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: "tally_invite", CurrentState: updated.NewState})
	if err != nil || len(ambiguous.Diagnostics) == 0 || mock.posts != 2 || mock.deletes != 1 {
		t.Fatal("duplicate workspace membership was accepted")
	}
	mock.duplicateFirstAndOmitSecond = false
	mock.hideOrganizationInvite = true
	conflict, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_invite", PriorState: webhookResourceDynamic(nil), PlannedState: plan.PlannedState, Config: webhookResourceDynamic(config)})
	if err != nil || len(conflict.Diagnostics) == 0 || mock.posts != 2 {
		t.Fatal("inconsistent invitation sources permitted a duplicate")
	}
	mock.hideOrganizationInvite = false
	savedID := mock.inviteID
	mock.inviteID = ""
	missing, err := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: "tally_invite", CurrentState: updated.NewState})
	if err != nil || len(missing.Diagnostics) == 0 || missing.NewState == nil || mock.posts != 2 {
		t.Fatalf("missing invitation was recreated or not diagnosed: %v %v", missing, err)
	}
	if isNull, e := missing.NewState.IsNull(); e != nil || isNull {
		t.Fatal("missing invitation removed state")
	}
	missingDelete, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_invite", PriorState: updated.NewState, PlannedState: webhookResourceDynamic(nil), Config: webhookResourceDynamic(nil)})
	if err != nil || len(missingDelete.Diagnostics) == 0 || mock.deletes != 1 {
		t.Fatal("missing invitation was cancelled")
	}
	missingUpdate, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_invite", PriorState: updated.NewState, PlannedState: plan.PlannedState, Config: webhookResourceDynamic(config)})
	if err != nil || len(missingUpdate.Diagnostics) == 0 || mock.posts != 2 || mock.deletes != 1 {
		t.Fatal("missing invitation was recreated")
	}
	mock.inviteID = savedID
	mock.forbidden = true
	failed, err := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: "tally_invite", CurrentState: updated.NewState})
	if err != nil || len(failed.Diagnostics) == 0 || failed.NewState == nil {
		t.Fatalf("permission failure lost state: %v %v", failed, err)
	}
	if isNull, e := failed.NewState.IsNull(); e != nil || isNull {
		t.Fatal("permission failure removed the invitation state")
	}
	beforeDelete, beforePost := mock.attempts["DELETE"], mock.attempts["POST"]
	blockedDelete, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_invite", PriorState: updated.NewState, PlannedState: webhookResourceDynamic(nil), Config: webhookResourceDynamic(nil)})
	if err != nil || len(blockedDelete.Diagnostics) == 0 || mock.attempts["DELETE"] != beforeDelete {
		t.Fatal("cancellation continued after lookup failure")
	}
	blockedChange, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_invite", PriorState: updated.NewState, PlannedState: plan.PlannedState, Config: webhookResourceDynamic(config)})
	if err != nil || len(blockedChange.Diagnostics) == 0 || mock.attempts["DELETE"] != beforeDelete || mock.attempts["POST"] != beforePost {
		t.Fatal("invitation update continued after lookup failure")
	}
	mock.forbidden = false
	mock.omitWorkspaceInvites = true
	blocked, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_invite", PriorState: updated.NewState, PlannedState: webhookResourceDynamic(nil), Config: webhookResourceDynamic(nil)})
	if err != nil || len(blocked.Diagnostics) == 0 || mock.deletes != 1 {
		t.Fatalf("ambiguous cancel was not blocked: %v %v", blocked, err)
	}
	mock.omitWorkspaceInvites = false
	deleted, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_invite", PriorState: updated.NewState, PlannedState: webhookResourceDynamic(nil), Config: webhookResourceDynamic(nil)})
	if err != nil || len(deleted.Diagnostics) > 0 || mock.deletes != 2 {
		t.Fatalf("delete: %v %v", deleted, err)
	}
	mock.losePostResponse = true
	beforePosts := mock.posts
	lost, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_invite", PriorState: webhookResourceDynamic(nil), PlannedState: plan.PlannedState, Config: webhookResourceDynamic(config)})
	if err != nil || len(lost.Diagnostics) == 0 || mock.posts != beforePosts+1 {
		t.Fatal("lost invitation response was retried")
	}
	mock.losePostResponse = false
	mock.inviteID = ""
	mock.workspaces = nil
	mock.member = true
	duplicate, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_invite", PriorState: webhookResourceDynamic(nil), PlannedState: plan.PlannedState, Config: webhookResourceDynamic(config)})
	if err != nil || len(duplicate.Diagnostics) == 0 || mock.posts != beforePosts+1 {
		t.Fatalf("member invitation was not blocked: %v %v", duplicate, err)
	}
	bad := map[string]any{"id": nil, "organization_id": "org1", "email": "a@example.invalid,b@example.invalid", "workspace_ids": []string{"ws1"}}
	before := mock.calls
	invalid, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_invite", PriorState: webhookResourceDynamic(nil), PlannedState: webhookResourceDynamic(bad), Config: webhookResourceDynamic(bad)})
	if err != nil || len(invalid.Diagnostics) == 0 || mock.calls != before {
		t.Fatal("multiple recipients were not rejected before sending")
	}
}

func inviteResourceRequestFailures(t *testing.T) {
	ctx := context.Background()
	for _, mode := range []string{"POST", "DELETE", "UPDATE_POST"} {
		for _, status := range []int{0, 429, 500} {
			t.Run(fmt.Sprintf("%s_%d", mode, status), func(t *testing.T) {
				mock := &inviteResourceTransport{}
				if mode != "POST" {
					mock.inviteID = "invite1"
					mock.email = "person@example.invalid"
					mock.workspaces = []string{"ws1"}
				}
				server := testharness.Server(mock, []func() resource.Resource{provider.NewInviteResource}, nil)
				sch, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
				if err != nil || len(sch.Diagnostics) > 0 {
					t.Fatalf("schema: %v %v", sch, err)
				}
				configured, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: webhookResourceDynamic(map[string]any{})})
				if err != nil || len(configured.Diagnostics) > 0 {
					t.Fatalf("configure: %v %v", configured, err)
				}
				config := map[string]any{"id": nil, "organization_id": "org1", "email": "person@example.invalid", "workspace_ids": []string{"ws1"}}
				prior := webhookResourceDynamic(nil)
				proposed := map[string]any{}
				for k, v := range config {
					proposed[k] = v
				}
				if mode != "POST" {
					imported, e := server.ImportResourceState(ctx, &tfprotov6.ImportResourceStateRequest{TypeName: "tally_invite", ID: "org1/invite1"})
					if e != nil || len(imported.Diagnostics) > 0 || len(imported.ImportedResources) != 1 {
						t.Fatalf("import: %v %v", imported, e)
					}
					read, e := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: "tally_invite", CurrentState: imported.ImportedResources[0].State})
					if e != nil || len(read.Diagnostics) > 0 {
						t.Fatalf("read: %v %v", read, e)
					}
					prior = read.NewState
					proposed["id"] = "invite1"
				}
				if mode == "UPDATE_POST" {
					config["workspace_ids"] = []string{"ws1", "ws2"}
					proposed["workspace_ids"] = config["workspace_ids"]
				}
				planned := webhookResourceDynamic(nil)
				requestConfig := webhookResourceDynamic(nil)
				if mode != "DELETE" {
					plan, e := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_invite", PriorState: prior, ProposedNewState: webhookResourceDynamic(proposed), Config: webhookResourceDynamic(config)})
					if e != nil || len(plan.Diagnostics) > 0 {
						t.Fatalf("plan: %v %v", plan, e)
					}
					planned = plan.PlannedState
					requestConfig = webhookResourceDynamic(config)
				}
				method := mode
				if mode == "UPDATE_POST" {
					method = "POST"
				}
				mock.faultMethod = method
				mock.faultStatus = status
				result, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_invite", PriorState: prior, PlannedState: planned, Config: requestConfig})
				if err != nil || len(result.Diagnostics) == 0 || mock.attempts[method] != 1 {
					t.Fatal("failed request was retried or not diagnosed")
				}
				if mode == "UPDATE_POST" && mock.attempts["DELETE"] != 1 {
					t.Fatal("replacement did not cancel exactly once")
				}
				if mode == "UPDATE_POST" && !strings.Contains(webhookResourceDiagnostics(result.Diagnostics), "previous invitation was cancelled") {
					t.Fatal("replacement failure omitted cancellation outcome")
				}
				if mode != "POST" {
					if result.NewState == nil {
						t.Fatal("known state was lost")
					}
					value, e := result.NewState.Unmarshal(sch.ResourceSchemas["tally_invite"].ValueType())
					if e != nil {
						t.Fatal(e)
					}
					var fields map[string]tftypes.Value
					if e = value.As(&fields); e != nil {
						t.Fatal(e)
					}
					var id string
					if e = fields["id"].As(&id); e != nil || id != "invite1" {
						t.Fatal("known ID was not retained")
					}
				}
			})
		}
	}
}

func inviteResourceCreationAmbiguity(t *testing.T) {
	ctx := context.Background()
	for _, fault := range []string{"reused_organization", "reused_workspace", "conflicting_workspace", "forbidden_after_post"} {
		t.Run(fault, func(t *testing.T) {
			mock := &inviteResourceTransport{createFault: fault}
			server := testharness.Server(mock, []func() resource.Resource{provider.NewInviteResource}, nil)
			sch, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
			if err != nil || len(sch.Diagnostics) > 0 {
				t.Fatalf("schema: %v %v", sch, err)
			}
			configured, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: webhookResourceDynamic(map[string]any{})})
			if err != nil || len(configured.Diagnostics) > 0 {
				t.Fatalf("configure: %v %v", configured, err)
			}
			config := map[string]any{"id": nil, "organization_id": "org1", "email": "person@example.invalid", "workspace_ids": []string{"ws1"}}
			result, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_invite", PriorState: webhookResourceDynamic(nil), PlannedState: webhookResourceDynamic(config), Config: webhookResourceDynamic(config)})
			if err != nil || len(result.Diagnostics) == 0 || mock.posts != 1 {
				t.Fatalf("ambiguous creation accepted or retried: %v %v", result, err)
			}
			// The sent invitation is kept without an ID, so that it is not sent again.
			typ := sch.ResourceSchemas["tally_invite"].ValueType()
			var id *string
			if e := specAttribute(t, typ, result.NewState, "id").As(&id); e != nil || id != nil {
				t.Fatalf("ambiguous invitation identity was stored: %v %v", id, e)
			}
			specInviteRefused(t, server, typ, mock, result.NewState)
		})
	}
}

func inviteResourceDeleteFailure(t *testing.T) {
	ctx := context.Background()
	for _, failure := range []string{"forbidden", "malformed", "remaining_organization", "remaining_workspace"} {
		t.Run(failure, func(t *testing.T) {
			mock := &inviteResourceTransport{inviteID: "invite1", email: "person@example.invalid", workspaces: []string{"ws1"}, afterDelete: failure}
			server := testharness.Server(mock, []func() resource.Resource{provider.NewInviteResource}, nil)
			sch, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
			if err != nil || len(sch.Diagnostics) > 0 {
				t.Fatalf("schema: %v %v", sch, err)
			}
			configured, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: webhookResourceDynamic(map[string]any{})})
			if err != nil || len(configured.Diagnostics) > 0 {
				t.Fatalf("configure: %v %v", configured, err)
			}
			imported, err := server.ImportResourceState(ctx, &tfprotov6.ImportResourceStateRequest{TypeName: "tally_invite", ID: "org1/invite1"})
			if err != nil || len(imported.Diagnostics) > 0 || len(imported.ImportedResources) != 1 {
				t.Fatalf("import: %v %v", imported, err)
			}
			read, err := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: "tally_invite", CurrentState: imported.ImportedResources[0].State})
			if err != nil || len(read.Diagnostics) > 0 {
				t.Fatalf("read: %v %v", read, err)
			}
			result, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_invite", PriorState: read.NewState, PlannedState: webhookResourceDynamic(nil), Config: webhookResourceDynamic(nil)})
			if err != nil || len(result.Diagnostics) == 0 || result.NewState == nil || mock.deletes != 1 {
				t.Fatalf("delete failure: %v %v", result, err)
			}
			if isNull, e := result.NewState.IsNull(); e != nil || isNull {
				t.Fatal("state was removed after unconfirmed cancellation")
			}
			value, e := result.NewState.Unmarshal(sch.ResourceSchemas["tally_invite"].ValueType())
			if e != nil {
				t.Fatal(e)
			}
			var fields map[string]tftypes.Value
			if e = value.As(&fields); e != nil {
				t.Fatal(e)
			}
			var id string
			if e = fields["id"].As(&id); e != nil || id != "invite1" {
				t.Fatal("known ID was not retained")
			}
			mock.forbidden = false
			mock.afterDelete = ""
			retry, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_invite", PriorState: result.NewState, PlannedState: webhookResourceDynamic(nil), Config: webhookResourceDynamic(nil)})
			if err != nil || len(retry.Diagnostics) == 0 || mock.deletes != 1 {
				t.Fatal("unverified cancellation was retried")
			}
		})
	}
}

func inviteResourceSequences(t *testing.T) {
	ctx := context.Background()
	for sequence := 0; sequence < 625; sequence++ {
		mock := &inviteResourceTransport{}
		server := testharness.Server(mock, []func() resource.Resource{provider.NewInviteResource}, nil)
		sch, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
		if err != nil || len(sch.Diagnostics) > 0 {
			t.Fatalf("sequence %d schema: %v", sequence, err)
		}
		configured, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: webhookResourceDynamic(map[string]any{})})
		if err != nil || len(configured.Diagnostics) > 0 {
			t.Fatalf("sequence %d configure: %v", sequence, err)
		}
		var state *tfprotov6.DynamicValue
		managed, both := false, false
		posts, deletes, digits := 0, 0, sequence
		expectedID := func() string {
			if posts == 1 {
				return "invite1"
			}
			return "invite2"
		}
		config := map[string]any{"id": nil, "organization_id": "org1", "email": "person@example.invalid", "workspace_ids": []string{"ws1"}}
		for step := 0; step < 4; step++ {
			action := digits % 5
			digits /= 5
			switch action {
			case 0:
				if managed {
					continue
				}
				config["id"] = nil
				config["workspace_ids"] = []string{"ws1"}
				both = false
				plan, e := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_invite", PriorState: webhookResourceDynamic(nil), ProposedNewState: webhookResourceDynamic(config), Config: webhookResourceDynamic(config)})
				if e != nil || len(plan.Diagnostics) > 0 {
					t.Fatalf("sequence %d create plan: %v %v", sequence, plan, e)
				}
				result, e := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_invite", PriorState: webhookResourceDynamic(nil), PlannedState: plan.PlannedState, Config: webhookResourceDynamic(config)})
				if e != nil || len(result.Diagnostics) > 0 {
					t.Fatalf("sequence %d create: %s %v", sequence, webhookResourceDiagnostics(result.Diagnostics), e)
				}
				state = result.NewState
				managed = true
				posts++
			case 1:
				if !managed {
					continue
				}
				result, e := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: "tally_invite", CurrentState: state})
				if e != nil || len(result.Diagnostics) > 0 {
					t.Fatalf("sequence %d read: %v %v", sequence, result, e)
				}
				state = result.NewState
			case 2:
				if !managed {
					continue
				}
				both = !both
				if both {
					config["workspace_ids"] = []string{"ws1", "ws2"}
				} else {
					config["workspace_ids"] = []string{"ws1"}
				}
				proposed := map[string]any{}
				for k, v := range config {
					proposed[k] = v
				}
				proposed["id"] = expectedID()
				plan, e := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_invite", PriorState: state, ProposedNewState: webhookResourceDynamic(proposed), Config: webhookResourceDynamic(config)})
				if e != nil || len(plan.Diagnostics) > 0 {
					t.Fatalf("sequence %d update plan: %v %v", sequence, plan, e)
				}
				result, e := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_invite", PriorState: state, PlannedState: plan.PlannedState, Config: webhookResourceDynamic(config)})
				if e != nil || len(result.Diagnostics) > 0 {
					t.Fatalf("sequence %d update: %s %v", sequence, webhookResourceDiagnostics(result.Diagnostics), e)
				}
				state = result.NewState
				posts++
				deletes++
			case 3:
				if !managed {
					continue
				}
				result, e := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_invite", PriorState: state, PlannedState: webhookResourceDynamic(nil), Config: webhookResourceDynamic(nil)})
				if e != nil || len(result.Diagnostics) > 0 {
					t.Fatalf("sequence %d delete: %v %v", sequence, result, e)
				}
				state = nil
				managed = false
				deletes++
			case 4:
				id := "invite1"
				if managed {
					id = expectedID()
				}
				result, e := server.ImportResourceState(ctx, &tfprotov6.ImportResourceStateRequest{TypeName: "tally_invite", ID: "org1/" + id})
				if e != nil || len(result.Diagnostics) > 0 || len(result.ImportedResources) != 1 {
					t.Fatalf("sequence %d import: %v %v", sequence, result, e)
				}
				read, e := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: "tally_invite", CurrentState: result.ImportedResources[0].State})
				if e != nil {
					t.Fatal(e)
				}
				if !managed {
					if len(read.Diagnostics) == 0 {
						t.Fatalf("sequence %d imported missing invitation", sequence)
					}
					continue
				}
				if len(read.Diagnostics) > 0 {
					t.Fatalf("sequence %d import read: %s", sequence, webhookResourceDiagnostics(read.Diagnostics))
				}
				state = read.NewState
			}
			if (mock.inviteID != "") != managed || mock.posts != posts || mock.deletes != deletes || (managed && (mock.inviteID != expectedID() || (len(mock.workspaces) == 2) != both)) {
				t.Fatalf("sequence %d step %d diverged from model", sequence, step)
			}
			if managed {
				value, e := state.Unmarshal(sch.ResourceSchemas["tally_invite"].ValueType())
				if e != nil {
					t.Fatal(e)
				}
				var fields map[string]tftypes.Value
				if e = value.As(&fields); e != nil {
					t.Fatal(e)
				}
				var id string
				if e = fields["id"].As(&id); e != nil || id != expectedID() {
					t.Fatalf("sequence %d wrong state identity", sequence)
				}
				var email string
				if e = fields["email"].As(&email); e != nil || email != "person@example.invalid" {
					t.Fatalf("sequence %d wrong state email", sequence)
				}
				var workspaceValues []tftypes.Value
				if e = fields["workspace_ids"].As(&workspaceValues); e != nil {
					t.Fatal(e)
				}
				want := map[string]bool{"ws1": true}
				if both {
					want["ws2"] = true
				}
				if len(workspaceValues) != len(want) {
					t.Fatalf("sequence %d wrong workspace count", sequence)
				}
				for _, value := range workspaceValues {
					var workspace string
					if e = value.As(&workspace); e != nil || !want[workspace] {
						t.Fatalf("sequence %d wrong workspace", sequence)
					}
					delete(want, workspace)
				}
			}
		}
	}
}
