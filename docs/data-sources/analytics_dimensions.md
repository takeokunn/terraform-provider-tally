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

| Name | Mode |
| --- | --- |
| `form_id` | required |
| `period` | required |
| `source` | computed |
| `browser` | computed |
| `os` | computed |
| `device` | computed |
| `country` | computed |
| `city` | computed |
| `language` | computed |
