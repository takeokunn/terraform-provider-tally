# tally_webhooks data source

Read Tally webhooks information.

## Example

This example uses input variables supplied by the calling configuration.

```hcl
data "tally_webhooks" "example" {
}
```

## Attributes

| Name | Mode |
| --- | --- |
| `page` | optional |
| `limit` | optional |
| `form_id` | optional |
| `webhooks` | computed |
| `result_page` | computed |
| `page_size` | computed |
| `total_count` | computed |
| `has_more` | computed |

When `page` is omitted, the provider reads all pages up to its limit.
