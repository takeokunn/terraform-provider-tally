# tally_organization_users data source

Read Tally organization users information.

## Example

This example uses input variables supplied by the calling configuration.

```hcl
data "tally_organization_users" "example" {
  organization_id = var.organization_id
}
```

## Attributes

| Name | Type | Mode |
| --- | --- | --- |
| `organization_id` | string | required |
| `users` | list(object) | computed |
| `users.id` | string | computed |
| `users.first_name` | string | computed |
| `users.last_name` | string | computed |
| `users.full_name` | string | computed |
| `users.email` | string | computed |
| `users.organization_id` | string | computed |
