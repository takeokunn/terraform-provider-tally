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

| Name | Mode |
| --- | --- |
| `form_id` | required |
| `period` | required |
| `interval` | computed |
| `data` | computed |
