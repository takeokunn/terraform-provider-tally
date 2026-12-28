# tally_form data source

Read Tally form information.

## Example

This example uses input variables supplied by the calling configuration.

```hcl
data "tally_form" "example" {
  id = var.id
}
```

## Attributes

| Name | Type | Mode |
| --- | --- | --- |
| `id` | string | required |
| `workspace_id` | string | computed |
| `name` | string | computed |
| `status` | string | computed |
