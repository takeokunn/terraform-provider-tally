package testharness

import (
	"net/http"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/takeokunn/terraform-provider-tally/internal/provider"
	"github.com/takeokunn/terraform-provider-tally/internal/tally"
)

func Server(transport http.RoundTripper, resources []func() resource.Resource, dataSources []func() datasource.DataSource) tfprotov6.ProviderServer {
	p := &provider.Tally{
		Version:             "test",
		Client:              func() (*tally.Client, error) { return tally.NewWithTransport("test-key", transport) },
		ResourceFactories:   resources,
		DataSourceFactories: dataSources,
	}
	return providerserver.NewProtocol6(p)()
}
