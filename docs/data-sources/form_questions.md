# tally_form_questions data source

Read Tally form questions information.

## Example

This example uses input variables supplied by the calling configuration.

```hcl
data "tally_form_questions" "example" {
  form_id = var.form_id
}
```

## Attributes

| Name | Mode |
| --- | --- |
| `form_id` | required |
| `questions` | computed |
| `has_responses` | computed |
