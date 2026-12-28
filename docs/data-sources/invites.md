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

| Name | Mode |
| --- | --- |
| `organization_id` | required |
| `invites` | computed |
