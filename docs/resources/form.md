# tally_form resource

Manage a Tally form. This version does not manage question titles. Read questions with the `tally_form_questions` data source.

## Example

This example uses an input variable supplied by the calling configuration.

```hcl
resource "tally_form" "example" {
  workspace_id = var.workspace_id
  blocks_json = jsonencode([{
    uuid      = "11111111-1111-4111-8111-111111111111"
    type      = "FORM_TITLE"
    groupUuid = "11111111-1111-4111-8111-111111111111"
    groupType = "FORM_TITLE"
    payload   = { title = "Example" }
  }])
}
```

Set `workspace_id` and `blocks_json` when creating a form, even though the schema marks them optional and computed. After creation, changing `workspace_id` is rejected. A new form defaults to DRAFT. `folder_id` and `template_id` are creation-only.

The title in `blocks_json` supplies the name. If `payload.title` is omitted, the form name is not managed by `blocks_json`. When `payload.title` is set, a name changed outside Terraform appears as a difference. In configured blocks, `showBlocks`, `hideBlocks`, and `requireAnswer` must refer to blocks in the same value. A string `jumpToPage` must refer to a `PAGE_BREAK` block or its group in the same value; a page number is also accepted.

Block content in `blocks_json` is stored in Terraform state. Do not put secrets in blocks, and restrict access to state.

`settings_json` must not contain a password. Set `password_version` with `password_wo`; change the version and provide `password_wo` or `password_clear_wo` to change it. Updating settings on a password-protected form also requires a changed version and the password or clear flag. A removed settings key is no longer managed. An update sends only the listed keys and reports an error if other settings disappear.

If a new form cannot be verified after creation, the provider refuses to read, update, or delete it, so `terraform apply` does not replace it. Check the ID in state against Tally, run `terraform state rm tally_form.example`, and import the form if it exists.

Do not use `create_before_destroy` and `-refresh=false` together. With both, an unverified form's replacement is created first: Terraform does not give the provider the previous state before it creates the replacement, so a second form is created and the provider then refuses to delete the unverified one.

If the result of a creation is unknown, list your forms with the `tally_forms` data source before you apply again, and look for the form by `name` in its `forms` output. If the form exists, import it with its form ID, the `id` in that output: `terraform import tally_form.example <form_id>`.

## Attributes

| Name | Type | Mode |
| --- | --- | --- |
| `id` | string | computed |
| `name` | string | computed |
| `workspace_id` | string | optional, computed |
| `folder_id` | string | optional |
| `template_id` | string | optional |
| `status` | string | optional, computed |
| `blocks_json` | string | optional, computed |
| `settings_json` | string | optional |
| `password_wo` | string | optional, write-only |
| `password_clear_wo` | bool | optional, write-only |
| `password_version` | number | optional |
| `creation_unverified` | bool | computed |

## Import

```shell
terraform import tally_form.example form_id
```
