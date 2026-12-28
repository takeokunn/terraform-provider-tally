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

| Name | Type | Mode |
| --- | --- | --- |
| `form_id` | string | required |
| `questions` | list(object) | computed |
| `questions.id` | string | computed |
| `questions.type` | string | computed |
| `questions.title` | string | computed |
| `questions.form_id` | string | computed |
| `questions.created_at` | string | computed |
| `questions.updated_at` | string | computed |
| `questions.is_deleted` | bool | computed |
| `questions.is_title_modified_by_user` | bool | computed |
| `questions.number_of_responses` | number | computed |
| `questions.fields` | list(object) | computed |
| `questions.fields.uuid` | string | computed |
| `questions.fields.type` | string | computed |
| `questions.fields.block_group_uuid` | string | computed |
| `questions.fields.title` | string | computed |
| `has_responses` | bool | computed |
