# tally_webhook resource

Manage a Tally webhook.

## Example

This example uses input variables supplied by the calling configuration.

```hcl
resource "tally_webhook" "example" {
  form_id     = var.form_id
  url         = "https://example.invalid/webhook"
  event_types = ["FORM_RESPONSE"]
  enabled     = true
}
```

New webhooks must be enabled. The URL is stored in state and must not contain credentials. Deleting the last webhook also removes the form webhook integration. Change the corresponding version when changing or clearing write-only secrets or headers.

## Attributes

| Name | Type | Mode |
| --- | --- | --- |
| `id` | string | computed |
| `form_id` | string | required |
| `url` | string | required |
| `event_types` | set(string) | required |
| `enabled` | bool | required |
| `external_subscriber` | string | optional |
| `signing_secret_wo` | string | optional, write-only |
| `signing_secret_clear_wo` | bool | optional, write-only |
| `signing_secret_version` | number | optional |
| `headers_wo` | map(string) | optional, write-only |
| `headers_clear_wo` | bool | optional, write-only |
| `headers_version` | number | optional |

## Import

```shell
terraform import tally_webhook.example form_id/webhook_id
```
