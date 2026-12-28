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
| `creation_unverified` | bool | computed |

`creation_unverified` is true when a creation could not be verified. While it is true, the provider rejects reads, updates, and deletes without sending a request. See [recovery](../index.md#recovering-from-a-failed-operation).

## Import

```shell
terraform import tally_workspace.example workspace_id
```
