# tally_webhooks data source

Read Tally webhooks information.

## Example

This example uses input variables supplied by the calling configuration.

```hcl
data "tally_webhooks" "example" {
}
```

## Attributes

| Name | Type | Mode |
| --- | --- | --- |
| `page` | number | optional |
| `limit` | number | optional |
| `form_id` | string | optional |
| `webhooks` | list(object) | computed |
| `webhooks.id` | string | computed |
| `webhooks.form_id` | string | computed |
| `webhooks.url` | string | computed |
| `webhooks.created_at` | string | computed |
| `webhooks.updated_at` | string | computed |
| `webhooks.last_synced_at` | string | computed |
| `webhooks.is_enabled` | bool | computed |
| `webhooks.event_types` | list(string) | computed |
| `result_page` | number | computed |
| `page_size` | number | computed |
| `total_count` | number | computed |
| `has_more` | bool | computed |

When `page` is omitted, the provider reads all pages up to its limit.
