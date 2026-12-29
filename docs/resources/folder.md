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

A move requires `allow_children_move = true` if the folder has descendant folders or the source workspace contains forms. Form membership in a folder cannot be verified. With the flag set, apply still reports the descendant folder count and the workspace form count as a warning. The flag is read at apply time and is not stored in state. Moving a parent folder to another workspace also moves its descendants; a refresh then reports the new `workspace_id` for each of them. If a folder was deleted externally, use `terraform state rm` for its stale state entry before reconciling.

The provider refuses to delete a folder if it has a child folder or if its workspace contains any forms. Because form membership in a folder cannot be verified, forms elsewhere in the same workspace also prevent deletion. The provider also refuses deletion if it cannot verify the folder or list the forms.

## Attributes

| Name | Type | Mode |
| --- | --- | --- |
| `id` | string | computed |
| `workspace_id` | string | required |
| `name` | string | required |
| `parent_id` | string | optional |
| `allow_children_move` | bool | optional, write-only |
| `creation_unverified` | bool | computed |

`creation_unverified` is true when a creation could not be verified. While it is true, the provider rejects reads, updates, and deletes without sending a request. See [recovery](../index.md#recovering-from-a-failed-operation).

Do not use `create_before_destroy` and `-refresh=false` together. With both, an unverified folder's replacement is created first: Terraform does not give the provider the previous state before it creates the replacement, so a second folder is created and the provider then refuses to delete the unverified one.

## Import

```shell
terraform import tally_folder.example workspace_id/folder_id
```
