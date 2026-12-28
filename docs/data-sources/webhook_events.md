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

| Name | Mode |
| --- | --- |
| `webhook_id` | required |
| `page` | optional |
| `events` | computed |
| `result_page` | computed |
| `page_size` | computed |
| `total_count` | computed |
| `has_more` | computed |

When `page` is omitted, the provider reads all pages up to its limit.
