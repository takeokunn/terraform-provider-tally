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

| Name | Mode |
| --- | --- |
| `form_id` | required |
| `page` | optional |
| `limit` | optional |
| `filter` | optional |
| `start_date` | optional |
| `end_date` | optional |
| `after_id` | optional |
| `submissions` | computed |

Only submission metadata is retained; response content is discarded.

When `page` is omitted, the provider reads all pages up to its limit.
