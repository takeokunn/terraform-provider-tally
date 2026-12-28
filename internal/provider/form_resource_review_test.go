package provider_test

import (
	"context"
	"fmt"
	"math/big"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func formResourceTestCreatePassword(t *testing.T, p *formResourceTestProtocol, password string) *tfprotov6.ApplyResourceChangeResponse {
	t.Helper()
	blocks := "[" + formResourceTestTitle + "]"
	config := p.values(blocks, "DRAFT", nil, nil)
	proposal := p.values(blocks, "DRAFT", tftypes.UnknownValue, tftypes.UnknownValue)
	update := func(in *tfprotov6.DynamicValue, configured bool) *tfprotov6.DynamicValue {
		value, err := in.Unmarshal(p.typ)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]tftypes.Value
		if err := value.As(&fields); err != nil {
			t.Fatal(err)
		}
		fields["password_version"] = tftypes.NewValue(tftypes.Number, int64(1))
		if configured {
			fields["password_wo"] = tftypes.NewValue(tftypes.String, password)
		}
		result, err := tfprotov6.NewDynamicValue(p.typ, tftypes.NewValue(p.typ, fields))
		if err != nil {
			t.Fatal(err)
		}
		return &result
	}
	config, proposal = update(config, true), update(proposal, false)
	plan, err := p.server.PlanResourceChange(context.Background(), &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, ProposedNewState: proposal, Config: config})
	if err != nil || formResourceTestHasErrors(plan.Diagnostics) {
		t.Fatal("password create did not plan")
	}
	result, err := p.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, PlannedState: plan.PlannedState, Config: config, PlannedPrivate: plan.PlannedPrivate})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func formResourceTestStateFields(t *testing.T, p *formResourceTestProtocol, state *tfprotov6.DynamicValue) map[string]tftypes.Value {
	t.Helper()
	if !p.hasID(state) {
		t.Fatal("known ID was lost")
	}
	value, err := state.Unmarshal(p.typ)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]tftypes.Value
	if err := value.As(&fields); err != nil {
		t.Fatal(err)
	}
	return fields
}

func formResourceTestPasswordReview(t *testing.T) {
	t.Run("create_reconciles_null", func(t *testing.T) {
		api := &formResourceTestAPI{ignoreCreatePassword: true}
		p := formResourceTestNew(t, api)
		result := formResourceTestCreatePassword(t, p, "synthetic-secret")
		if !api.createPasswordPresent {
			t.Fatal("create did not send the password")
		}
		if !formResourceTestHasErrors(result.Diagnostics) {
			t.Fatal("null observed password was accepted")
		}
		if strings.Contains(formResourceTestDiagnosticText(result.Diagnostics), "synthetic-secret") {
			t.Fatal("create diagnostic disclosed the password")
		}
		if !formResourceTestStateFields(t, p, result.NewState)["password_version"].IsNull() {
			t.Fatal("failed create recorded a password version")
		}
	})
	t.Run("unchanged_version", func(t *testing.T) {
		api := &formResourceTestAPI{}
		p := formResourceTestNew(t, api)
		created := formResourceTestCreatePassword(t, p, "original-secret")
		if formResourceTestHasErrors(created.Diagnostics) || !api.createPasswordPresent {
			t.Fatal("password create failed")
		}
		p.state = created.NewState
		api.settings["isClosed"] = false
		target := `{"isClosed":true}`
		replacement := "different-secret"
		before := len(api.calls)
		rejected := formResourceTestApplyChange(t, p, formResourceTestChange{settings: &target, password: &replacement})
		if !formResourceTestHasErrors(rejected.Diagnostics) || !strings.Contains(formResourceTestDiagnosticText(rejected.Diagnostics), "password_version") {
			t.Fatal("hidden password did not require a new version")
		}
		for _, call := range api.calls[before:] {
			if strings.HasPrefix(call, "PATCH ") {
				t.Fatal("unsafe settings change sent a patch")
			}
		}
		api.settings["password"] = nil
		accepted := formResourceTestApplyChange(t, p, formResourceTestChange{settings: &target, password: &replacement})
		if formResourceTestHasErrors(accepted.Diagnostics) {
			t.Fatal("settings change with null password failed")
		}
		if _, sent := api.lastSettings["password"]; sent {
			t.Fatal("unchanged password was included in patch")
		}
	})
	t.Run("update_reconciles_null", func(t *testing.T) {
		api := &formResourceTestAPI{ignorePasswordUpdate: true}
		p := formResourceTestNew(t, api)
		p.apply("["+formResourceTestTitle+"]", "DRAFT")
		api.settings = map[string]any{"password": nil}
		secret := "synthetic-secret"
		version := int64(1)
		result := formResourceTestApplyChange(t, p, formResourceTestChange{password: &secret, version: &version})
		if _, sent := api.lastSettings["password"]; !sent {
			t.Fatal("password update did not reach API")
		}
		if !formResourceTestHasErrors(result.Diagnostics) {
			t.Fatal("ignored password update succeeded")
		}
		if strings.Contains(formResourceTestDiagnosticText(result.Diagnostics), secret) {
			t.Fatal("update diagnostic disclosed the password")
		}
		if !formResourceTestStateFields(t, p, result.NewState)["password_version"].IsNull() {
			t.Fatal("failed password update recorded version")
		}
	})
}

func formResourceTestTitleFailureBeforePublish(t *testing.T) {
	for _, fault := range []string{"reject", "lost-response", "wrong-id", "wrong-form"} {
		t.Run(fault, func(t *testing.T) {
			api := &formResourceTestAPI{}
			p := formResourceTestNew(t, api)
			p.apply("["+formResourceTestTitle+"]", "DRAFT")
			api.questions = map[string]string{"q1": "Old", "q2": "Old"}
			switch fault {
			case "reject":
				api.failQuestionAt = 1
			case "lost-response", "wrong-id":
				api.fault = fault
			case "wrong-form":
				api.wrongQuestionForm = true
			}
			before := len(api.calls)
			result := formResourceTestApplyChange(t, p, formResourceTestChange{questions: map[string]string{"q1": "New", "q2": "New"}, status: "PUBLISHED", omitBlocks: true})
			if !formResourceTestHasErrors(result.Diagnostics) {
				t.Fatal("question failure succeeded")
			}
			writes := []string{}
			for _, call := range api.calls[before:] {
				if strings.HasPrefix(call, "PATCH ") {
					writes = append(writes, call)
				}
			}
			if len(writes) != 1 || writes[0] != "PATCH /forms/form1/questions/q1" {
				t.Fatalf("unexpected writes: %v", writes)
			}
			if api.status != "DRAFT" {
				t.Fatal("failure published the form")
			}
			fields := formResourceTestStateFields(t, p, result.NewState)
			if !fields["question_titles"].IsNull() || !fields["settings_json"].IsNull() {
				t.Fatal("failure recorded planned settings or questions")
			}
			var status, blocks string
			if fields["status"].As(&status) != nil || fields["blocks_json"].As(&blocks) != nil || status != "DRAFT" || !formResourceTestSameJSON(blocks, "["+formResourceTestTitle+"]") {
				t.Fatal("failure altered status or blocks in state")
			}
		})
	}
}

func formResourceTestReviewDrift(t *testing.T) {
	for _, drift := range []string{"settings", "questions"} {
		t.Run(drift, func(t *testing.T) {
			api := &formResourceTestAPI{}
			p := formResourceTestNew(t, api)
			p.apply("["+formResourceTestTitle+"]", "DRAFT")
			api.settings = map[string]any{"password": nil, "isClosed": false}
			api.questions = map[string]string{"q1": "Old"}
			old := `{"isClosed":false}`
			target := `{"isClosed":true}`
			if result := formResourceTestApplyChange(t, p, formResourceTestChange{settings: &old, questions: map[string]string{"q1": "Old"}, omitBlocks: true}); formResourceTestHasErrors(result.Diagnostics) {
				t.Fatal("management start failed")
			}
			if drift == "settings" {
				api.settings["isClosed"] = true
			} else {
				api.questions["q1"] = "External"
			}
			before := len(api.calls)
			result := formResourceTestApplyChange(t, p, formResourceTestChange{settings: &target, questions: map[string]string{"q1": "New"}, omitBlocks: true})
			if !formResourceTestHasErrors(result.Diagnostics) {
				t.Fatal("external change was accepted")
			}
			for _, call := range api.calls[before:] {
				if strings.HasPrefix(call, "PATCH ") {
					t.Fatal("external change was overwritten")
				}
			}
		})
	}
}

func formResourceTestReviewObservedState(t *testing.T) {
	t.Run("blocks_before_form_patch", func(t *testing.T) {
		api := &formResourceTestAPI{questionMode: "blocks"}
		p := formResourceTestNew(t, api)
		p.apply("["+formResourceTestTitle+"]", "DRAFT")
		api.questions = map[string]string{"q1": "Old"}
		before := len(api.calls)
		result := formResourceTestApplyChange(t, p, formResourceTestChange{questions: map[string]string{"q1": "New"}, status: "PUBLISHED"})
		if !formResourceTestHasErrors(result.Diagnostics) {
			t.Fatal("question side effect on configured blocks succeeded")
		}
		for _, call := range api.calls[before:] {
			if call == "PATCH /forms/form1" {
				t.Fatal("form patch followed incompatible blocks")
			}
		}
		fields := formResourceTestStateFields(t, p, result.NewState)
		var blocks, status string
		if fields["blocks_json"].As(&blocks) != nil || !strings.Contains(blocks, "New") || fields["status"].As(&status) != nil || status != "DRAFT" {
			t.Fatal("observed blocks or status missing from state")
		}
		p.state = result.NewState
		if formResourceTestQuestionState(t, p)["q1"] != "New" {
			t.Fatal("observed question missing from state")
		}
	})
	t.Run("mismatch_state", func(t *testing.T) {
		api := &formResourceTestAPI{}
		p := formResourceTestNew(t, api)
		p.apply("["+formResourceTestTitle+"]", "DRAFT")
		api.settings = map[string]any{"password": nil, "isClosed": false}
		api.questions = map[string]string{"q1": "Old"}
		old := `{"isClosed":false}`
		target := `{"isClosed":true}`
		if result := formResourceTestApplyChange(t, p, formResourceTestChange{settings: &old, questions: map[string]string{"q1": "Old"}, omitBlocks: true}); formResourceTestHasErrors(result.Diagnostics) {
			t.Fatal("management start failed")
		}
		api.settingsMode = "ignore"
		result := formResourceTestApplyChange(t, p, formResourceTestChange{settings: &target, questions: map[string]string{"q1": "New"}, status: "PUBLISHED", omitBlocks: true})
		if !formResourceTestHasErrors(result.Diagnostics) {
			t.Fatal("ignored settings update succeeded")
		}
		fields := formResourceTestStateFields(t, p, result.NewState)
		var settings, blocks, status string
		if fields["settings_json"].As(&settings) != nil || !formResourceTestSameJSON(settings, old) || fields["blocks_json"].As(&blocks) != nil || !formResourceTestSameJSON(blocks, "["+formResourceTestTitle+"]") || fields["status"].As(&status) != nil || status != "PUBLISHED" {
			t.Fatal("state contains unobserved settings, blocks, or status")
		}
		p.state = result.NewState
		if formResourceTestQuestionState(t, p)["q1"] != "New" {
			t.Fatal("state does not contain observed question")
		}
	})
}

func formResourceTestUnmanagedDiagnostics(t *testing.T) {
	for _, stage := range []string{"before_form", "after_form"} {
		t.Run(stage, func(t *testing.T) {
			api := &formResourceTestAPI{}
			p := formResourceTestNew(t, api)
			p.apply("["+formResourceTestTitle+"]", "DRAFT")
			api.settings = map[string]any{"password": nil, "language": "pt-BR", "isClosed": false}
			api.questions = map[string]string{"q1": "Old"}
			target := `{"isClosed":true}`
			change := formResourceTestChange{settings: &target}
			if stage == "before_form" {
				api.questionMode = "drop-language"
				change.questions = map[string]string{"q1": "New"}
				change.omitBlocks = true
			} else {
				api.changeLanguageOnPatch = true
			}
			result := formResourceTestApplyChange(t, p, change)
			text := formResourceTestDiagnosticText(result.Diagnostics)
			if !formResourceTestHasErrors(result.Diagnostics) || !strings.Contains(text, "language") || strings.Contains(text, "pt-BR") || strings.Contains(text, "zh-CN") {
				t.Fatal("unmanaged diagnostic did not identify only the key")
			}
			if stage == "before_form" {
				if _, present := api.settings["language"]; present {
					t.Fatal("language was not removed")
				}
			} else if api.settings["language"] != "zh-CN" {
				t.Fatal("language was not changed")
			}
		})
	}
}

func formResourceTestInvalidPasswordValues(t *testing.T) {
	for _, value := range []string{"", "********"} {
		t.Run(fmt.Sprintf("length_%d", len(value)), func(t *testing.T) {
			api := &formResourceTestAPI{}
			p := formResourceTestNew(t, api)
			p.apply("["+formResourceTestTitle+"]", "DRAFT")
			version := int64(1)
			plan, _ := formResourceTestPlanChange(t, p, formResourceTestChange{password: &value, version: &version})
			if !formResourceTestHasErrors(plan.Diagnostics) {
				t.Fatal("invalid password planned")
			}
		})
	}
}

func formResourceTestNullQuestionTitle(t *testing.T) {
	api := &formResourceTestAPI{}
	p := formResourceTestNew(t, api)
	p.apply("["+formResourceTestTitle+"]", "DRAFT")
	api.questions = map[string]string{"q1": "Old"}
	plan, config := formResourceTestPlanChange(t, p, formResourceTestChange{questions: map[string]string{"q1": "Old"}, omitBlocks: true})
	if formResourceTestHasErrors(plan.Diagnostics) {
		t.Fatal("baseline plan failed")
	}
	nullTitle := func(input *tfprotov6.DynamicValue) *tfprotov6.DynamicValue {
		value, err := input.Unmarshal(p.typ)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]tftypes.Value
		if err := value.As(&fields); err != nil {
			t.Fatal(err)
		}
		fields["question_titles"] = tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, map[string]tftypes.Value{"q1": tftypes.NewValue(tftypes.String, nil)})
		output, err := tfprotov6.NewDynamicValue(p.typ, tftypes.NewValue(p.typ, fields))
		if err != nil {
			t.Fatal(err)
		}
		return &output
	}
	before := len(api.calls)
	result, err := p.server.PlanResourceChange(context.Background(), &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, ProposedNewState: nullTitle(plan.PlannedState), Config: nullTitle(config)})
	if err != nil || !formResourceTestHasErrors(result.Diagnostics) {
		t.Fatal("null question title was accepted")
	}
	if len(api.calls) != before {
		t.Fatal("null question title reached the API")
	}
}

func formResourceTestReplacementWithNullPassword(t *testing.T) {
	api := &formResourceTestAPI{settingsMode: "replace", alwaysNullPassword: true}
	p := formResourceTestNew(t, api)
	p.apply("["+formResourceTestTitle+"]", "DRAFT")
	api.settings = map[string]any{"password": nil, "isClosed": false, "language": "fr"}
	initial := `{"isClosed":false}`
	if result := formResourceTestApplyChange(t, p, formResourceTestChange{settings: &initial}); formResourceTestHasErrors(result.Diagnostics) {
		t.Fatal("management start failed")
	}
	before := len(api.calls)
	target := `{"isClosed":true}`
	result := formResourceTestApplyChange(t, p, formResourceTestChange{settings: &target})
	text := formResourceTestDiagnosticText(result.Diagnostics)
	if !formResourceTestHasErrors(result.Diagnostics) || !strings.Contains(text, "Unmanaged settings changed") || !strings.Contains(text, "language") {
		t.Fatal("replacement loss of an unmanaged setting was not diagnosed")
	}
	writes := 0
	for _, call := range api.calls[before:] {
		if call == "PATCH /forms/form1" {
			writes++
		}
	}
	if writes != 1 {
		t.Fatalf("form patch count = %d, want 1", writes)
	}
	if len(api.lastSettings) != 1 || api.lastSettings["isClosed"] != true {
		t.Fatalf("patch settings = %v", api.lastSettings)
	}
	if len(api.settings) != 1 {
		t.Fatal("mock did not replace settings")
	}
}

func formResourceTestPatchRequestedSettingsOnly(t *testing.T) {
	api := &formResourceTestAPI{}
	p := formResourceTestNew(t, api)
	p.apply("["+formResourceTestTitle+"]", "DRAFT")
	api.settings = map[string]any{"password": nil, "isClosed": false, "language": "fr"}
	api.questions = map[string]string{"q1": "Old"}
	initial := `{"isClosed":false}`
	if result := formResourceTestApplyChange(t, p, formResourceTestChange{settings: &initial, questions: map[string]string{"q1": "Old"}}); formResourceTestHasErrors(result.Diagnostics) {
		t.Fatal("management start failed")
	}
	target := `{"isClosed":true}`
	result := formResourceTestApplyChange(t, p, formResourceTestChange{settings: &target, questions: map[string]string{"q1": "New"}})
	if formResourceTestHasErrors(result.Diagnostics) || api.questions["q1"] != "New" {
		t.Fatal("settings and question update failed")
	}
	if len(api.lastSettings) != 1 || api.lastSettings["isClosed"] != true {
		t.Fatalf("patch after a question update carried settings = %v", api.lastSettings)
	}
}

func formResourceTestCreateWithoutSettingsObject(t *testing.T) {
	for _, mode := range []string{"null", "absent", "array", "string"} {
		t.Run(mode, func(t *testing.T) {
			api := &formResourceTestAPI{readSettings: mode}
			p := formResourceTestNew(t, api)
			result := formResourceTestCreatePassword(t, p, "synthetic-secret")
			if !api.createPasswordPresent {
				t.Fatal("create did not send the password")
			}
			if !formResourceTestHasErrors(result.Diagnostics) {
				t.Fatal("create without a readable settings object succeeded")
			}
			if !formResourceTestStateFields(t, p, result.NewState)["password_version"].IsNull() {
				t.Fatal("failed create recorded a password version")
			}
		})
	}
}

// A settings object without the password key confirms nothing about the password.
func formResourceTestPasswordKeyAbsent(t *testing.T) {
	t.Run("create", func(t *testing.T) {
		api := &formResourceTestAPI{hidePassword: true}
		p := formResourceTestNew(t, api)
		created := formResourceTestCreatePassword(t, p, "synthetic-secret")
		var marked bool
		if err := formResourceTestStateFields(t, p, created.NewState)["creation_unverified"].As(&marked); err != nil || !formResourceTestHasErrors(created.Diagnostics) || !marked {
			t.Fatalf("unconfirmed password was accepted: %v %v", marked, err)
		}
	})
	t.Run("update", func(t *testing.T) {
		api := &formResourceTestAPI{}
		p := formResourceTestNew(t, api)
		p.apply("["+formResourceTestTitle+"]", "DRAFT")
		api.settings = map[string]any{"password": nil}
		password, first, second := "synthetic-secret", int64(1), int64(2)
		written := formResourceTestApplyChange(t, p, formResourceTestChange{password: &password, version: &first})
		if formResourceTestHasErrors(written.Diagnostics) {
			t.Fatal("verified password write failed")
		}
		p.state, api.hidePassword = written.NewState, true
		result := formResourceTestApplyChange(t, p, formResourceTestChange{password: &password, version: &second})
		var version big.Float
		if err := formResourceTestStateFields(t, p, result.NewState)["password_version"].As(&version); err != nil || !formResourceTestHasErrors(result.Diagnostics) || version.Cmp(big.NewFloat(1)) != 0 {
			t.Fatalf("password_version advanced without the key: %v %v", &version, err)
		}
	})
	for name, set := range map[string]func(*formResourceTestAPI){
		"unmanaged_password_disappears": func(api *formResourceTestAPI) {
			api.settings, api.hidePasswordAfterPatch = map[string]any{"password": "existing"}, true
		},
		"unmanaged_password_appears": func(api *formResourceTestAPI) {
			api.settings, api.setPasswordOnPatch = map[string]any{"password": nil}, true
		},
	} {
		t.Run(name, func(t *testing.T) {
			api := &formResourceTestAPI{}
			p := formResourceTestNew(t, api)
			p.apply("["+formResourceTestTitle+"]", "DRAFT")
			set(api)
			result := formResourceTestApplyChange(t, p, formResourceTestChange{status: "PUBLISHED"})
			if !strings.Contains(formResourceTestDiagnosticText(result.Diagnostics), "password") || !formResourceTestHasErrors(result.Diagnostics) {
				t.Fatalf("password change was not reported: %v", result.Diagnostics)
			}
		})
	}
}

func formResourceTestUnverifiedCreate(t *testing.T) {
	for _, tc := range []struct {
		name string
		api  formResourceTestAPI
	}{
		{"read denied", formResourceTestAPI{failMethod: "GET", failStatus: 403, failures: 1}},
		{"response mismatch", formResourceTestAPI{badCreateStatus: true}},
		{"read mismatch", formResourceTestAPI{alterCreate: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := tc.api
			p := formResourceTestNew(t, &api)
			config := p.values("["+formResourceTestTitle+","+formResourceTestText+"]", "DRAFT", nil, nil)
			proposed := p.values("["+formResourceTestTitle+","+formResourceTestText+"]", "DRAFT", tftypes.UnknownValue, tftypes.UnknownValue)
			ctx := context.Background()
			plan, err := p.server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, ProposedNewState: proposed, Config: config})
			if err != nil || formResourceTestHasErrors(plan.Diagnostics) {
				t.Fatal("create did not plan")
			}
			created, err := p.server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, PlannedState: plan.PlannedState, Config: config, PlannedPrivate: plan.PlannedPrivate})
			if err != nil || !formResourceTestHasErrors(created.Diagnostics) || !p.hasID(created.NewState) {
				t.Fatalf("unverified create: %v %v", created, err)
			}
			if !strings.Contains(formResourceTestDiagnosticText(created.Diagnostics), "terraform state rm") {
				t.Fatal("diagnostic lacks the recovery steps")
			}
			before := len(api.calls)
			refreshed, err := p.server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: "tally_form", CurrentState: created.NewState, Private: created.Private})
			if err != nil || !strings.Contains(formResourceTestDiagnosticText(refreshed.Diagnostics), "is not read") {
				t.Fatalf("unverified form was read: %v %v", refreshed, err)
			}
			updated, err := p.server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_form", PriorState: created.NewState, PlannedState: created.NewState, Config: config})
			if err != nil || !strings.Contains(formResourceTestDiagnosticText(updated.Diagnostics), "is not updated") {
				t.Fatalf("unverified form was updated: %v %v", updated, err)
			}
			// Terraform does not pass the stored private state to the delete half of a replacement.
			deleted, err := p.server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_form", PriorState: created.NewState, PlannedState: p.null(), Config: p.null()})
			if err != nil || !formResourceTestHasErrors(deleted.Diagnostics) || !p.hasID(deleted.NewState) || !api.exists {
				t.Fatalf("unverified form was deleted: %v %v", deleted, err)
			}
			if len(api.calls) != before {
				t.Fatalf("an unverified form reached the API: %v", api.calls[before:])
			}
		})
	}
	t.Run("verified", func(t *testing.T) {
		api := &formResourceTestAPI{}
		p := formResourceTestNew(t, api)
		created := formResourceTestCreatePassword(t, p, "synthetic-secret")
		if formResourceTestHasErrors(created.Diagnostics) {
			t.Fatal("create failed")
		}
		deleted, err := p.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_form", PriorState: created.NewState, PlannedState: p.null(), Config: p.null(), PlannedPrivate: created.Private})
		if err != nil || formResourceTestHasErrors(deleted.Diagnostics) || api.exists {
			t.Fatalf("verified form was not deleted: %v %v", deleted, err)
		}
	})
}

func formResourceTestReviewSuite(t *testing.T) {
	t.Run("update_without_settings_object", func(t *testing.T) {
		for _, mode := range []string{"null", "absent", "array", "string"} {
			for _, clear := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s_clear_%t", mode, clear), func(t *testing.T) {
					api := &formResourceTestAPI{}
					p := formResourceTestNew(t, api)
					p.apply("["+formResourceTestTitle+"]", "DRAFT")
					api.settings = map[string]any{"password": nil}
					password, first, second := "synthetic-secret", int64(1), int64(2)
					written := formResourceTestApplyChange(t, p, formResourceTestChange{password: &password, version: &first})
					if formResourceTestHasErrors(written.Diagnostics) {
						t.Fatal("verified password write failed")
					}
					api.lastSettings, api.afterPatchSettings = nil, mode
					change := formResourceTestChange{password: &password, version: &second}
					if clear {
						change = formResourceTestChange{clear: true, version: &second}
					}
					result := formResourceTestApplyChange(t, p, change)
					if api.lastSettings == nil {
						t.Fatal("password change was not sent")
					}
					if !formResourceTestHasErrors(result.Diagnostics) {
						t.Fatal("password change without a readable settings object succeeded")
					}
					var version big.Float
					if err := formResourceTestStateFields(t, p, result.NewState)["password_version"].As(&version); err != nil || version.Cmp(big.NewFloat(1)) != 0 {
						t.Fatalf("password_version advanced: %v %v", &version, err)
					}
				})
			}
		}
	})
	t.Run("password_key_absent", formResourceTestPasswordKeyAbsent)
	t.Run("create_without_settings_object", formResourceTestCreateWithoutSettingsObject)
	t.Run("unverified_create", formResourceTestUnverifiedCreate)
	t.Run("patch_requested_settings_only", formResourceTestPatchRequestedSettingsOnly)
	t.Run("password", formResourceTestPasswordReview)
	t.Run("title_failure", formResourceTestTitleFailureBeforePublish)
	t.Run("drift", formResourceTestReviewDrift)
	t.Run("observed_state", formResourceTestReviewObservedState)
	t.Run("unmanaged_diagnostics", formResourceTestUnmanagedDiagnostics)
	t.Run("invalid_password", formResourceTestInvalidPasswordValues)
	t.Run("null_question_title", formResourceTestNullQuestionTitle)
	t.Run("replacement_null_password", formResourceTestReplacementWithNullPassword)
}
