# tally_analytics_dimensions data source

Read Tally analytics dimensions information.

## Example

This example uses input variables supplied by the calling configuration.

```hcl
data "tally_analytics_dimensions" "example" {
  form_id = var.form_id
  period = "7d"
}
```

## Attributes

| Name | Type | Mode |
| --- | --- | --- |
| `form_id` | string | required |
| `period` | string | required |
| `source` | map(number) | computed |
| `browser` | map(number) | computed |
| `os` | map(number) | computed |
| `device` | map(number) | computed |
| `country` | map(number) | computed |
| `city` | map(number) | computed |
| `language` | map(number) | computed |
