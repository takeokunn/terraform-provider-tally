package provider

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/takeokunn/terraform-provider-tally/internal/tally"
)

type formResource struct{ client *tally.Client }
type formResourceModel struct {
	ID              types.String          `tfsdk:"id"`
	WorkspaceID     types.String          `tfsdk:"workspace_id"`
	FolderID        types.String          `tfsdk:"folder_id"`
	TemplateID      types.String          `tfsdk:"template_id"`
	Status          types.String          `tfsdk:"status"`
	Name            types.String          `tfsdk:"name"`
	Blocks          formResourceJSONValue `tfsdk:"blocks_json"`
	Settings        formResourceJSONValue `tfsdk:"settings_json"`
	Questions       types.Map             `tfsdk:"question_titles"`
	Password        types.String          `tfsdk:"password_wo"`
	PasswordClear   types.Bool            `tfsdk:"password_clear_wo"`
	PasswordVersion types.Int64           `tfsdk:"password_version"`
	Unverified      types.Bool            `tfsdk:"creation_unverified"`
}
type formResourceAPI struct {
	ID             string          `json:"id"`
	WorkspaceID    string          `json:"workspaceId"`
	Status         string          `json:"status"`
	Name           *string         `json:"name"`
	Blocks         json.RawMessage `json:"blocks"`
	Settings       json.RawMessage `json:"settings"`
	HasDraftBlocks *bool           `json:"hasDraftBlocks"`
}

func NewFormResource() resource.Resource { return &formResource{} }
func (r *formResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_form"
}
func (r *formResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{Attributes: map[string]schema.Attribute{
		"id":                  schema.StringAttribute{Computed: true},
		"name":                schema.StringAttribute{Computed: true},
		"workspace_id":        schema.StringAttribute{Optional: true, Computed: true},
		"folder_id":           schema.StringAttribute{Optional: true},
		"template_id":         schema.StringAttribute{Optional: true},
		"status":              schema.StringAttribute{Optional: true, Computed: true},
		"blocks_json":         schema.StringAttribute{Optional: true, Computed: true, CustomType: formResourceJSONType{}},
		"settings_json":       schema.StringAttribute{Optional: true, CustomType: formResourceJSONType{}, Description: "Managed settings as JSON. Removing a key stops managing it. An update sends only the listed keys and reports an error if other settings disappear. For a form with a password, change password_version and provide password_wo when updating settings. If a managed key disappears from the API, remove it from configuration and apply with -refresh=false. Changes made outside Terraform between read and update may be overwritten."},
		"question_titles":     schema.MapAttribute{Optional: true, ElementType: types.StringType},
		"password_wo":         schema.StringAttribute{Optional: true, WriteOnly: true, Sensitive: true, Description: "Form password. This value is not stored in state; change password_version to update it."},
		"password_clear_wo":   schema.BoolAttribute{Optional: true, WriteOnly: true, Description: "Set to true with a changed password_version to clear the password."},
		"password_version":    schema.Int64Attribute{Optional: true, Description: "Set an integer with a password. Change it with password_wo or the clear flag to update it, including when updating settings on a password-protected form."},
		"creation_unverified": schema.BoolAttribute{Computed: true, Description: "True when a created form could not be verified. Terraform does not delete such a form. Recover with terraform state rm and terraform import."},
	}}
}
func (r *formResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*tally.Client)
	if !ok {
		resp.Diagnostics.AddError("Invalid client", "Unexpected provider data.")
		return
	}
	r.client = client
}

var formResourceIdentifier = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
var formResourceUUID = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func formResourceValidID(v types.String) bool {
	return !v.IsNull() && !v.IsUnknown() && formResourceIdentifier.MatchString(v.ValueString())
}
func formResourceOptionalID(v types.String) bool { return v.IsNull() || formResourceValidID(v) }
func formResourceBlocks(s string) ([]any, *string, error) {
	var blocks []any
	if formResourceDecode(s, &blocks) != nil || blocks == nil || len(blocks) > 65536 {
		return nil, nil, errors.New("blocks_json must be an array with at most 65536 blocks")
	}
	seen := map[string]bool{}
	var title *string
	titles := 0
	for _, value := range blocks {
		block, ok := value.(map[string]any)
		if !ok {
			return nil, nil, errors.New("each block must be an object")
		}
		id, ok := block["uuid"].(string)
		id = strings.ToLower(id)
		if !ok || !formResourceUUID.MatchString(id) || seen[id] {
			return nil, nil, errors.New("block UUIDs must be present and unique")
		}
		seen[id] = true
		if block["type"] == "FORM_TITLE" {
			titles++
			payload, ok := block["payload"].(map[string]any)
			if !ok {
				return nil, nil, errors.New("FORM_TITLE requires a payload")
			}
			if raw, present := payload["title"]; present && raw != nil {
				value, ok := raw.(string)
				if !ok {
					return nil, nil, errors.New("FORM_TITLE title must be a string or null")
				}
				title = &value
			}
		}
	}
	if titles != 1 {
		return nil, nil, errors.New("exactly one FORM_TITLE is required")
	}
	groups := map[string]string{}
	for _, value := range blocks {
		block := value.(map[string]any)
		group, ok := block["groupUuid"].(string)
		if !ok || !formResourceUUID.MatchString(group) {
			return nil, nil, errors.New("each block group UUID must be a UUID")
		}
		groups[strings.ToLower(block["uuid"].(string))] = strings.ToLower(group)
	}
	fields := formResourceFieldGroups(blocks, groups)
	stack := append([]any(nil), blocks...)
	identities := map[string]bool{}
	for len(stack) > 0 {
		value := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		switch item := value.(type) {
		case map[string]any:
			if raw, present := item["uuid"]; present {
				if _, reference := item["blockGroupUuid"]; !reference {
					id, ok := raw.(string)
					id = strings.ToLower(id)
					if !ok || !formResourceUUID.MatchString(id) || identities[id] {
						return nil, nil, errors.New("defined UUIDs must be valid and unique")
					}
					identities[id] = true
				}
			}
			if raw, ok := item["blockGroupUuid"]; ok {
				ref, ok := raw.(string)
				id, idOK := item["uuid"].(string)
				if !ok || !idOK || (ref == "utility::today()" && id != ref) || (ref != "utility::today()" && (fields[strings.ToLower(id)] == "" || fields[strings.ToLower(id)] != strings.ToLower(ref))) {
					return nil, nil, errors.New("field UUID and block group UUID must refer to the same known block group")
				}
			}
			if raw, ok := item["updateUuid"]; ok && raw != nil {
				ref, ok := raw.(string)
				if !ok || !seen[strings.ToLower(ref)] {
					return nil, nil, errors.New("logic update UUID must refer to a block")
				}
			}
			for key, child := range item {
				if key != "defaultValue" {
					stack = append(stack, child)
				}
			}
		case []any:
			stack = append(stack, item...)
		}
	}
	return blocks, title, nil
}

// formResourceFieldGroups maps every referenceable field to its block group,
// including the fields that hidden and calculated field blocks define in their payload.
func formResourceFieldGroups(blocks []any, groups map[string]string) map[string]string {
	fields := make(map[string]string, len(groups))
	for id, group := range groups {
		fields[id] = group
	}
	keys := map[string]string{"HIDDEN_FIELDS": "hiddenFields", "CALCULATED_FIELDS": "calculatedFields"}
	for _, value := range blocks {
		block := value.(map[string]any)
		kind, _ := block["type"].(string)
		payload, _ := block["payload"].(map[string]any)
		defined, _ := payload[keys[kind]].([]any)
		for _, item := range defined {
			field, _ := item.(map[string]any)
			if id, ok := field["uuid"].(string); ok {
				fields[strings.ToLower(id)] = groups[strings.ToLower(block["uuid"].(string))]
			}
		}
	}
	return fields
}

// formResourceActionTargets checks the blocks and pages that conditional actions point at.
// It applies to configured blocks only, so an existing form with a stale target stays manageable.
func formResourceActionTargets(blocks []any) error {
	known, pages := map[string]bool{}, map[string]bool{}
	for _, value := range blocks {
		block := value.(map[string]any)
		id, _ := block["uuid"].(string)
		known[strings.ToLower(id)] = true
		if block["type"] == "PAGE_BREAK" {
			group, _ := block["groupUuid"].(string)
			pages[strings.ToLower(id)], pages[strings.ToLower(group)] = true, true
		}
	}
	isBlock := func(v any) bool {
		id, ok := v.(string)
		return ok && known[strings.ToLower(id)]
	}
	for _, value := range blocks {
		block := value.(map[string]any)
		if block["type"] != "CONDITIONAL_LOGIC" {
			continue
		}
		payload, _ := block["payload"].(map[string]any)
		actions, _ := payload["actions"].([]any)
		for _, item := range actions {
			action, _ := item.(map[string]any)
			target, _ := action["payload"].(map[string]any)
			for _, key := range []string{"showBlocks", "hideBlocks"} {
				list, _ := target[key].([]any)
				for _, id := range list {
					if !isBlock(id) {
						return errors.New(key + " must refer to blocks in blocks_json")
					}
				}
			}
			if id := target["requireAnswer"]; id != nil && !isBlock(id) {
				return errors.New("requireAnswer must refer to a block in blocks_json")
			}
			if page, ok := target["jumpToPage"].(string); ok && !pages[strings.ToLower(page)] {
				return errors.New("jumpToPage must refer to a PAGE_BREAK block in blocks_json")
			}
		}
	}
	return nil
}
func formResourceSettings(s string) (map[string]any, error) {
	var v map[string]any
	if formResourceDecode(s, &v) != nil || v == nil {
		return nil, errors.New("settings_json must be an object")
	}
	stack := []any{v}
	for len(stack) > 0 {
		item := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		switch value := item.(type) {
		case map[string]any:
			for key, child := range value {
				if strings.EqualFold(key, "password") {
					return nil, errors.New("settings_json cannot contain password")
				}
				stack = append(stack, child)
			}
		case []any:
			stack = append(stack, value...)
		}
	}
	return v, nil
}
func formResourceBody(m formResourceModel) (map[string]any, *string, error) {
	if !formResourceValidID(m.WorkspaceID) || !formResourceOptionalID(m.FolderID) || !formResourceOptionalID(m.TemplateID) {
		return nil, nil, errors.New("workspace_id and supplied creation IDs must be valid")
	}
	if m.Status.IsUnknown() || m.Status.IsNull() || (m.Status.ValueString() != "DRAFT" && m.Status.ValueString() != "BLANK" && m.Status.ValueString() != "PUBLISHED") {
		return nil, nil, errors.New("status must be DRAFT, BLANK, or PUBLISHED")
	}
	if m.Blocks.IsNull() || m.Blocks.IsUnknown() {
		return nil, nil, errors.New("blocks_json must be known")
	}
	blocks, title, err := formResourceBlocks(m.Blocks.ValueString())
	if err != nil {
		return nil, nil, err
	}
	body := map[string]any{"workspaceId": m.WorkspaceID.ValueString(), "status": m.Status.ValueString(), "blocks": blocks}
	if !m.FolderID.IsNull() {
		body["folderId"] = m.FolderID.ValueString()
	}
	if !m.TemplateID.IsNull() {
		body["templateId"] = m.TemplateID.ValueString()
	}
	if m.Settings.IsUnknown() {
		return nil, nil, errors.New("settings_json must be known")
	}
	if !m.Settings.IsNull() {
		settings, err := formResourceSettings(m.Settings.ValueString())
		if err != nil {
			return nil, nil, err
		}
		body["settings"] = settings
	}
	if !tally.ValidateRequestBody(tally.CreateForm, body) {
		return nil, nil, errors.New("form does not satisfy the Tally API schema")
	}
	return body, title, nil
}
func formResourceQuestionsEmpty(v types.Map) bool {
	return v.IsNull() || (!v.IsUnknown() && len(v.Elements()) == 0)
}
func formResourceSettingsMatch(want formResourceJSONValue, actual json.RawMessage) bool {
	if want.IsNull() {
		return true
	}
	var expected, observed map[string]json.RawMessage
	if json.Unmarshal([]byte(want.ValueString()), &expected) != nil || expected == nil {
		return false
	}
	if len(expected) == 0 {
		return true
	}
	if json.Unmarshal(actual, &observed) != nil || observed == nil {
		return false
	}
	for key, value := range expected {
		got, ok := observed[key]
		if !ok || !formResourceJSONEqual(string(value), string(got)) {
			return false
		}
	}
	return true
}
func formResourceChanged(a, b formResourceJSONValue) bool {
	if a.IsNull() || b.IsNull() || a.IsUnknown() || b.IsUnknown() {
		return !a.Equal(b)
	}
	return !formResourceJSONEqual(a.ValueString(), b.ValueString())
}
func (r *formResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	var plan, config, old formResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	hasPrior := !req.State.Raw.IsNull()
	if hasPrior {
		resp.Diagnostics.Append(req.State.Get(ctx, &old)...)
	}
	if resp.Diagnostics.HasError() {
		return
	}
	if config.Status.IsNull() {
		if hasPrior {
			plan.Status = old.Status
		} else {
			plan.Status = types.StringValue("DRAFT")
		}
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("status"), plan.Status)...)
	}
	if hasPrior && config.WorkspaceID.IsNull() && plan.WorkspaceID.IsUnknown() {
		plan.WorkspaceID = old.WorkspaceID
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("workspace_id"), plan.WorkspaceID)...)
	}
	if hasPrior {
		plan.Unverified = old.Unverified
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("creation_unverified"), plan.Unverified)...)
	}
	var writes []string
	questionsUnknown := plan.Questions.IsUnknown()
	if !questionsUnknown && !plan.Questions.IsNull() {
		for _, value := range plan.Questions.Elements() {
			if value.IsUnknown() {
				questionsUnknown = true
				break
			}
		}
	}
	if !questionsUnknown {
		target, err := formResourceQuestionTitles(plan.Questions)
		if err != nil {
			resp.Diagnostics.AddError("Invalid question titles", err.Error())
			return
		}
		if hasPrior {
			prior, err := formResourceQuestionTitles(old.Questions)
			if err != nil {
				resp.Diagnostics.AddError("Invalid question titles", err.Error())
				return
			}
			writes = formResourceChangedQuestionIDs(prior, target)
		}
	}
	if hasPrior && config.Blocks.IsNull() {
		if len(writes) > 0 || questionsUnknown {
			plan.Blocks = formResourceJSONValue{StringValue: types.StringUnknown()}
			resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("blocks_json"), plan.Blocks)...)
			resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("name"), types.StringUnknown())...)
		} else if plan.Blocks.IsUnknown() && plan.Status.Equal(old.Status) && !formResourceChanged(old.Settings, plan.Settings) && plan.PasswordVersion.Equal(old.PasswordVersion) {
			plan.Blocks = old.Blocks
			resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("blocks_json"), plan.Blocks)...)
			resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("name"), old.Name)...)
		}
	}
	if hasPrior && !config.Blocks.IsNull() && !config.Blocks.IsUnknown() && !plan.Blocks.IsUnknown() && len(writes) > 0 && formResourceChanged(old.Blocks, plan.Blocks) {
		resp.Diagnostics.AddError("Separate block and question changes", "Temporarily remove added or changed IDs from question_titles, apply the blocks, and restore the IDs in the next apply.")
		return
	}
	if !plan.PasswordVersion.IsUnknown() && !config.Password.IsUnknown() && !config.PasswordClear.IsUnknown() {
		password := plan
		password.Password = config.Password
		password.PasswordClear = config.PasswordClear
		var prior *formResourceModel
		if hasPrior {
			prior = &old
		}
		if _, _, err := formResourcePasswordAction(password, prior); err != nil {
			resp.Diagnostics.AddError("Invalid password arguments", err.Error())
			return
		}
	}
	if !plan.Settings.IsNull() && !plan.Settings.IsUnknown() {
		settings, err := formResourceSettingsMap(plan.Settings)
		if err != nil || !tally.ValidateRequestBody(tally.UpdateForm, map[string]any{"settings": settings}) {
			resp.Diagnostics.AddError("Invalid settings", "settings_json does not satisfy the Tally API schema.")
			return
		}
	}
	checked := plan
	if hasPrior && config.Blocks.IsNull() && checked.Blocks.IsUnknown() {
		checked.Blocks = old.Blocks
	}
	if !checked.WorkspaceID.IsUnknown() && !checked.FolderID.IsUnknown() && !checked.TemplateID.IsUnknown() && !checked.Status.IsUnknown() && !checked.Blocks.IsUnknown() && !checked.Settings.IsUnknown() {
		body, title, err := formResourceBody(checked)
		if err == nil && !config.Blocks.IsNull() && (!hasPrior || formResourceChanged(old.Blocks, plan.Blocks)) {
			err = formResourceActionTargets(body["blocks"].([]any))
		}
		if err != nil {
			resp.Diagnostics.AddError("Invalid form", err.Error())
			return
		}
		if title != nil && !config.Blocks.IsNull() {
			resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("name"), types.StringValue(*title))...)
		}
	}
	if !hasPrior {
		if !plan.Questions.IsUnknown() && !formResourceQuestionsEmpty(plan.Questions) {
			resp.Diagnostics.AddError("Question update unavailable", "Remove question_titles from the configuration before creating the form.")
		}
		return
	}
	if !old.ID.IsNull() && !old.ID.IsUnknown() {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("id"), old.ID)...)
	}
	if !formResourceChanged(old.Blocks, plan.Blocks) && !old.Blocks.Equal(plan.Blocks) {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("blocks_json"), old.Blocks)...)
	}
	if !formResourceChanged(old.Settings, plan.Settings) && !old.Settings.Equal(plan.Settings) {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("settings_json"), old.Settings)...)
	}
	if (!plan.WorkspaceID.IsUnknown() && !plan.WorkspaceID.Equal(old.WorkspaceID)) || (!plan.FolderID.IsUnknown() && !plan.FolderID.Equal(old.FolderID)) || (!plan.TemplateID.IsUnknown() && !plan.TemplateID.Equal(old.TemplateID)) {
		resp.Diagnostics.AddError("Creation-only attribute changed", "Restore the previous workspace_id, folder_id, and template_id values. Changing them requires separate management of the form.")
		return
	}
	if !plan.Settings.IsUnknown() && !old.Settings.IsUnknown() {
		prior, err := formResourceSettingsMap(old.Settings)
		if err != nil {
			resp.Diagnostics.AddError("Invalid settings", err.Error())
			return
		}
		target, err := formResourceSettingsMap(plan.Settings)
		if err != nil {
			resp.Diagnostics.AddError("Invalid settings", err.Error())
			return
		}
		var removed []string
		for key := range prior {
			if _, ok := target[key]; !ok {
				removed = append(removed, key)
			}
		}
		if len(removed) > 0 {
			sort.Strings(removed)
			resp.Diagnostics.AddWarning("Settings no longer managed", "The following settings remain unchanged in Tally: "+strings.Join(removed, ", "))
		}
	}
}
func (r *formResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m formResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("password_wo"), &m.Password)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("password_clear_wo"), &m.PasswordClear)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body, title, err := formResourceBody(m)
	if err != nil {
		resp.Diagnostics.AddError("Invalid form", err.Error())
		return
	}
	passwordChange, password, err := formResourcePasswordAction(m, nil)
	if err != nil {
		resp.Diagnostics.AddError("Invalid password arguments", err.Error())
		return
	}
	if passwordChange {
		settings, ok := body["settings"].(map[string]any)
		if !ok {
			settings = map[string]any{}
		}
		settings["password"] = password
		body["settings"] = settings
		if !tally.ValidateRequestBody(tally.CreateForm, body) {
			resp.Diagnostics.AddError("Invalid form", "The settings do not satisfy the Tally API schema.")
			return
		}
	}
	if !formResourceQuestionsEmpty(m.Questions) {
		resp.Diagnostics.AddError("Question update unavailable", "Remove question_titles from the configuration before creating the form.")
		return
	}
	ctx, cancel := tally.OperationContext(ctx)
	defer cancel()
	var result formResourceAPI
	if err := r.client.Do(ctx, tally.Request{Operation: tally.CreateForm, Body: body}, &result); err != nil {
		resp.Diagnostics.AddError("Create form failed", err.Error()+". Check Tally for a created form before retrying. Import it if it exists.")
		return
	}
	if !formResourceIdentifier.MatchString(result.ID) {
		resp.Diagnostics.AddError("Unable to verify created form", "The response did not identify the created form. Check Tally before retrying and import the form if it exists.")
		return
	}
	m.ID = types.StringValue(result.ID)
	if result.Name != nil {
		m.Name = types.StringValue(*result.Name)
	} else {
		m.Name = types.StringNull()
	}
	passwordVersion := m.PasswordVersion
	m.PasswordVersion = types.Int64Null()
	m.Password = types.StringNull()
	m.PasswordClear = types.BoolNull()
	m.Unverified = types.BoolValue(true)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if result.WorkspaceID != m.WorkspaceID.ValueString() || result.Name == nil || (title != nil && *result.Name != *title) || result.Status != m.Status.ValueString() {
		resp.Diagnostics.AddError("Unable to verify created form", "The create response does not match the request. "+formResourceRecovery)
		return
	}
	created, err := r.fetch(ctx, result.ID)
	if err != nil || created.WorkspaceID != m.WorkspaceID.ValueString() || created.Status != m.Status.ValueString() || (title != nil && *created.Name != *title) || !formResourceJSONEqual(string(created.Blocks), m.Blocks.ValueString()) || !formResourceSettingsMatch(m.Settings, created.Settings) {
		resp.Diagnostics.AddError("Unable to verify created form", "The form could not be read back as configured. "+formResourceRecovery)
		return
	}
	if passwordChange {
		var settings map[string]json.RawMessage
		if json.Unmarshal(created.Settings, &settings) != nil || settings == nil {
			resp.Diagnostics.AddError("Unable to verify created form", "The response has no settings object, so the password cannot be verified. "+formResourceRecovery)
			return
		}
		if value, present := settings["password"]; present && strings.TrimSpace(string(value)) == "null" {
			resp.Diagnostics.AddError("Unable to verify created form", "The password was not retained. "+formResourceRecovery)
			return
		}
	}
	m.PasswordVersion = passwordVersion
	m.Unverified = types.BoolNull()
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

const formResourceRecovery = "Terraform will not delete this form. Check the ID in Terraform state against Tally, then run terraform state rm on this resource and terraform import with that ID. If the form does not exist, run terraform state rm only."

func formResourceNotFound(err error) bool {
	var e *tally.Error
	return errors.As(err, &e) && e.Kind == tally.NotFound
}
func (r *formResource) fetch(ctx context.Context, id string) (formResourceAPI, error) {
	var result formResourceAPI
	err := r.client.Do(ctx, tally.Request{Operation: tally.GetForm, IDs: map[string]string{"formId": id}}, &result)
	if err != nil {
		return result, err
	}
	if result.ID != id || !formResourceIdentifier.MatchString(result.WorkspaceID) || result.Name == nil || (result.Status != "DRAFT" && result.Status != "BLANK" && result.Status != "PUBLISHED") || len(result.Blocks) == 0 {
		return result, errors.New("form response is incomplete or has a different ID")
	}
	blocks, _, err := formResourceBlocks(string(result.Blocks))
	if err != nil || !tally.ValidateRequestBody(tally.CreateForm, map[string]any{"workspaceId": result.WorkspaceID, "status": result.Status, "blocks": blocks}) {
		return result, errors.New("form blocks could not be verified")
	}
	return result, nil
}
func formResourceSnapshotMatches(f formResourceAPI, m formResourceModel) bool {
	return formResourceValidID(m.WorkspaceID) && f.WorkspaceID == m.WorkspaceID.ValueString() &&
		!m.Status.IsNull() && !m.Status.IsUnknown() && f.Status == m.Status.ValueString() &&
		!m.Name.IsNull() && !m.Name.IsUnknown() && f.Name != nil && *f.Name == m.Name.ValueString() &&
		!m.Blocks.IsNull() && !m.Blocks.IsUnknown() && formResourceJSONEqual(string(f.Blocks), m.Blocks.ValueString())
}
func (r *formResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m formResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !formResourceValidID(m.ID) {
		resp.Diagnostics.AddError("Invalid form ID", "The form ID is missing or invalid.")
		return
	}
	ctx, cancel := tally.OperationContext(ctx)
	defer cancel()
	f, err := r.fetch(ctx, m.ID.ValueString())
	if formResourceNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Read form failed", err.Error())
		return
	}
	m.WorkspaceID = types.StringValue(f.WorkspaceID)
	m.Name = types.StringValue(*f.Name)
	m.Status = types.StringValue(f.Status)
	m.Blocks = formResourceJSON(string(f.Blocks))
	if !m.Settings.IsNull() && !m.Settings.IsUnknown() {
		var prior, current map[string]json.RawMessage
		if json.Unmarshal([]byte(m.Settings.ValueString()), &prior) != nil || prior == nil {
			resp.Diagnostics.AddError("Read settings failed", "The settings response is missing or invalid. Check the form in Tally before retrying.")
			return
		}
		if len(prior) > 0 && (json.Unmarshal(f.Settings, &current) != nil || current == nil) {
			resp.Diagnostics.AddError("Read settings failed", "The settings response is missing or invalid. Check the form in Tally before retrying.")
			return
		}
		selected := map[string]json.RawMessage{}
		for key := range prior {
			v, ok := current[key]
			if !ok {
				resp.Diagnostics.AddError("Read settings failed", "A managed setting is missing from the response. Check the form in Tally before retrying.")
				return
			}
			selected[key] = v
		}
		b, err := json.Marshal(selected)
		if err != nil {
			resp.Diagnostics.AddError("Read settings failed", "The settings cannot be encoded.")
			return
		}
		if _, err := formResourceSettings(string(b)); err != nil {
			resp.Diagnostics.AddError("Read settings failed", "A managed setting contains a password field. Check the form in Tally before retrying.")
			return
		}
		m.Settings = formResourceJSON(string(b))
	}
	target, err := formResourceQuestionTitles(m.Questions)
	if err != nil {
		resp.Diagnostics.AddError("Read questions failed", err.Error())
		return
	}
	if len(target) > 0 {
		questions, err := r.questions(ctx, m.ID.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Read questions failed", err.Error())
			return
		}
		projected, missing, err := formResourceQuestionProjection(target, questions)
		if err != nil {
			resp.Diagnostics.AddError("Read questions failed", err.Error())
			return
		}
		value, diagnostics := types.MapValueFrom(ctx, types.StringType, projected)
		resp.Diagnostics.Append(diagnostics...)
		if resp.Diagnostics.HasError() {
			return
		}
		m.Questions = value
		if len(missing) > 0 {
			resp.Diagnostics.AddWarning("Questions no longer available", "The following question IDs were removed from state: "+strings.Join(missing, ", "))
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
func (r *formResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m formResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !formResourceValidID(m.ID) {
		resp.Diagnostics.AddError("Invalid form ID", "The form ID is missing or invalid.")
		return
	}
	// The marker is a state value because Terraform does not pass stored private
	// state to the delete half of a replacement.
	if m.Unverified.ValueBool() {
		resp.Diagnostics.AddError("Unverified form is not deleted", "This form was never verified after its creation. "+formResourceRecovery)
		return
	}
	ctx, cancel := tally.OperationContext(ctx)
	defer cancel()
	f, err := r.fetch(ctx, m.ID.ValueString())
	if formResourceNotFound(err) {
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Verify form failed", err.Error())
		return
	}
	if !formResourceSnapshotMatches(f, m) {
		resp.Diagnostics.AddError("Form changed since refresh", "Refresh and review the form before deleting it.")
		return
	}
	if err := r.client.Do(ctx, tally.Request{Operation: tally.DeleteForm, IDs: map[string]string{"formId": m.ID.ValueString()}}, nil); err != nil {
		resp.Diagnostics.AddError("Delete form failed", err.Error()+". Inspect the form before retrying; the deletion may have been applied.")
		return
	}
	if _, err := r.fetch(ctx, m.ID.ValueString()); !formResourceNotFound(err) {
		resp.Diagnostics.AddError("Unable to confirm form deletion", "The form is still readable or cannot be checked after deletion. Inspect the form before retrying.")
	}
}
func (r *formResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !formResourceIdentifier.MatchString(req.ID) {
		resp.Diagnostics.AddError("Invalid form ID", "Import requires a single valid form ID.")
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

var _ resource.ResourceWithConfigure = (*formResource)(nil)
var _ resource.ResourceWithImportState = (*formResource)(nil)
var _ resource.ResourceWithModifyPlan = (*formResource)(nil)
