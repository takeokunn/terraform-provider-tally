# tally_analytics_submissions data source

Read Tally analytics submissions information.

## Example

This example uses input variables supplied by the calling configuration.

```hcl
data "tally_analytics_submissions" "example" {
  form_id = var.form_id
  period = "7d"
}
```

## Attributes

| Name | Type | Mode |
| --- | --- | --- |
| `form_id` | string | required |
| `period` | string | required |
| `interval` | number | computed |
| `data` | map(object) | computed |
| `data.completed` | number | computed |
| `data.partial` | number | computed |
