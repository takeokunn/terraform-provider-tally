package main

import (
	"context"
	"log"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/takeokunn/terraform-provider-tally/internal/provider"
)

func main() {
	err := providerserver.Serve(context.Background(), provider.New("dev"), providerserver.ServeOpts{Address: "registry.terraform.io/takeokunn/tally"})
	if err != nil {
		log.Fatal(err)
	}
}
