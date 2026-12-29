# tally_form_blocks data source

Read Tally form blocks information.

This data source reads the blocks returned by the form endpoint. When a published form has unpublished draft changes, the API does not specify which version of the blocks is returned.

## Example

This example uses input variables supplied by the calling configuration.

```hcl
data "tally_form_blocks" "example" {
  form_id = var.form_id
}
```

## Attributes

| Name | Type | Mode |
| --- | --- | --- |
| `form_id` | string | required |
| `name` | string | computed |
| `blocks` | list(string) | computed |
