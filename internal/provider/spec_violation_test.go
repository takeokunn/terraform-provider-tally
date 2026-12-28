package provider_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/takeokunn/terraform-provider-tally/internal/provider"
	"github.com/takeokunn/terraform-provider-tally/internal/testharness"
)

const (
	specHidden = `{"uuid":"33333333-3333-4333-8333-333333333333","type":"HIDDEN_FIELDS","groupUuid":"33333333-3333-4333-8333-333333333333","groupType":"HIDDEN_FIELDS","payload":{"hiddenFields":[{"uuid":"55555555-5555-4555-8555-555555555555","name":"source"}]}}`
	specCalc   = `{"uuid":"66666666-6666-4666-8666-666666666666","type":"CALCULATED_FIELDS","groupUuid":"66666666-6666-4666-8666-666666666666","groupType":"CALCULATED_FIELDS","payload":{"calculatedFields":[{"uuid":"77777777-7777-4777-8777-777777777777","name":"score","type":"NUMBER","value":0}]}}`
)

func specLogic(hiddenGroup, action string) string {
	return `{"uuid":"88888888-8888-4888-8888-888888888888","type":"CONDITIONAL_LOGIC","groupUuid":"88888888-8888-4888-8888-888888888888","groupType":"CONDITIONAL_LOGIC","payload":{"updateUuid":null,"logicalOperator":"AND","conditionals":[{"uuid":"99999999-9999-4999-8999-999999999999","type":"SINGLE","payload":{"field":{"uuid":"55555555-5555-4555-8555-555555555555","type":"HIDDEN_FIELD","questionType":"HIDDEN_FIELDS","blockGroupUuid":"` + hiddenGroup + `","title":"source"},"comparison":"IS_EMPTY"}}],"actions":[{"uuid":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",` + action + `}]}}`
}

// specBlockLogic conditions on a top-level block, so it does not depend on payload field references.
func specBlockLogic(action string) string {
	return strings.Replace(specLogic("", action), `"uuid":"55555555-5555-4555-8555-555555555555","type":"HIDDEN_FIELD","questionType":"HIDDEN_FIELDS","blockGroupUuid":""`, `"uuid":"22222222-2222-4222-8222-222222222222","type":"INPUT_FIELD","questionType":"INPUT_TEXT","blockGroupUuid":"22222222-2222-4222-8222-222222222222"`, 1)
}

func specBlocks(extra ...string) string {
	return "[" + strings.Join(append([]string{formResourceTestTitle, formResourceTestText}, extra...), ",") + "]"
}

const specCalculate = `"type":"CALCULATE","payload":{"calculate":{"field":{"uuid":"77777777-7777-4777-8777-777777777777","type":"CALCULATED_FIELD","questionType":"CALCULATED_FIELDS","blockGroupUuid":"66666666-6666-4666-8666-666666666666","title":"score","calculatedFieldType":"NUMBER"},"operator":"ADDITION","value":1}}`

func specImport(t *testing.T, blocks string) (*formResourceTestAPI, *formResourceTestProtocol) {
	t.Helper()
	api := &formResourceTestAPI{exists: true, status: "DRAFT", name: "Example"}
	if err := json.Unmarshal([]byte(blocks), &api.blocks); err != nil {
		t.Fatal(err)
	}
	p := formResourceTestNew(t, api)
	if d := p.importID("form1"); formResourceTestHasErrors(d) {
		t.Fatalf("import: %v", d)
	}
	return api, p
}

func TestSpecFormPayloadFieldReferences(t *testing.T) {
	blocks := specBlocks(specHidden, specCalc, specLogic("33333333-3333-4333-8333-333333333333", specCalculate))
	_, p := specImport(t, blocks)
	if d := p.read(); formResourceTestHasErrors(d) {
		t.Fatalf("read: %v", formResourceTestDiagnosticText(d))
	}
	p.delete()
	wrongGroup := specBlocks(specHidden, specCalc, specLogic("66666666-6666-4666-8666-666666666666", specCalculate))
	created := formResourceTestNew(t, &formResourceTestAPI{})
	if plan := created.plan(wrongGroup, "DRAFT", nil, nil); !formResourceTestHasErrors(plan.Diagnostics) {
		t.Fatal("a hidden field with another block's group was accepted")
	}
}

func TestSpecFormActionTargets(t *testing.T) {
	const missing = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	for _, action := range []string{
		`"type":"SHOW_BLOCKS","payload":{"showBlocks":["` + missing + `"]}`,
		`"type":"HIDE_BLOCKS","payload":{"hideBlocks":["` + missing + `"]}`,
		`"type":"REQUIRE_ANSWER","payload":{"requireAnswer":"` + missing + `"}`,
		`"type":"JUMP_TO_PAGE","payload":{"jumpToPage":"` + missing + `"}`,
		`"type":"JUMP_TO_PAGE","payload":{"jumpToPage":"22222222-2222-4222-8222-222222222222"}`,
		`"type":"JUMP_TO_PAGE","payload":{"jumpToPage":"not-a-page"}`,
		`"type":"JUMP_TO_PAGE","payload":{"jumpToPage":""}`,
	} {
		t.Run(action, func(t *testing.T) {
			blocks := specBlocks(specBlockLogic(action))
			created := formResourceTestNew(t, &formResourceTestAPI{})
			if plan := created.plan(blocks, "DRAFT", nil, nil); !formResourceTestHasErrors(plan.Diagnostics) {
				t.Fatal("a missing target was accepted")
			}
			// An existing form with a stale target stays readable, plannable without change, and removable.
			_, p := specImport(t, blocks)
			if d := p.read(); formResourceTestHasErrors(d) {
				t.Fatalf("read: %v", formResourceTestDiagnosticText(d))
			}
			if plan := p.plan(blocks, "DRAFT", nil, nil); formResourceTestHasErrors(plan.Diagnostics) {
				t.Fatalf("plan: %v", formResourceTestDiagnosticText(plan.Diagnostics))
			}
			p.delete()
		})
	}
	const pageBreak = `{"uuid":"cccccccc-cccc-4ccc-8ccc-cccccccccccc","type":"PAGE_BREAK","groupUuid":"dddddddd-dddd-4ddd-8ddd-dddddddddddd","groupType":"PAGE_BREAK","payload":{}}`
	for _, action := range []string{
		`"type":"SHOW_BLOCKS","payload":{"showBlocks":["22222222-2222-4222-8222-222222222222"]}`,
		`"type":"HIDE_BLOCKS","payload":{"hideBlocks":["22222222-2222-4222-8222-222222222222"]}`,
		`"type":"REQUIRE_ANSWER","payload":{"requireAnswer":"22222222-2222-4222-8222-222222222222"}`,
		`"type":"JUMP_TO_PAGE","payload":{"jumpToPage":"cccccccc-cccc-4ccc-8ccc-cccccccccccc"}`,
		`"type":"JUMP_TO_PAGE","payload":{"jumpToPage":"dddddddd-dddd-4ddd-8ddd-dddddddddddd"}`,
		`"type":"JUMP_TO_PAGE","payload":{"jumpToPage":2}`,
	} {
		valid := specBlocks(pageBreak, specBlockLogic(action))
		if plan := formResourceTestNew(t, &formResourceTestAPI{}).plan(valid, "DRAFT", nil, nil); formResourceTestHasErrors(plan.Diagnostics) {
			t.Fatalf("plan %s: %v", action, formResourceTestDiagnosticText(plan.Diagnostics))
		}
	}
}

func TestSpecFormLogicUpdateReference(t *testing.T) {
	const action = `"type":"SHOW_BLOCKS","payload":{"showBlocks":["22222222-2222-4222-8222-222222222222"]}`
	for _, tc := range []struct {
		reference string
		accepted  bool
	}{
		{"88888888-8888-4888-8888-888888888888", true},
		{"bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", false},
	} {
		blocks := specBlocks(strings.Replace(specBlockLogic(action), `"updateUuid":null`, `"updateUuid":"`+tc.reference+`"`, 1))
		plan := formResourceTestNew(t, &formResourceTestAPI{}).plan(blocks, "DRAFT", nil, nil)
		if formResourceTestHasErrors(plan.Diagnostics) == tc.accepted {
			t.Fatalf("updateUuid %s: %v", tc.reference, formResourceTestDiagnosticText(plan.Diagnostics))
		}
	}
}

func TestSpecFormExternalRenameIsDrift(t *testing.T) {
	api := &formResourceTestAPI{}
	p := formResourceTestNew(t, api)
	p.apply(specBlocks(), "DRAFT")
	api.name = "Renamed outside"
	if d := p.read(); formResourceTestHasErrors(d) || p.field("name") != "Renamed outside" {
		t.Fatalf("read: %v", formResourceTestDiagnosticText(d))
	}
	result := formResourceTestApplyChange(t, p, formResourceTestChange{})
	if formResourceTestHasErrors(result.Diagnostics) || api.name != "Example" || p.field("name") != "Example" {
		t.Fatalf("rename back: name=%q %v", api.name, formResourceTestDiagnosticText(result.Diagnostics))
	}
	api.name = "Renamed again"
	if d := p.read(); formResourceTestHasErrors(d) {
		t.Fatalf("read: %v", formResourceTestDiagnosticText(d))
	}
	p.delete()
}

func TestSpecFormOmittedBlocksStayUnknownOnUpdate(t *testing.T) {
	api := &formResourceTestAPI{}
	p := formResourceTestNew(t, api)
	p.apply(specBlocks(), "DRAFT")
	api.rewriteTextOnPatch = true
	plan, config := formResourceTestPlanChange(t, p, formResourceTestChange{omitBlocks: true, status: "PUBLISHED"})
	if formResourceTestHasErrors(plan.Diagnostics) {
		t.Fatalf("plan: %v", formResourceTestDiagnosticText(plan.Diagnostics))
	}
	result, err := p.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, PlannedState: plan.PlannedState, Config: config, PlannedPrivate: plan.PlannedPrivate})
	if err != nil || formResourceTestHasErrors(result.Diagnostics) {
		t.Fatalf("apply: %v %v", err, result.Diagnostics)
	}
	planned := specAttribute(t, p.typ, plan.PlannedState, "blocks_json")
	applied := specAttribute(t, p.typ, result.NewState, "blocks_json")
	if planned.IsKnown() && !planned.Equal(applied) {
		t.Fatalf("inconsistent result: planned %v, applied %v", planned, applied)
	}
}

func TestSpecFormDeletionIsConfirmed(t *testing.T) {
	api := &formResourceTestAPI{keepOnDelete: true}
	p := formResourceTestNew(t, api)
	p.apply(specBlocks(), "DRAFT")
	result, err := p.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, PlannedState: p.null(), Config: p.null()})
	if err != nil || !formResourceTestHasErrors(result.Diagnostics) || !p.hasID(result.NewState) {
		t.Fatalf("unconfirmed deletion accepted: %v %v", err, result.Diagnostics)
	}
}

func specAttribute(t *testing.T, typ tftypes.Type, d *tfprotov6.DynamicValue, name string) tftypes.Value {
	t.Helper()
	value, err := d.Unmarshal(typ)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]tftypes.Value
	if err := value.As(&fields); err != nil {
		t.Fatal(err)
	}
	return fields[name]
}

// The read after a write records a missing key, so a plan without a refresh refuses too.
func TestSpecWebhookSubscriberMissingAfterWrite(t *testing.T) {
	for _, operation := range []string{"create", "update"} {
		t.Run(operation, func(t *testing.T) {
			url, writes := "https://example.invalid/hook", 0
			srv := testharness.Server(formDataSourceTransport(func(r *http.Request) (*http.Response, error) {
				status, body := 200, `{"webhooks":[{"id":"h","formId":"form","url":"`+url+`","eventTypes":["FORM_RESPONSE"],"isEnabled":true,"httpHeaders":[]}],"page":1,"limit":50,"totalCount":1,"hasMore":false}`
				if r.Method != http.MethodGet {
					writes++
					var sent struct {
						URL string `json:"url"`
					}
					if err := json.NewDecoder(r.Body).Decode(&sent); err != nil {
						return nil, err
					}
					url = sent.URL
					status, body = 204, ""
					if r.Method == http.MethodPost {
						status, body = 201, `{"id":"h"}`
					}
				}
				return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
			}), []func() resource.Resource{provider.NewWebhookResource}, nil)
			typ := specResourceType(t, srv, "tally_webhook")
			events := []tftypes.Value{tftypes.NewValue(tftypes.String, "FORM_RESPONSE")}
			config := map[string]any{"form_id": "form", "url": url, "enabled": true, "event_types": events}
			state := map[string]any{"id": "h", "form_id": "form", "url": url, "enabled": true, "event_types": events}

			prior, proposed := specValue(t, typ, nil), specValue(t, typ, config)
			if operation == "update" {
				prior = specValue(t, typ, state)
				config["url"], state["url"] = url+"/changed", url+"/changed"
				proposed = specValue(t, typ, state)
			}
			plan, err := srv.PlanResourceChange(context.Background(), &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_webhook", PriorState: prior, ProposedNewState: proposed, Config: specValue(t, typ, config)})
			if err != nil || len(plan.Diagnostics) != 0 {
				t.Fatalf("plan: %v %v", formResourceTestDiagnosticText(plan.Diagnostics), err)
			}
			applied, err := srv.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_webhook", PriorState: prior, PlannedState: plan.PlannedState, Config: specValue(t, typ, config), PlannedPrivate: plan.PlannedPrivate})
			if err != nil || len(applied.Diagnostics) != 0 || writes != 1 {
				t.Fatalf("apply: writes=%d %v %v", writes, formResourceTestDiagnosticText(applied.Diagnostics), err)
			}

			config["external_subscriber"], state["external_subscriber"] = "s", "s"
			replan, err := srv.PlanResourceChange(context.Background(), &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_webhook", PriorState: applied.NewState, ProposedNewState: specValue(t, typ, state), Config: specValue(t, typ, config), PriorPrivate: applied.Private})
			if err != nil {
				t.Fatal(err)
			}
			if text := formResourceTestDiagnosticText(replan.Diagnostics); !strings.Contains(text, "Unable to verify webhook") || writes != 1 {
				t.Fatalf("writes=%d diagnostics=%v", writes, text)
			}
		})
	}
}

// specValue builds an object of typ; attributes that are not named are null.
func specValue(t *testing.T, typ tftypes.Type, set map[string]any) *tfprotov6.DynamicValue {
	t.Helper()
	var value tftypes.Value
	if set == nil {
		value = tftypes.NewValue(typ, nil)
	} else {
		fields := map[string]tftypes.Value{}
		for name, attribute := range typ.(tftypes.Object).AttributeTypes {
			fields[name] = tftypes.NewValue(attribute, set[name])
		}
		value = tftypes.NewValue(typ, fields)
	}
	d, err := tfprotov6.NewDynamicValue(typ, value)
	if err != nil {
		t.Fatal(err)
	}
	return &d
}

func specFolderState(t *testing.T, typ tftypes.Type, workspace string, name any) *tfprotov6.DynamicValue {
	return specValue(t, typ, map[string]any{"id": "f", "workspace_id": workspace, "name": name})
}

func TestSpecFolderMovedWithParent(t *testing.T) {
	ctx := context.Background()
	for _, missingSource := range []bool{false, true} {
		m := &workspaceFolderTransport{folder: true, exists: true, name: "child", location: "x", missingSource: missingSource}
		srv, typ, kind := workspaceFolderSetup(t, m)
		read, err := srv.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: kind, CurrentState: specFolderState(t, typ, "w", "child")})
		if err != nil || len(read.Diagnostics) != 0 {
			t.Fatalf("missingSource=%v read: %v %v", missingSource, read.Diagnostics, err)
		}
		var workspace string
		if err := specAttribute(t, typ, read.NewState, "workspace_id").As(&workspace); err != nil || workspace != "x" {
			t.Fatalf("workspace_id=%q %v", workspace, err)
		}
	}
	// Applying the parent and the child together leaves the child's state one refresh behind.
	m := &workspaceFolderTransport{folder: true, exists: true, name: "child", location: "x"}
	srv, typ, kind := workspaceFolderSetup(t, m)
	planned := specFolderState(t, typ, "x", "child")
	applied, err := srv.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: kind, PriorState: specFolderState(t, typ, "w", "child"), PlannedState: planned, Config: planned})
	if err != nil || len(applied.Diagnostics) != 0 || m.patchBody["workspaceId"] != nil {
		t.Fatalf("update after parent move: %v %v %v", applied.Diagnostics, err, m.patchBody)
	}
	for _, tc := range []struct {
		name  string
		m     *workspaceFolderTransport
		state any
	}{
		{"other workspace forbidden", &workspaceFolderTransport{folder: true, exists: true, name: "child", location: "x", denyOtherList: true}, "child"},
		{"nowhere", &workspaceFolderTransport{folder: true, name: "child"}, "child"},
		{"import with another parent", &workspaceFolderTransport{folder: true, exists: true, name: "child", location: "x"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, typ, kind := workspaceFolderSetup(t, tc.m)
			read, err := srv.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: kind, CurrentState: specFolderState(t, typ, "w", tc.state)})
			if err != nil || len(read.Diagnostics) == 0 || read.NewState == nil || specAttribute(t, typ, read.NewState, "id").IsNull() {
				t.Fatalf("state must be kept with a diagnostic: %v %v", read, err)
			}
		})
	}
}

func TestSpecFolderPermissionIsNotState(t *testing.T) {
	m := &workspaceFolderTransport{folder: true, exists: true, name: "initial"}
	srv, _, kind := workspaceFolderSetup(t, m)
	schemas, err := srv.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, attribute := range schemas.ResourceSchemas[kind].Block.Attributes {
		if attribute.Name == "allow_children_move" {
			if !attribute.WriteOnly {
				t.Fatal("allow_children_move is stored, so a configured value differs from an import")
			}
			return
		}
	}
	t.Fatal("allow_children_move is missing")
}

func TestSpecContainerDeletionIsConfirmed(t *testing.T) {
	for _, folder := range []bool{false, true} {
		m := &workspaceFolderTransport{folder: folder, exists: true, name: "initial", ignoreDelete: true}
		srv, typ, kind := workspaceFolderSetup(t, m)
		id := "w"
		if folder {
			id = "f"
		}
		state := workspaceFolderValue(t, typ, folder, id, "initial")
		null := workspaceFolderValue(t, typ, folder, nil, nil)
		result, err := srv.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{TypeName: kind, PriorState: state, PlannedState: null, Config: null})
		if err != nil || len(result.Diagnostics) == 0 {
			t.Fatalf("folder=%v unconfirmed deletion accepted: %v %v", folder, result.Diagnostics, err)
		}
		deletes := 0
		for _, call := range m.requests {
			if strings.HasPrefix(call, "DELETE ") {
				deletes++
			}
		}
		if deletes != 1 {
			t.Fatalf("folder=%v deletes=%d", folder, deletes)
		}
	}
}

func TestSpecInviteReplacementConfirmsCancellation(t *testing.T) {
	m := &inviteResourceTransport{inviteID: "invite1", email: "person@example.invalid", workspaces: []string{"ws1"}, afterDelete: "remaining_organization"}
	srv := testharness.Server(m, []func() resource.Resource{provider.NewInviteResource}, nil)
	typ := specResourceType(t, srv, "tally_invite")
	value := func(email string, id any) *tfprotov6.DynamicValue {
		return specValue(t, typ, map[string]any{"id": id, "organization_id": "org1", "email": email, "workspace_ids": []tftypes.Value{tftypes.NewValue(tftypes.String, "ws1")}})
	}
	planned := value("next@example.invalid", tftypes.UnknownValue)
	result, err := srv.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_invite", PriorState: value("person@example.invalid", "invite1"), PlannedState: planned, Config: value("next@example.invalid", nil)})
	if err != nil || len(result.Diagnostics) == 0 || m.posts != 0 || m.deletes != 1 {
		t.Fatalf("posts=%d deletes=%d diagnostics=%v %v", m.posts, m.deletes, result.Diagnostics, err)
	}
	if detail := result.Diagnostics[0].Detail; !strings.Contains(detail, "state rm") {
		t.Fatalf("no next step: %s", detail)
	}
}

// A uniquely listed new invitation is kept even when the checks after it fail.
func TestSpecInviteUnverifiedCreationKeepsID(t *testing.T) {
	for _, fault := range []string{"wrong_workspaces", "workspaces_forbidden_after_post", "moved_organization", "moved_workspace", "moved_both"} {
		for _, replace := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s_replace_%t", fault, replace), func(t *testing.T) {
				m := &inviteResourceTransport{createFault: fault}
				prior, wantID, next := any(nil), "invite1", "terraform state rm"
				if replace {
					// The mock numbers a second POST invite2.
					m.inviteID, m.email, m.workspaces, m.posts = "invite1", "person@example.invalid", []string{"ws1"}, 1
					prior, wantID, next = "invite1", "invite2", "tally_invites"
				}
				srv := testharness.Server(m, []func() resource.Resource{provider.NewInviteResource}, nil)
				typ := specResourceType(t, srv, "tally_invite")
				value := func(email string, id any) *tfprotov6.DynamicValue {
					return specValue(t, typ, map[string]any{"id": id, "organization_id": "org1", "email": email, "workspace_ids": []tftypes.Value{tftypes.NewValue(tftypes.String, "ws1")}})
				}
				priorState := specValue(t, typ, nil)
				if prior != nil {
					priorState = value("person@example.invalid", prior)
				}
				posts := m.posts
				result, err := srv.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_invite", PriorState: priorState, PlannedState: value("next@example.invalid", tftypes.UnknownValue), Config: value("next@example.invalid", nil)})
				if err != nil || len(result.Diagnostics) == 0 || m.posts != posts+1 {
					t.Fatalf("posts=%d diagnostics=%v %v", m.posts, result.Diagnostics, err)
				}
				if detail := formResourceTestDiagnosticText(result.Diagnostics); !strings.Contains(detail, next) {
					t.Fatalf("no next step: %s", detail)
				}
				state, err := result.NewState.Unmarshal(typ)
				if err != nil {
					t.Fatal(err)
				}
				var fields map[string]tftypes.Value
				var id string
				if state.IsNull() || state.As(&fields) != nil || fields["id"].As(&id) != nil || id != wantID {
					t.Fatalf("known ID was not retained: %v", state)
				}
				specInviteRefused(t, srv, typ, m, result.NewState)
			})
		}
	}
}

// The invitation was sent but cannot be identified, so it is kept without an ID.
func TestSpecInviteUnidentifiedCreationIsNotResent(t *testing.T) {
	for _, tc := range []struct {
		name, fault     string
		hidden, replace bool
	}{
		{name: "hidden_from_both_lists", hidden: true},
		{name: "hidden_from_both_lists_replace", hidden: true, replace: true},
		{name: "reused_organization", fault: "reused_organization"},
		{name: "reused_workspace", fault: "reused_workspace"},
		{name: "conflicting_workspace", fault: "conflicting_workspace"},
		{name: "conflicting_workspace_replace", fault: "conflicting_workspace", replace: true},
		{name: "forbidden_after_post", fault: "forbidden_after_post"},
		{name: "forbidden_after_post_replace", fault: "forbidden_after_post", replace: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &inviteResourceTransport{createFault: tc.fault, hideAfterPost: tc.hidden}
			prior := any(nil)
			if tc.replace {
				m.inviteID, m.email, m.workspaces, m.posts = "invite1", "person@example.invalid", []string{"ws1"}, 1
				prior = "invite1"
			}
			srv := testharness.Server(m, []func() resource.Resource{provider.NewInviteResource}, nil)
			typ := specResourceType(t, srv, "tally_invite")
			value := func(email string, id any) *tfprotov6.DynamicValue {
				return specValue(t, typ, map[string]any{"id": id, "organization_id": "org1", "email": email, "workspace_ids": []tftypes.Value{tftypes.NewValue(tftypes.String, "ws1")}})
			}
			priorState := specValue(t, typ, nil)
			if prior != nil {
				priorState = value("person@example.invalid", prior)
			}
			posts := m.posts
			result, err := srv.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_invite", PriorState: priorState, PlannedState: value("next@example.invalid", tftypes.UnknownValue), Config: value("next@example.invalid", nil)})
			if err != nil || len(result.Diagnostics) == 0 || m.posts != posts+1 {
				t.Fatalf("posts=%d diagnostics=%v %v", m.posts, result.Diagnostics, err)
			}
			if detail := formResourceTestDiagnosticText(result.Diagnostics); !strings.Contains(detail, "terraform state rm") || strings.Contains(detail, "untaint") || strings.Contains(detail, "replaces it") {
				t.Fatalf("recovery steps: %s", detail)
			}
			var id *string
			if err := specAttribute(t, typ, result.NewState, "id").As(&id); err != nil || id != nil {
				t.Fatalf("unidentified invitation has an ID: %v %v", id, err)
			}
			specInviteRefused(t, srv, typ, m, result.NewState)
		})
	}
}

// specInviteRefused checks that a marked state is refused without any request.
func specInviteRefused(t *testing.T, srv tfprotov6.ProviderServer, typ tftypes.Type, m *inviteResourceTransport, state *tfprotov6.DynamicValue) {
	t.Helper()
	ctx := context.Background()
	var marked bool
	if err := specAttribute(t, typ, state, "creation_unverified").As(&marked); err != nil || !marked {
		t.Fatalf("unverified creation is not marked: %v %v", marked, err)
	}
	calls, posts := m.calls, m.posts
	none := specValue(t, typ, nil)
	read, err := srv.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: "tally_invite", CurrentState: state})
	if err != nil || len(read.Diagnostics) == 0 {
		t.Fatalf("read was not refused: %v", err)
	}
	updated, err := srv.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_invite", PriorState: state, PlannedState: state, Config: state})
	if err != nil || len(updated.Diagnostics) == 0 {
		t.Fatalf("update was not refused: %v", err)
	}
	deleted, err := srv.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_invite", PriorState: state, PlannedState: none, Config: none})
	if err != nil || len(deleted.Diagnostics) == 0 {
		t.Fatalf("delete was not refused: %v", err)
	}
	if m.calls != calls || m.posts != posts {
		t.Fatalf("requests after refusal: calls %d, posts %d", m.calls-calls, m.posts-posts)
	}
}

func specResourceType(t *testing.T, srv tfprotov6.ProviderServer, name string) tftypes.Type {
	t.Helper()
	ctx := context.Background()
	schemas, err := srv.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	config := specValue(t, schemas.Provider.ValueType(), map[string]any{})
	if configured, err := srv.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: config}); err != nil || len(configured.Diagnostics) != 0 {
		t.Fatalf("configure: %v %v", configured, err)
	}
	return schemas.ResourceSchemas[name].ValueType()
}

func TestSpecCreationDiagnosticsGiveNextSteps(t *testing.T) {
	events := []tftypes.Value{tftypes.NewValue(tftypes.String, "FORM_RESPONSE")}
	webhook := map[string]any{"id": tftypes.UnknownValue, "form_id": "form", "url": "https://example.invalid/hook", "event_types": events, "enabled": true}
	folder := map[string]any{"id": tftypes.UnknownValue, "workspace_id": "w", "name": "folder"}
	workspace := map[string]any{"id": tftypes.UnknownValue, "name": "space"}
	for _, tc := range []struct {
		name, kind, posted, want string
		status                   int
		values                   map[string]any
	}{
		{"webhook unverified", "tally_webhook", `{"id":"h"}`, "terraform state rm", 201, webhook},
		{"webhook unknown", "tally_webhook", `{}`, "import", 500, webhook},
		{"folder unverified", "tally_folder", `{"id":"f"}`, "terraform state rm", 201, folder},
		{"folder unknown", "tally_folder", `{}`, "import", 500, folder},
		{"workspace unverified", "tally_workspace", `{"id":"w","name":"other"}`, "terraform state rm", 201, workspace},
		{"workspace unknown", "tally_workspace", `{}`, "import", 500, workspace},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := testharness.Server(formDataSourceTransport(func(r *http.Request) (*http.Response, error) {
				status, body := 200, `[]`
				switch {
				case r.Method == "POST":
					status, body = tc.status, tc.posted
				case r.URL.Path == "/webhooks":
					body = `{"webhooks":[],"page":1,"limit":50,"totalCount":0,"hasMore":false}`
				case r.URL.Path == "/workspaces/w":
					body = `{"id":"w","name":"container"}`
				}
				return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
			}), []func() resource.Resource{provider.NewWebhookResource, provider.NewFolderResource, provider.NewWorkspaceResource}, nil)
			typ := specResourceType(t, srv, tc.kind)
			planned := specValue(t, typ, tc.values)
			configured := map[string]any{}
			for name, value := range tc.values {
				if name != "id" {
					configured[name] = value
				}
			}
			result, err := srv.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{TypeName: tc.kind, PriorState: specValue(t, typ, nil), PlannedState: planned, Config: specValue(t, typ, configured)})
			if err != nil || !strings.Contains(formResourceTestDiagnosticText(result.Diagnostics), tc.want) {
				t.Fatalf("diagnostics=%v %v", formResourceTestDiagnosticText(result.Diagnostics), err)
			}
			if tc.status != 201 {
				return
			}
			var marked bool
			var id string
			if err := specAttribute(t, typ, result.NewState, "creation_unverified").As(&marked); err != nil || !marked {
				t.Fatalf("unverified creation is not marked: %v %v", marked, err)
			}
			if err := specAttribute(t, typ, result.NewState, "id").As(&id); err != nil || id == "" {
				t.Fatalf("known ID was not retained: %q %v", id, err)
			}
		})
	}
	t.Run("invite", func(t *testing.T) {
		m := &inviteResourceTransport{createFault: "wrong_workspaces"}
		srv := testharness.Server(m, []func() resource.Resource{provider.NewInviteResource}, nil)
		typ := specResourceType(t, srv, "tally_invite")
		values := map[string]any{"organization_id": "org1", "email": "person@example.invalid", "workspace_ids": []tftypes.Value{tftypes.NewValue(tftypes.String, "ws1")}}
		result, err := srv.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_invite", PriorState: specValue(t, typ, nil), PlannedState: specValue(t, typ, values), Config: specValue(t, typ, values)})
		if err != nil || !strings.Contains(formResourceTestDiagnosticText(result.Diagnostics), "terraform state rm") {
			t.Fatalf("diagnostics=%v %v", formResourceTestDiagnosticText(result.Diagnostics), err)
		}
	})
}

func TestSpecDataSourcePageTotals(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		inputs     map[string]any
		valid      bool
	}{
		{"empty page before the total", `{"items":[],"page":2,"limit":50,"total":100,"hasMore":false}`, nil, false},
		{"more after the total", `{"items":[{"id":"a"}],"page":2,"limit":1,"total":2,"hasMore":true}`, nil, false},
		{"short last page", `{"items":[{"id":"a"}],"page":2,"limit":50,"total":100,"hasMore":false}`, nil, false},
		{"empty page claiming more", `{"items":[],"page":2,"limit":50,"total":100,"hasMore":true}`, nil, false},
		{"past the end", `{"items":[],"page":2,"limit":50,"total":50,"hasMore":false}`, nil, true},
		{"last page", `{"items":[{"id":"a"}],"page":2,"limit":50,"total":51,"hasMore":false}`, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := testharness.Server(formDataSourceTransport(func(r *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(tc.body)), Request: r}, nil
			}), nil, []func() datasource.DataSource{provider.NewFormsDataSource})
			read := datasourceTestRead(t, server, "tally_forms", map[string]any{"page": int64(2)})
			if datasourceTestHasError(read.Diagnostics) == tc.valid {
				t.Fatalf("diagnostics=%v", read.Diagnostics)
			}
		})
	}
}

func TestSpecNestedSetsAreSorted(t *testing.T) {
	server := testharness.Server(formDataSourceTransport(func(r *http.Request) (*http.Response, error) {
		body := `{"id":"ws","members":[{"id":"m2"},{"id":"m1"}],"invites":[{"id":"i2","workspaceIds":["w2","w1"]},{"id":"i1","workspaceIds":[]}],"folders":[{"id":"f2"},{"id":"f1"}]}`
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	}), nil, []func() datasource.DataSource{provider.NewWorkspaceDataSource})
	read := datasourceTestRead(t, server, "tally_workspace", map[string]any{"workspace_id": "ws"})
	schemas, err := server.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil || datasourceTestHasError(read.Diagnostics) {
		t.Fatalf("read: %v %v", read.Diagnostics, err)
	}
	state, err := read.State.Unmarshal(schemas.DataSourceSchemas["tally_workspace"].ValueType())
	if err != nil {
		t.Fatal(err)
	}
	workspace := datasourceTestPlain(t, state).(map[string]any)["workspace"].(map[string]any)
	ids := func(list any) string {
		var out []string
		for _, item := range list.([]any) {
			out = append(out, item.(map[string]any)["id"].(string))
		}
		return strings.Join(out, ",")
	}
	got := []string{ids(workspace["members"]), ids(workspace["invites"]), ids(workspace["folders"])}
	for _, id := range workspace["invites"].([]any)[1].(map[string]any)["workspace_ids"].([]any) {
		got = append(got, id.(string))
	}
	if strings.Join(got, " ") != "m1,m2 i1,i2 f1,f2 w1 w2" {
		t.Fatalf("order: %v", got)
	}
}

// An absent externalSubscriber key must not be read as null, which would plan a replacement.
func TestSpecWebhookSubscriberPresence(t *testing.T) {
	for _, tc := range []struct {
		name, key string
		verified  bool
	}{
		{"absent", ``, false},
		{"null", `,"externalSubscriber":null`, true},
		{"same", `,"externalSubscriber":"s"`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := `{"webhooks":[{"id":"h","formId":"form","url":"https://example.invalid/hook","eventTypes":["FORM_RESPONSE"],"isEnabled":true` + tc.key + `}],"page":1,"limit":50,"totalCount":1,"hasMore":false}`
			srv := testharness.Server(formDataSourceTransport(func(r *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
			}), []func() resource.Resource{provider.NewWebhookResource}, nil)
			typ := specResourceType(t, srv, "tally_webhook")
			state := specValue(t, typ, map[string]any{"id": "h", "form_id": "form", "url": "https://example.invalid/hook", "enabled": true, "external_subscriber": "s", "event_types": []tftypes.Value{tftypes.NewValue(tftypes.String, "FORM_RESPONSE")}})
			read, err := srv.ReadResource(context.Background(), &tfprotov6.ReadResourceRequest{TypeName: "tally_webhook", CurrentState: state})
			if err != nil || (len(read.Diagnostics) == 0) != tc.verified {
				t.Fatalf("diagnostics=%v %v", formResourceTestDiagnosticText(read.Diagnostics), err)
			}

			// After an import the state has no subscriber, so only the plan names one.
			values := map[string]any{"id": "h", "form_id": "form", "url": "https://example.invalid/hook", "enabled": true, "event_types": []tftypes.Value{tftypes.NewValue(tftypes.String, "FORM_RESPONSE")}}
			imported, err := srv.ReadResource(context.Background(), &tfprotov6.ReadResourceRequest{TypeName: "tally_webhook", CurrentState: specValue(t, typ, values)})
			if err != nil || len(imported.Diagnostics) != 0 {
				t.Fatalf("import read diagnostics=%v %v", formResourceTestDiagnosticText(imported.Diagnostics), err)
			}
			if tc.name == "same" {
				return
			}
			values["external_subscriber"] = "s"
			configured := specValue(t, typ, map[string]any{"form_id": "form", "url": "https://example.invalid/hook", "enabled": true, "external_subscriber": "s", "event_types": values["event_types"]})
			plan, err := srv.PlanResourceChange(context.Background(), &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_webhook", PriorState: imported.NewState, ProposedNewState: specValue(t, typ, values), Config: configured, PriorPrivate: imported.Private})
			if err != nil || (len(plan.Diagnostics) == 0) != tc.verified {
				t.Fatalf("plan diagnostics=%v %v", formResourceTestDiagnosticText(plan.Diagnostics), err)
			}
		})
	}
}
