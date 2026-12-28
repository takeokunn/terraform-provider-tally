# tally_workspace data source

Read Tally workspace information.

## Example

This example uses input variables supplied by the calling configuration.

```hcl
data "tally_workspace" "example" {
  workspace_id = var.workspace_id
}
```

## Attributes

| Name | Type | Mode |
| --- | --- | --- |
| `workspace_id` | string | required |
| `workspace` | object | computed |
| `workspace.id` | string | computed |
| `workspace.name` | string | computed |
| `workspace.created_by_user_id` | string | computed |
| `workspace.created_at` | string | computed |
| `workspace.updated_at` | string | computed |
| `workspace.index` | number | computed |
| `workspace.members` | list(object) | computed |
| `workspace.members.id` | string | computed |
| `workspace.members.first_name` | string | computed |
| `workspace.members.last_name` | string | computed |
| `workspace.members.full_name` | string | computed |
| `workspace.members.email` | string | computed |
| `workspace.members.organization_id` | string | computed |
| `workspace.invites` | list(object) | computed |
| `workspace.invites.id` | string | computed |
| `workspace.invites.email` | string | computed |
| `workspace.invites.workspace_ids` | list(string) | computed |
| `workspace.folders` | list(object) | computed |
| `workspace.folders.id` | string | computed |
| `workspace.folders.name` | string | computed |
| `workspace.folders.workspace_id` | string | computed |
| `workspace.folders.parent_id` | string | computed |
| `workspace.folders.created_by_user_id` | string | computed |
| `workspace.folders.created_at` | string | computed |
| `workspace.folders.updated_at` | string | computed |
