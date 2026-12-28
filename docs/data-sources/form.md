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

| Name | Mode |
| --- | --- |
| `id` | required |
| `workspace_id` | computed |
| `name` | computed |
| `status` | computed |
