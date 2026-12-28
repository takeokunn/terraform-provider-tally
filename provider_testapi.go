//go:build tallytest

package main

import (
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/provider"
	tallyprovider "github.com/takeokunn/terraform-provider-tally/internal/provider"
	"github.com/takeokunn/terraform-provider-tally/internal/tally"
)

type testTransport struct {
	endpoint *url.URL
}

func (t testTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	if request.URL.Scheme != "https" || request.URL.Host != "api.tally.so" {
		return nil, fmt.Errorf("unexpected API destination")
	}
	copy := request.Clone(request.Context())
	copy.URL.Scheme = t.endpoint.Scheme
	copy.URL.Host = t.endpoint.Host
	copy.Host = t.endpoint.Host
	return http.DefaultTransport.RoundTrip(copy)
}

func newProvider(version string) func() provider.Provider {
	return func() provider.Provider {
		p := tallyprovider.New(version)().(*tallyprovider.Tally)
		p.Client = func() (*tally.Client, error) {
			endpoint, err := url.Parse(os.Getenv("TALLY_TEST_API"))
			if err != nil || endpoint.Scheme != "http" || endpoint.User != nil || endpoint.Path != "" || endpoint.RawQuery != "" || endpoint.Fragment != "" {
				return nil, fmt.Errorf("invalid test API endpoint")
			}
			host, port, err := net.SplitHostPort(endpoint.Host)
			ip := net.ParseIP(host)
			if err != nil || ip == nil || !ip.IsLoopback() || port == "" {
				return nil, fmt.Errorf("test API endpoint must be loopback")
			}
			return tally.NewWithTransport(os.Getenv("TALLY_API_KEY"), testTransport{endpoint: endpoint})
		}
		return p
	}
}
