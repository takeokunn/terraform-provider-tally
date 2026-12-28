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

| Name | Mode |
| --- | --- |
| `form_id` | required |
| `period` | required |
| `stats` | computed |
| `data` | computed |
| `data_available_since` | computed |
| `should_show_data_cutoff_notice` | computed |
| `has_conditional_logic` | computed |
