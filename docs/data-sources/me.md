# tally_me data source

Read Tally me information.

## Example

This example uses input variables supplied by the calling configuration.

```hcl
data "tally_me" "example" {
}
```

## Attributes

| Name | Type | Mode |
| --- | --- | --- |
| `timezone` | string | optional |
| `user` | object | computed |
| `user.id` | string | computed |
| `user.first_name` | string | computed |
| `user.last_name` | string | computed |
| `user.full_name` | string | computed |
| `user.email` | string | computed |
| `user.organization_id` | string | computed |
