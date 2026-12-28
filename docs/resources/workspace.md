# tally_workspace resource

Manage a Tally workspace.

## Example

This example uses input variables supplied by the calling configuration.

```hcl
resource "tally_workspace" "example" {
  name = "Example"
}
```

## Attributes

| Name | Type | Mode |
| --- | --- | --- |
| `id` | string | computed |
| `name` | string | required |

## Import

```shell
terraform import tally_workspace.example workspace_id
```
