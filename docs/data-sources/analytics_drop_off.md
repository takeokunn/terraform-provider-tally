# tally_analytics_drop_off data source

Read Tally analytics drop off information.

## Example

This example uses input variables supplied by the calling configuration.

```hcl
data "tally_analytics_drop_off" "example" {
  form_id = var.form_id
  period = "7d"
}
```

## Attributes

| Name | Type | Mode |
| --- | --- | --- |
| `form_id` | string | required |
| `period` | string | required |
| `stats` | object | computed |
| `stats.total_visitors` | number | computed |
| `stats.form_starts` | number | computed |
| `stats.form_completes` | number | computed |
| `stats.completion_rate` | number | computed |
| `stats.completion_time_in_seconds` | number | computed |
| `stats.visit_duration_in_seconds` | number | computed |
| `data` | list(object) | computed |
| `data.block_group_uuid` | string | computed |
| `data.title` | string | computed |
| `data.type` | string | computed |
| `data.views` | number | computed |
| `data.started_views` | number | computed |
| `data.answers` | number | computed |
| `data.drops` | number | computed |
| `data.answer_rate` | number | computed |
| `data.drop_rate` | number | computed |
| `data.is_required` | bool | computed |
| `data_available_since` | string | computed |
| `should_show_data_cutoff_notice` | bool | computed |
| `has_conditional_logic` | bool | computed |
