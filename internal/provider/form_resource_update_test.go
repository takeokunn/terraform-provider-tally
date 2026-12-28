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
	settings        *string
	questions       map[string]string
	questionUnknown bool
	blocks          *string
	status          string
	omitBlocks      bool
	omitWorkspace   bool
	password        *string
	clear           bool
	version         *int64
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
	} else {
		config["status"] = old["status"]
	}
	if change.settings != nil {
		config["settings_json"] = tftypes.NewValue(tftypes.String, *change.settings)
		proposed["settings_json"] = config["settings_json"]
	} else {
		proposed["settings_json"] = tftypes.NewValue(tftypes.String, nil)
	}
	mapType := tftypes.Map{ElementType: tftypes.String}
	if change.questions != nil {
		values := map[string]tftypes.Value{}
		for id, title := range change.questions {
			if change.questionUnknown {
				values[id] = tftypes.NewValue(tftypes.String, tftypes.UnknownValue)
			} else {
				values[id] = tftypes.NewValue(tftypes.String, title)
			}
		}
		config["question_titles"] = tftypes.NewValue(mapType, values)
		proposed["question_titles"] = config["question_titles"]
	} else {
		proposed["question_titles"] = tftypes.NewValue(mapType, nil)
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
	if formResourceTestHasErrors(updated.Diagnostics) || api.settings["password"] != secret || api.settings["language"] != "fr" {
		t.Fatal("password and settings were not updated")
	}
	if bytes.Contains(p.state.MsgPack, []byte(secret)) || bytes.Contains(p.state.JSON, []byte(secret)) || strings.Contains(fmt.Sprint(updated.Diagnostics), secret) {
		t.Fatal("password appeared in state or diagnostics")
	}
	version = 2
	cleared := formResourceTestApplyChange(t, p, formResourceTestChange{settings: &target, clear: true, version: &version})
	if formResourceTestHasErrors(cleared.Diagnostics) || api.settings["password"] != nil {
		t.Fatal("password clear was not applied")
	}
}

func formResourceTestQuestionUpdates(t *testing.T) {
	blocks := "[" + formResourceTestTitle + "]"
	api := &formResourceTestAPI{}
	p := formResourceTestNew(t, api)
	p.apply(blocks, "DRAFT")
	api.questions = map[string]string{"q1": "Old", "q2": "Other", "q3": "Third", "outside": "Untouched"}
	initial := map[string]string{"q1": "Old", "q2": "Other", "q3": "Third"}
	before := len(api.calls)
	start := formResourceTestApplyChange(t, p, formResourceTestChange{questions: initial, omitBlocks: true, omitWorkspace: true})
	if formResourceTestHasErrors(start.Diagnostics) {
		t.Fatal("question management start failed")
	}
	for _, call := range api.calls[before:] {
		if strings.HasPrefix(call, "PATCH ") {
			t.Fatal("matching question management sent a patch")
		}
	}
	target := map[string]string{"q1": "New", "q2": "Changed", "q3": "Updated"}
	api.failQuestionAt = 2
	failed := formResourceTestApplyChange(t, p, formResourceTestChange{questions: target, omitBlocks: true, omitWorkspace: true})
	if !formResourceTestHasErrors(failed.Diagnostics) || api.questions["q1"] != "New" || api.questions["q2"] != "Other" || api.questions["q3"] != "Third" {
		t.Fatal("question failure did not stop the sequence")
	}
	api.failQuestionAt = 0
	if d := p.read(); formResourceTestHasErrors(d) {
		t.Fatal("question refresh failed")
	}
	before = len(api.calls)
	result := formResourceTestApplyChange(t, p, formResourceTestChange{questions: target, omitBlocks: true, omitWorkspace: true})
	if formResourceTestHasErrors(result.Diagnostics) || api.questions["outside"] != "Untouched" {
		t.Fatal("question update failed or overwrote an unrelated question")
	}
	var patches []string
	for _, call := range api.calls[before:] {
		if strings.HasPrefix(call, "PATCH ") {
			patches = append(patches, call)
		}
	}
	if !reflect.DeepEqual(patches, []string{"PATCH /forms/form1/questions/q2", "PATCH /forms/form1/questions/q3"}) {
		t.Fatalf("unexpected question patches: %v", patches)
	}
}

func formResourceTestQuestionReadFailures(t *testing.T) {
	blocks := "[" + formResourceTestTitle + "]"
	for _, mode := range []string{"missing", "deleted", "duplicate", "no-title", "wrong-form", "missing-array", "403", "404"} {
		t.Run(mode, func(t *testing.T) {
			api := &formResourceTestAPI{}
			p := formResourceTestNew(t, api)
			p.apply(blocks, "DRAFT")
			api.questions = map[string]string{"q1": "Old"}
			if result := formResourceTestApplyChange(t, p, formResourceTestChange{questions: map[string]string{"q1": "Old"}, omitBlocks: true}); formResourceTestHasErrors(result.Diagnostics) {
				t.Fatal("management start failed")
			}
			switch mode {
			case "missing":
				delete(api.questions, "q1")
			case "deleted":
				api.questionDeleted = map[string]bool{"q1": true}
			case "duplicate":
				api.questionDuplicate = true
			case "no-title":
				api.questionNoTitle = map[string]bool{"q1": true}
			case "wrong-form":
				api.questionWrongForm = true
			case "missing-array":
				api.questionAbsent = true
			case "403":
				api.questionStatus = 403
			case "404":
				api.questionStatus = 404
			}
			diagnostics := p.read()
			if mode == "missing" || mode == "deleted" {
				if formResourceTestHasErrors(diagnostics) || len(diagnostics) == 0 {
					t.Fatal("missing question did not produce a warning")
				}
			} else if !formResourceTestHasErrors(diagnostics) {
				t.Fatal("invalid question response succeeded")
			}
			if !p.managed() || p.field("id") != "form1" {
				t.Fatal("question failure removed the form")
			}
		})
	}
}

func formResourceTestConcurrentEdits(t *testing.T) {
	blocks := "[" + formResourceTestTitle + "," + formResourceTestText + "]"
	api := &formResourceTestAPI{}
	p := formResourceTestNew(t, api)
	p.apply(blocks, "DRAFT")
	api.questions = map[string]string{"q1": "Old"}
	target := map[string]string{"q1": "New"}
	reordered := "[" + formResourceTestText + "," + formResourceTestTitle + "]"
	plan, _ := formResourceTestPlanChange(t, p, formResourceTestChange{questions: target, blocks: &reordered})
	if !formResourceTestHasErrors(plan.Diagnostics) {
		t.Fatal("simultaneous blocks and question changes were accepted")
	}
	unknown, _ := formResourceTestPlanChange(t, p, formResourceTestChange{questions: target, questionUnknown: true, blocks: &reordered})
	if formResourceTestHasErrors(unknown.Diagnostics) {
		t.Fatal("unknown question title was rejected during planning")
	}
}

func formResourceTestObservedSideEffects(t *testing.T) {
	for _, configured := range []bool{false, true} {
		t.Run(fmt.Sprintf("blocks_configured_%t", configured), func(t *testing.T) {
			api := &formResourceTestAPI{questionMode: "blocks"}
			p := formResourceTestNew(t, api)
			p.apply("["+formResourceTestTitle+"]", "DRAFT")
			api.questions = map[string]string{"q1": "Old"}
			initial := map[string]string{"q1": "Old"}
			if result := formResourceTestApplyChange(t, p, formResourceTestChange{questions: initial, omitBlocks: !configured}); formResourceTestHasErrors(result.Diagnostics) {
				t.Fatal("management start failed")
			}
			result := formResourceTestApplyChange(t, p, formResourceTestChange{questions: map[string]string{"q1": "New"}, omitBlocks: !configured})
			if formResourceTestHasErrors(result.Diagnostics) != configured {
				t.Fatal("question side effect on blocks was not reconciled")
			}
		})
	}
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

func formResourceTestUpdateSuite(t *testing.T) {
	t.Run("official_title", formResourceTestOfficialTitle)
	t.Run("settings_updates", formResourceTestSettingsUpdates)
	t.Run("password_updates", formResourceTestPasswordUpdates)
	t.Run("question_updates", formResourceTestQuestionUpdates)
	t.Run("question_read_failures", formResourceTestQuestionReadFailures)
	t.Run("concurrent_edits", formResourceTestConcurrentEdits)
	t.Run("observed_side_effects", formResourceTestObservedSideEffects)
}
