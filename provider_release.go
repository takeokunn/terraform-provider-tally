//go:build !tallytest

package main

import (
	"github.com/hashicorp/terraform-plugin-framework/provider"
	tallyprovider "github.com/takeokunn/terraform-provider-tally/internal/provider"
)

func newProvider(version string) func() provider.Provider {
	return tallyprovider.New(version)
}
