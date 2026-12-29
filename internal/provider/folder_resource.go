package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/takeokunn/terraform-provider-tally/internal/tally"
)

type folderResource struct{ client *tally.Client }
type folderResourceModel struct {
	ID                types.String `tfsdk:"id"`
	WorkspaceID       types.String `tfsdk:"workspace_id"`
	Name              types.String `tfsdk:"name"`
	ParentID          types.String `tfsdk:"parent_id"`
	AllowChildrenMove types.Bool   `tfsdk:"allow_children_move"`
	Unverified        types.Bool   `tfsdk:"creation_unverified"`
}

func NewFolderResource() resource.Resource { return &folderResource{} }
func (r *folderResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_folder"
}
func (r *folderResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{Attributes: map[string]schema.Attribute{
		"id":           schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
		"workspace_id": schema.StringAttribute{Required: true}, "name": schema.StringAttribute{Required: true}, "parent_id": schema.StringAttribute{Optional: true}, "allow_children_move": schema.BoolAttribute{Optional: true, WriteOnly: true, Description: "Permit a move that may affect descendant folders or forms. It is read at apply time and never stored in state."},
		"creation_unverified": unverifiedAttribute(),
	}}
}
func (r *folderResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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
func folderResourceValid(m folderResourceModel, requireID bool) bool {
	return workspaceResourceValidID(m.WorkspaceID.ValueString()) && !m.WorkspaceID.IsUnknown() && workspaceResourceValidName(m.Name) && (!requireID || workspaceResourceValidID(m.ID.ValueString())) && !m.ParentID.IsUnknown() && (m.ParentID.IsNull() || workspaceResourceValidID(m.ParentID.ValueString()))
}
func folderResourceFind(folders []workspaceResourceFolder, id string) (workspaceResourceFolder, error) {
	for _, f := range folders {
		if f.ID == id {
			return f, nil
		}
	}
	return workspaceResourceFolder{}, errFolderResourceAbsent
}

var errFolderResourceAbsent = errors.New("folder was not found in the verified workspace list")

// folderResourceLocate also searches other workspaces, because moving a parent folder moves its descendants.
// Failing to find the folder is never proof that it was deleted.
func folderResourceLocate(ctx context.Context, c *tally.Client, workspace, id string) (workspaceResourceFolder, []workspaceResourceFolder, error) {
	f, fs, err := folderResourceRead(ctx, c, workspace, id)
	if !errors.Is(err, errFolderResourceAbsent) && !workspaceResourceNotFound(err) {
		return f, fs, err
	}
	items, listErr := c.List(ctx, tally.Request{Operation: tally.ListWorkspaces})
	if listErr != nil {
		return f, nil, listErr
	}
	for _, raw := range items {
		var other workspaceResourceObject
		if json.Unmarshal(raw, &other) != nil || !workspaceResourceValidID(other.ID) {
			return f, nil, fmt.Errorf("invalid workspace list")
		}
		if other.ID == workspace {
			continue
		}
		candidates, candidateErr := workspaceResourceFolders(ctx, c, other.ID)
		if candidateErr != nil {
			err = candidateErr
			continue
		}
		if found, findErr := folderResourceFind(candidates, id); findErr == nil {
			return found, candidates, nil
		}
	}
	return f, nil, err
}
func folderResourceRead(ctx context.Context, c *tally.Client, workspace, id string) (workspaceResourceFolder, []workspaceResourceFolder, error) {
	if _, err := workspaceResourceGet(ctx, c, workspace); err != nil {
		return workspaceResourceFolder{}, nil, err
	}
	fs, err := workspaceResourceFolders(ctx, c, workspace)
	if err != nil {
		return workspaceResourceFolder{}, nil, err
	}
	f, err := folderResourceFind(fs, id)
	return f, fs, err
}
func folderResourceParent(fs []workspaceResourceFolder, id string, parent types.String) error {
	if parent.IsNull() {
		return nil
	}
	p := parent.ValueString()
	seen := map[string]bool{}
	for p != "" {
		if p == id || seen[p] {
			return fmt.Errorf("parent would create a cycle")
		}
		seen[p] = true
		f, err := folderResourceFind(fs, p)
		if err != nil {
			return fmt.Errorf("parent is not in the destination workspace")
		}
		if f.ParentID == nil {
			return nil
		}
		p = *f.ParentID
	}
	return nil
}
func folderResourceSet(m *folderResourceModel, f workspaceResourceFolder) {
	m.ID = types.StringValue(f.ID)
	m.WorkspaceID = types.StringValue(f.WorkspaceID)
	m.Name = types.StringValue(f.Name)
	if f.ParentID == nil {
		m.ParentID = types.StringNull()
	} else {
		m.ParentID = types.StringValue(*f.ParentID)
	}
}
func folderResourceMatches(m folderResourceModel, f workspaceResourceFolder) bool {
	if f.ID != m.ID.ValueString() || f.WorkspaceID != m.WorkspaceID.ValueString() || f.Name != m.Name.ValueString() {
		return false
	}
	if m.ParentID.IsNull() {
		return f.ParentID == nil
	}
	return f.ParentID != nil && *f.ParentID == m.ParentID.ValueString()
}
func (r *folderResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m folderResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !folderResourceValid(m, false) {
		resp.Diagnostics.AddError("Invalid folder", "A valid workspace, name, and parent are required.")
		return
	}
	ctx, cancel := tally.OperationContext(ctx)
	defer cancel()
	wid := m.WorkspaceID.ValueString()
	if _, err := workspaceResourceGet(ctx, r.client, wid); err != nil {
		resp.Diagnostics.AddError("Unable to verify workspace", workspaceResourceError(err))
		return
	}
	fs, err := workspaceResourceFolders(ctx, r.client, wid)
	if err == nil {
		err = folderResourceParent(fs, "", m.ParentID)
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to verify parent", workspaceResourceError(err))
		return
	}
	body := map[string]any{"name": m.Name.ValueString()}
	if !m.ParentID.IsNull() {
		body["parentId"] = m.ParentID.ValueString()
	}
	var f workspaceResourceFolder
	err = r.client.Do(ctx, tally.Request{Operation: tally.CreateFolder, IDs: map[string]string{"workspaceId": wid}, Body: body}, &f)
	if err != nil || !workspaceResourceValidID(f.ID) {
		resp.Diagnostics.AddError("Unable to create folder", workspaceResourceError(err)+" The creation outcome is unknown. List the folders of the workspace and import an existing one as workspace_id/folder_id before applying again.")
		return
	}
	m.ID = types.StringValue(f.ID)
	m.Unverified = types.BoolValue(true)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	f, _, err = folderResourceRead(ctx, r.client, wid, f.ID)
	if err != nil || !folderResourceMatches(m, f) {
		resp.Diagnostics.AddError("Unable to verify created folder", workspaceResourceError(err)+" "+unverifiedRecovery)
		return
	}
	m.Unverified = types.BoolNull()
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
func (r *folderResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if refuseUnverified(ctx, req.State, &resp.Diagnostics, "Unverified folder is not read") {
		return
	}
	var m folderResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !workspaceResourceValidID(m.ID.ValueString()) || !workspaceResourceValidID(m.WorkspaceID.ValueString()) {
		resp.Diagnostics.AddError("Invalid folder identity", "Valid workspace and folder IDs are required.")
		return
	}
	ctx, cancel := tally.OperationContext(ctx)
	defer cancel()
	read := folderResourceLocate
	if m.Name.IsNull() {
		// An import must name the workspace that holds the folder.
		read = folderResourceRead
	}
	f, _, err := read(ctx, r.client, m.WorkspaceID.ValueString(), m.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Unable to read folder", workspaceResourceError(err))
		return
	}
	folderResourceSet(&m, f)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
func (r *folderResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if refuseUnverified(ctx, req.State, &resp.Diagnostics, "Unverified folder is not updated") {
		return
	}
	var m, old folderResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &old)...)
	var allow types.Bool
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("allow_children_move"), &allow)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !folderResourceValid(m, true) || !workspaceResourceValidID(old.WorkspaceID.ValueString()) {
		resp.Diagnostics.AddError("Invalid folder", "A valid folder, workspace, name, and parent are required.")
		return
	}
	ctx, cancel := tally.OperationContext(ctx)
	defer cancel()
	id, src, dst := m.ID.ValueString(), old.WorkspaceID.ValueString(), m.WorkspaceID.ValueString()
	f, fs, err := folderResourceLocate(ctx, r.client, src, id)
	if err == nil && f.WorkspaceID != src && f.WorkspaceID != dst {
		err = fmt.Errorf("folder moved to another workspace since refresh")
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to verify folder", workspaceResourceError(err))
		return
	}
	src = f.WorkspaceID
	moving := src != dst || (f.ParentID == nil) != m.ParentID.IsNull() || (f.ParentID != nil && !m.ParentID.IsNull() && *f.ParentID != m.ParentID.ValueString())
	if moving {
		children := 0
		visited := map[string]bool{id: true}
		queue := []string{id}
		for len(queue) > 0 {
			parent := queue[0]
			queue = queue[1:]
			for _, child := range fs {
				if child.ParentID != nil && *child.ParentID == parent && !visited[child.ID] {
					visited[child.ID] = true
					children++
					queue = append(queue, child.ID)
				}
			}
		}
		forms, listErr := r.client.List(ctx, tally.Request{Operation: tally.ListForms, Query: url.Values{"workspaceIds": {src}}})
		if listErr != nil {
			resp.Diagnostics.AddError("Folder move cannot be verified", workspaceResourceError(listErr))
			return
		}
		if children > 0 || len(forms) > 0 {
			impact := fmt.Sprintf("The folder has %d descendant folders and the workspace has %d forms. Form membership in this folder cannot be verified.", children, len(forms))
			if !allow.ValueBool() {
				resp.Diagnostics.AddError("Folder move requires permission", impact+" Set allow_children_move to true to permit the move.")
				return
			}
			resp.Diagnostics.AddWarning("Folder move affects its contents", impact)
		}
	}
	dest := fs
	if src != dst {
		if _, err = workspaceResourceGet(ctx, r.client, dst); err == nil {
			dest, err = workspaceResourceFolders(ctx, r.client, dst)
		}
		if err != nil {
			resp.Diagnostics.AddError("Unable to verify destination", workspaceResourceError(err))
			return
		}
	}
	if err = folderResourceParent(dest, id, m.ParentID); err != nil {
		resp.Diagnostics.AddError("Invalid parent", workspaceResourceError(err))
		return
	}
	body := map[string]any{"name": m.Name.ValueString()}
	if moving {
		if src != dst {
			body["workspaceId"] = dst
		}
		if m.ParentID.IsNull() {
			body["parentId"] = nil
		} else {
			body["parentId"] = m.ParentID.ValueString()
		}
	}
	err = r.client.Do(ctx, tally.Request{Operation: tally.UpdateFolder, IDs: map[string]string{"workspaceId": src, "id": id}, Body: body}, nil)
	if err != nil {
		resp.Diagnostics.AddError("Unable to update folder", workspaceResourceError(err))
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	f, _, err = folderResourceRead(ctx, r.client, dst, id)
	if err != nil && src != dst {
		if original, _, originalErr := folderResourceRead(ctx, r.client, src, id); originalErr == nil {
			f, err = original, nil
		}
	}
	if err != nil || !folderResourceMatches(m, f) {
		if err == nil {
			folderResourceSet(&m, f)
			resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
		}
		resp.Diagnostics.AddError("Unable to verify updated folder", workspaceResourceError(err))
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
func (r *folderResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if refuseUnverified(ctx, req.State, &resp.Diagnostics, "Unverified folder is not deleted") {
		return
	}
	var m folderResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	wid, id := m.WorkspaceID.ValueString(), m.ID.ValueString()
	if !workspaceResourceValidID(wid) || !workspaceResourceValidID(id) {
		resp.Diagnostics.AddError("Invalid folder identity", "Valid workspace and folder IDs are required.")
		return
	}
	ctx, cancel := tally.OperationContext(ctx)
	defer cancel()
	_, fs, err := folderResourceRead(ctx, r.client, wid, id)
	if err != nil {
		resp.Diagnostics.AddError("Unable to verify folder", workspaceResourceError(err))
		return
	}
	for _, f := range fs {
		if f.ParentID != nil && *f.ParentID == id {
			resp.Diagnostics.AddError("Folder is not empty", "The folder contains a child folder.")
			return
		}
	}
	if err = workspaceResourceNoForms(ctx, r.client, wid); err != nil {
		resp.Diagnostics.AddError("Folder is not proven empty", workspaceResourceError(err))
		return
	}
	if err = r.client.Do(ctx, tally.Request{Operation: tally.DeleteFolder, IDs: map[string]string{"workspaceId": wid, "id": id}}, nil); err != nil {
		resp.Diagnostics.AddError("Unable to delete folder", workspaceResourceError(err))
		return
	}
	if _, _, err = folderResourceRead(ctx, r.client, wid, id); !errors.Is(err, errFolderResourceAbsent) {
		resp.Diagnostics.AddError("Unable to confirm folder deletion", "The folder is still listed or cannot be checked after deletion. Inspect the folder before retrying.")
	}
}
func (r *folderResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(req.ID, "/")
	if len(parts) != 2 || !workspaceResourceValidID(parts[0]) || !workspaceResourceValidID(parts[1]) {
		resp.Diagnostics.AddError("Invalid import ID", "Expected workspace_id/folder_id.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("workspace_id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), parts[1])...)
}
