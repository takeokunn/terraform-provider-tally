# tally_folders data source

Read Tally folders information.

## Example

This example uses input variables supplied by the calling configuration.

```hcl
data "tally_folders" "example" {
  workspace_id = var.workspace_id
}
```

## Attributes

| Name | Type | Mode |
| --- | --- | --- |
| `workspace_id` | string | required |
| `folders` | list(object) | computed |
| `folders.id` | string | computed |
| `folders.name` | string | computed |
| `folders.workspace_id` | string | computed |
| `folders.parent_id` | string | computed |
| `folders.created_by_user_id` | string | computed |
| `folders.created_at` | string | computed |
| `folders.updated_at` | string | computed |
