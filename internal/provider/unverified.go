package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const unverifiedRecovery = "Terraform will not read, update, delete, or recreate it. Check it in Tally, then run terraform state rm on this resource. If it exists, run terraform import; if it does not, the next apply creates it."

// The mark of an unverified creation is a state value because Terraform does not
// pass stored private state to the delete half of a replacement.
func unverifiedAttribute() schema.BoolAttribute {
	return schema.BoolAttribute{Computed: true, PlanModifiers: []planmodifier.Bool{priorBool{}}, Description: "True when a creation could not be verified. Terraform does not read, update, or delete such an object. Recover with terraform state rm and terraform import."}
}

// priorBool keeps the prior value, including null, for as long as the object exists.
type priorBool struct{}

func (priorBool) Description(context.Context) string { return "Keeps the prior value." }

func (p priorBool) MarkdownDescription(ctx context.Context) string { return p.Description(ctx) }

func (priorBool) PlanModifyBool(_ context.Context, req planmodifier.BoolRequest, resp *planmodifier.BoolResponse) {
	if !req.State.Raw.IsNull() {
		resp.PlanValue = req.StateValue
	}
}

// refuseUnverified reports whether an operation on the prior state must stop
// before any API request.
func refuseUnverified(ctx context.Context, state tfsdk.State, diagnostics *diag.Diagnostics, title string) bool {
	var mark types.Bool
	diagnostics.Append(state.GetAttribute(ctx, path.Root("creation_unverified"), &mark)...)
	if diagnostics.HasError() {
		return true
	}
	if !mark.ValueBool() {
		return false
	}
	diagnostics.AddError(title, "Its creation was never verified. "+unverifiedRecovery)
	return true
}
