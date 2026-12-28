package provider_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/takeokunn/terraform-provider-tally/internal/provider"
	"github.com/takeokunn/terraform-provider-tally/internal/testharness"
)

const formResourceTestTitle = `{"uuid":"11111111-1111-4111-8111-111111111111","type":"FORM_TITLE","groupUuid":"11111111-1111-4111-8111-111111111111","groupType":"FORM_TITLE","payload":{"title":"Example"}}`
const formResourceTestText = `{"uuid":"22222222-2222-4222-8222-222222222222","type":"TEXT","groupUuid":"22222222-2222-4222-8222-222222222222","groupType":"TEXT","payload":{"html":"hello"}}`
const formResourceTestInput = `{"uuid":"22222222-2222-4222-8222-222222222222","type":"INPUT_TEXT","groupUuid":"22222222-2222-4222-8222-222222222222","groupType":"INPUT_TEXT","payload":{}}`
const formResourceTestTitleWithReference = `{"uuid":"11111111-1111-4111-8111-111111111111","type":"FORM_TITLE","groupUuid":"11111111-1111-4111-8111-111111111111","groupType":"FORM_TITLE","payload":{"title":"Example","mentions":[{"uuid":"44444444-4444-4444-8444-444444444444","field":{"uuid":"22222222-2222-4222-8222-222222222222","type":"INPUT_FIELD","questionType":"INPUT_TEXT","blockGroupUuid":"22222222-2222-4222-8222-222222222222","title":"Field"}}]}}`

type formResourceTestAPI struct {
	exists                bool
	denied                bool
	status                string
	name                  string
	blocks                []any
	settings              map[string]any
	calls                 []string
	badCreate             bool
	badRead               bool
	wrongReadID           bool
	badUpdate             bool
	deleteMissing         bool
	deleteStatus          int
	createdFolder         string
	createdTemplate       string
	createdWorkspace      string
	failMethod            string
	failStatus            int
	failures              int
	alterCreate           bool
	ignoreBlocks          bool
	wrongUpdateID         bool
	settingsMode          string
	nullMode              string
	questions             map[string]string
	questionMode          string
	questionPatches       int
	failQuestionAt        int
	questionStatus        int
	questionAbsent        bool
	questionDuplicate     bool
	questionDeleted       map[string]bool
	questionNoTitle       map[string]bool
	questionWrongForm     bool
	hasDraftBlocks        bool
	blockMode             string
	hidePassword          bool
	alwaysNullPassword    bool
	fault                 string
	patchSeen             bool
	ignoreCreatePassword  bool
	ignorePasswordUpdate  bool
	wrongQuestionForm     bool
	lastSettings          map[string]any
	createPasswordPresent bool
	changeLanguageOnPatch bool
	rewriteTextOnPatch    bool
	keepOnDelete          bool
	readSettings          string
	afterPatchSettings    string
	badCreateStatus       bool

	hidePasswordAfterPatch bool
	setPasswordOnPatch     bool
	readFolder             string
	otherName              bool
}

func (a *formResourceTestAPI) RoundTrip(req *http.Request) (*http.Response, error) {
	a.calls = append(a.calls, req.Method+" "+req.URL.Path)
	if a.patchSeen && req.Method == "GET" && ((a.fault == "get-form" && req.URL.Path == "/forms/form1") || (a.fault == "get-questions" && req.URL.Path == "/forms/form1/questions")) {
		return &http.Response{StatusCode: 403, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{}`)), Request: req}, nil
	}
	if req.Method == a.failMethod && a.failures > 0 {
		a.failures--
		if a.failStatus == 0 {
			return nil, fmt.Errorf("injected transport failure")
		}
		return &http.Response{StatusCode: a.failStatus, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{}`)), Request: req}, nil
	}
	status := 200
	var value any = map[string]any{}
	if a.denied {
		status = 403
	} else {
		switch {
		case req.Method == "POST" && req.URL.Path == "/forms":
			if a.exists {
				status = 409
				break
			}
			var body struct {
				Status   string         `json:"status"`
				Blocks   []any          `json:"blocks"`
				Settings map[string]any `json:"settings"`
				Folder   string         `json:"folderId"`
				Template string         `json:"templateId"`
				Owner    string         `json:"workspaceId"`
			}
			if json.NewDecoder(req.Body).Decode(&body) != nil {
				return nil, fmt.Errorf("invalid JSON")
			}
			a.exists = true
			a.status = body.Status
			a.blocks = body.Blocks
			if a.alterCreate && len(a.blocks) > 1 {
				a.blocks[0], a.blocks[1] = a.blocks[1], a.blocks[0]
			}
			a.settings = body.Settings
			_, a.createPasswordPresent = body.Settings["password"]
			if a.ignoreCreatePassword && a.settings != nil {
				a.settings["password"] = nil
			}
			a.createdFolder, a.createdTemplate, a.createdWorkspace = body.Folder, body.Template, body.Owner
			for _, raw := range a.blocks {
				block := raw.(map[string]any)
				if block["type"] == "FORM_TITLE" {
					payload := block["payload"].(map[string]any)
					if title, ok := payload["title"].(string); ok {
						a.name = title
					} else if html, ok := payload["html"].(string); ok {
						a.name = html
					}
				}
			}
			if a.otherName {
				a.name = "Other"
			}
			status = 201
			value = map[string]any{"id": "form1", "workspaceId": "work1", "status": a.status, "name": a.name}
			if a.badCreate {
				value = map[string]any{"error": "invalid"}
			}
			if a.badCreateStatus {
				value.(map[string]any)["status"] = "PUBLISHED"
			}
		case req.Method == "GET" && req.URL.Path == "/forms/form1":
			if !a.exists {
				status = 404
				break
			}
			value = map[string]any{"id": "form1", "workspaceId": "work1", "status": a.status, "name": a.name, "blocks": a.blocks, "settings": a.settings}
			if (a.hidePassword || (a.hidePasswordAfterPatch && a.patchSeen)) && a.settings != nil {
				settings := make(map[string]any, len(a.settings))
				for key, item := range a.settings {
					if key != "password" {
						settings[key] = item
					}
				}
				value.(map[string]any)["settings"] = settings
			}
			if a.alwaysNullPassword && a.settings != nil {
				settings := make(map[string]any, len(a.settings)+1)
				for key, item := range a.settings {
					settings[key] = item
				}
				settings["password"] = nil
				value.(map[string]any)["settings"] = settings
			}
			mode := a.readSettings
			if a.afterPatchSettings != "" && a.lastSettings != nil {
				mode = a.afterPatchSettings
			}
			switch mode {
			case "null":
				value.(map[string]any)["settings"] = nil
			case "absent":
				delete(value.(map[string]any), "settings")
			case "array":
				value.(map[string]any)["settings"] = []any{}
			case "string":
				value.(map[string]any)["settings"] = "settings"
			}
			if a.readFolder != "" {
				value.(map[string]any)["folderId"] = a.readFolder
			}
			if a.hasDraftBlocks {
				value.(map[string]any)["hasDraftBlocks"] = true
			}
			if a.wrongReadID {
				value.(map[string]any)["id"] = "other"
			}
			if a.badRead {
				value = map[string]any{}
			}
		case req.Method == "GET" && req.URL.Path == "/forms/form1/questions":
			if !a.exists {
				status = 404
				break
			}
			if a.questionStatus != 0 {
				status = a.questionStatus
				break
			}
			if a.questionAbsent {
				value = map[string]any{}
				break
			}
			questions := make([]any, 0, len(a.questions))
			for id, title := range a.questions {
				question := map[string]any{"id": id, "formId": "form1", "title": title}
				if a.questionDeleted[id] {
					question["isDeleted"] = true
				}
				if a.questionNoTitle[id] {
					delete(question, "title")
				}
				if a.questionWrongForm {
					question["formId"] = "other"
				}
				questions = append(questions, question)
				if a.questionDuplicate {
					questions = append(questions, question)
				}
			}
			value = map[string]any{"questions": questions}
		case req.Method == "PATCH" && strings.HasPrefix(req.URL.Path, "/forms/form1/questions/"):
			id := strings.TrimPrefix(req.URL.Path, "/forms/form1/questions/")
			a.questionPatches++
			if a.failQuestionAt == a.questionPatches {
				status = 500
				break
			}
			if _, ok := a.questions[id]; !ok {
				status = 404
				break
			}
			var body struct {
				Title string `json:"title"`
			}
			if json.NewDecoder(req.Body).Decode(&body) != nil {
				return nil, fmt.Errorf("invalid question JSON")
			}
			a.questions[id] = body.Title
			a.patchSeen = true
			value = map[string]any{"id": id, "formId": "form1", "title": body.Title}
			if a.wrongQuestionForm {
				value.(map[string]any)["formId"] = "wrong"
			}
			if a.fault == "wrong-id" {
				value = map[string]any{"id": "wrong"}
			}
			if a.questionMode == "mention" {
				a.settings["styles"] = map[string]any{"mention": map[string]any{"title": body.Title}}
			}
			if a.questionMode == "drop-language" {
				delete(a.settings, "language")
			}
			if a.questionMode == "blocks" {
				for _, raw := range a.blocks {
					block := raw.(map[string]any)
					if block["type"] == "FORM_TITLE" {
						block["payload"].(map[string]any)["html"] = body.Title
					}
				}
			}
		case req.Method == "PATCH" && (req.URL.Path == "/forms/form1" || req.URL.Path == "/forms/form1/blocks"):
			if !a.exists {
				status = 404
				break
			}
			var body map[string]json.RawMessage
			if json.NewDecoder(req.Body).Decode(&body) != nil {
				return nil, fmt.Errorf("invalid JSON")
			}
			if b, ok := body["blocks"]; ok && !a.ignoreBlocks {
				if json.Unmarshal(b, &a.blocks) != nil {
					return nil, fmt.Errorf("invalid blocks")
				}
				if a.blockMode == "title" {
					a.questions["q1"] = "From block"
				}
				if a.blockMode == "delete" {
					delete(a.questions, "q1")
				}
			}
			if b, ok := body["status"]; ok {
				if json.Unmarshal(b, &a.status) != nil {
					return nil, fmt.Errorf("invalid status")
				}
			}
			if b, ok := body["name"]; ok {
				if json.Unmarshal(b, &a.name) != nil {
					return nil, fmt.Errorf("invalid name")
				}
			}
			if settings, ok := body["settings"]; ok {
				var requested map[string]any
				if json.Unmarshal(settings, &requested) != nil || requested == nil {
					return nil, fmt.Errorf("invalid settings")
				}
				a.lastSettings = make(map[string]any, len(requested))
				for key, item := range requested {
					a.lastSettings[key] = item
				}
				if a.ignorePasswordUpdate {
					delete(requested, "password")
				}
				if a.settingsMode != "ignore" {
					if a.settingsMode == "replace" || a.settings == nil {
						a.settings = map[string]any{}
					}
					for key, item := range requested {
						if item == nil && a.nullMode == "omit" {
							delete(a.settings, key)
							continue
						}
						if item == nil && a.nullMode == "ignore" {
							continue
						}
						a.settings[key] = item
					}
				}
			} else if a.settingsMode == "drop-omitted" {
				a.settings = map[string]any{}
			}
			if a.rewriteTextOnPatch {
				a.blocks[1].(map[string]any)["payload"] = map[string]any{"html": "rewritten"}
			}
			if a.changeLanguageOnPatch {
				a.settings["language"] = "zh-CN"
			}
			if a.setPasswordOnPatch {
				a.settings["password"] = "set-elsewhere"
			}
			if req.URL.Path == "/forms/form1" {
				value = map[string]any{"id": "form1"}
				if a.wrongUpdateID {
					value = map[string]any{"id": "other"}
				}
			} else {
				value = a.blocks[0]
			}
			if a.badUpdate {
				value = map[string]any{}
			}
			a.patchSeen = true
		case req.Method == "DELETE" && req.URL.Path == "/forms/form1":
			if !a.exists {
				status = 404
				break
			}
			if a.deleteMissing {
				status = 404
				break
			}
			a.exists = a.keepOnDelete
			status = 204
			if a.deleteStatus != 0 {
				status = a.deleteStatus
			}
		default:
			return nil, fmt.Errorf("unexpected request %s %s", req.Method, req.URL.Path)
		}
	}
	if req.Method == "PATCH" && a.patchSeen && a.fault == "lost-response" {
		return nil, fmt.Errorf("injected lost response")
	}
	b, _ := json.Marshal(value)
	if status == 204 {
		b = nil
	}
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(string(b))), Request: req}, nil
}

type formResourceTestProtocol struct {
	t      *testing.T
	server tfprotov6.ProviderServer
	typ    tftypes.Type
	state  *tfprotov6.DynamicValue
}

func formResourceTestNew(t *testing.T, api *formResourceTestAPI) *formResourceTestProtocol {
	t.Helper()
	ctx := context.Background()
	s := testharness.Server(api, []func() resource.Resource{provider.NewFormResource}, nil)
	schemas, err := s.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil || len(schemas.Diagnostics) > 0 {
		t.Fatalf("schema: %v %v", err, schemas.Diagnostics)
	}
	pt := schemas.Provider.ValueType()
	config, err := tfprotov6.NewDynamicValue(pt, tftypes.NewValue(pt, map[string]tftypes.Value{}))
	if err != nil {
		t.Fatal(err)
	}
	configured, err := s.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: &config})
	if err != nil || len(configured.Diagnostics) > 0 {
		t.Fatalf("configure: %v %v", err, configured.Diagnostics)
	}
	p := &formResourceTestProtocol{t: t, server: s, typ: schemas.ResourceSchemas["tally_form"].ValueType()}
	p.state = p.null()
	return p
}
func (p *formResourceTestProtocol) null() *tfprotov6.DynamicValue {
	p.t.Helper()
	v, err := tfprotov6.NewDynamicValue(p.typ, tftypes.NewValue(p.typ, nil))
	if err != nil {
		p.t.Fatal(err)
	}
	return &v
}
func (p *formResourceTestProtocol) values(blocks string, status string, id any, name any) *tfprotov6.DynamicValue {
	p.t.Helper()
	obj := p.typ.(tftypes.Object)
	fields := map[string]tftypes.Value{}
	for key, typ := range obj.AttributeTypes {
		fields[key] = tftypes.NewValue(typ, nil)
	}
	fields["workspace_id"] = tftypes.NewValue(tftypes.String, "work1")
	fields["blocks_json"] = tftypes.NewValue(tftypes.String, blocks)
	fields["status"] = tftypes.NewValue(tftypes.String, status)
	fields["id"] = tftypes.NewValue(tftypes.String, id)
	fields["name"] = tftypes.NewValue(tftypes.String, name)
	v, err := tfprotov6.NewDynamicValue(p.typ, tftypes.NewValue(p.typ, fields))
	if err != nil {
		p.t.Fatal(err)
	}
	return &v
}
func (p *formResourceTestProtocol) apply(blocks, status string) {
	p.t.Helper()
	ctx := context.Background()
	old, err := p.state.Unmarshal(p.typ)
	if err != nil {
		p.t.Fatal(err)
	}
	id, name := any(tftypes.UnknownValue), any(tftypes.UnknownValue)
	if !old.IsNull() {
		var fields map[string]tftypes.Value
		if err := old.As(&fields); err != nil {
			p.t.Fatal(err)
		}
		var priorID string
		if err := fields["id"].As(&priorID); err != nil {
			p.t.Fatal(err)
		}
		id = priorID
		name = tftypes.UnknownValue
	}
	config := p.values(blocks, status, nil, nil)
	proposed := p.values(blocks, status, id, name)
	plan, err := p.server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, ProposedNewState: proposed, Config: config})
	if err != nil || len(plan.Diagnostics) > 0 {
		p.t.Fatalf("plan: %v %v", err, plan.Diagnostics)
	}
	if len(plan.RequiresReplace) != 0 {
		p.t.Fatal("ordinary form change requires replacement")
	}
	applied, err := p.server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, PlannedState: plan.PlannedState, Config: config, PlannedPrivate: plan.PlannedPrivate})
	if err != nil || len(applied.Diagnostics) > 0 {
		p.t.Fatalf("apply: %v %v", err, applied.Diagnostics)
	}
	p.state = applied.NewState
}
func (p *formResourceTestProtocol) read() []*tfprotov6.Diagnostic {
	p.t.Helper()
	result, err := p.server.ReadResource(context.Background(), &tfprotov6.ReadResourceRequest{TypeName: "tally_form", CurrentState: p.state})
	if err != nil {
		p.t.Fatal(err)
	}
	if !formResourceTestHasErrors(result.Diagnostics) {
		p.state = result.NewState
	} else if result.NewState != nil && p.managed() && !p.hasID(result.NewState) {
		p.t.Fatal("read failure returned state without the known ID")
	}
	return result.Diagnostics
}
func formResourceTestHasErrors(diagnostics []*tfprotov6.Diagnostic) bool {
	for _, diagnostic := range diagnostics {
		if diagnostic.Severity == tfprotov6.DiagnosticSeverityError {
			return true
		}
	}
	return false
}

func formResourceTestDiagnosticText(diagnostics []*tfprotov6.Diagnostic) string {
	var text strings.Builder
	for _, diagnostic := range diagnostics {
		text.WriteString(diagnostic.Summary)
		text.WriteByte('\n')
		text.WriteString(diagnostic.Detail)
		text.WriteByte('\n')
		if diagnostic.Attribute != nil {
			text.WriteString(fmt.Sprint(diagnostic.Attribute))
			text.WriteByte('\n')
		}
	}
	return text.String()
}
func (p *formResourceTestProtocol) hasID(state *tfprotov6.DynamicValue) bool {
	p.t.Helper()
	if state == nil {
		return false
	}
	v, err := state.Unmarshal(p.typ)
	if err != nil || v.IsNull() {
		return false
	}
	var fields map[string]tftypes.Value
	if v.As(&fields) != nil {
		return false
	}
	var id string
	return fields["id"].As(&id) == nil && id == "form1"
}
func (p *formResourceTestProtocol) delete() {
	p.t.Helper()
	result, err := p.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, PlannedState: p.null(), Config: p.null()})
	if err != nil || len(result.Diagnostics) > 0 {
		p.t.Fatalf("delete: %v %v", err, result.Diagnostics)
	}
	p.state = result.NewState
}
func (p *formResourceTestProtocol) importID(id string) []*tfprotov6.Diagnostic {
	p.t.Helper()
	result, err := p.server.ImportResourceState(context.Background(), &tfprotov6.ImportResourceStateRequest{TypeName: "tally_form", ID: id})
	if err != nil {
		p.t.Fatal(err)
	}
	if len(result.Diagnostics) == 0 {
		p.state = result.ImportedResources[0].State
	}
	return result.Diagnostics
}
func (p *formResourceTestProtocol) plan(blocks, status string, settings *string, titles map[string]string) *tfprotov6.PlanResourceChangeResponse {
	p.t.Helper()
	state, err := p.state.Unmarshal(p.typ)
	if err != nil {
		p.t.Fatal(err)
	}
	var id, name any
	if state.IsNull() {
		id, name = tftypes.UnknownValue, tftypes.UnknownValue
	} else {
		var fields map[string]tftypes.Value
		if err := state.As(&fields); err != nil {
			p.t.Fatal(err)
		}
		var idString, nameString string
		if err := fields["id"].As(&idString); err != nil {
			p.t.Fatal(err)
		}
		if err := fields["name"].As(&nameString); err != nil {
			p.t.Fatal(err)
		}
		id, name = idString, nameString
	}
	config := p.values(blocks, status, nil, nil)
	proposed := p.values(blocks, status, id, name)
	modify := func(input *tfprotov6.DynamicValue) *tfprotov6.DynamicValue {
		value, err := input.Unmarshal(p.typ)
		if err != nil {
			p.t.Fatal(err)
		}
		var fields map[string]tftypes.Value
		if err := value.As(&fields); err != nil {
			p.t.Fatal(err)
		}
		if settings != nil {
			fields["settings_json"] = tftypes.NewValue(tftypes.String, *settings)
		}
		if titles != nil {
			entries := map[string]tftypes.Value{}
			for k, v := range titles {
				entries[k] = tftypes.NewValue(tftypes.String, v)
			}
			fields["question_titles"] = tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, entries)
		}
		result, err := tfprotov6.NewDynamicValue(p.typ, tftypes.NewValue(p.typ, fields))
		if err != nil {
			p.t.Fatal(err)
		}
		return &result
	}
	result, err := p.server.PlanResourceChange(context.Background(), &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, ProposedNewState: modify(proposed), Config: modify(config)})
	if err != nil {
		p.t.Fatal(err)
	}
	return result
}
func (p *formResourceTestProtocol) managed() bool {
	p.t.Helper()
	v, err := p.state.Unmarshal(p.typ)
	if err != nil {
		p.t.Fatal(err)
	}
	return !v.IsNull()
}

func (p *formResourceTestProtocol) field(name string) string {
	p.t.Helper()
	v, err := p.state.Unmarshal(p.typ)
	if err != nil {
		p.t.Fatal(err)
	}
	var fields map[string]tftypes.Value
	if err := v.As(&fields); err != nil {
		p.t.Fatal(err)
	}
	var result string
	if err := fields[name].As(&result); err != nil {
		p.t.Fatal(err)
	}
	return result
}

func formResourceTestSameJSON(a, b string) bool {
	var left, right any
	return json.Unmarshal([]byte(a), &left) == nil && json.Unmarshal([]byte(b), &right) == nil && reflect.DeepEqual(left, right)
}

func formResourceTestQuestionState(t *testing.T, p *formResourceTestProtocol) map[string]string {
	t.Helper()
	value, err := p.state.Unmarshal(p.typ)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]tftypes.Value
	if err := value.As(&fields); err != nil {
		t.Fatal(err)
	}
	var entries map[string]tftypes.Value
	if err := fields["question_titles"].As(&entries); err != nil {
		t.Fatal(err)
	}
	result := map[string]string{}
	for id, value := range entries {
		var title string
		if err := value.As(&title); err != nil {
			t.Fatal(err)
		}
		result[id] = title
	}
	return result
}

func formResourceTestSequences(t *testing.T) {
	initial := "[" + formResourceTestTitle + "," + formResourceTestText + "]"
	reordered := "[" + formResourceTestText + "," + formResourceTestTitle + "]"
	for length := 1; length <= 4; length++ {
		count := 1
		for i := 0; i < length; i++ {
			count *= 7
		}
		for sequence := 0; sequence < count; sequence++ {
			t.Run(fmt.Sprintf("sequence_%d_%d", length, sequence), func(t *testing.T) {
				api := &formResourceTestAPI{}
				p := formResourceTestNew(t, api)
				managed, exists := false, false
				status, blocks := "DRAFT", initial
				setting, title := false, "Old"
				manageSetting, manageTitle := false, false
				steps := sequence
				for step := 0; step < length; step++ {
					action := steps % 7
					steps /= 7
					switch action {
					case 0:
						if !managed && !exists {
							p.apply(initial, "DRAFT")
							managed, exists, status, blocks = true, true, "DRAFT", initial
							setting, title, manageSetting, manageTitle = false, "Old", false, false
							api.settings = map[string]any{"password": nil, "isClosed": false}
							api.questions = map[string]string{"q1": "Old"}
						}
					case 1:
						if managed {
							if d := p.read(); len(d) != 0 {
								t.Fatalf("read: %v", d)
							}
						}
					case 2:
						if managed {
							if status == "DRAFT" {
								status = "PUBLISHED"
							} else {
								status = "DRAFT"
							}
							if blocks == initial {
								blocks = reordered
							} else {
								blocks = initial
							}
							change := formResourceTestChange{blocks: &blocks, status: status}
							if manageSetting {
								value := fmt.Sprintf(`{"isClosed":%t}`, setting)
								change.settings = &value
							}
							if manageTitle {
								change.questions = map[string]string{"q1": title}
							}
							if result := formResourceTestApplyChange(t, p, change); formResourceTestHasErrors(result.Diagnostics) {
								t.Fatal("status and blocks update failed")
							}
						}
					case 3:
						if managed {
							p.delete()
							managed, exists = false, false
						}
					case 4:
						p.state = p.null()
						before := len(api.calls)
						if d := p.importID("form1"); len(d) != 0 {
							t.Fatalf("import: %v", d)
						}
						if len(api.calls) != before {
							t.Fatal("import sent a request")
						}
						if d := p.read(); len(d) != 0 {
							t.Fatalf("import read: %v", d)
						}
						managed = exists
						manageSetting, manageTitle = false, false
					case 5:
						if managed {
							setting = !setting
							value := fmt.Sprintf(`{"isClosed":%t}`, setting)
							change := formResourceTestChange{settings: &value}
							if manageTitle {
								change.questions = map[string]string{"q1": title}
							}
							if result := formResourceTestApplyChange(t, p, change); formResourceTestHasErrors(result.Diagnostics) {
								t.Fatal("setting update failed")
							}
							manageSetting = true
						}
					case 6:
						if managed {
							if title == "Old" {
								title = "New"
							} else {
								title = "Old"
							}
							change := formResourceTestChange{questions: map[string]string{"q1": title}, omitBlocks: true}
							if manageSetting {
								value := fmt.Sprintf(`{"isClosed":%t}`, setting)
								change.settings = &value
							}
							if result := formResourceTestApplyChange(t, p, change); formResourceTestHasErrors(result.Diagnostics) {
								t.Fatal("question update failed")
							}
							manageTitle = true
						}
					}
					if p.managed() != managed || api.exists != exists {
						t.Fatalf("step %d action %d: state or remote differs", step, action)
					}
					if managed && (p.field("id") != "form1" || p.field("status") != status || !formResourceTestSameJSON(p.field("blocks_json"), blocks)) {
						t.Fatalf("step %d action %d: state content differs", step, action)
					}
					if managed && (api.settings["isClosed"] != setting || api.questions["q1"] != title) {
						t.Fatalf("step %d: remote setting or title differs", step)
					}
					if managed && manageSetting && !formResourceTestSameJSON(p.field("settings_json"), fmt.Sprintf(`{"isClosed":%t}`, setting)) {
						t.Fatal("setting state differs")
					}
					if managed && manageTitle && !reflect.DeepEqual(formResourceTestQuestionState(t, p), map[string]string{"q1": title}) {
						t.Fatal("question state differs")
					}
				}
			})
		}
	}
}

func formResourceTestSample(t *testing.T, schemas map[string]any, schema map[string]any) any {
	t.Helper()
	if ref, ok := schema["$ref"].(string); ok {
		return formResourceTestSample(t, schemas, schemas[strings.TrimPrefix(ref, "#/components/schemas/")].(map[string]any))
	}
	for _, key := range []string{"allOf", "oneOf", "anyOf"} {
		if options, ok := schema[key].([]any); ok && len(options) > 0 {
			return formResourceTestSample(t, schemas, options[0].(map[string]any))
		}
	}
	if values, ok := schema["enum"].([]any); ok {
		for _, value := range values {
			if value != nil {
				return value
			}
		}
	}
	switch schema["type"] {
	case "object":
		result := map[string]any{}
		props, _ := schema["properties"].(map[string]any)
		if required, ok := schema["required"].([]any); ok {
			for _, name := range required {
				key := name.(string)
				result[key] = formResourceTestSample(t, schemas, props[key].(map[string]any))
			}
		}
		return result
	case "array":
		result := []any{}
		n, _ := schema["minItems"].(float64)
		for i := 0; i < int(n); i++ {
			result = append(result, formResourceTestSample(t, schemas, schema["items"].(map[string]any)))
		}
		return result
	case "string":
		switch schema["format"] {
		case "uuid":
			return "22222222-2222-4222-8222-222222222222"
		case "uri", "url":
			return "https://example.invalid"
		case "date":
			return "2026-01-01"
		case "date-time":
			return "2026-01-01T00:00:00Z"
		}
		return "example"
	case "number", "integer":
		if n, ok := schema["minimum"].(float64); ok {
			return n
		}
		return 0
	case "boolean":
		return false
	default:
		t.Fatalf("unsupported sample schema: %v", schema)
		return nil
	}
}

func formResourceTestBranches(t *testing.T) {
	data, err := os.ReadFile("../tally/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Components struct {
			Schemas map[string]any `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	schemas := doc.Components.Schemas
	variants := schemas["Block"].(map[string]any)["oneOf"].([]any)
	if len(variants) != 39 {
		t.Fatalf("expected 39 block variants, got %d", len(variants))
	}
	for _, variant := range variants {
		ref := variant.(map[string]any)["$ref"].(string)
		name := strings.TrimPrefix(ref, "#/components/schemas/")
		t.Run(name, func(t *testing.T) {
			if name == "FormTitleBlock" {
				api := &formResourceTestAPI{}
				p := formResourceTestNew(t, api)
				blocks := "[" + formResourceTestTitle + "]"
				p.apply(blocks, "DRAFT")
				if d := p.read(); len(d) != 0 || !formResourceTestSameJSON(p.field("blocks_json"), blocks) {
					t.Fatalf("title round trip: %v", d)
				}
				return
			}
			sample := formResourceTestSample(t, schemas, variant.(map[string]any)).(map[string]any)
			data, err := json.Marshal(sample)
			if err != nil {
				t.Fatal(err)
			}
			blocks := "[" + formResourceTestTitle + "," + string(data) + "]"
			api := &formResourceTestAPI{}
			p := formResourceTestNew(t, api)
			p.apply(blocks, "DRAFT")
			if d := p.read(); len(d) != 0 || !formResourceTestSameJSON(p.field("blocks_json"), blocks) {
				t.Fatalf("block round trip: %v", d)
			}
		})
	}
}

// formResourceTestManyBlocks returns the title and count text blocks with distinct UUIDs.
func formResourceTestManyBlocks(count int) string {
	var b strings.Builder
	b.WriteString("[" + formResourceTestTitle)
	for i := range count {
		id := fmt.Sprintf("%08x-3333-4333-8333-333333333333", i)
		b.WriteString("," + strings.ReplaceAll(formResourceTestText, "22222222-2222-4222-8222-222222222222", id))
	}
	b.WriteString("]")
	return b.String()
}
func formResourceTestInvalid(t *testing.T) {
	title := "[" + formResourceTestTitle + "]"
	wrongGroup := strings.Replace(formResourceTestText, `"groupUuid":"22222222-2222-4222-8222-222222222222"`, `"groupUuid":"not-a-uuid"`, 1)
	invalidType := strings.Replace(formResourceTestText, `"type":"TEXT"`, `"type":"INVALID"`, 1)
	missingReference := strings.Replace(formResourceTestTitleWithReference, `"field":{"uuid":"22222222-2222-4222-8222-222222222222"`, `"field":{"uuid":"33333333-3333-4333-8333-333333333333"`, 1)
	missingGroup := strings.Replace(formResourceTestTitleWithReference, `"blockGroupUuid":"22222222-2222-4222-8222-222222222222",`, "", 1)
	duplicateReferenceID := strings.Replace(formResourceTestTitleWithReference, `"uuid":"44444444-4444-4444-8444-444444444444"`, `"uuid":"22222222-2222-4222-8222-222222222222"`, 1)
	password := `{"password":"protected-value"}`
	nestedPassword := `{"uniqueSubmissionKey":{"password":"protected-value"}}`
	for _, tc := range []struct {
		name, blocks string
		settings     *string
		titles       map[string]string
	}{
		{"not-array", `{}`, nil, nil},
		{"duplicate-id", "[" + formResourceTestTitle + "," + formResourceTestTitle + "]", nil, nil},
		{"invalid-group", "[" + formResourceTestTitle + "," + wrongGroup + "]", nil, nil},
		{"unknown-type", "[" + formResourceTestTitle + "," + invalidType + "]", nil, nil},
		{"missing-field-reference", "[" + missingReference + "," + formResourceTestInput + "]", nil, nil},
		{"missing-field-group", "[" + missingGroup + "," + formResourceTestInput + "]", nil, nil},
		{"duplicate-nested-id", "[" + duplicateReferenceID + "," + formResourceTestInput + "]", nil, nil},
		{"too-many", formResourceTestManyBlocks(65536), nil, nil},
		{"password-in-settings", title, &password, nil},
		{"nested-password", title, &nestedPassword, nil},
		{"question-change", title, nil, map[string]string{"question1": "Changed"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := &formResourceTestAPI{}
			p := formResourceTestNew(t, api)
			result := p.plan(tc.blocks, "DRAFT", tc.settings, tc.titles)
			if len(result.Diagnostics) == 0 || len(api.calls) != 0 {
				t.Fatal("invalid configuration was not rejected before sending")
			}
			if strings.Contains(formResourceTestDiagnosticText(result.Diagnostics), "protected-value") {
				t.Fatal("diagnostics contain a secret")
			}
			if tc.name == "too-many" && !strings.Contains(formResourceTestDiagnosticText(result.Diagnostics), "at most 65536 blocks") {
				t.Fatal("the block limit did not reject the form")
			}
		})
	}
	t.Run("limit", func(t *testing.T) {
		p := formResourceTestNew(t, &formResourceTestAPI{})
		if result := p.plan(formResourceTestManyBlocks(65535), "DRAFT", nil, nil); formResourceTestHasErrors(result.Diagnostics) {
			t.Fatal("65536 blocks were rejected")
		}
	})
}

func formResourceTestReferences(t *testing.T) {
	blocks := "[" + formResourceTestTitleWithReference + "," + formResourceTestInput + "]"
	api := &formResourceTestAPI{}
	p := formResourceTestNew(t, api)
	p.apply(blocks, "DRAFT")
	if d := p.read(); len(d) != 0 || !formResourceTestSameJSON(p.field("blocks_json"), blocks) {
		t.Fatal("valid field reference did not round trip")
	}
	withValue := strings.Replace(formResourceTestTitleWithReference, `"title":"Field"}}]`, `"title":"Field"},"defaultValue":{"uuid":"ordinary text"}}]`, 1)
	valueBlocks := "[" + withValue + "," + formResourceTestInput + "]"
	api = &formResourceTestAPI{}
	p = formResourceTestNew(t, api)
	p.apply(valueBlocks, "DRAFT")
	if d := p.read(); len(d) != 0 || !formResourceTestSameJSON(p.field("blocks_json"), valueBlocks) {
		t.Fatal("opaque default value did not round trip")
	}
	withNull := strings.Replace(formResourceTestTitleWithReference, `"title":"Field"}}]`, `"title":"Field"},"defaultValue":null}]`, 1)
	nullBlocks := "[" + withNull + "," + formResourceTestInput + "]"
	api = &formResourceTestAPI{}
	p = formResourceTestNew(t, api)
	p.apply(nullBlocks, "DRAFT")
	if d := p.read(); len(d) != 0 || !formResourceTestSameJSON(p.field("blocks_json"), nullBlocks) {
		t.Fatal("explicit null did not round trip")
	}
	omitted := p.plan(blocks, "DRAFT", nil, nil)
	if len(omitted.Diagnostics) != 0 {
		t.Fatal("omitting null did not plan")
	}
	before, err := p.state.Unmarshal(p.typ)
	if err != nil {
		t.Fatal(err)
	}
	after, err := omitted.PlannedState.Unmarshal(p.typ)
	if err != nil {
		t.Fatal(err)
	}
	if before.Equal(after) {
		t.Fatal("explicit null was treated as omission")
	}
}

func formResourceTestUnknown(t *testing.T) {
	blocks := "[" + formResourceTestTitle + "]"
	for _, name := range []string{"workspace_id", "folder_id", "template_id", "status", "blocks_json", "settings_json", "question_titles"} {
		t.Run(name, func(t *testing.T) {
			api := &formResourceTestAPI{}
			p := formResourceTestNew(t, api)
			p.apply(blocks, "DRAFT")
			markUnknown := func(input *tfprotov6.DynamicValue) *tfprotov6.DynamicValue {
				value, err := input.Unmarshal(p.typ)
				if err != nil {
					t.Fatal(err)
				}
				var fields map[string]tftypes.Value
				if err := value.As(&fields); err != nil {
					t.Fatal(err)
				}
				typ := p.typ.(tftypes.Object).AttributeTypes[name]
				fields[name] = tftypes.NewValue(typ, tftypes.UnknownValue)
				result, err := tfprotov6.NewDynamicValue(p.typ, tftypes.NewValue(p.typ, fields))
				if err != nil {
					t.Fatal(err)
				}
				return &result
			}
			config := markUnknown(p.values(blocks, "DRAFT", nil, nil))
			proposed := markUnknown(p.values(blocks, "DRAFT", "form1", "Example"))
			before := len(api.calls)
			plan, err := p.server.PlanResourceChange(context.Background(), &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, ProposedNewState: proposed, Config: config})
			if err != nil || len(plan.Diagnostics) != 0 || len(api.calls) != before {
				t.Fatalf("unknown value did not remain deferred: %v", err)
			}
			result, err := p.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, PlannedState: plan.PlannedState, Config: config})
			if err != nil || len(result.Diagnostics) == 0 || len(api.calls) != before {
				t.Fatal("unknown value reached the API")
			}
		})
	}
}

func formResourceTestImmutable(t *testing.T) {
	blocks := "[" + formResourceTestTitle + "]"
	for _, name := range []string{"workspace_id", "folder_id", "template_id"} {
		t.Run(name, func(t *testing.T) {
			api := &formResourceTestAPI{}
			p := formResourceTestNew(t, api)
			p.apply(blocks, "DRAFT")
			change := func(input *tfprotov6.DynamicValue) *tfprotov6.DynamicValue {
				v, err := input.Unmarshal(p.typ)
				if err != nil {
					t.Fatal(err)
				}
				var fields map[string]tftypes.Value
				if err := v.As(&fields); err != nil {
					t.Fatal(err)
				}
				fields[name] = tftypes.NewValue(tftypes.String, "different")
				result, err := tfprotov6.NewDynamicValue(p.typ, tftypes.NewValue(p.typ, fields))
				if err != nil {
					t.Fatal(err)
				}
				return &result
			}
			before := len(api.calls)
			plan, err := p.server.PlanResourceChange(context.Background(), &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, ProposedNewState: change(p.values(blocks, "DRAFT", "form1", "Example")), Config: change(p.values(blocks, "DRAFT", nil, nil))})
			if err != nil || len(plan.Diagnostics) == 0 || len(plan.RequiresReplace) != 0 || len(api.calls) != before {
				t.Fatal("creation-only change was not rejected without replacement")
			}
		})
	}
}

func formResourceTestCreationOnly(t *testing.T) {
	blocks := "[" + formResourceTestTitle + "]"
	api := &formResourceTestAPI{}
	p := formResourceTestNew(t, api)
	withIDs := func(input *tfprotov6.DynamicValue) *tfprotov6.DynamicValue {
		v, err := input.Unmarshal(p.typ)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]tftypes.Value
		if err := v.As(&fields); err != nil {
			t.Fatal(err)
		}
		fields["folder_id"] = tftypes.NewValue(tftypes.String, "folder1")
		fields["template_id"] = tftypes.NewValue(tftypes.String, "template1")
		result, err := tfprotov6.NewDynamicValue(p.typ, tftypes.NewValue(p.typ, fields))
		if err != nil {
			t.Fatal(err)
		}
		return &result
	}
	config := withIDs(p.values(blocks, "DRAFT", nil, nil))
	proposed := withIDs(p.values(blocks, "DRAFT", tftypes.UnknownValue, tftypes.UnknownValue))
	plan, err := p.server.PlanResourceChange(context.Background(), &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, ProposedNewState: proposed, Config: config})
	if err != nil || len(plan.Diagnostics) != 0 {
		t.Fatal("creation-only attributes did not plan")
	}
	result, err := p.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, PlannedState: plan.PlannedState, Config: config})
	if err != nil || len(result.Diagnostics) != 0 || api.createdFolder != "folder1" || api.createdTemplate != "template1" || api.createdWorkspace != "work1" {
		t.Fatal("creation-only attributes were not sent")
	}
	p.state = result.NewState
	if d := p.read(); len(d) != 0 || p.field("folder_id") != "folder1" || p.field("template_id") != "template1" {
		t.Fatal("creation-only attributes were not retained")
	}
	api.readFolder = "folder2"
	if d := p.read(); len(d) != 0 || p.field("folder_id") != "folder1" {
		t.Fatal("external folder move changed folder_id")
	}
	moved, err := p.server.PlanResourceChange(context.Background(), &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, ProposedNewState: p.state, Config: config})
	if err != nil || len(moved.Diagnostics) != 0 || len(moved.RequiresReplace) != 0 {
		t.Fatal("external folder move did not plan")
	}
	prior, err := p.state.Unmarshal(p.typ)
	if err != nil {
		t.Fatal(err)
	}
	planned, err := moved.PlannedState.Unmarshal(p.typ)
	if err != nil || !prior.Equal(planned) {
		t.Fatal("external folder move produced a change")
	}
	api.readFolder = ""
	removed := p.plan(blocks, "DRAFT", nil, nil)
	if len(removed.Diagnostics) == 0 || len(removed.RequiresReplace) != 0 {
		t.Fatal("removing creation-only attributes did not fail safely")
	}
	p.state = p.null()
	if d := p.importID("form1"); len(d) != 0 {
		t.Fatal("import failed")
	}
	if d := p.read(); len(d) != 0 {
		t.Fatal("import read failed")
	}
	imported, err := p.state.Unmarshal(p.typ)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]tftypes.Value
	if err := imported.As(&fields); err != nil {
		t.Fatal(err)
	}
	if !fields["folder_id"].IsNull() || !fields["template_id"].IsNull() {
		t.Fatal("import invented creation-only attributes")
	}
}

func formResourceTestSettings(t *testing.T) {
	for _, tc := range []struct {
		name, settings, missingKey string
		injectPassword             bool
	}{
		{"explicit-null", `{"closeMessageTitle":null,"isClosed":false}`, "closeMessageTitle", false},
		{"nested-password", `{"uniqueSubmissionKey":{"html":"value"}}`, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			blocks := "[" + formResourceTestTitle + "]"
			api := &formResourceTestAPI{}
			p := formResourceTestNew(t, api)
			plan := p.plan(blocks, "DRAFT", &tc.settings, nil)
			if len(plan.Diagnostics) != 0 {
				t.Fatalf("settings plan: %v", plan.Diagnostics)
			}
			configValue, err := p.values(blocks, "DRAFT", nil, nil).Unmarshal(p.typ)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]tftypes.Value
			if err := configValue.As(&fields); err != nil {
				t.Fatal(err)
			}
			fields["settings_json"] = tftypes.NewValue(tftypes.String, tc.settings)
			config, err := tfprotov6.NewDynamicValue(p.typ, tftypes.NewValue(p.typ, fields))
			if err != nil {
				t.Fatal(err)
			}
			result, err := p.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, PlannedState: plan.PlannedState, Config: &config})
			if err != nil || len(result.Diagnostics) != 0 {
				t.Fatalf("settings create: %v %v", err, result.Diagnostics)
			}
			p.state = result.NewState
			if d := p.read(); len(d) != 0 || !formResourceTestSameJSON(p.field("settings_json"), tc.settings) {
				t.Fatal("settings did not round trip")
			}
			if tc.injectPassword {
				api.settings["uniqueSubmissionKey"] = map[string]any{"html": "value", "password": "protected-value"}
			} else {
				delete(api.settings, tc.missingKey)
			}
			d := p.read()
			if len(d) == 0 || strings.Contains(formResourceTestDiagnosticText(d), "protected-value") || bytes.Contains(p.state.MsgPack, []byte("protected-value")) {
				t.Fatal("unsafe or incomplete settings response was accepted")
			}
		})
	}
}

func formResourceTestExternalChanges(t *testing.T) {
	initial := "[" + formResourceTestTitle + "," + formResourceTestText + "]"
	reordered := "[" + formResourceTestText + "," + formResourceTestTitle + "]"
	api := &formResourceTestAPI{}
	p := formResourceTestNew(t, api)
	p.apply(initial, "DRAFT")
	if err := json.Unmarshal([]byte(reordered), &api.blocks); err != nil {
		t.Fatal(err)
	}
	if d := p.read(); len(d) != 0 || !formResourceTestSameJSON(p.field("blocks_json"), reordered) {
		t.Fatal("external reorder was not detected")
	}
	settings := `{"isClosed":true}`
	before := len(api.calls)
	if d := p.plan(reordered, "DRAFT", &settings, nil).Diagnostics; len(d) != 0 || len(api.calls) != before {
		t.Fatal("settings change did not plan without communication")
	}
	api.exists = false
	if d := p.read(); len(d) != 0 || p.managed() {
		t.Fatal("confirmed deletion did not clear state")
	}
}

func formResourceTestDriftBeforeMutation(t *testing.T) {
	initial := "[" + formResourceTestTitle + "," + formResourceTestText + "]"
	reordered := "[" + formResourceTestText + "," + formResourceTestTitle + "]"
	for _, operation := range []string{"update", "delete"} {
		for _, drift := range []string{"blocks", "status"} {
			t.Run(operation+"_"+drift, func(t *testing.T) {
				api := &formResourceTestAPI{}
				p := formResourceTestNew(t, api)
				p.apply(initial, "DRAFT")
				plan := p.plan(reordered, "DRAFT", nil, nil)
				if len(plan.Diagnostics) != 0 {
					t.Fatal("update did not plan")
				}
				if drift == "blocks" {
					if err := json.Unmarshal([]byte(reordered), &api.blocks); err != nil {
						t.Fatal(err)
					}
				} else {
					api.status = "PUBLISHED"
				}
				before := len(api.calls)
				var result *tfprotov6.ApplyResourceChangeResponse
				var err error
				if operation == "update" {
					config := p.values(reordered, "DRAFT", nil, nil)
					result, err = p.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, PlannedState: plan.PlannedState, Config: config})
				} else {
					result, err = p.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, PlannedState: p.null(), Config: p.null()})
				}
				if err != nil || len(result.Diagnostics) == 0 || !p.hasID(result.NewState) || len(api.calls) != before+1 || api.calls[before] != "GET /forms/form1" {
					t.Fatal("external change was overwritten or state was lost")
				}
			})
		}
	}
}

func formResourceTestNoRetry(t *testing.T) {
	blocks := "[" + formResourceTestTitle + "," + formResourceTestText + "]"
	for _, method := range []string{"POST", "PATCH", "DELETE"} {
		for _, status := range []int{429, 500, 0} {
			t.Run(fmt.Sprintf("%s_%d", method, status), func(t *testing.T) {
				api := &formResourceTestAPI{}
				p := formResourceTestNew(t, api)
				if method != "POST" {
					p.apply(blocks, "DRAFT")
				}
				plan := p.plan(blocks, "PUBLISHED", nil, nil)
				if len(plan.Diagnostics) != 0 || len(plan.RequiresReplace) != 0 {
					t.Fatal("operation did not plan")
				}
				config := p.values(blocks, "PUBLISHED", nil, nil)
				planned := plan.PlannedState
				if method == "DELETE" {
					config, planned = p.null(), p.null()
				}
				api.failMethod, api.failStatus, api.failures = method, status, 1
				before := len(api.calls)
				result, err := p.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, PlannedState: planned, Config: config})
				if err != nil || len(result.Diagnostics) == 0 {
					t.Fatal("write failure was not reported")
				}
				writes := 0
				for _, call := range api.calls[before:] {
					if strings.HasPrefix(call, method+" ") {
						writes++
					}
				}
				if writes != 1 {
					t.Fatalf("write attempts = %d, want 1", writes)
				}
				if method != "POST" && (!p.hasID(result.NewState) || !api.exists) {
					t.Fatal("known form was lost after a write failure")
				}
			})
		}
	}
}

func formResourceTestPreflightFailures(t *testing.T) {
	blocks := "[" + formResourceTestTitle + "," + formResourceTestText + "]"
	reordered := "[" + formResourceTestText + "," + formResourceTestTitle + "]"
	for _, method := range []string{"PATCH", "DELETE"} {
		for _, failure := range []string{"permission", "wrong-id", "malformed"} {
			t.Run(method+"_"+failure, func(t *testing.T) {
				api := &formResourceTestAPI{}
				p := formResourceTestNew(t, api)
				p.apply(blocks, "DRAFT")
				plan := p.plan(reordered, "DRAFT", nil, nil)
				if len(plan.Diagnostics) != 0 || len(plan.RequiresReplace) != 0 {
					t.Fatal("update did not plan")
				}
				switch failure {
				case "permission":
					api.denied = true
				case "wrong-id":
					api.wrongReadID = true
				case "malformed":
					api.badRead = true
				}
				before := len(api.calls)
				config, planned := p.values(reordered, "DRAFT", nil, nil), plan.PlannedState
				if method == "DELETE" {
					config, planned = p.null(), p.null()
				}
				result, err := p.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, PlannedState: planned, Config: config})
				if err != nil || len(result.Diagnostics) == 0 || !p.hasID(result.NewState) || len(api.calls) != before+1 || api.calls[before] != "GET /forms/form1" {
					t.Fatal("failed preflight allowed a write or lost state")
				}
			})
		}
	}
}

func formResourceTestPostWriteVerification(t *testing.T) {
	blocks := "[" + formResourceTestTitle + "," + formResourceTestText + "]"
	reordered := "[" + formResourceTestText + "," + formResourceTestTitle + "]"
	t.Run("create", func(t *testing.T) {
		api := &formResourceTestAPI{alterCreate: true}
		p := formResourceTestNew(t, api)
		plan := p.plan(blocks, "DRAFT", nil, nil)
		if len(plan.Diagnostics) != 0 {
			t.Fatal("create did not plan")
		}
		before := len(api.calls)
		result, err := p.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, PlannedState: plan.PlannedState, Config: p.values(blocks, "DRAFT", nil, nil)})
		if err != nil || len(result.Diagnostics) == 0 || !p.hasID(result.NewState) || !api.exists {
			t.Fatal("altered created blocks were accepted or ID was lost")
		}
		if !reflect.DeepEqual(api.calls[before:], []string{"POST /forms", "GET /forms/form1"}) {
			t.Fatal("create did not verify the written form")
		}
	})
	t.Run("update-blocks", func(t *testing.T) {
		api := &formResourceTestAPI{}
		p := formResourceTestNew(t, api)
		p.apply(blocks, "DRAFT")
		plan := p.plan(reordered, "DRAFT", nil, nil)
		if len(plan.Diagnostics) != 0 || len(plan.RequiresReplace) != 0 {
			t.Fatal("update did not plan")
		}
		api.ignoreBlocks = true
		before := len(api.calls)
		result, err := p.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, PlannedState: plan.PlannedState, Config: p.values(reordered, "DRAFT", nil, nil)})
		if err != nil || len(result.Diagnostics) == 0 || !p.hasID(result.NewState) {
			t.Fatal("ignored blocks update was accepted or ID was lost")
		}
		if !reflect.DeepEqual(api.calls[before:], []string{"GET /forms/form1", "PATCH /forms/form1/blocks", "GET /forms/form1"}) {
			t.Fatal("blocks update did not reach the write and verification")
		}
	})
	t.Run("update-wrong-id", func(t *testing.T) {
		api := &formResourceTestAPI{}
		p := formResourceTestNew(t, api)
		p.apply(blocks, "DRAFT")
		plan := p.plan(blocks, "PUBLISHED", nil, nil)
		if len(plan.Diagnostics) != 0 || len(plan.RequiresReplace) != 0 {
			t.Fatal("update did not plan")
		}
		api.wrongUpdateID = true
		before := len(api.calls)
		result, err := p.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, PlannedState: plan.PlannedState, Config: p.values(blocks, "PUBLISHED", nil, nil)})
		if err != nil || len(result.Diagnostics) == 0 || !p.hasID(result.NewState) {
			t.Fatal("wrong update response ID was accepted or ID was lost")
		}
		if !reflect.DeepEqual(api.calls[before:], []string{"GET /forms/form1", "PATCH /forms/form1"}) {
			t.Fatal("wrong update ID was not checked at the write")
		}
	})
}

func formResourceTestIllegalTransitions(t *testing.T) {
	api := &formResourceTestAPI{}
	p := formResourceTestNew(t, api)
	read, readErr := p.server.ReadResource(context.Background(), &tfprotov6.ReadResourceRequest{TypeName: "tally_form", CurrentState: p.state})
	if readErr == nil && len(read.Diagnostics) == 0 {
		t.Fatal("read without state was accepted")
	}
	deleted, deleteErr := p.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_form", PriorState: p.null(), PlannedState: p.null(), Config: p.null()})
	if deleteErr == nil && len(deleted.Diagnostics) == 0 {
		t.Fatal("delete without state was accepted")
	}
	noID := p.values("["+formResourceTestTitle+"]", "DRAFT", nil, nil)
	deleted, deleteErr = p.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_form", PriorState: noID, PlannedState: p.null(), Config: p.null()})
	if deleteErr != nil || len(deleted.Diagnostics) == 0 {
		t.Fatal("delete of a state without an ID was accepted")
	}
	if len(api.calls) != 0 {
		t.Fatal("an illegal transition sent an API request")
	}
}

func formResourceTestFailures(t *testing.T) {
	blocks := "[" + formResourceTestTitle + "," + formResourceTestText + "]"
	for _, tc := range []struct {
		name                            string
		badCreate, badRead, wrongReadID bool
		retainID                        bool
	}{
		{"missing-create-id", true, false, false, false},
		{"malformed-create-read", false, true, false, true},
		{"mismatched-create-read", false, false, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := &formResourceTestAPI{badCreate: tc.badCreate, badRead: tc.badRead, wrongReadID: tc.wrongReadID}
			p := formResourceTestNew(t, api)
			plan := p.plan(blocks, "DRAFT", nil, nil)
			if len(plan.Diagnostics) != 0 {
				t.Fatalf("plan: %v", plan.Diagnostics)
			}
			config := p.values(blocks, "DRAFT", nil, nil)
			result, err := p.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, PlannedState: plan.PlannedState, Config: config})
			if err != nil || len(result.Diagnostics) == 0 || !api.exists {
				t.Fatal("invalid create response was accepted")
			}
			if tc.retainID {
				p.state = result.NewState
				if !p.managed() || p.field("id") != "form1" {
					t.Fatal("known ID was not retained")
				}
			}
		})
	}
	t.Run("malformed-update", func(t *testing.T) {
		api := &formResourceTestAPI{}
		p := formResourceTestNew(t, api)
		p.apply(blocks, "DRAFT")
		api.badUpdate = true
		plan := p.plan(blocks, "PUBLISHED", nil, nil)
		if len(plan.Diagnostics) != 0 {
			t.Fatalf("plan: %v", plan.Diagnostics)
		}
		config := p.values(blocks, "PUBLISHED", nil, nil)
		result, err := p.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, PlannedState: plan.PlannedState, Config: config})
		if err != nil || len(result.Diagnostics) == 0 || !p.hasID(result.NewState) {
			t.Fatal("invalid update response was accepted or ID lost")
		}
	})
	t.Run("delete-404-after-read", func(t *testing.T) {
		api := &formResourceTestAPI{}
		p := formResourceTestNew(t, api)
		p.apply(blocks, "DRAFT")
		api.deleteMissing = true
		result, err := p.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, PlannedState: p.null(), Config: p.null()})
		if err != nil || len(result.Diagnostics) == 0 || !p.hasID(result.NewState) || !api.exists {
			t.Fatal("DELETE 404 after successful GET was treated as confirmed absence")
		}
	})
	t.Run("delete-unexpected-success", func(t *testing.T) {
		api := &formResourceTestAPI{}
		p := formResourceTestNew(t, api)
		p.apply(blocks, "DRAFT")
		api.deleteStatus = 200
		result, err := p.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, PlannedState: p.null(), Config: p.null()})
		if err != nil || len(result.Diagnostics) == 0 || !p.hasID(result.NewState) || api.exists {
			t.Fatal("unexpected DELETE response did not retain state for reconciliation")
		}
	})
}

func formResourceTestDefaultRenameImport(t *testing.T) {
	blocks := "[" + formResourceTestTitle + "]"
	api := &formResourceTestAPI{}
	p := formResourceTestNew(t, api)
	withoutStatus := func(input *tfprotov6.DynamicValue) *tfprotov6.DynamicValue {
		v, err := input.Unmarshal(p.typ)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]tftypes.Value
		if err := v.As(&fields); err != nil {
			t.Fatal(err)
		}
		fields["status"] = tftypes.NewValue(tftypes.String, nil)
		result, err := tfprotov6.NewDynamicValue(p.typ, tftypes.NewValue(p.typ, fields))
		if err != nil {
			t.Fatal(err)
		}
		return &result
	}
	config := withoutStatus(p.values(blocks, "DRAFT", nil, nil))
	proposed := withoutStatus(p.values(blocks, "DRAFT", tftypes.UnknownValue, tftypes.UnknownValue))
	plan, err := p.server.PlanResourceChange(context.Background(), &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, ProposedNewState: proposed, Config: config})
	if err != nil || len(plan.Diagnostics) != 0 {
		t.Fatalf("default plan: %v", err)
	}
	created, err := p.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, PlannedState: plan.PlannedState, Config: config})
	if err != nil || len(created.Diagnostics) != 0 || api.status != "DRAFT" {
		t.Fatal("omitted status did not create a draft")
	}
	p.state = created.NewState
	renamed := strings.Replace(blocks, `"title":"Example"`, `"title":"Renamed"`, 1)
	p.apply(renamed, "DRAFT")
	if api.name != "Renamed" || p.field("name") != "Renamed" || p.field("id") != "form1" {
		t.Fatal("rename did not preserve identity and title")
	}
	p.apply(renamed, "PUBLISHED")
	p.state = p.null()
	before := len(api.calls)
	if d := p.importID("form1"); len(d) != 0 || len(api.calls) != before {
		t.Fatal("import sent a request or failed")
	}
	if d := p.read(); len(d) != 0 {
		t.Fatal("imported form could not be read")
	}
	noChange := p.plan(renamed, "PUBLISHED", nil, nil)
	if len(noChange.Diagnostics) != 0 {
		t.Fatalf("import plan: %v", noChange.Diagnostics)
	}
	old, err := p.state.Unmarshal(p.typ)
	if err != nil {
		t.Fatal(err)
	}
	next, err := noChange.PlannedState.Unmarshal(p.typ)
	if err != nil {
		t.Fatal(err)
	}
	if !old.Equal(next) {
		t.Fatal("equivalent imported configuration produced a change")
	}
	omitted := withoutStatus(p.values(renamed, "PUBLISHED", nil, nil))
	omittedProposed := withoutStatus(p.values(renamed, "PUBLISHED", "form1", "Renamed"))
	omittedPlan, err := p.server.PlanResourceChange(context.Background(), &tfprotov6.PlanResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, ProposedNewState: omittedProposed, Config: omitted})
	if err != nil || len(omittedPlan.Diagnostics) != 0 {
		t.Fatal("omitted import status failed to plan")
	}
	omittedState, err := omittedPlan.PlannedState.Unmarshal(p.typ)
	if err != nil || !old.Equal(omittedState) {
		t.Fatal("omitting status changed the imported published form")
	}
	blankAPI := &formResourceTestAPI{}
	blank := formResourceTestNew(t, blankAPI)
	blank.apply(blocks, "BLANK")
	if blankAPI.status != "BLANK" {
		t.Fatal("explicit BLANK status was not preserved")
	}
	emptyTitle := strings.Replace(blocks, `"title":"Example"`, `"title":""`, 1)
	emptyAPI := &formResourceTestAPI{}
	empty := formResourceTestNew(t, emptyAPI)
	empty.apply(emptyTitle, "DRAFT")
	if d := empty.read(); len(d) != 0 || empty.field("name") != "" {
		t.Fatal("empty title did not round trip")
	}
}

func formResourceTestRequiredBlockFields(t *testing.T) {
	for _, field := range []string{"uuid", "type", "groupUuid", "groupType", "payload"} {
		t.Run(field, func(t *testing.T) {
			var text map[string]any
			if err := json.Unmarshal([]byte(formResourceTestText), &text); err != nil {
				t.Fatal(err)
			}
			if _, ok := text[field]; !ok {
				t.Fatal("fixture lacks the field")
			}
			delete(text, field)
			raw, err := json.Marshal(text)
			if err != nil {
				t.Fatal(err)
			}
			api := &formResourceTestAPI{}
			p := formResourceTestNew(t, api)
			plan := p.plan("["+formResourceTestTitle+","+string(raw)+"]", "DRAFT", nil, nil)
			if len(plan.Diagnostics) == 0 || len(api.calls) != 0 {
				t.Fatal("block without a required field was planned")
			}
		})
	}
}

func formResourceTestCreatedName(t *testing.T) {
	api := &formResourceTestAPI{otherName: true}
	p := formResourceTestNew(t, api)
	blocks := "[" + formResourceTestTitle + "]"
	plan := p.plan(blocks, "DRAFT", nil, nil)
	result, err := p.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, PlannedState: plan.PlannedState, Config: p.values(blocks, "DRAFT", nil, nil)})
	if err != nil || !formResourceTestHasErrors(result.Diagnostics) {
		t.Fatal("a form created under another name was accepted")
	}
}

func TestForm(t *testing.T) {
	t.Run("created_name", formResourceTestCreatedName)
	t.Run("updates", formResourceTestUpdateSuite)
	t.Run("required_block_fields", formResourceTestRequiredBlockFields)
	api := &formResourceTestAPI{}
	p := formResourceTestNew(t, api)
	initial := "[" + formResourceTestTitle + "," + formResourceTestText + "]"
	p.apply(initial, "DRAFT")
	if !api.exists || api.status != "DRAFT" || !p.managed() {
		t.Fatal("create did not retain draft")
	}
	if diagnostics := p.read(); len(diagnostics) != 0 {
		t.Fatalf("read: %v", diagnostics)
	}
	api.settings = map[string]any{"password": "protected-value"}
	api.denied = true
	if diagnostics := p.read(); len(diagnostics) == 0 || !p.managed() {
		t.Fatal("permission error removed state")
	}
	api.denied = false
	api.denied = true
	deniedDelete, err := p.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{TypeName: "tally_form", PriorState: p.state, PlannedState: p.null(), Config: p.null()})
	if err != nil || len(deniedDelete.Diagnostics) == 0 || !p.hasID(deniedDelete.NewState) || !api.exists {
		t.Fatal("permission failure removed the form or state")
	}
	api.denied = false
	if diagnostics := p.read(); len(diagnostics) != 0 {
		t.Fatalf("read with secret: %v", diagnostics)
	}
	if bytes.Contains(p.state.MsgPack, []byte("protected-value")) || bytes.Contains(p.state.JSON, []byte("protected-value")) {
		t.Fatal("state contains a password")
	}
	formatted := strings.ReplaceAll(initial, ":", ": ")
	noChange := p.plan(formatted, "DRAFT", nil, nil)
	if len(noChange.Diagnostics) != 0 {
		t.Fatalf("equivalent JSON plan: %v", noChange.Diagnostics)
	}
	before, err := p.state.Unmarshal(p.typ)
	if err != nil {
		t.Fatal(err)
	}
	after, err := noChange.PlannedState.Unmarshal(p.typ)
	if err != nil {
		t.Fatal(err)
	}
	if !before.Equal(after) {
		t.Fatal("equivalent JSON produced a plan change")
	}
	var reorderedKeys any
	if err := json.Unmarshal([]byte(initial), &reorderedKeys); err != nil {
		t.Fatal(err)
	}
	reorderedJSON, err := json.Marshal(reorderedKeys)
	if err != nil {
		t.Fatal(err)
	}
	keyPlan := p.plan(string(reorderedJSON), "DRAFT", nil, nil)
	if len(keyPlan.Diagnostics) != 0 {
		t.Fatal("reordered object keys did not plan")
	}
	keyState, err := keyPlan.PlannedState.Unmarshal(p.typ)
	if err != nil || !before.Equal(keyState) {
		t.Fatal("object key order produced a plan change")
	}
	reordered := "[" + formResourceTestText + "," + formResourceTestTitle + "]"
	p.apply(reordered, "DRAFT")
	if api.settings["password"] != "protected-value" {
		t.Fatal("update removed the existing password")
	}
	if !strings.Contains(api.calls[len(api.calls)-2], "PATCH /forms/form1/blocks") {
		t.Fatalf("unexpected calls: %v", api.calls)
	}
	p.apply(reordered, "PUBLISHED")
	if api.status != "PUBLISHED" {
		t.Fatal("explicit publication failed")
	}
	p.delete()
	if api.exists || p.managed() {
		t.Fatal("delete failed")
	}
	if diagnostics := p.importID("bad/id"); len(diagnostics) == 0 {
		t.Fatal("invalid import accepted")
	}
	t.Run("sequences", formResourceTestSequences)
	t.Run("branches", formResourceTestBranches)
	t.Run("invalid", formResourceTestInvalid)
	t.Run("failures", formResourceTestFailures)
	t.Run("unknown", formResourceTestUnknown)
	t.Run("immutable", formResourceTestImmutable)
	t.Run("creation_only", formResourceTestCreationOnly)
	t.Run("settings", formResourceTestSettings)
	t.Run("external_changes", formResourceTestExternalChanges)
	t.Run("drift_before_mutation", formResourceTestDriftBeforeMutation)
	t.Run("no_retry", formResourceTestNoRetry)
	t.Run("preflight_failures", formResourceTestPreflightFailures)
	t.Run("post_write_verification", formResourceTestPostWriteVerification)
	t.Run("illegal_transitions", formResourceTestIllegalTransitions)
	t.Run("references", formResourceTestReferences)
	t.Run("default_rename_import", formResourceTestDefaultRenameImport)
}
