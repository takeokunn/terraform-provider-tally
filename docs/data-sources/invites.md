# tally_invites data source

Read Tally invites information.

## Example

This example uses input variables supplied by the calling configuration.

```hcl
data "tally_invites" "example" {
  organization_id = var.organization_id
}
```

## Attributes

| Name | Type | Mode |
| --- | --- | --- |
| `organization_id` | string | required |
| `invites` | list(object) | computed |
| `invites.id` | string | computed |
| `invites.organization_id` | string | computed |
| `invites.email` | string | computed |
| `invites.created_at` | string | computed |
| `invites.updated_at` | string | computed |
