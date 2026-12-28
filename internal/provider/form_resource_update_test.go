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
	plan, _ := formResourceTestPlanChange(t, p, formResourceTestChange{questions: target, omitBlocks: true, omitWorkspace: true})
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
		t.Fatal("question updates did not converge")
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
	_, resolvedConfig := formResourceTestPlanChange(t, p, formResourceTestChange{questions: target, blocks: &reordered})
	value, err := unknown.PlannedState.Unmarshal(p.typ)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]tftypes.Value
	if err := value.As(&fields); err != nil {
		t.Fatal(err)
	}
	fields["question_titles"] = tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, map[string]tftypes.Value{"q1": tftypes.NewValue(tftypes.String, "New")})
	resolvedPlan, err := tfprotov6.NewDynamicValue(p.typ, tftypes.NewValue(p.typ, fields))
	if err != nil {
		t.Fatal(err)
	}
	before := len(api.calls)
	result, err := p.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, PlannedState: &resolvedPlan, Config: resolvedConfig, PlannedPrivate: unknown.PlannedPrivate})
	if err != nil || !formResourceTestHasErrors(result.Diagnostics) {
		t.Fatal("resolved simultaneous changes were accepted")
	}
	if len(api.calls) != before {
		t.Fatal("resolved simultaneous changes reached the API")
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

func formResourceTestImportManagement(t *testing.T) {
	for _, omitted := range []bool{false, true} {
		t.Run(fmt.Sprintf("omitted_%t", omitted), func(t *testing.T) {
			api := &formResourceTestAPI{}
			p := formResourceTestNew(t, api)
			p.apply("["+formResourceTestTitle+"]", "DRAFT")
			api.settings = map[string]any{"password": nil, "isClosed": false, "language": "fr"}
			api.questions = map[string]string{"q1": "Old"}
			p.state = p.null()
			if d := p.importID("form1"); formResourceTestHasErrors(d) {
				t.Fatal("import failed")
			}
			if d := p.read(); formResourceTestHasErrors(d) {
				t.Fatal("import read failed")
			}
			value := `{"isClosed":false}`
			change := formResourceTestChange{settings: &value, questions: map[string]string{"q1": "Old"}, omitBlocks: omitted, omitWorkspace: omitted}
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
			if formResourceTestHasErrors(removed.Diagnostics) || api.settings["isClosed"] != false || api.questions["q1"] != "Old" {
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

func formResourceTestQuestionPublishOrder(t *testing.T) {
	api := &formResourceTestAPI{}
	p := formResourceTestNew(t, api)
	p.apply("["+formResourceTestTitle+"]", "DRAFT")
	api.questions = map[string]string{"q1": "Old", "outside": "Untouched"}
	before := len(api.calls)
	result := formResourceTestApplyChange(t, p, formResourceTestChange{questions: map[string]string{"q1": "New"}, status: "PUBLISHED", omitBlocks: true})
	if formResourceTestHasErrors(result.Diagnostics) {
		t.Fatal("question and publish update failed")
	}
	var patches []string
	for _, call := range api.calls[before:] {
		if strings.HasPrefix(call, "PATCH ") {
			patches = append(patches, call)
		}
	}
	if !reflect.DeepEqual(patches, []string{"PATCH /forms/form1/questions/q1", "PATCH /forms/form1"}) {
		t.Fatalf("unexpected write order: %v", patches)
	}
	if api.questions["outside"] != "Untouched" {
		t.Fatal("unmanaged question changed")
	}
}

func formResourceTestSettingsAfterQuestionSideEffect(t *testing.T) {
	api := &formResourceTestAPI{questionMode: "mention", settingsMode: "merge"}
	p := formResourceTestNew(t, api)
	p.apply("["+formResourceTestTitle+"]", "DRAFT")
	api.settings = map[string]any{"password": nil, "closeMessageTitle": "old", "styles": map[string]any{"mention": map[string]any{"title": "Old"}}}
	api.questions = map[string]string{"q1": "Old"}
	target := `{"closeMessageTitle":null}`
	before := len(api.calls)
	result := formResourceTestApplyChange(t, p, formResourceTestChange{settings: &target, questions: map[string]string{"q1": "New"}, omitBlocks: true})
	if formResourceTestHasErrors(result.Diagnostics) {
		t.Fatal("question and settings update failed")
	}
	wantStyles := map[string]any{"mention": map[string]any{"title": "New"}}
	if !reflect.DeepEqual(api.settings["styles"], wantStyles) {
		t.Fatal("settings patch overwrote the observed question side effect")
	}
	var relevant []string
	for _, call := range api.calls[before:] {
		if strings.HasPrefix(call, "PATCH ") || call == "GET /forms/form1" {
			relevant = append(relevant, call)
		}
	}
	wantCalls := []string{"GET /forms/form1", "PATCH /forms/form1/questions/q1", "GET /forms/form1", "PATCH /forms/form1", "GET /forms/form1"}
	if !reflect.DeepEqual(relevant, wantCalls) {
		t.Fatalf("unexpected observation and write order: %v", relevant)
	}
}

func formResourceTestUpdateSuite(t *testing.T) {
	t.Run("official_title", formResourceTestOfficialTitle)
	t.Run("settings_updates", formResourceTestSettingsUpdates)
	t.Run("password_updates", formResourceTestPasswordUpdates)
	t.Run("question_updates", formResourceTestQuestionUpdates)
	t.Run("question_read_failures", formResourceTestQuestionReadFailures)
	t.Run("concurrent_edits", formResourceTestConcurrentEdits)
	t.Run("observed_side_effects", formResourceTestObservedSideEffects)
	t.Run("import_management", formResourceTestImportManagement)
	t.Run("stop_managing_setting", formResourceTestStopManagingSetting)
	t.Run("question_publish_order", formResourceTestQuestionPublishOrder)
	t.Run("settings_after_question", formResourceTestSettingsAfterQuestionSideEffect)
	t.Run("matrix", formResourceTestUpdateMatrix)
	t.Run("review", formResourceTestReviewSuite)
}
