package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/takeokunn/terraform-provider-tally/internal/tally"
)

func TestConfigureReadsAPIKeyFromEnvironment(t *testing.T) {
	for _, tc := range []struct {
		name, key string
		ok        bool
	}{{"set", "dummy-key", true}, {"empty", "", false}, {"blank", "  ", false}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("TALLY_API_KEY", tc.key)
			var resp provider.ConfigureResponse
			New("test")().Configure(context.Background(), provider.ConfigureRequest{}, &resp)
			client, configured := resp.ResourceData.(*tally.Client)
			if tc.ok != (configured && client != nil) || tc.ok == resp.Diagnostics.HasError() {
				t.Fatalf("client=%v diagnostics=%v", configured, resp.Diagnostics)
			}
		})
	}
}
