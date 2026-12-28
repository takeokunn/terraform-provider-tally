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

| Name | Mode |
| --- | --- |
| `workspace_id` | required |
| `folders` | computed |
