# tally_forms data source

Read Tally forms information.

## Example

This example uses input variables supplied by the calling configuration.

```hcl
data "tally_forms" "example" {
}
```

## Attributes

| Name | Mode |
| --- | --- |
| `page` | optional |
| `limit` | optional |
| `workspace_ids` | optional |
| `forms` | computed |
| `result_page` | computed |
| `page_size` | computed |
| `total_count` | computed |
| `has_more` | computed |

An empty `workspace_ids` list is an error.

When `page` is omitted, the provider reads all pages up to its limit.
