# Tally provider

Set `TALLY_API_KEY` in the environment. The API key must use Tally API version 2025-02-01 or later; the provider does not send a `tally-version` header. Terraform 1.11 or later is required. Terraform 1.11.0 fails to plan a value marked both `ephemeral` and `sensitive`; use 1.11.1 or later, or omit `sensitive` on ephemeral variables.

Names with leading or trailing whitespace are rejected. `allow_children_move` also applies to forms within a folder being moved.

If a folder was deleted outside Terraform, remove its stale state entry with `terraform state rm` before reconciling the configuration. If verification after creation fails, inspect the remote object and its state before using `terraform untaint` to retain a confirmed object. Forms are the exception: the provider refuses to delete a form whose creation was never verified, even after `terraform untaint`. Check the ID against Tally, run `terraform state rm`, and import the form if it exists. With `create_before_destroy`, the replacement is created before the refusal, so do not apply a tainted form again before recovering it. If the creation result is unknown, stop and establish whether it exists before applying again; import it if it exists.

Deleting the last webhook can affect the integration itself. API requests are subject to Tally's nominal limit of 100 requests per minute.

The `resources` and `data-sources` directories contain type references and examples. Each resource reference includes its import format.
