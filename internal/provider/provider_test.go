package provider

import (
	"context"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
)

func TestNew(t *testing.T) {
	if New("test")() == nil {
		t.Fatal("provider is nil")
	}
}

func TestProviderResourceSet(t *testing.T) {
	var names []string
	for _, factory := range New("test")().Resources(context.Background()) {
		var resp resource.MetadataResponse
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "tally"}, &resp)
		names = append(names, resp.TypeName)
	}
	slices.Sort(names)
	want := []string{"tally_form", "tally_invite", "tally_folder", "tally_webhook", "tally_workspace"}
	slices.Sort(want)
	if !slices.Equal(names, want) {
		t.Fatalf("resource types: %v", names)
	}
}
