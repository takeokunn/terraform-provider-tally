# tally_forms data source

Read Tally forms information.

## Example

This example uses input variables supplied by the calling configuration.

```hcl
data "tally_forms" "example" {
}
```

## Attributes

| Name | Type | Mode |
| --- | --- | --- |
| `page` | number | optional |
| `limit` | number | optional |
| `workspace_ids` | list(string) | optional |
| `forms` | list(object) | computed |
| `forms.id` | string | computed |
| `forms.name` | string | computed |
| `forms.workspace_id` | string | computed |
| `forms.status` | string | computed |
| `forms.created_at` | string | computed |
| `forms.updated_at` | string | computed |
| `forms.number_of_submissions` | number | computed |
| `forms.is_closed` | bool | computed |
| `forms.payments` | list(object) | computed |
| `forms.payments.amount` | number | computed |
| `forms.payments.currency` | string | computed |
| `result_page` | number | computed |
| `page_size` | number | computed |
| `total_count` | number | computed |
| `has_more` | bool | computed |

An empty `workspace_ids` list is an error.

When `page` is omitted, the provider reads all pages up to its limit.
