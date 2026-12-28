# tally_form_blocks data source

Read Tally form blocks information.

## Example

This example uses input variables supplied by the calling configuration.

```hcl
data "tally_form_blocks" "example" {
  form_id = var.form_id
}
```

## Attributes

| Name | Mode |
| --- | --- |
| `form_id` | required |
| `name` | computed |
| `blocks` | computed |
