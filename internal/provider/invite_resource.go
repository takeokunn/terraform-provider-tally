package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/mail"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/takeokunn/terraform-provider-tally/internal/tally"
)

type inviteResource struct{ client *tally.Client }
type inviteResourceModel struct {
	ID             types.String `tfsdk:"id"`
	OrganizationID types.String `tfsdk:"organization_id"`
	Email          types.String `tfsdk:"email"`
	WorkspaceIDs   types.Set    `tfsdk:"workspace_ids"`
	Unverified     types.Bool   `tfsdk:"creation_unverified"`
}
type inviteResourceInvite struct {
	ID             string `json:"id"`
	OrganizationID string `json:"organizationId"`
	Email          string `json:"email"`
}
type inviteResourceWorkspace struct {
	ID      string `json:"id"`
	Invites *[]struct {
		ID           string    `json:"id"`
		Email        string    `json:"email"`
		WorkspaceIDs *[]string `json:"workspaceIds"`
	} `json:"invites"`
}
type inviteResourceInventory struct {
	invites []inviteResourceInvite
	users   []struct {
		Email string `json:"email"`
	}
	workspaces []inviteResourceWorkspace
}

const inviteResourceReconcile = "list invitations with the tally_invites data source and import an existing one as organization_id/invite_id before applying again."

const (
	inviteResourceForget     = "Run terraform state rm on this resource before applying again."
	inviteResourceUnverified = "The invitation is not sent again. " + unverifiedRecovery + " Find it with the tally_invites data source and import it as organization_id/invite_id."
)

var inviteResourceIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func NewInviteResource() resource.Resource { return &inviteResource{} }
func (*inviteResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_invite"
}
func (*inviteResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{Description: "Manage one pending invitation. Stop concurrent invitation and organization membership changes for the recipient until apply finishes. Import using organization_id/invite_id. If the invitation is accepted, expired, or unverifiable, check membership and access. To stop managing it, remove its configuration and use terraform state rm before the next apply. This does not revoke membership.", Attributes: map[string]schema.Attribute{
		"id":                  schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
		"organization_id":     schema.StringAttribute{Required: true},
		"email":               schema.StringAttribute{Required: true, Description: "One recipient email address, stored in state."},
		"workspace_ids":       schema.SetAttribute{Required: true, ElementType: types.StringType, Description: "Non-empty set of workspace IDs."},
		"creation_unverified": unverifiedAttribute(),
	}}
}
func (r *inviteResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	var ok bool
	r.client, ok = req.ProviderData.(*tally.Client)
	if !ok {
		resp.Diagnostics.AddError("Invalid provider configuration", "The Tally client is unavailable.")
	}
}
func (*inviteResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var plan, prior inviteResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !plan.Email.IsNull() && !plan.Email.IsUnknown() && strings.EqualFold(plan.Email.ValueString(), prior.Email.ValueString()) {
		plan.Email = prior.Email
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("email"), prior.Email)...)
	}
	if !plan.OrganizationID.Equal(prior.OrganizationID) || !plan.Email.Equal(prior.Email) || !plan.WorkspaceIDs.Equal(prior.WorkspaceIDs) {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("id"), types.StringUnknown())...)
	}
}

func inviteResourceInput(ctx context.Context, m inviteResourceModel) ([]string, error) {
	if m.OrganizationID.IsNull() || m.OrganizationID.IsUnknown() || !inviteResourceIDPattern.MatchString(m.OrganizationID.ValueString()) || m.Email.IsNull() || m.Email.IsUnknown() || m.WorkspaceIDs.IsNull() || m.WorkspaceIDs.IsUnknown() {
		return nil, fmt.Errorf("Organization, email and workspaces must be known and valid.")
	}
	email := m.Email.ValueString()
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email || strings.ContainsAny(email, ",;\r\n") {
		return nil, fmt.Errorf("Exactly one email address is required.")
	}
	var ids []string
	if d := m.WorkspaceIDs.ElementsAs(ctx, &ids, false); d.HasError() || len(ids) == 0 {
		return nil, fmt.Errorf("At least one workspace is required.")
	}
	for _, id := range ids {
		if !inviteResourceIDPattern.MatchString(id) {
			return nil, fmt.Errorf("Invalid workspace ID.")
		}
	}
	return ids, nil
}

func (r *inviteResource) organizationInvites(ctx context.Context, org string) ([]inviteResourceInvite, error) {
	var invites []inviteResourceInvite
	if err := r.client.Do(ctx, tally.Request{Operation: tally.ListInvites, ExpectedStatus: 200, IDs: map[string]string{"organizationId": org}}, &invites); err != nil {
		return nil, err
	}
	if invites == nil {
		return nil, fmt.Errorf("Organization invitations cannot be verified.")
	}
	seen := map[string]bool{}
	for _, i := range invites {
		if !inviteResourceIDPattern.MatchString(i.ID) || i.Email == "" || i.OrganizationID != org || seen[i.ID] {
			return nil, fmt.Errorf("Organization invitation identity cannot be verified.")
		}
		seen[i.ID] = true
	}
	return invites, nil
}

func (r *inviteResource) inventory(ctx context.Context, org string) (*inviteResourceInventory, error) {
	if !inviteResourceIDPattern.MatchString(org) {
		return nil, fmt.Errorf("Invalid organization ID.")
	}
	inv := &inviteResourceInventory{}
	if err := r.client.Do(ctx, tally.Request{Operation: tally.ListOrganizationUsers, ExpectedStatus: 200, IDs: map[string]string{"organizationId": org}}, &inv.users); err != nil {
		return nil, err
	}
	if inv.users == nil {
		return nil, fmt.Errorf("Organization users cannot be verified.")
	}
	for _, u := range inv.users {
		if u.Email == "" {
			return nil, fmt.Errorf("Organization user email is missing.")
		}
	}
	invites, err := r.organizationInvites(ctx, org)
	if err != nil {
		return nil, err
	}
	inv.invites = invites
	items, err := r.client.List(ctx, tally.Request{Operation: tally.ListWorkspaces, ExpectedStatus: 200})
	if err != nil {
		return nil, err
	}
	for _, raw := range items {
		var w inviteResourceWorkspace
		if json.Unmarshal(raw, &w) != nil || !inviteResourceIDPattern.MatchString(w.ID) || w.Invites == nil {
			return nil, fmt.Errorf("Workspace invitations cannot be verified.")
		}
		for _, i := range *w.Invites {
			if !inviteResourceIDPattern.MatchString(i.ID) || i.Email == "" || i.WorkspaceIDs == nil || len(*i.WorkspaceIDs) == 0 {
				return nil, fmt.Errorf("Workspace invitation details cannot be verified.")
			}
			seen := map[string]bool{}
			for _, id := range *i.WorkspaceIDs {
				if !inviteResourceIDPattern.MatchString(id) || seen[id] {
					return nil, fmt.Errorf("Workspace invitation details cannot be verified.")
				}
				seen[id] = true
			}
			if !seen[w.ID] {
				return nil, fmt.Errorf("Workspace invitation details cannot be verified.")
			}
		}
		inv.workspaces = append(inv.workspaces, w)
	}
	return inv, nil
}

func (inv *inviteResourceInventory) pending(id string) (inviteResourceInvite, []string, error) {
	var found inviteResourceInvite
	count := 0
	for _, i := range inv.invites {
		if i.ID == id {
			found = i
			count++
		}
	}
	if count != 1 {
		return found, nil, fmt.Errorf("The invitation is missing or ambiguous; stop and remove it from management only after checking access.")
	}
	for _, user := range inv.users {
		if strings.EqualFold(user.Email, found.Email) {
			return found, nil, fmt.Errorf("The recipient is already a member; the invitation is not verifiably pending.")
		}
	}
	var ids []string
	var reported map[string]bool
	seenWorkspaces := map[string]bool{}
	for _, w := range inv.workspaces {
		for _, i := range *w.Invites {
			if i.ID != id {
				continue
			}
			if seenWorkspaces[w.ID] {
				return found, nil, fmt.Errorf("Invitation is repeated in a workspace.")
			}
			seenWorkspaces[w.ID] = true
			if !strings.EqualFold(i.Email, found.Email) || i.WorkspaceIDs == nil || len(*i.WorkspaceIDs) == 0 {
				return found, nil, fmt.Errorf("Pending invitation details cannot be verified.")
			}
			if reported == nil {
				reported = map[string]bool{}
				for _, id := range *i.WorkspaceIDs {
					if !inviteResourceIDPattern.MatchString(id) || reported[id] {
						return found, nil, fmt.Errorf("Invitation workspaces are invalid.")
					}
					reported[id] = true
				}
			} else {
				next := map[string]bool{}
				for _, id := range *i.WorkspaceIDs {
					if !inviteResourceIDPattern.MatchString(id) || next[id] {
						return found, nil, fmt.Errorf("Invitation workspaces are invalid.")
					}
					next[id] = true
				}
				if len(next) != len(reported) {
					return found, nil, fmt.Errorf("Invitation workspace reports disagree.")
				}
				for id := range reported {
					if !next[id] {
						return found, nil, fmt.Errorf("Invitation workspace reports disagree.")
					}
				}
			}
			ids = append(ids, w.ID)
		}
	}
	if len(ids) == 0 || len(ids) != len(reported) {
		return found, nil, fmt.Errorf("Pending invitation or its full workspace set cannot be verified.")
	}
	for _, id := range ids {
		if !reported[id] {
			return found, nil, fmt.Errorf("Invitation workspace reports disagree.")
		}
	}
	return found, ids, nil
}

func (inv *inviteResourceInventory) preflight(email string, ids []string, ignoreID string) error {
	for _, u := range inv.users {
		if strings.EqualFold(u.Email, email) {
			return fmt.Errorf("The recipient is already an organization member.")
		}
	}
	for _, i := range inv.invites {
		if strings.EqualFold(i.Email, email) {
			return fmt.Errorf("An invitation for this recipient already exists.")
		}
	}
	known := map[string]bool{}
	for _, w := range inv.workspaces {
		known[w.ID] = true
		for _, i := range *w.Invites {
			if !inviteResourceIDPattern.MatchString(i.ID) || i.Email == "" {
				return fmt.Errorf("A workspace invitation cannot be verified.")
			}
			if i.ID != ignoreID && strings.EqualFold(i.Email, email) {
				return fmt.Errorf("An invitation for this recipient already exists in a workspace.")
			}
		}
	}
	for _, id := range ids {
		if !known[id] {
			return fmt.Errorf("A requested workspace cannot be verified.")
		}
	}
	return nil
}

// sentTo reports whether every listing of the invitation names the recipient.
func (inv *inviteResourceInventory) sentTo(id, email string) bool {
	for _, i := range inv.invites {
		if i.ID == id && !strings.EqualFold(i.Email, email) {
			return false
		}
	}
	for _, w := range inv.workspaces {
		for _, i := range *w.Invites {
			if i.ID == id && !strings.EqualFold(i.Email, email) {
				return false
			}
		}
	}
	return true
}
func inviteResourceSameIDs(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	set := map[string]bool{}
	for _, v := range a {
		if set[v] {
			return false
		}
		set[v] = true
	}
	for _, v := range b {
		if !set[v] {
			return false
		}
		delete(set, v)
	}
	return true
}
func inviteResourceSet(ctx context.Context, m *inviteResourceModel, i inviteResourceInvite, ids []string) error {
	m.ID = types.StringValue(i.ID)
	if m.Email.IsNull() || m.Email.IsUnknown() || !strings.EqualFold(m.Email.ValueString(), i.Email) {
		m.Email = types.StringValue(i.Email)
	}
	values := make([]attr.Value, 0, len(ids))
	for _, id := range ids {
		values = append(values, types.StringValue(id))
	}
	s, d := types.SetValue(types.StringType, values)
	if d.HasError() {
		return fmt.Errorf("Invalid invitation workspace set.")
	}
	m.WorkspaceIDs = s
	return nil
}

// create marks m as unverified once the invitation has been sent, so that the
// caller keeps it in state, without an ID if it cannot be identified.
func (r *inviteResource) create(ctx context.Context, m *inviteResourceModel) error {
	m.ID = types.StringUnknown()
	m.Unverified = types.BoolNull()
	ids, err := inviteResourceInput(ctx, *m)
	if err != nil {
		return err
	}
	inv, err := r.inventory(ctx, m.OrganizationID.ValueString())
	if err != nil {
		return err
	}
	if err = inv.preflight(m.Email.ValueString(), ids, ""); err != nil {
		return err
	}
	existingIDs := map[string]bool{}
	for _, i := range inv.invites {
		existingIDs[i.ID] = true
	}
	for _, w := range inv.workspaces {
		for _, i := range *w.Invites {
			existingIDs[i.ID] = true
		}
	}
	err = r.client.Do(ctx, tally.Request{Operation: tally.CreateInvite, ExpectedStatus: 204, IDs: map[string]string{"organizationId": m.OrganizationID.ValueString()}, Body: map[string]any{"workspaceIds": ids, "emails": m.Email.ValueString()}}, nil)
	if err != nil {
		return fmt.Errorf("Invitation outcome is unknown; %s", inviteResourceReconcile)
	}
	m.ID = types.StringNull()
	m.Unverified = types.BoolValue(true)
	invites, err := r.organizationInvites(ctx, m.OrganizationID.ValueString())
	if err != nil {
		return fmt.Errorf("Invitation was sent but cannot be verified.")
	}
	var id string
	for _, i := range invites {
		if strings.EqualFold(i.Email, m.Email.ValueString()) {
			if id != "" {
				return fmt.Errorf("Invitation was sent but its identity is ambiguous.")
			}
			id = i.ID
		}
	}
	if id == "" {
		return fmt.Errorf("Invitation was sent but its identity is unavailable.")
	}
	if existingIDs[id] {
		return fmt.Errorf("Invitation was sent but its ID existed before sending.")
	}
	// The organization list identifies the invitation, so later failures keep its ID.
	inv, err = r.inventory(ctx, m.OrganizationID.ValueString())
	if err != nil {
		m.ID = types.StringValue(id)
		return fmt.Errorf("Invitation was sent and its ID is saved, but it cannot be verified.")
	}
	if !inv.sentTo(id, m.Email.ValueString()) {
		m.ID = types.StringValue(id)
		return fmt.Errorf("Invitation was sent and its ID is saved, but it is now listed for another recipient.")
	}
	for _, w := range inv.workspaces {
		for _, i := range *w.Invites {
			if strings.EqualFold(i.Email, m.Email.ValueString()) && i.ID != id {
				return fmt.Errorf("Invitation was sent but workspace identities disagree.")
			}
		}
	}
	m.ID = types.StringValue(id)
	_, actual, err := inv.pending(id)
	if err != nil || !inviteResourceSameIDs(ids, actual) {
		return fmt.Errorf("Invitation was sent and its ID is saved, but its workspace set cannot be verified.")
	}
	m.Unverified = types.BoolNull()
	return nil
}
func (r *inviteResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	ctx, cancel := tally.OperationContext(ctx)
	defer cancel()
	if r.client == nil {
		resp.Diagnostics.AddError("Missing Tally client", "Configure the provider before using this resource.")
		return
	}
	var m inviteResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.create(ctx, &m); err != nil {
		detail := err.Error()
		if m.Unverified.ValueBool() {
			detail += " " + inviteResourceUnverified
			resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
		}
		resp.Diagnostics.AddError("Unable to create invitation", detail)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
func (r *inviteResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if refuseUnverified(ctx, req.State, &resp.Diagnostics, "Unverified invitation is not read") {
		return
	}
	ctx, cancel := tally.OperationContext(ctx)
	defer cancel()
	if r.client == nil {
		resp.Diagnostics.AddError("Missing Tally client", "Configure the provider before using this resource.")
		return
	}
	var m inviteResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	inv, err := r.inventory(ctx, m.OrganizationID.ValueString())
	if err == nil {
		var i inviteResourceInvite
		var ids []string
		i, ids, err = inv.pending(m.ID.ValueString())
		if err == nil {
			err = inviteResourceSet(ctx, &m, i, ids)
		}
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to verify invitation", err.Error()+" Check membership and access. To stop managing the invitation, remove its configuration and use terraform state rm before the next apply.")
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
func (r *inviteResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if refuseUnverified(ctx, req.State, &resp.Diagnostics, "Unverified invitation is not updated") {
		return
	}
	ctx, cancel := tally.OperationContext(ctx)
	defer cancel()
	if r.client == nil {
		resp.Diagnostics.AddError("Missing Tally client", "Configure the provider before using this resource.")
		return
	}
	var m, prior inviteResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	ids, err := inviteResourceInput(ctx, m)
	if err != nil {
		resp.Diagnostics.AddError("Invalid invitation", err.Error())
		return
	}
	inv, err := r.inventory(ctx, prior.OrganizationID.ValueString())
	if err == nil {
		var old inviteResourceInvite
		var oldIDs []string
		old, oldIDs, err = inv.pending(prior.ID.ValueString())
		var expected []string
		resp.Diagnostics.Append(prior.WorkspaceIDs.ElementsAs(ctx, &expected, false)...)
		if err == nil && (!strings.EqualFold(old.Email, prior.Email.ValueString()) || !inviteResourceSameIDs(oldIDs, expected)) {
			err = fmt.Errorf("The existing invitation changed; stop before cancellation.")
		}
	}
	if err == nil {
		ignoreID := ""
		if !m.OrganizationID.Equal(prior.OrganizationID) {
			inv, err = r.inventory(ctx, m.OrganizationID.ValueString())
		} else {
			ignoreID = prior.ID.ValueString()
			filtered := *inv
			filtered.invites = nil
			for _, i := range inv.invites {
				if i.ID != prior.ID.ValueString() {
					filtered.invites = append(filtered.invites, i)
				}
			}
			inv = &filtered
		}
		if err == nil {
			err = inv.preflight(m.Email.ValueString(), ids, ignoreID)
		}
	}
	if err != nil || resp.Diagnostics.HasError() {
		if err != nil {
			resp.Diagnostics.AddError("Unable to verify invitation", err.Error())
		}
		return
	}
	if err = r.cancelInvite(ctx, prior.OrganizationID.ValueString(), prior.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError("Unable to replace invitation", "Check the invitation with the tally_invites data source before applying again; if it was cancelled, run terraform state rm first. "+err.Error())
		return
	}
	if err = r.create(ctx, &m); err != nil {
		detail := "The previous invitation was cancelled. " + err.Error()
		if m.Unverified.ValueBool() {
			detail += " " + inviteResourceUnverified
			resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
		} else {
			detail += " " + inviteResourceForget
		}
		resp.Diagnostics.AddError("Unable to replace invitation", detail)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// cancelInvite cancels once and reads again to confirm that the invitation is gone.
func (r *inviteResource) cancelInvite(ctx context.Context, org, id string) error {
	if err := r.client.Do(ctx, tally.Request{Operation: tally.DeleteInvite, ExpectedStatus: 204, IDs: map[string]string{"organizationId": org, "inviteId": id}}, nil); err != nil {
		return err
	}
	inv, err := r.inventory(ctx, org)
	if err != nil {
		return err
	}
	unconfirmed := fmt.Errorf("Invitation cancellation cannot be confirmed.")
	for _, i := range inv.invites {
		if i.ID == id {
			return unconfirmed
		}
	}
	for _, w := range inv.workspaces {
		for _, i := range *w.Invites {
			if i.ID == id {
				return unconfirmed
			}
		}
	}
	return nil
}
func (r *inviteResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if refuseUnverified(ctx, req.State, &resp.Diagnostics, "Unverified invitation is not deleted") {
		return
	}
	ctx, cancel := tally.OperationContext(ctx)
	defer cancel()
	if r.client == nil {
		resp.Diagnostics.AddError("Missing Tally client", "Configure the provider before using this resource.")
		return
	}
	var m inviteResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	inv, err := r.inventory(ctx, m.OrganizationID.ValueString())
	if err == nil {
		_, _, err = inv.pending(m.ID.ValueString())
	}
	if err == nil {
		err = r.cancelInvite(ctx, m.OrganizationID.ValueString(), m.ID.ValueString())
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to cancel invitation", "Check the invitation before retrying. If cancellation succeeded, remove its configuration and use terraform state rm before the next apply. "+err.Error())
	}
}
func (*inviteResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(req.ID, "/")
	if len(parts) != 2 || !inviteResourceIDPattern.MatchString(parts[0]) || !inviteResourceIDPattern.MatchString(parts[1]) {
		resp.Diagnostics.AddError("Invalid import ID", "Expected organization_id/invite_id.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("organization_id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), parts[1])...)
}
