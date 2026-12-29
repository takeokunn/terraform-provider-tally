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

New webhooks must be enabled. The URL must use HTTPS and cannot contain credentials. The URL is stored in Terraform state; do not put secrets in it, and restrict access to state. Changing `form_id` or `external_subscriber` replaces the webhook. Deleting the last webhook also removes the form webhook integration. Change the corresponding version when changing or clearing write-only secrets or headers. After creation and updates, the provider checks whether a signing secret is present and which header names are present; it cannot verify their values.

If a webhook is deleted outside Terraform, refresh and destroy report an error. Remove the stale resource from state with `terraform state rm` after verifying that the webhook is absent.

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
| `creation_unverified` | bool | computed |

`creation_unverified` is true when a creation could not be verified. While it is true, the provider rejects reads, updates, and deletes without sending a request. See [recovery](../index.md#recovering-from-a-failed-operation).

Do not use `create_before_destroy` and `-refresh=false` together. With both, an unverified webhook's replacement is created first: Terraform does not give the provider the previous state before it creates the replacement, so a second webhook is created and the provider then refuses to delete the unverified one.

If the webhook has an external subscriber and a response omits `externalSubscriber`, the provider reports an error instead of planning a replacement. If a response returns `externalSubscriber` as null for a webhook with `external_subscriber` configured, the provider treats it as an external change and plans a replacement. Applying that plan deletes the webhook and creates it again. If the plan shows a replacement you did not intend, do not apply it. You can then look for the webhook's subscriber in Tally, but it has not been confirmed that the Tally screen shows external subscribers.

## Import

```shell
terraform import tally_webhook.example form_id/webhook_id
```
