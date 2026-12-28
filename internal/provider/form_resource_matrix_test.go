package provider_test

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
)

func formResourceTestUpdateMatrix(t *testing.T) {
	settingsModes := []string{"merge", "replace", "ignore", "drop-omitted"}
	nullModes := []string{"store", "omit", "ignore"}
	questionModes := []string{"stable", "blocks", "mention"}
	blockModes := []string{"stable", "title", "delete"}
	passwordModes := []string{"null", "value", "hidden"}
	faults := []string{"none", "reject", "lost-response", "get-form", "get-questions", "wrong-id"}
	lists := []string{"normal", "missing", "deleted", "duplicate", "missing-array", "403", "404"}
	initial := "[" + formResourceTestTitle + "," + formResourceTestText + "]"
	reordered := "[" + formResourceTestText + "," + formResourceTestTitle + "]"
	for mask := 1; mask < 16; mask++ {
		for variant := 0; variant < 28; variant++ {
			name := fmt.Sprintf("mask_%02d_variant_%02d", mask, variant)
			t.Run(name, func(t *testing.T) {
				api := &formResourceTestAPI{}
				p := formResourceTestNew(t, api)
				p.apply(initial, "DRAFT")
				api.settings = map[string]any{"password": nil, "language": "fr", "closeMessageTitle": "old", "styles": map[string]any{"mention": map[string]any{"title": "Old"}}}
				api.questions = map[string]string{"q1": "Old", "outside": "Untouched"}
				api.settingsMode = settingsModes[variant%len(settingsModes)]
				api.nullMode = nullModes[(variant/4)%len(nullModes)]
				api.questionMode = questionModes[(variant/7)%len(questionModes)]
				api.blockMode = blockModes[(variant/11)%len(blockModes)]
				passwordMode := passwordModes[(variant/5)%len(passwordModes)]
				if passwordMode != "null" {
					api.settings["password"] = "existing"
				}
				api.hidePassword = passwordMode == "hidden"
				api.fault = faults[(variant/3)%len(faults)]
				switch lists[(variant/2)%len(lists)] {
				case "missing":
					delete(api.questions, "q1")
				case "deleted":
					api.questionDeleted = map[string]bool{"q1": true}
				case "duplicate":
					api.questionDuplicate = true
				case "missing-array":
					api.questionAbsent = true
				case "403":
					api.questionStatus = 403
				case "404":
					api.questionStatus = 404
				}
				target := `{"closeMessageTitle":null}`
				change := formResourceTestChange{omitBlocks: mask&4 == 0}
				if mask&1 != 0 {
					change.settings = &target
				}
				if mask&2 != 0 {
					change.status = "PUBLISHED"
				}
				if mask&4 != 0 {
					change.blocks = &reordered
				}
				if mask&8 != 0 {
					change.questions = map[string]string{"q1": "New"}
				}
				if api.fault == "reject" {
					api.failMethod, api.failStatus, api.failures = "PATCH", 500, 1
				}
				before := len(api.calls)
				plan, config := formResourceTestPlanChange(t, p, change)
				if formResourceTestHasErrors(plan.Diagnostics) {
					if mask&4 == 0 || mask&8 == 0 {
						t.Fatalf("unexpected planning error: %v", plan.Diagnostics)
					}
					for _, call := range api.calls[before:] {
						if strings.HasPrefix(call, "PATCH ") {
							t.Fatal("planning rejection wrote to the API")
						}
					}
					return
				}
				if mask&4 != 0 && mask&8 != 0 {
					t.Fatal("simultaneous block and question changes planned")
				}
				if len(plan.RequiresReplace) != 0 {
					t.Fatal("ordinary update requires replacement")
				}
				result, err := p.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, PlannedState: plan.PlannedState, Config: config, PlannedPrivate: plan.PlannedPrivate})
				if err != nil {
					t.Fatal(err)
				}
				counts := map[string]int{}
				for _, call := range api.calls[before:] {
					if strings.HasPrefix(call, "PATCH ") {
						counts[call]++
						if counts[call] > 1 {
							t.Fatalf("repeated write: %s", call)
						}
					}
				}
				writesSettings, writesQuestion := mask&1 != 0, mask&8 != 0
				list := lists[(variant/2)%len(lists)]
				wantError := (writesQuestion && (list != "normal" || api.fault == "get-questions" || api.fault == "wrong-id")) ||
					api.fault == "reject" || api.fault == "lost-response" || api.fault == "get-form" ||
					(writesSettings && (passwordMode != "null" || api.settingsMode == "ignore" || api.settingsMode == "replace" || api.nullMode != "store")) ||
					(!writesSettings && mask&6 != 0 && api.settingsMode == "drop-omitted")
				if got := formResourceTestHasErrors(result.Diagnostics); got != wantError {
					t.Fatalf("update error = %v, want %v: %v", got, wantError, formResourceTestDiagnosticText(result.Diagnostics))
				}
				if formResourceTestHasErrors(result.Diagnostics) {
					if api.fault == "reject" && len(counts) > 1 {
						t.Fatal("writes continued after rejection")
					}
					if !p.hasID(result.NewState) {
						t.Fatal("failed update lost the form ID")
					}
					prior := p.state
					p.state = result.NewState
					stateStatus := p.field("status")
					p.state = prior
					if stateStatus != "DRAFT" && stateStatus != api.status {
						t.Fatal("failed update recorded an unobserved status")
					}
					return
				}
				p.state = result.NewState
				if p.field("status") != api.status {
					t.Fatal("state status differs from observed form")
				}
				remoteBlocks, err := json.Marshal(api.blocks)
				if err != nil || !formResourceTestSameJSON(p.field("blocks_json"), string(remoteBlocks)) {
					t.Fatal("state blocks differ from observed form")
				}
				if mask&1 != 0 && (api.settings["closeMessageTitle"] != nil || !formResourceTestSameJSON(p.field("settings_json"), target)) {
					t.Fatal("managed settings differ")
				}
				passwordValue, passwordPresent := api.settings["password"]
				if api.settings["language"] != "fr" || (passwordMode == "null" && (!passwordPresent || passwordValue != nil)) || (passwordMode != "null" && (!passwordPresent || passwordValue != "existing")) {
					t.Fatal("unmanaged settings changed on success")
				}
				if mask&8 != 0 && (api.questions["q1"] != "New" || api.questions["outside"] != "Untouched") {
					t.Fatal("managed or unmanaged question differs")
				}
				if mask&8 != 0 && !reflect.DeepEqual(formResourceTestQuestionState(t, p), map[string]string{"q1": "New"}) {
					t.Fatal("question state differs")
				}
				if mask&8 != 0 && api.questionMode == "mention" && !reflect.DeepEqual(api.settings["styles"], map[string]any{"mention": map[string]any{"title": "New"}}) {
					t.Fatal("question side effect was overwritten")
				}
			})
		}
	}
}
