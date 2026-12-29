package provider_test

import (
	"bytes"
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

type formResourceTestChange struct {
	settings      *string
	blocks        *string
	status        string
	omitBlocks    bool
	omitWorkspace bool
	omitStatus    bool
	password      *string
	clear         bool
	version       *int64
}

func formResourceTestPlanChange(t *testing.T, p *formResourceTestProtocol, change formResourceTestChange) (*tfprotov6.PlanResourceChangeResponse, *tfprotov6.DynamicValue) {
	t.Helper()
	state, err := p.state.Unmarshal(p.typ)
	if err != nil {
		t.Fatal(err)
	}
	var old map[string]tftypes.Value
	if err := state.As(&old); err != nil {
		t.Fatal(err)
	}
	typ := p.typ.(tftypes.Object)
	config := make(map[string]tftypes.Value, len(old))
	proposed := make(map[string]tftypes.Value, len(old))
	for key, value := range old {
		config[key] = tftypes.NewValue(typ.AttributeTypes[key], nil)
		proposed[key] = value
	}
	config["workspace_id"] = old["workspace_id"]
	config["blocks_json"] = old["blocks_json"]
	config["folder_id"] = old["folder_id"]
	config["template_id"] = old["template_id"]
	if change.omitWorkspace {
		config["workspace_id"] = tftypes.NewValue(tftypes.String, nil)
		proposed["workspace_id"] = tftypes.NewValue(tftypes.String, tftypes.UnknownValue)
	}
	if change.omitBlocks {
		config["blocks_json"] = tftypes.NewValue(tftypes.String, nil)
		proposed["blocks_json"] = tftypes.NewValue(tftypes.String, tftypes.UnknownValue)
	}
	if change.blocks != nil {
		config["blocks_json"] = tftypes.NewValue(tftypes.String, *change.blocks)
		proposed["blocks_json"] = config["blocks_json"]
	}
	if change.status != "" {
		config["status"] = tftypes.NewValue(tftypes.String, change.status)
		proposed["status"] = config["status"]
	} else if !change.omitStatus {
		config["status"] = old["status"]
	}
	if change.settings != nil {
		config["settings_json"] = tftypes.NewValue(tftypes.String, *change.settings)
		proposed["settings_json"] = config["settings_json"]
	} else {
		proposed["settings_json"] = tftypes.NewValue(tftypes.String, nil)
	}
	config["password_version"] = old["password_version"]
	if change.version != nil {
		config["password_version"] = tftypes.NewValue(tftypes.Number, *change.version)
		proposed["password_version"] = config["password_version"]
	}
	if change.password != nil {
		config["password_wo"] = tftypes.NewValue(tftypes.String, *change.password)
	}
	if change.clear {
		config["password_clear_wo"] = tftypes.NewValue(tftypes.Bool, true)
	}
	configValue, err := tfprotov6.NewDynamicValue(p.typ, tftypes.NewValue(p.typ, config))
	if err != nil {
		t.Fatal(err)
	}
	proposal, err := tfprotov6.NewDynamicValue(p.typ, tftypes.NewValue(p.typ, proposed))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := p.server.PlanResourceChange(context.Background(), &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, ProposedNewState: &proposal, Config: &configValue})
	if err != nil {
		t.Fatal(err)
	}
	return plan, &configValue
}

func formResourceTestApplyChange(t *testing.T, p *formResourceTestProtocol, change formResourceTestChange) *tfprotov6.ApplyResourceChangeResponse {
	t.Helper()
	plan, config := formResourceTestPlanChange(t, p, change)
	if formResourceTestHasErrors(plan.Diagnostics) || len(plan.RequiresReplace) != 0 {
		t.Fatalf("plan failed: %v", plan.Diagnostics)
	}
	result, err := p.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, PlannedState: plan.PlannedState, Config: config, PlannedPrivate: plan.PlannedPrivate})
	if err != nil {
		t.Fatal(err)
	}
	if !formResourceTestHasErrors(result.Diagnostics) {
		p.state = result.NewState
	}
	return result
}

func formResourceTestOfficialTitle(t *testing.T) {
	blocks := `[{"uuid":"ea43ce44-71ae-4e79-b6c2-40e739f61c4b","type":"FORM_TITLE","groupUuid":"36cfc6e4-6c15-495b-a415-be648f3214b6","groupType":"TEXT","payload":{"html":"Hello world"}}]`
	api := &formResourceTestAPI{}
	p := formResourceTestNew(t, api)
	p.apply(blocks, "DRAFT")
	if p.field("name") != "Hello world" {
		t.Fatal("API name was not retained")
	}
	p.state = p.null()
	if d := p.importID("form1"); formResourceTestHasErrors(d) {
		t.Fatal("import failed")
	}
	if d := p.read(); formResourceTestHasErrors(d) || p.field("name") != "Hello world" || !formResourceTestSameJSON(p.field("blocks_json"), blocks) {
		t.Fatal("official title example did not import")
	}
}

func formResourceTestSettingsUpdates(t *testing.T) {
	blocks := "[" + formResourceTestTitle + "]"
	for _, mode := range []string{"merge", "replace", "ignore"} {
		t.Run(mode, func(t *testing.T) {
			api := &formResourceTestAPI{settingsMode: mode}
			p := formResourceTestNew(t, api)
			p.apply(blocks, "DRAFT")
			api.settings = map[string]any{"password": nil, "isClosed": false, "language": "fr"}
			initial := `{"isClosed":false}`
			before := len(api.calls)
			start := formResourceTestApplyChange(t, p, formResourceTestChange{settings: &initial})
			if formResourceTestHasErrors(start.Diagnostics) {
				t.Fatal("matching management start failed")
			}
			for _, call := range api.calls[before:] {
				if strings.HasPrefix(call, "PATCH ") {
					t.Fatal("management start sent a patch")
				}
			}
			target := `{"isClosed":true}`
			result := formResourceTestApplyChange(t, p, formResourceTestChange{settings: &target})
			if mode == "ignore" {
				if !formResourceTestHasErrors(result.Diagnostics) {
					t.Fatal("ignored settings update succeeded")
				}
				return
			}
			if mode == "replace" {
				text := formResourceTestDiagnosticText(result.Diagnostics)
				if !formResourceTestHasErrors(result.Diagnostics) || !strings.Contains(text, "Unmanaged settings changed") || !strings.Contains(text, "language") {
					t.Fatal("replacement loss of an unmanaged setting was not diagnosed")
				}
				if !reflect.DeepEqual(api.lastSettings, map[string]any{"isClosed": true}) {
					t.Fatalf("patch settings = %v", api.lastSettings)
				}
				return
			}
			if !reflect.DeepEqual(api.lastSettings, map[string]any{"isClosed": true}) {
				t.Fatalf("patch settings = %v", api.lastSettings)
			}
			if formResourceTestHasErrors(result.Diagnostics) || api.settings["isClosed"] != true || api.settings["language"] != "fr" {
				t.Fatal("settings update did not preserve unmanaged values")
			}
			if !formResourceTestSameJSON(p.field("settings_json"), target) {
				t.Fatal("settings state did not match")
			}
		})
	}
	for _, nullMode := range []string{"store", "omit", "ignore"} {
		t.Run("null_"+nullMode, func(t *testing.T) {
			api := &formResourceTestAPI{nullMode: nullMode}
			p := formResourceTestNew(t, api)
			p.apply(blocks, "DRAFT")
			api.settings = map[string]any{"password": nil, "closeMessageTitle": "old"}
			old := `{"closeMessageTitle":"old"}`
			if result := formResourceTestApplyChange(t, p, formResourceTestChange{settings: &old}); formResourceTestHasErrors(result.Diagnostics) {
				t.Fatal("management start failed")
			}
			target := `{"closeMessageTitle":null}`
			result := formResourceTestApplyChange(t, p, formResourceTestChange{settings: &target})
			if (nullMode == "store") == formResourceTestHasErrors(result.Diagnostics) {
				t.Fatal("null result was not reconciled")
			}
		})
	}
}

func formResourceTestPasswordUpdates(t *testing.T) {
	blocks := "[" + formResourceTestTitle + "]"
	secret := "test-password-value"
	api := &formResourceTestAPI{settingsMode: "replace"}
	p := formResourceTestNew(t, api)
	p.apply(blocks, "DRAFT")
	api.settings = map[string]any{"password": "old-password-value", "language": "fr", "isClosed": false}
	target := `{"isClosed":true}`
	before := len(api.calls)
	rejected := formResourceTestApplyChange(t, p, formResourceTestChange{settings: &target})
	if !formResourceTestHasErrors(rejected.Diagnostics) {
		t.Fatal("hidden password update was accepted without a value")
	}
	for _, call := range api.calls[before:] {
		if strings.HasPrefix(call, "PATCH ") {
			t.Fatal("unsafe settings update was sent")
		}
	}
	version := int64(1)
	updated := formResourceTestApplyChange(t, p, formResourceTestChange{settings: &target, password: &secret, version: &version})
	text := formResourceTestDiagnosticText(updated.Diagnostics)
	if !formResourceTestHasErrors(updated.Diagnostics) || !strings.Contains(text, "Unmanaged settings changed") || !strings.Contains(text, "language") || api.settings["password"] != secret {
		t.Fatal("password update on a replacing API did not diagnose the lost setting")
	}
	if !reflect.DeepEqual(api.lastSettings, map[string]any{"isClosed": true, "password": secret}) {
		t.Fatal("password patch carried keys that were not requested")
	}
	if bytes.Contains(updated.NewState.MsgPack, []byte(secret)) || strings.Contains(text, secret) {
		t.Fatal("password appeared in state or diagnostics")
	}

	api = &formResourceTestAPI{}
	p = formResourceTestNew(t, api)
	p.apply(blocks, "DRAFT")
	api.settings = map[string]any{"password": "old-password-value", "language": "fr", "isClosed": false}
	updated = formResourceTestApplyChange(t, p, formResourceTestChange{settings: &target, password: &secret, version: &version})
	if formResourceTestHasErrors(updated.Diagnostics) || api.settings["password"] != secret || api.settings["language"] != "fr" {
		t.Fatal("password and settings were not updated")
	}
	if !reflect.DeepEqual(api.lastSettings, map[string]any{"isClosed": true, "password": secret}) {
		t.Fatal("password patch carried keys that were not requested")
	}
	if bytes.Contains(p.state.MsgPack, []byte(secret)) || bytes.Contains(p.state.JSON, []byte(secret)) || strings.Contains(formResourceTestDiagnosticText(updated.Diagnostics), secret) {
		t.Fatal("password appeared in state or diagnostics")
	}
	version = 2
	cleared := formResourceTestApplyChange(t, p, formResourceTestChange{settings: &target, clear: true, version: &version})
	if formResourceTestHasErrors(cleared.Diagnostics) || api.settings["password"] != nil || api.settings["language"] != "fr" {
		t.Fatal("password clear was not applied")
	}
	if !reflect.DeepEqual(api.lastSettings, map[string]any{"isClosed": true, "password": nil}) {
		t.Fatal("password clear carried keys that were not requested")
	}
}

func formResourceTestObservedSideEffects(t *testing.T) {
	t.Run("settings_disappear", func(t *testing.T) {
		api := &formResourceTestAPI{settingsMode: "drop-omitted"}
		p := formResourceTestNew(t, api)
		p.apply("["+formResourceTestTitle+"]", "DRAFT")
		api.settings = map[string]any{"language": "fr", "password": nil}
		result := formResourceTestApplyChange(t, p, formResourceTestChange{status: "PUBLISHED"})
		if !formResourceTestHasErrors(result.Diagnostics) {
			t.Fatal("unmanaged settings loss was accepted")
		}
	})
}

func formResourceTestImportManagement(t *testing.T) {
	for _, omitted := range []bool{false, true} {
		t.Run(fmt.Sprintf("omitted_%t", omitted), func(t *testing.T) {
			api := &formResourceTestAPI{}
			p := formResourceTestNew(t, api)
			p.apply("["+formResourceTestTitle+"]", "DRAFT")
			api.settings = map[string]any{"password": nil, "isClosed": false, "language": "fr"}

			p.state = p.null()
			if d := p.importID("form1"); formResourceTestHasErrors(d) {
				t.Fatal("import failed")
			}
			if d := p.read(); formResourceTestHasErrors(d) {
				t.Fatal("import read failed")
			}
			value := `{"isClosed":false}`
			change := formResourceTestChange{settings: &value, omitBlocks: omitted, omitWorkspace: omitted}
			before := len(api.calls)
			result := formResourceTestApplyChange(t, p, change)
			if formResourceTestHasErrors(result.Diagnostics) {
				t.Fatal("management start failed")
			}
			for _, call := range api.calls[before:] {
				if strings.HasPrefix(call, "PATCH ") {
					t.Fatal("matching import wrote to API")
				}
			}
			plan, _ := formResourceTestPlanChange(t, p, change)
			if formResourceTestHasErrors(plan.Diagnostics) {
				t.Fatal("follow-up plan failed")
			}
			old, err := p.state.Unmarshal(p.typ)
			if err != nil {
				t.Fatal(err)
			}
			next, err := plan.PlannedState.Unmarshal(p.typ)
			if err != nil {
				t.Fatal(err)
			}
			if !old.Equal(next) {
				t.Fatal("matching import has a second plan change")
			}
			before = len(api.calls)
			removed := formResourceTestApplyChange(t, p, formResourceTestChange{omitBlocks: omitted, omitWorkspace: omitted})
			if formResourceTestHasErrors(removed.Diagnostics) || api.settings["isClosed"] != false {
				t.Fatal("ending management altered remote values")
			}
			for _, call := range api.calls[before:] {
				if strings.HasPrefix(call, "PATCH ") {
					t.Fatal("ending management sent a write")
				}
			}
		})
	}
}

func formResourceTestStopManagingSetting(t *testing.T) {
	api := &formResourceTestAPI{}
	p := formResourceTestNew(t, api)
	p.apply("["+formResourceTestTitle+"]", "DRAFT")
	api.settings = map[string]any{"password": nil, "isClosed": false, "language": "fr"}
	both := `{"isClosed":false,"language":"fr"}`
	if result := formResourceTestApplyChange(t, p, formResourceTestChange{settings: &both}); formResourceTestHasErrors(result.Diagnostics) {
		t.Fatal("management start failed")
	}
	one := `{"isClosed":false}`
	plan, _ := formResourceTestPlanChange(t, p, formResourceTestChange{settings: &one})
	if formResourceTestHasErrors(plan.Diagnostics) || len(plan.Diagnostics) == 0 || !strings.Contains(formResourceTestDiagnosticText(plan.Diagnostics), "language") {
		t.Fatal("ending key management did not warn")
	}
	before := len(api.calls)
	result := formResourceTestApplyChange(t, p, formResourceTestChange{settings: &one})
	if formResourceTestHasErrors(result.Diagnostics) || api.settings["language"] != "fr" {
		t.Fatal("ending key management changed its value")
	}
	for _, call := range api.calls[before:] {
		if strings.HasPrefix(call, "PATCH ") {
			t.Fatal("ending key management sent a patch")
		}
	}
}

func formResourceTestUpdateSuite(t *testing.T) {
	t.Run("official_title", formResourceTestOfficialTitle)
	t.Run("settings_updates", formResourceTestSettingsUpdates)
	t.Run("password_updates", formResourceTestPasswordUpdates)
	t.Run("observed_side_effects", formResourceTestObservedSideEffects)
	t.Run("import_management", formResourceTestImportManagement)
	t.Run("stop_managing_setting", formResourceTestStopManagingSetting)
	t.Run("matrix", formResourceTestUpdateMatrix)
	t.Run("review", formResourceTestReviewSuite)
}
