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

| Name | Mode |
| --- | --- |
| `form_id` | required |
| `period` | required |
| `visits` | computed |
| `visit_duration` | computed |
| `submissions` | computed |
| `unique_respondents` | computed |
| `total_views` | computed |
| `starts` | computed |
| `completions` | computed |
| `completion_duration` | computed |
| `completion_rate` | computed |
