package provider

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/takeokunn/terraform-provider-tally/internal/tally"
)

type formResource struct{ client *tally.Client }
type formResourceModel struct {
	ID          types.String          `tfsdk:"id"`
	WorkspaceID types.String          `tfsdk:"workspace_id"`
	FolderID    types.String          `tfsdk:"folder_id"`
	TemplateID  types.String          `tfsdk:"template_id"`
	Status      types.String          `tfsdk:"status"`
	Name        types.String          `tfsdk:"name"`
	Blocks      formResourceJSONValue `tfsdk:"blocks_json"`
	Settings    formResourceJSONValue `tfsdk:"settings_json"`
	Questions   types.Map             `tfsdk:"question_titles"`
}
type formResourceAPI struct {
	ID          string          `json:"id"`
	WorkspaceID string          `json:"workspaceId"`
	Status      string          `json:"status"`
	Name        *string         `json:"name"`
	Blocks      json.RawMessage `json:"blocks"`
	Settings    json.RawMessage `json:"settings"`
}

func NewFormResource() resource.Resource { return &formResource{} }
func (r *formResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_form"
}
func (r *formResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{Attributes: map[string]schema.Attribute{
		"id":              schema.StringAttribute{Computed: true},
		"name":            schema.StringAttribute{Computed: true},
		"workspace_id":    schema.StringAttribute{Optional: true, Computed: true},
		"folder_id":       schema.StringAttribute{Optional: true},
		"template_id":     schema.StringAttribute{Optional: true},
		"status":          schema.StringAttribute{Optional: true, Computed: true},
		"blocks_json":     schema.StringAttribute{Optional: true, Computed: true, CustomType: formResourceJSONType{}},
		"settings_json":   schema.StringAttribute{Optional: true, CustomType: formResourceJSONType{}},
		"question_titles": schema.MapAttribute{Optional: true, ElementType: types.StringType},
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
func formResourceBlocks(s string) ([]any, string, error) {
	var blocks []any
	if formResourceDecode(s, &blocks) != nil || blocks == nil || len(blocks) > 65536 {
		return nil, "", errors.New("blocks_json must be an array with at most 65536 blocks")
	}
	seen := map[string]bool{}
	title, titles := "", 0
	for _, value := range blocks {
		block, ok := value.(map[string]any)
		if !ok {
			return nil, "", errors.New("each block must be an object")
		}
		id, ok := block["uuid"].(string)
		id = strings.ToLower(id)
		if !ok || !formResourceUUID.MatchString(id) || seen[id] {
			return nil, "", errors.New("block UUIDs must be present and unique")
		}
		seen[id] = true
		if block["type"] == "FORM_TITLE" {
			titles++
			payload, ok := block["payload"].(map[string]any)
			if !ok {
				return nil, "", errors.New("FORM_TITLE requires a payload")
			}
			title, ok = payload["title"].(string)
			if !ok {
				return nil, "", errors.New("FORM_TITLE requires a string title")
			}
		}
	}
	if titles != 1 {
		return nil, "", errors.New("exactly one FORM_TITLE is required")
	}
	groups := map[string]string{}
	for _, value := range blocks {
		block := value.(map[string]any)
		group, ok := block["groupUuid"].(string)
		if !ok || !seen[strings.ToLower(group)] {
			return nil, "", errors.New("each block group UUID must refer to a block")
		}
		groups[strings.ToLower(block["uuid"].(string))] = strings.ToLower(group)
	}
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
						return nil, "", errors.New("defined UUIDs must be valid and unique")
					}
					identities[id] = true
				}
			}
			if raw, ok := item["blockGroupUuid"]; ok {
				ref, ok := raw.(string)
				id, idOK := item["uuid"].(string)
				if !ok || !idOK || (ref == "utility::today()" && id != ref) || (ref != "utility::today()" && (!seen[strings.ToLower(id)] || groups[strings.ToLower(id)] != strings.ToLower(ref))) {
					return nil, "", errors.New("field UUID and block group UUID must refer to the same known block group")
				}
			}
			if raw, ok := item["updateUuid"]; ok && raw != nil {
				ref, ok := raw.(string)
				if !ok || !seen[strings.ToLower(ref)] {
					return nil, "", errors.New("logic update UUID must refer to a block")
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
func formResourceBody(m formResourceModel) (map[string]any, string, error) {
	if !formResourceValidID(m.WorkspaceID) || !formResourceOptionalID(m.FolderID) || !formResourceOptionalID(m.TemplateID) {
		return nil, "", errors.New("workspace_id and supplied creation IDs must be valid")
	}
	if m.Status.IsUnknown() || m.Status.IsNull() || (m.Status.ValueString() != "DRAFT" && m.Status.ValueString() != "BLANK" && m.Status.ValueString() != "PUBLISHED") {
		return nil, "", errors.New("status must be DRAFT, BLANK, or PUBLISHED")
	}
	if m.Blocks.IsNull() || m.Blocks.IsUnknown() {
		return nil, "", errors.New("blocks_json must be known")
	}
	blocks, title, err := formResourceBlocks(m.Blocks.ValueString())
	if err != nil {
		return nil, "", err
	}
	body := map[string]any{"workspaceId": m.WorkspaceID.ValueString(), "status": m.Status.ValueString(), "blocks": blocks}
	if !m.FolderID.IsNull() {
		body["folderId"] = m.FolderID.ValueString()
	}
	if !m.TemplateID.IsNull() {
		body["templateId"] = m.TemplateID.ValueString()
	}
	if m.Settings.IsUnknown() {
		return nil, "", errors.New("settings_json must be known")
	}
	if !m.Settings.IsNull() {
		settings, err := formResourceSettings(m.Settings.ValueString())
		if err != nil {
			return nil, "", err
		}
		body["settings"] = settings
	}
	if !tally.ValidateRequestBody(tally.CreateForm, body) {
		return nil, "", errors.New("form does not satisfy the Tally API schema")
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
	if json.Unmarshal([]byte(want.ValueString()), &expected) != nil || json.Unmarshal(actual, &observed) != nil || observed == nil {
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
	if !plan.WorkspaceID.IsUnknown() && !plan.FolderID.IsUnknown() && !plan.TemplateID.IsUnknown() && !plan.Status.IsUnknown() && !plan.Blocks.IsUnknown() && !plan.Settings.IsUnknown() {
		_, title, err := formResourceBody(plan)
		if err != nil {
			resp.Diagnostics.AddError("Invalid form", err.Error())
			return
		}
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("name"), types.StringValue(title))...)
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
	if !plan.Settings.IsUnknown() && formResourceChanged(old.Settings, plan.Settings) {
		resp.Diagnostics.AddError("Settings update unavailable", "Restore the previous settings_json value. Changing or removing managed settings is not supported.")
		return
	}
	if !plan.Questions.IsUnknown() && !old.Questions.Equal(plan.Questions) {
		resp.Diagnostics.AddError("Question update unavailable", "Remove question_titles from the configuration and manage question titles outside Terraform.")
	}
}
func (r *formResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m formResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body, title, err := formResourceBody(m)
	if err != nil {
		resp.Diagnostics.AddError("Invalid form", err.Error())
		return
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
	m.Name = types.StringValue(title)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if result.WorkspaceID != m.WorkspaceID.ValueString() || result.Name == nil || *result.Name != title || result.Status != m.Status.ValueString() {
		resp.Diagnostics.AddError("Unable to verify created form", "The response does not match the requested form. Check the ID in Terraform state against Tally before retrying.")
		return
	}
	created, err := r.fetch(ctx, result.ID)
	if err != nil || created.WorkspaceID != m.WorkspaceID.ValueString() || created.Status != m.Status.ValueString() || *created.Name != title || !formResourceJSONEqual(string(created.Blocks), m.Blocks.ValueString()) || !formResourceSettingsMatch(m.Settings, created.Settings) {
		resp.Diagnostics.AddError("Unable to verify created form", "The created form does not match the requested values. Check the ID in Terraform state and the form in Tally before retrying.")
	}
}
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
	blocks, title, err := formResourceBlocks(string(result.Blocks))
	if err != nil || title != *result.Name || !tally.ValidateRequestBody(tally.CreateForm, map[string]any{"workspaceId": result.WorkspaceID, "status": result.Status, "blocks": blocks}) {
		return result, errors.New("form blocks or title could not be verified")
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
		if json.Unmarshal([]byte(m.Settings.ValueString()), &prior) != nil || json.Unmarshal(f.Settings, &current) != nil || current == nil {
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
	if !formResourceQuestionsEmpty(m.Questions) {
		resp.Diagnostics.AddError("Question read unavailable", "Review the Terraform state and reimport the form without question_titles.")
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
func (r *formResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var old, m formResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &old)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !formResourceValidID(old.ID) {
		resp.Diagnostics.AddError("Invalid form ID", "The form ID is missing or invalid.")
		return
	}
	if !m.WorkspaceID.Equal(old.WorkspaceID) || !m.FolderID.Equal(old.FolderID) || !m.TemplateID.Equal(old.TemplateID) || formResourceChanged(old.Settings, m.Settings) || !old.Questions.Equal(m.Questions) {
		resp.Diagnostics.AddError("Unsafe form update", "Restore the previous creation-only attributes, settings, and question titles before applying.")
		return
	}
	_, title, err := formResourceBody(m)
	if err != nil {
		resp.Diagnostics.AddError("Invalid form", err.Error())
		return
	}
	ctx, cancel := tally.OperationContext(ctx)
	defer cancel()
	current, err := r.fetch(ctx, old.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Verify form failed", err.Error())
		return
	}
	if !formResourceSnapshotMatches(current, old) {
		resp.Diagnostics.AddError("Form changed since refresh", "Refresh and review the form before applying the update.")
		return
	}
	blocksChanged := formResourceChanged(old.Blocks, m.Blocks)
	statusChanged := !old.Status.Equal(m.Status)
	if !blocksChanged && !statusChanged {
		resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
		return
	}
	var blocks []any
	if err := formResourceDecode(m.Blocks.ValueString(), &blocks); err != nil {
		resp.Diagnostics.AddError("Invalid form", "Invalid blocks JSON.")
		return
	}
	op := tally.UpdateBlocks
	body := map[string]any{"blocks": blocks}
	if statusChanged || title != old.Name.ValueString() {
		op = tally.UpdateForm
		body = map[string]any{}
		if blocksChanged {
			body["blocks"] = blocks
		}
		if statusChanged {
			body["status"] = m.Status.ValueString()
		}
		if title != old.Name.ValueString() {
			body["name"] = title
		}
	}
	var result struct {
		ID   string `json:"id"`
		UUID string `json:"uuid"`
	}
	if err := r.client.Do(ctx, tally.Request{Operation: op, IDs: map[string]string{"formId": old.ID.ValueString()}, Body: body}, &result); err != nil {
		resp.Diagnostics.AddError("Update form failed", err.Error()+". Inspect the form before retrying; the update may have been applied.")
		return
	}
	if op == tally.UpdateForm && result.ID != old.ID.ValueString() {
		resp.Diagnostics.AddError("Verify update failed", "The update response did not identify the requested form. Inspect the form before retrying.")
		return
	}
	if op == tally.UpdateBlocks {
		found := false
		for _, block := range blocks {
			if item, ok := block.(map[string]any); ok && item["uuid"] == result.UUID {
				found = true
				break
			}
		}
		if !found {
			resp.Diagnostics.AddError("Verify update failed", "The update response did not identify a requested block. Inspect the form before retrying.")
			return
		}
	}
	updated, err := r.fetch(ctx, old.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Verify update failed", err.Error()+". Inspect the form before retrying; the update may have been applied.")
		return
	}
	if *updated.Name != title || updated.Status != m.Status.ValueString() || !formResourceJSONEqual(string(updated.Blocks), m.Blocks.ValueString()) {
		resp.Diagnostics.AddError("Verify update failed", "The returned form does not match the requested update. Inspect the form before retrying.")
		return
	}
	m.ID = old.ID
	m.Name = types.StringValue(*updated.Name)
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
