package provider

import (
	"context"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/takeokunn/terraform-provider-tally/internal/tally"
)

type Tally struct {
	Version             string
	Client              func() (*tally.Client, error)
	ResourceFactories   []func() resource.Resource
	DataSourceFactories []func() datasource.DataSource
}

func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &Tally{
			Version: version,
			ResourceFactories: []func() resource.Resource{
				NewWorkspaceResource, NewFolderResource, NewFormResource, NewWebhookResource, NewInviteResource,
			},
			DataSourceFactories: []func() datasource.DataSource{
				NewMeDataSource, NewOrganizationUsersDataSource, NewInvitesDataSource,
				NewWorkspacesDataSource, NewWorkspaceDataSource, NewFoldersDataSource,
				NewFormsDataSource, NewFormDataSource, NewFormBlocksDataSource, NewFormQuestionsDataSource,
				NewSubmissionsDataSource, NewSubmissionDataSource,
				NewAnalyticsMetricsDataSource, NewAnalyticsVisitsDataSource, NewAnalyticsSubmissionsDataSource,
				NewAnalyticsDimensionsDataSource, NewAnalyticsDropOffDataSource, NewWebhooksDataSource, NewWebhookEventsDataSource,
			},
		}
	}
}

func (p *Tally) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "tally"
	resp.Version = p.Version
}
func (p *Tally) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{}
}
func (p *Tally) Configure(_ context.Context, _ provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	newClient := p.Client
	if newClient == nil {
		newClient = func() (*tally.Client, error) { return tally.New(os.Getenv("TALLY_API_KEY")) }
	}
	client, err := newClient()
	if err != nil {
		resp.Diagnostics.AddError("Unable to configure Tally", "A non-empty TALLY_API_KEY is required.")
		return
	}
	resp.ResourceData = client
	resp.DataSourceData = client
}
func (p *Tally) Resources(context.Context) []func() resource.Resource { return p.ResourceFactories }
func (p *Tally) DataSources(context.Context) []func() datasource.DataSource {
	return p.DataSourceFactories
}
