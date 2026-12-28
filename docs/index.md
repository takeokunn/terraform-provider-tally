# Tally provider

Set `TALLY_API_KEY` in the environment. The API key must use Tally API version 2025-02-01 or later; the provider does not send a `tally-version` header. Terraform 1.11 or later is required. Terraform 1.11.0 fails to plan a value marked both `ephemeral` and `sensitive`; use 1.11.1 or later, or omit `sensitive` on ephemeral variables.

Names with leading or trailing whitespace are rejected. `allow_children_move` also applies to forms within a folder being moved.

## Recovering from a failed operation

If an apply fails while creating a resource, do not run `terraform apply` again until you have checked the object in Tally. Terraform may mark the resource as tainted.

While a resource's `creation_unverified` attribute is true, the provider refuses to read, update, or delete it. Do not combine `create_before_destroy` with `-refresh=false`: without a refresh, Terraform can create a replacement before the provider refuses the deletion.

### The creation result is unknown

If the error leaves no ID in state, find out whether the object exists in Tally. Import it if it does; otherwise apply again.

### Verification failed for a workspace, folder, webhook, or invite

Compare the object in Tally with the ID in state. `terraform untaint` does not lift the refusal. Follow the steps in the error message.

### Verification failed for a form

The provider refuses to delete a form whose creation was never verified, even after `terraform untaint`. Check whether the form with the ID in state exists in Tally, then run `terraform state rm <address>`. If the form exists, run `terraform import <address> <id>`. If it does not, run `terraform apply` to create it.

With `create_before_destroy` and `-refresh=false`, an apply creates the replacement before the provider refuses the deletion. In that case `terraform state rm` removes both forms from state. First record both IDs from `terraform show`. After removing them, import the form you keep and delete the other in Tally if you no longer need it.

### A folder was deleted outside Terraform

Run `terraform state rm <address>`. Then remove the resource block, or keep it and apply to create a new folder.

## Limits

Deleting the last webhook can affect the integration itself. API requests are subject to Tally's nominal limit of 100 requests per minute.

The `resources` and `data-sources` directories contain type references and examples. Each resource reference includes its import format.
