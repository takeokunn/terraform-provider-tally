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

| Name | Mode |
| --- | --- |
| `organization_id` | required |
| `users` | computed |
