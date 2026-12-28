# tally_analytics_metrics data source

Read Tally analytics metrics information.

## Example

This example uses input variables supplied by the calling configuration.

```hcl
data "tally_analytics_metrics" "example" {
  form_id = var.form_id
  period = "7d"
}
```

## Attributes

| Name | Type | Mode |
| --- | --- | --- |
| `form_id` | string | required |
| `period` | string | required |
| `visits` | number | computed |
| `visit_duration` | number | computed |
| `submissions` | number | computed |
| `unique_respondents` | number | computed |
| `total_views` | number | computed |
| `starts` | number | computed |
| `completions` | number | computed |
| `completion_duration` | number | computed |
| `completion_rate` | number | computed |
