# Tally Terraform Provider

This provider manages Tally through its public API. Terraform 1.11 or later is required.
Use an API key whose Tally API version is 2025-02-01 or later. The provider does not send a `tally-version` header.
Set `TALLY_API_KEY` in the environment before running Terraform.
This version does not manage question titles. Read questions with the `tally_form_questions` data source.
The `tally_form_blocks` data source reads blocks from the form endpoint; the returned version is unspecified when unpublished drafts exist.

```hcl
terraform {
  required_providers {
    tally = {
      source  = "takeokunn/tally"
      version = "0.1.0"
    }
  }
}

provider "tally" {}
```

The API has a nominal limit of 100 requests per minute. Avoid concurrent changes to the same objects.
See [the provider guide](docs/index.md) for recovery and usage notes.

Run `nix run .#check-provider` from the repository root to check the provider with Terraform 1.11.0 and 1.15.9, a local mock API, and a release preview signed with a throwaway GPG key. The check requires Git, Go dependencies, and the pinned Terraform downloads. It fails if a required check does not pass.

MPL-2.0 was selected as the project license on 2026-12-28.
