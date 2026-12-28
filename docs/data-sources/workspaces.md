# tally_workspaces data source

Read Tally workspaces information.

## Example

This example uses input variables supplied by the calling configuration.

```hcl
data "tally_workspaces" "example" {
}
```

## Attributes

| Name | Mode |
| --- | --- |
| `page` | optional |
| `workspaces` | computed |
| `result_page` | computed |
| `page_size` | computed |
| `total_count` | computed |
| `has_more` | computed |

When `page` is omitted, the provider reads all pages up to its limit.
