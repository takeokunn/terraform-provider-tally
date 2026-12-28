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

| Name | Mode |
| --- | --- |
| `workspace_id` | required |
| `workspace` | computed |
