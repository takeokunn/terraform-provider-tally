# tally_workspaces data source

Read Tally workspaces information.

## Example

This example uses input variables supplied by the calling configuration.

```hcl
data "tally_workspaces" "example" {
}
```

## Attributes

| Name | Type | Mode |
| --- | --- | --- |
| `page` | number | optional |
| `workspaces` | list(object) | computed |
| `workspaces.id` | string | computed |
| `workspaces.name` | string | computed |
| `workspaces.created_by_user_id` | string | computed |
| `workspaces.created_at` | string | computed |
| `workspaces.updated_at` | string | computed |
| `workspaces.index` | number | computed |
| `workspaces.members` | list(object) | computed |
| `workspaces.members.id` | string | computed |
| `workspaces.members.first_name` | string | computed |
| `workspaces.members.last_name` | string | computed |
| `workspaces.members.full_name` | string | computed |
| `workspaces.members.email` | string | computed |
| `workspaces.members.organization_id` | string | computed |
| `workspaces.invites` | list(object) | computed |
| `workspaces.invites.id` | string | computed |
| `workspaces.invites.email` | string | computed |
| `workspaces.invites.workspace_ids` | list(string) | computed |
| `workspaces.folders` | list(object) | computed |
| `workspaces.folders.id` | string | computed |
| `workspaces.folders.name` | string | computed |
| `workspaces.folders.workspace_id` | string | computed |
| `workspaces.folders.parent_id` | string | computed |
| `workspaces.folders.created_by_user_id` | string | computed |
| `workspaces.folders.created_at` | string | computed |
| `workspaces.folders.updated_at` | string | computed |
| `result_page` | number | computed |
| `page_size` | number | computed |
| `total_count` | number | computed |
| `has_more` | bool | computed |

When `page` is omitted, the provider reads all pages up to its limit.
