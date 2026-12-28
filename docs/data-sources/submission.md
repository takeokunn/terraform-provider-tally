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

| Name | Mode |
| --- | --- |
| `form_id` | required |
| `submission_id` | required |
| `submission` | computed |

Only submission metadata is retained; response content is discarded.
