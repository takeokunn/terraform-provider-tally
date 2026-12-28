# tally_invite resource

Manage a Tally invite.

## Example

This example uses input variables supplied by the calling configuration.

```hcl
resource "tally_invite" "example" {
  organization_id = var.organization_id
  email           = var.recipient_email
  workspace_ids   = [var.workspace_id]
}
```

An empty `workspace_ids` set is an error. Stop concurrent invitation and membership changes for the recipient until the operation finishes. Check membership and access if an invitation is accepted, expired, or cannot be verified. Email addresses are stored in state.

## Attributes

| Name | Type | Mode |
| --- | --- | --- |
| `id` | string | computed |
| `organization_id` | string | required |
| `email` | string | required |
| `workspace_ids` | set(string) | required |
| `creation_unverified` | bool | computed |

`creation_unverified` is true when a sent invitation could not be verified. `id` is null if the invitation could not be identified. While it is true, the provider rejects reads, updates, and deletes without sending a request. See [recovery](../index.md#recovering-from-a-failed-operation).

Do not use `create_before_destroy` and `-refresh=false` together. With both, Terraform does not give the provider the previous state before it creates the replacement. If the first invitation is not listed yet, the invitation is sent twice. If it is listed, the provider's check before sending stops the second send.

## Import

```shell
terraform import tally_invite.example organization_id/invite_id
```
