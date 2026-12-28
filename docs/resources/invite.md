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

## Import

```shell
terraform import tally_invite.example organization_id/invite_id
```
