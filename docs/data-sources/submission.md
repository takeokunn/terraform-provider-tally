# tally_submission data source

Read Tally submission information.

## Example

This example uses input variables supplied by the calling configuration.

```hcl
data "tally_submission" "example" {
  form_id = var.form_id
  submission_id = var.submission_id
}
```

## Attributes

| Name | Type | Mode |
| --- | --- | --- |
| `form_id` | string | required |
| `submission_id` | string | required |
| `submission` | object | computed |
| `submission.id` | string | computed |
| `submission.form_id` | string | computed |
| `submission.submitted_at` | string | computed |
| `submission.is_completed` | bool | computed |

Only submission metadata is retained; response content is discarded.
