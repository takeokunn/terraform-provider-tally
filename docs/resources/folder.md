# tally_folder resource

Manage a Tally folder.

## Example

This example uses input variables supplied by the calling configuration.

```hcl
resource "tally_folder" "example" {
  workspace_id = var.workspace_id
  name         = "Example"
}
```

A move requires `allow_children_move = true` if descendant folders or any forms in the workspace may be affected. Form membership in a folder cannot be verified. If a folder was deleted externally, use `terraform state rm` for its stale state entry before reconciling.

## Attributes

| Name | Type | Mode |
| --- | --- | --- |
| `id` | string | computed |
| `workspace_id` | string | required |
| `name` | string | required |
| `parent_id` | string | optional |
| `allow_children_move` | bool | optional |

## Import

```shell
terraform import tally_folder.example workspace_id/folder_id
```
