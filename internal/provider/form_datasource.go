package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/takeokunn/terraform-provider-tally/internal/tally"
)

type formDataSource struct{ client *tally.Client }

type formDataSourceModel struct {
	ID          types.String `tfsdk:"id"`
	WorkspaceID types.String `tfsdk:"workspace_id"`
	Name        types.String `tfsdk:"name"`
	Status      types.String `tfsdk:"status"`
}

func NewFormDataSource() datasource.DataSource { return &formDataSource{} }

func (d *formDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_form"
}

func (d *formDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{Attributes: map[string]schema.Attribute{
		"id":           schema.StringAttribute{Required: true},
		"workspace_id": schema.StringAttribute{Computed: true},
		"name":         schema.StringAttribute{Computed: true},
		"status":       schema.StringAttribute{Computed: true},
	}}
}

func (d *formDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*tally.Client)
	if !ok || client == nil {
		resp.Diagnostics.AddError("Invalid client", "Unexpected provider data.")
		return
	}
	d.client = client
}

func (d *formDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model formDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if d.client == nil || model.ID.IsNull() || model.ID.IsUnknown() {
		resp.Diagnostics.AddError("Unable to read form", "A configured client and known form ID are required.")
		return
	}
	var form struct {
		ID          *string `json:"id"`
		WorkspaceID *string `json:"workspaceId"`
		Name        *string `json:"name"`
		Status      *string `json:"status"`
	}
	err := d.client.Do(ctx, tally.Request{Operation: tally.GetForm, IDs: map[string]string{"formId": model.ID.ValueString()}}, &form)
	if err != nil {
		resp.Diagnostics.AddError("Unable to read form", err.Error())
		return
	}
	if form.ID == nil || *form.ID != model.ID.ValueString() || form.WorkspaceID == nil || *form.WorkspaceID == "" || form.Name == nil || form.Status == nil || *form.Status == "" {
		resp.Diagnostics.AddError("Invalid form response", "The response must identify the requested form and contain its workspace, name, and status.")
		return
	}
	model.ID = types.StringValue(*form.ID)
	model.WorkspaceID = types.StringValue(*form.WorkspaceID)
	model.Name = types.StringValue(*form.Name)
	model.Status = types.StringValue(*form.Status)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
