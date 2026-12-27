package testharness

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/takeokunn/terraform-provider-tally/internal/tally"
)

type mockTransport func(*http.Request) (*http.Response, error)

func (f mockTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type probe struct{ client *tally.Client }

func (p *probe) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_probe"
}
func (p *probe) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{Attributes: map[string]schema.Attribute{"id": schema.StringAttribute{Computed: true}}}
}
func (p *probe) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*tally.Client)
	if !ok {
		resp.Diagnostics.AddError("Invalid client", "Unexpected provider data.")
		return
	}
	p.client = client
}
func (p *probe) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	var result struct {
		ID string `json:"id"`
	}
	if p.client == nil {
		resp.Diagnostics.AddError("Missing client", "Provider was not configured.")
		return
	}
	if err := p.client.Do(ctx, tally.Request{Operation: tally.GetMe}, &result); err != nil {
		resp.Diagnostics.AddError("Read failed", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &struct {
		ID types.String `tfsdk:"id"`
	}{ID: types.StringValue(result.ID)})...)
}

func TestServer(t *testing.T) {
	calls := 0
	server := Server(mockTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Host != "api.tally.so" || r.Header.Get("Authorization") != "Bearer test-key" {
			t.Fatal("unexpected request")
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"id":"abc"}`)), Request: r}, nil
	}), nil, []func() datasource.DataSource{func() datasource.DataSource { return &probe{} }})
	result, err := server.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Diagnostics) != 0 {
		t.Fatalf("diagnostics: %v", result.Diagnostics)
	}
	providerType := result.Provider.ValueType()
	providerConfig, err := tfprotov6.NewDynamicValue(providerType, tftypes.NewValue(providerType, map[string]tftypes.Value{}))
	if err != nil {
		t.Fatal(err)
	}
	configured, err := server.ConfigureProvider(context.Background(), &tfprotov6.ConfigureProviderRequest{Config: &providerConfig})
	if err != nil || len(configured.Diagnostics) != 0 {
		t.Fatalf("configure: %v %v", configured, err)
	}
	dataType := result.DataSourceSchemas["tally_probe"].ValueType()
	dataConfig, err := tfprotov6.NewDynamicValue(dataType, tftypes.NewValue(dataType, map[string]tftypes.Value{"id": tftypes.NewValue(tftypes.String, nil)}))
	if err != nil {
		t.Fatal(err)
	}
	read, err := server.ReadDataSource(context.Background(), &tfprotov6.ReadDataSourceRequest{TypeName: "tally_probe", Config: &dataConfig})
	if err != nil || len(read.Diagnostics) != 0 {
		t.Fatalf("read: %v %v", read, err)
	}
	state, err := read.State.Unmarshal(dataType)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]tftypes.Value
	if err := state.As(&fields); err != nil {
		t.Fatal(err)
	}
	var id string
	if err := fields["id"].As(&id); err != nil || id != "abc" || calls != 1 {
		t.Fatalf("id=%q calls=%d error=%v", id, calls, err)
	}
}
