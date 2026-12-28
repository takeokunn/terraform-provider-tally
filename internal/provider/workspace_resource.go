package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/takeokunn/terraform-provider-tally/internal/tally"
)

type workspaceResource struct{ client *tally.Client }
type workspaceResourceModel struct {
	ID         types.String `tfsdk:"id"`
	Name       types.String `tfsdk:"name"`
	Unverified types.Bool   `tfsdk:"creation_unverified"`
}
type workspaceResourceObject struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type workspaceResourceFolder struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	WorkspaceID string  `json:"workspaceId"`
	ParentID    *string `json:"parentId"`
}

var workspaceResourceID = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func NewWorkspaceResource() resource.Resource { return &workspaceResource{} }
func (r *workspaceResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workspace"
}
func (r *workspaceResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{Attributes: map[string]schema.Attribute{
		"id":                  schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
		"name":                schema.StringAttribute{Required: true},
		"creation_unverified": unverifiedAttribute(),
	}}
}
func (r *workspaceResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*tally.Client)
	if !ok {
		resp.Diagnostics.AddError("Invalid provider configuration", "Expected a Tally client.")
		return
	}
	r.client = c
}
func workspaceResourceValidName(v types.String) bool {
	return !v.IsNull() && !v.IsUnknown() && strings.TrimSpace(v.ValueString()) != "" && strings.TrimSpace(v.ValueString()) == v.ValueString()
}
func workspaceResourceValidID(v string) bool { return workspaceResourceID.MatchString(v) }
func workspaceResourceError(err error) string {
	if err == nil {
		return "The API returned an invalid or inconsistent response."
	}
	return err.Error()
}
func workspaceResourceNotFound(err error) bool {
	var e *tally.Error
	return errors.As(err, &e) && e.Kind == tally.NotFound
}
func workspaceResourceGet(ctx context.Context, c *tally.Client, id string) (workspaceResourceObject, error) {
	var o workspaceResourceObject
	err := c.Do(ctx, tally.Request{Operation: tally.GetWorkspace, IDs: map[string]string{"workspaceId": id}}, &o)
	if err == nil && (o.ID != id || strings.TrimSpace(o.Name) == "") {
		err = fmt.Errorf("workspace response has inconsistent identity or name")
	}
	return o, err
}
func workspaceResourceFolders(ctx context.Context, c *tally.Client, id string) ([]workspaceResourceFolder, error) {
	var raw []json.RawMessage
	err := c.Do(ctx, tally.Request{Operation: tally.ListFolders, IDs: map[string]string{"workspaceId": id}}, &raw)
	if err != nil {
		return nil, err
	}
	if raw == nil {
		return nil, fmt.Errorf("missing folder list")
	}
	out := make([]workspaceResourceFolder, 0, len(raw))
	seen := map[string]bool{}
	for _, v := range raw {
		var fields map[string]json.RawMessage
		var f workspaceResourceFolder
		if json.Unmarshal(v, &fields) != nil || json.Unmarshal(v, &f) != nil || fields["parentId"] == nil || !workspaceResourceValidID(f.ID) || f.WorkspaceID != id || strings.TrimSpace(f.Name) == "" || seen[f.ID] || (f.ParentID != nil && !workspaceResourceValidID(*f.ParentID)) {
			return nil, fmt.Errorf("invalid folder list")
		}
		seen[f.ID] = true
		out = append(out, f)
	}
	for _, f := range out {
		if f.ParentID != nil && !seen[*f.ParentID] {
			return nil, fmt.Errorf("incomplete folder hierarchy")
		}
	}
	return out, nil
}
func workspaceResourceNoForms(ctx context.Context, c *tally.Client, id string) error {
	items, err := c.List(ctx, tally.Request{Operation: tally.ListForms, Query: url.Values{"workspaceIds": {id}}})
	if err != nil {
		return err
	}
	if len(items) > 0 {
		return fmt.Errorf("workspace contains forms")
	}
	return nil
}
func (r *workspaceResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m workspaceResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !workspaceResourceValidName(m.Name) {
		resp.Diagnostics.AddError("Invalid name", "The name must be non-empty and have no surrounding whitespace.")
		return
	}
	var o workspaceResourceObject
	err := r.client.Do(ctx, tally.Request{Operation: tally.CreateWorkspace, Body: map[string]any{"name": m.Name.ValueString()}}, &o)
	if err != nil || !workspaceResourceValidID(o.ID) {
		resp.Diagnostics.AddError("Unable to create workspace", workspaceResourceError(err)+" The creation outcome is unknown. List workspaces with the tally_workspaces data source and import an existing one before applying again.")
		return
	}
	m.ID = types.StringValue(o.ID)
	m.Unverified = types.BoolValue(true)
	if o.Name != m.Name.ValueString() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
		resp.Diagnostics.AddError("Unable to verify created workspace", workspaceResourceError(nil)+" "+unverifiedRecovery)
		return
	}
	m.Unverified = types.BoolNull()
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
func (r *workspaceResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if refuseUnverified(ctx, req.State, &resp.Diagnostics, "Unverified workspace is not read") {
		return
	}
	var m workspaceResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !workspaceResourceValidID(m.ID.ValueString()) {
		resp.Diagnostics.AddError("Invalid workspace ID", "The workspace ID is invalid.")
		return
	}
	o, err := workspaceResourceGet(ctx, r.client, m.ID.ValueString())
	if workspaceResourceNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to read workspace", workspaceResourceError(err))
		return
	}
	m.Name = types.StringValue(o.Name)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
func (r *workspaceResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if refuseUnverified(ctx, req.State, &resp.Diagnostics, "Unverified workspace is not updated") {
		return
	}
	var m workspaceResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !workspaceResourceValidID(m.ID.ValueString()) || !workspaceResourceValidName(m.Name) {
		resp.Diagnostics.AddError("Invalid workspace", "A valid ID and name are required.")
		return
	}
	ctx, cancel := tally.OperationContext(ctx)
	defer cancel()
	if _, err := workspaceResourceGet(ctx, r.client, m.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError("Unable to verify workspace", workspaceResourceError(err))
		return
	}
	err := r.client.Do(ctx, tally.Request{Operation: tally.UpdateWorkspace, IDs: map[string]string{"workspaceId": m.ID.ValueString()}, Body: map[string]any{"name": m.Name.ValueString()}}, nil)
	if err != nil {
		resp.Diagnostics.AddError("Unable to update workspace", workspaceResourceError(err))
		return
	}
	o, err := workspaceResourceGet(ctx, r.client, m.ID.ValueString())
	if err != nil || o.Name != m.Name.ValueString() {
		resp.Diagnostics.AddError("Unable to verify workspace", workspaceResourceError(err))
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
func (r *workspaceResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if refuseUnverified(ctx, req.State, &resp.Diagnostics, "Unverified workspace is not deleted") {
		return
	}
	var m workspaceResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := m.ID.ValueString()
	ctx, cancel := tally.OperationContext(ctx)
	defer cancel()
	if !workspaceResourceValidID(id) {
		resp.Diagnostics.AddError("Invalid workspace ID", "A valid ID is required.")
		return
	}
	if _, err := workspaceResourceGet(ctx, r.client, id); err != nil {
		if workspaceResourceNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Unable to verify workspace", workspaceResourceError(err))
		return
	}
	folders, err := workspaceResourceFolders(ctx, r.client, id)
	if err != nil || len(folders) != 0 {
		resp.Diagnostics.AddError("Workspace is not proven empty", workspaceResourceError(err))
		return
	}
	if err = workspaceResourceNoForms(ctx, r.client, id); err != nil {
		resp.Diagnostics.AddError("Workspace is not proven empty", workspaceResourceError(err))
		return
	}
	if err = r.client.Do(ctx, tally.Request{Operation: tally.DeleteWorkspace, IDs: map[string]string{"workspaceId": id}}, nil); err != nil {
		resp.Diagnostics.AddError("Unable to delete workspace", workspaceResourceError(err))
		return
	}
	if _, err = workspaceResourceGet(ctx, r.client, id); !workspaceResourceNotFound(err) {
		resp.Diagnostics.AddError("Unable to confirm workspace deletion", "The workspace is still readable or cannot be checked after deletion. Inspect the workspace before retrying.")
	}
}
func (r *workspaceResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !workspaceResourceValidID(req.ID) {
		resp.Diagnostics.AddError("Invalid import ID", "Expected a workspace ID.")
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
