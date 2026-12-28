# tally_webhook_events data source

Read Tally webhook events information.

## Example

This example uses input variables supplied by the calling configuration.

```hcl
data "tally_webhook_events" "example" {
  webhook_id = var.webhook_id
}
```

## Attributes

| Name | Type | Mode |
| --- | --- | --- |
| `webhook_id` | string | required |
| `page` | number | optional |
| `events` | list(object) | computed |
| `events.id` | string | computed |
| `events.webhook_id` | string | computed |
| `events.created_at` | string | computed |
| `events.event_type` | string | computed |
| `events.delivery_status` | string | computed |
| `events.status_code` | number | computed |
| `result_page` | number | computed |
| `page_size` | number | computed |
| `total_count` | number | computed |
| `has_more` | bool | computed |

When `page` is omitted, the provider reads all pages up to its limit.
