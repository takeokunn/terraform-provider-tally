# tally_submissions data source

Read Tally submissions information.

## Example

This example uses input variables supplied by the calling configuration.

```hcl
data "tally_submissions" "example" {
  form_id = var.form_id
}
```

## Attributes

| Name | Type | Mode |
| --- | --- | --- |
| `form_id` | string | required |
| `page` | number | optional |
| `limit` | number | optional |
| `filter` | string | optional |
| `start_date` | string | optional |
| `end_date` | string | optional |
| `after_id` | string | optional |
| `submissions` | list(object) | computed |
| `submissions.id` | string | computed |
| `submissions.form_id` | string | computed |
| `submissions.submitted_at` | string | computed |
| `submissions.is_completed` | bool | computed |

Only submission metadata is retained; response content is discarded.

When `page` is omitted, the provider reads all pages up to its limit.
