# Tally provider

Set `TALLY_API_KEY` in the environment. The API key must use Tally API version 2025-02-01 or later; the provider does not send a `tally-version` header. Terraform 1.11 or later is required. Terraform 1.11.0 fails to plan a value marked both `ephemeral` and `sensitive`; use 1.11.1 or later, or omit `sensitive` on ephemeral variables.

Names with leading or trailing whitespace are rejected. `allow_children_move` also applies to forms within a folder being moved.

## Recovering from a failed operation

If an apply fails while creating a resource, do not run `terraform apply` again until you have checked the object in Tally. Terraform may mark the resource as tainted.

While a resource's `creation_unverified` attribute is true, the provider refuses to read, update, or delete it. Do not combine `create_before_destroy` with `-refresh=false`: without a refresh, Terraform can create a replacement before the provider refuses the deletion.

### The creation result is unknown

If the error leaves nothing in state, find out whether the object exists in Tally before you apply again (see [looking up an object](#looking-up-an-object)). Import it if it does. Then run `terraform plan`, check every change in it, and run `terraform apply` only when the plan is what you intend.

An invitation that is missing from the list may only be late. If you apply again while it is still not listed, the recipient gets a second email.

An invitation can also stay in state with `creation_unverified` true and no ID. `terraform apply` does not send it again; follow the steps in the next section.

### Verification failed for a workspace, folder, webhook, or invite

`terraform untaint` does not lift the refusal. Recover as follows:

1. Run `terraform show` and record the ID, if there is one.
2. [Look up the object](#looking-up-an-object) in Tally. Compare it with the ID and your configuration.
3. Back in your configuration, run `terraform state rm <address>`.
4. If the object exists, run `terraform import <address> <import ID>`. If it does not, skip this step.
5. Run `terraform plan` and check every change in it, including changes to other resources. If the object does not exist, the plan creates it.
6. Run `terraform apply` only when the plan is what you intend.

| Resource | Data source | Import ID |
| --- | --- | --- |
| `tally_workspace` | `tally_workspaces` | `workspace_id` |
| `tally_folder` | `tally_folders` | `workspace_id/folder_id` |
| `tally_webhook` | `tally_webhooks` | `form_id/webhook_id` |
| `tally_invite` | `tally_invites` | `organization_id/invite_id` |

For an invitation without an ID, look it up by the recipient's address. If the invitation is not listed, wait and check again before you apply: applying while it is not listed yet sends a second email.

With `create_before_destroy` and `-refresh=false`, an apply can leave two entries for one address in state: the unverified object and its replacement. This happens for a workspace, folder, or webhook, and for an invitation that is still not listed. A listed invitation is not sent again and keeps one entry. `terraform state rm` removes both entries. First record both IDs, where there are any, from `terraform show`. After removing them, import the object you keep, delete the other in Tally if you no longer need it, and continue with step 5.

### Looking up an object

While an unverified object is in state, `terraform plan` fails in that configuration, so a data source added there returns nothing. Read it from a new, empty directory instead. Write a `main.tf` with this provider configuration:

```hcl
terraform {
  required_providers {
    tally = { source = "takeokunn/tally" }
  }
}

provider "tally" {}
```

Add the block for your resource, replacing the values in angle brackets. Then run `terraform init` and `terraform plan`, and read the ID under `Changes to Outputs`. Do not apply this configuration.

The output lists every object the data source returns. Pick the entry whose `name` (workspace, folder, or form) or `url` (webhook) matches your configuration; the invitation block already filters by address. If more than one entry matches, compare them in Tally before you import one. If none matches, check in Tally before you conclude that the object does not exist.

For a workspace:

```hcl
data "tally_workspaces" "all" {}

output "found" {
  value = [for w in data.tally_workspaces.all.workspaces : { id = w.id, name = w.name }]
}
```

For a folder:

```hcl
data "tally_folders" "all" {
  workspace_id = "<workspace_id>"
}

output "found" {
  value = [for f in data.tally_folders.all.folders : { id = f.id, name = f.name, parent_id = f.parent_id }]
}
```

For a webhook:

```hcl
data "tally_webhooks" "all" {
  form_id = "<form_id>"
}

output "found" {
  value = [for w in data.tally_webhooks.all.webhooks : { id = w.id, url = w.url }]
}
```

For an invitation:

```hcl
data "tally_invites" "all" {
  organization_id = "<organization_id>"
}

output "found" {
  value = [for i in data.tally_invites.all.invites : { id = i.id, email = i.email } if lower(i.email) == lower("<email>")]
}
```

For a form:

```hcl
data "tally_forms" "all" {}

output "found" {
  value = [for f in data.tally_forms.all.forms : { id = f.id, name = f.name }]
}
```

### Verification failed for a form

The provider refuses to read, update, or delete a form whose creation was never verified, even after `terraform untaint`. Check whether the form with the ID in state exists in Tally, reading the `tally_forms` data source from a new, empty directory as in [looking up an object](#looking-up-an-object). Then run `terraform state rm <address>`. If the form exists, run `terraform import <address> <id>`. Run `terraform plan` and check every change in it; if the form does not exist, the plan creates it. Run `terraform apply` only when the plan is what you intend.

With `create_before_destroy` and `-refresh=false`, an apply creates the replacement before the provider refuses the deletion. In that case `terraform state rm` removes both forms from state. First record both IDs from `terraform show`. After removing them, import the form you keep and delete the other in Tally if you no longer need it. Then run `terraform plan`, check every change in it, and run `terraform apply` only when the plan is what you intend.

### A folder was deleted outside Terraform

Run `terraform state rm <address>`. Then remove the resource block, or keep it to create a new folder. Run `terraform plan`, check every change in it, and run `terraform apply` only when the plan is what you intend.

## Limits

Deleting the last webhook can affect the integration itself. API requests are subject to Tally's nominal limit of 100 requests per minute.

The `resources` and `data-sources` directories contain type references and examples. Each resource reference includes its import format.
