package main

import (
	"context"
	"log"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
)

var version = "dev"

func main() {
	err := providerserver.Serve(context.Background(), newProvider(version), providerserver.ServeOpts{Address: "registry.terraform.io/takeokunn/tally"})
	if err != nil {
		log.Fatal(err)
	}
}
