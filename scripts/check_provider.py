import hashlib
import json
import os
from pathlib import Path
import platform
import re
import shutil
import subprocess
import sys
import tempfile
import zipfile

sys.dont_write_bytecode = True

from check_provider_mock import MockAPI


ROOT = Path.cwd()
KEY = "tally-check-api-key-4e42f9"
SECRET = "tally-check-write-only-8b71c3"
MARKERS = (KEY, SECRET)
VERSION = "0.0.1"
GORELEASER_VERSION = "v2.12.7"
RESOURCES = {"workspace", "folder", "form", "webhook", "invite"}
DATA_SOURCES = {
    "me", "organization_users", "invites", "workspaces", "workspace", "folders", "forms", "form", "form_blocks", "form_questions", "submissions", "submission", "analytics_metrics", "analytics_visits", "analytics_submissions", "analytics_dimensions", "analytics_drop_off", "webhooks", "webhook_events",
}
OPERATIONS = {
    "GET /forms", "POST /forms", "GET /forms/{formId}", "PATCH /forms/{formId}", "DELETE /forms/{formId}",
    "GET /users/me", "GET /workspaces", "POST /workspaces", "GET /workspaces/{workspaceId}", "PATCH /workspaces/{workspaceId}", "DELETE /workspaces/{workspaceId}",
    "GET /workspaces/{workspaceId}/folders", "POST /workspaces/{workspaceId}/folders", "PATCH /workspaces/{workspaceId}/folders/{id}", "DELETE /workspaces/{workspaceId}/folders/{id}",
    "GET /organizations/{organizationId}/users", "GET /organizations/{organizationId}/invites", "POST /organizations/{organizationId}/invites", "DELETE /organizations/{organizationId}/invites/{inviteId}",
    "GET /forms/{formId}/questions", "PATCH /forms/{formId}/questions/{questionId}", "GET /forms/{formId}/blocks", "PATCH /forms/{formId}/blocks",
    "GET /forms/{formId}/submissions", "GET /forms/{formId}/submissions/{submissionId}", "GET /forms/{formId}/analytics/metrics", "GET /forms/{formId}/analytics/visits", "GET /forms/{formId}/analytics/submissions", "GET /forms/{formId}/analytics/dimensions", "GET /forms/{formId}/analytics/drop-off",
    "GET /webhooks", "POST /webhooks", "PATCH /webhooks/{webhookId}", "DELETE /webhooks/{webhookId}", "GET /webhooks/{webhookId}/events",
}


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def no_secrets(data, where):
    for marker in MARKERS:
        require(marker.encode() not in data, f"secret appeared in {where}")


def run(args, cwd, env, allowed=(0,)):
    result = subprocess.run(args, cwd=cwd, env=env, stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=1200)
    no_secrets(result.stdout, "command output")
    no_secrets(result.stderr, "command error output")
    if result.returncode not in allowed:
        output = (result.stdout + result.stderr).decode(errors="replace")
        raise RuntimeError(f"{args[0]} exited {result.returncode}:\n{output}")
    return result


def check_tests(env):
    result = run(["go", "test", "-count=1", "-json", "./..."], ROOT, env)
    events = [json.loads(line) for line in result.stdout.splitlines()]
    require(not any(event.get("Action") in ("skip", "fail") for event in events), "Go tests skipped or failed")
    passed = {event.get("Test") for event in events if event.get("Action") == "pass"}
    require({"TestTransport", "TestWorkspaceFolder", "TestForm", "TestWebhook", "TestInvite", "TestDataSources", "TestFormDataSource"} <= passed, "required Go tests did not run")
    result = run(["go", "test", "-count=1", "-json", "-tags=tallytest", "-run=^TestTestAPIRequiresLoopback$", "."], ROOT, env)
    events = [json.loads(line) for line in result.stdout.splitlines()]
    require(any(e.get("Test") == "TestTestAPIRequiresLoopback" and e.get("Action") == "pass" for e in events), "test transport check did not run")
    require(not any(e.get("Action") in ("skip", "fail") for e in events), "test transport check skipped or failed")


def binaries(work, env):
    test_binary = work / "terraform-provider-tally_v0.0.1"
    release_binary = work / "release-provider"
    run(["go", "build", "-tags=tallytest", "-o", str(test_binary), "."], ROOT, env)
    run(["go", "build", "-o", str(release_binary), "."], ROOT, env)
    require(b"TALLY_TEST_API" in test_binary.read_bytes(), "test build lacks mock transport")
    require(b"TALLY_TEST_API" not in release_binary.read_bytes(), "release build contains mock transport")
    return test_binary


def preview(work, env):
    dist = work / "distribution"
    config = work / "goreleaser.yml"
    config.write_text("dist: " + json.dumps(str(dist)) + "\n" + (ROOT / ".goreleaser.yml").read_text())
    version_pin = "github.com/goreleaser/goreleaser/v2@" + GORELEASER_VERSION
    require(version_pin in (ROOT / ".github/workflows/release.yml").read_text(), "release and preview GoReleaser versions differ")
    run(["go", "install", version_pin], ROOT, env)
    run([str(Path(env["GOBIN"]) / "goreleaser"), "release", "--snapshot", "--skip=sign", "--config", str(config)], ROOT, env)
    archives = list(dist.glob("terraform-provider-tally_*_*.zip"))
    require(len(archives) == 4, f"expected four release archives, got {len(archives)}")
    platforms = set()
    for archive in archives:
        match = re.fullmatch(r"terraform-provider-tally_(.+)_(linux|darwin)_(amd64|arm64)\.zip", archive.name)
        require(match is not None, "unexpected release archive name")
        platforms.add((match[2], match[3]))
        with zipfile.ZipFile(archive) as bundle:
            names = bundle.namelist()
            binary = [name for name in names if re.fullmatch(r"terraform-provider-tally_v.+", name)]
            require(len(binary) == 1 and {"README.md", "LICENSE"} <= set(names), "archive contents incomplete")
            require(b"TALLY_TEST_API" not in bundle.read(binary[0]), "archive contains mock transport")
            require(bundle.testzip() is None, "corrupt archive")
    require(platforms == {(osname, arch) for osname in ("linux", "darwin") for arch in ("amd64", "arm64")}, "release platform mismatch")
    sums = list(dist.glob("terraform-provider-tally_*_SHA256SUMS"))
    require(len(sums) == 1, "checksum file missing or ambiguous")
    entries = {}
    for line in sums[0].read_text().splitlines():
        fields = line.split()
        require(len(fields) == 2 and re.fullmatch(r"[0-9a-f]{64}", fields[0]), "malformed checksum entry")
        name = fields[1].lstrip("*")
        require(name not in entries, "duplicate checksum entry")
        entries[name] = fields[0]
    for archive in archives:
        require(entries.get(archive.name) == hashlib.sha256(archive.read_bytes()).hexdigest(), "archive checksum mismatch")
    manifests = [name for name in entries if name.endswith("_manifest.json")]
    require(len(manifests) == 1, "manifest missing from checksums")
    manifest = (ROOT / "terraform-registry-manifest.json").read_bytes()
    require(entries[manifests[0]] == hashlib.sha256(manifest).hexdigest(), "manifest checksum mismatch")
    require(json.loads(manifest) == {"version": 1, "metadata": {"protocol_versions": ["6.0"]}}, "manifest mismatch")


def document_schema(schema):
    for schema_key, folder, expected in (("resource_schemas", "resources", RESOURCES), ("data_source_schemas", "data-sources", DATA_SOURCES)):
        actual = schema[schema_key]
        require(set(actual) == {"tally_" + name for name in expected}, f"{schema_key} type mismatch")
        files = {file.stem for file in (ROOT / "docs" / folder).glob("*.md")}
        require(files == expected, f"{folder} document set mismatch")
        for name in expected:
            text = (ROOT / "docs" / folder / f"{name}.md").read_text()
            rows = re.findall(r"^\| `([a-z_]+)` \| (.+?) \|$", text, re.MULTILINE)
            documented = {attribute: columns.split(" | ") for attribute, columns in rows}
            attributes = actual["tally_" + name]["block"]["attributes"]
            require(len(rows) == len(documented), f"{folder}/{name} repeats an attribute")
            require(set(documented) == set(attributes), f"{folder}/{name} attributes differ: {set(documented) ^ set(attributes)}")
            for attribute, spec in attributes.items():
                mode = "required" if spec.get("required") else "optional, computed" if spec.get("optional") and spec.get("computed") else "optional" if spec.get("optional") else "computed"
                columns = documented[attribute]
                require(columns[-1].split(", write-only")[0] == mode, f"{folder}/{name}: {attribute} mode differs")
                if folder == "resources":
                    schema_type = spec["type"]
                    type_name = schema_type[0] if isinstance(schema_type, list) else schema_type
                    type_name = {"number": "int64"}.get(type_name, type_name)
                    require(len(columns) == 2 and columns[0] == type_name, f"{folder}/{name}: {attribute} type differs")
            require("```hcl" in text, f"{folder}/{name} lacks an example")
            if folder == "resources":
                require("terraform import" in text, f"{name} lacks import instructions")


def normalized(method, path):
    parts = path.strip("/").split("/")
    if parts[0] == "forms" and len(parts) >= 2:
        parts[1] = "{formId}"
        if len(parts) == 4 and parts[2] == "questions":
            parts[3] = "{questionId}"
        if len(parts) == 4 and parts[2] == "submissions":
            parts[3] = "{submissionId}"
    if parts[0] == "workspaces" and len(parts) >= 2:
        parts[1] = "{workspaceId}"
        if len(parts) == 4 and parts[2] == "folders":
            parts[3] = "{id}"
    if parts[0] == "organizations" and len(parts) >= 2:
        parts[1] = "{organizationId}"
        if len(parts) == 4 and parts[2] == "invites":
            parts[3] = "{inviteId}"
    if parts[0] == "webhooks" and len(parts) >= 2:
        parts[1] = "{webhookId}"
    return method + " /" + "/".join(parts)


def platform_name():
    systems = {"Linux": "linux", "Darwin": "darwin"}
    machines = {"x86_64": "amd64", "AMD64": "amd64", "arm64": "arm64", "aarch64": "arm64"}
    return systems[platform.system()] + "_" + machines[platform.machine()]


def write_config(directory, content):
    (directory / "main.tf").write_text('terraform {\n  required_providers {\n    tally = { source = "takeokunn/tally", version = "= 0.0.1" }\n  }\n}\nprovider "tally" {}\n' + content)


def terraform(tf, work, name, content, api_url, binary):
    directory = work / name
    directory.mkdir()
    mirror = directory / "mirror" / "registry.terraform.io" / "takeokunn" / "tally" / VERSION / platform_name()
    mirror.mkdir(parents=True)
    shutil.copy2(binary, mirror / binary.name)
    config = directory / "terraformrc"
    config.write_text('provider_installation {\n  filesystem_mirror {\n    path = ' + json.dumps(str(directory / "mirror")) + '\n    include = ["registry.terraform.io/takeokunn/tally"]\n  }\n}\n')
    home = directory / "home"
    home.mkdir()
    env = {"PATH": os.environ["PATH"], "HOME": str(home), "TF_CLI_CONFIG_FILE": str(config), "TF_IN_AUTOMATION": "1", "TALLY_TEST_API": api_url, "TALLY_API_KEY": KEY, "TF_VAR_signing_secret": SECRET}
    write_config(directory, content)
    require(json.loads(run([tf, "version", "-json"], directory, env).stdout)["terraform_version"] == work.name, "unexpected Terraform version")
    run([tf, "init", "-input=false", "-no-color"], directory, env)
    return directory, env


def tf_run(tf, directory, env, *args, allowed=(0,)):
    color_option = ["-no-color"] if args[0] in ("plan", "apply", "destroy", "import") else []
    result = run([tf, args[0], *color_option, *args[1:]], directory, env, allowed)
    for state in directory.glob("terraform.tfstate*"):
        if state.is_file():
            no_secrets(state.read_bytes(), "Terraform state")
    return result


def stable(tf, directory, env):
    tf_run(tf, directory, env, "plan", "-input=false", "-detailed-exitcode")


def change(tf, directory, env, content):
    write_config(directory, content)
    result = tf_run(tf, directory, env, "plan", "-input=false", "-detailed-exitcode", allowed=(0, 2))
    require(result.returncode == 2, "intentional change was not detected")
    tf_run(tf, directory, env, "apply", "-input=false", "-auto-approve")
    stable(tf, directory, env)


def lifecycle(tf, work, api, url, binary, name, initial, changes, import_id):
    directory, env = terraform(tf, work, name, initial, url, binary)
    tf_run(tf, directory, env, "apply", "-input=false", "-auto-approve")
    stable(tf, directory, env)
    tf_run(tf, directory, env, "state", "rm", f"tally_{name}.example")
    tf_run(tf, directory, env, "import", "-input=false", f"tally_{name}.example", import_id)
    stable(tf, directory, env)
    for config in changes:
        change(tf, directory, env, config)
    tf_run(tf, directory, env, "destroy", "-input=false", "-auto-approve")
    result = tf_run(tf, directory, env, "state", "list")
    require(not result.stdout.strip(), f"{name} remained in state after destroy")


def form_config(status="DRAFT", extra_block=False, question=False):
    blocks = [{"uuid": "11111111-1111-4111-8111-111111111111", "type": "FORM_TITLE", "groupUuid": "11111111-1111-4111-8111-111111111111", "groupType": "FORM_TITLE", "payload": {"title": "Example"}}]
    if extra_block:
        blocks.append({"uuid": "22222222-2222-4222-8222-222222222222", "type": "TEXT", "groupUuid": "22222222-2222-4222-8222-222222222222", "groupType": "TEXT", "payload": {"html": "Hello"}})
    content = 'resource "tally_form" "example" {\n  workspace_id = "work1"\n  status = ' + json.dumps(status) + '\n  blocks_json = jsonencode(' + json.dumps(blocks) + ')\n'
    if question:
        content += '  question_titles = { question1 = "Changed" }\n'
    return content + '}\n'


def seed_form(api):
    api.form = {"id": "form1", "workspaceId": "work1", "name": "Example", "status": "DRAFT", "blocks": [{"uuid": "11111111-1111-4111-8111-111111111111", "type": "FORM_TITLE", "groupUuid": "11111111-1111-4111-8111-111111111111", "groupType": "FORM_TITLE", "payload": {"title": "Example"}}], "settings": {}}


def data_sources(tf, work, api, url, binary):
    seed_form(api)
    api.webhook = {"id": "hook1", "formId": "form1", "url": "https://example.invalid/hook", "eventTypes": ["FORM_RESPONSE"], "isEnabled": True, "httpHeaders": []}
    inputs = {"organization_users": 'organization_id = "org1"', "invites": 'organization_id = "org1"', "workspace": 'workspace_id = "work1"', "folders": 'workspace_id = "work1"', "form": 'id = "form1"', "form_blocks": 'form_id = "form1"', "form_questions": 'form_id = "form1"', "submissions": 'form_id = "form1"', "submission": 'form_id = "form1"\n  submission_id = "submission1"', "webhook_events": 'webhook_id = "hook1"'}
    for name in DATA_SOURCES:
        if name.startswith("analytics_"):
            inputs[name] = 'form_id = "form1"\n  period = "7d"'
    content = "\n".join('data "tally_' + name + '" "example" {\n  ' + inputs.get(name, "") + '\n}' for name in sorted(DATA_SOURCES))
    directory, env = terraform(tf, work, "data-sources", content, url, binary)
    result = tf_run(tf, directory, env, "providers", "schema", "-json")
    schema = json.loads(result.stdout)["provider_schemas"]["registry.terraform.io/takeokunn/tally"]
    document_schema(schema)
    tf_run(tf, directory, env, "apply", "-input=false", "-auto-approve")
    stable(tf, directory, env)
    state = json.loads((directory / "terraform.tfstate").read_text())
    actual = {item["type"] for item in state["resources"] if item["mode"] == "data"}
    require(actual == {"tally_" + name for name in DATA_SOURCES}, "not all data sources were read")
    api.form = None
    api.webhook = None


def run_cli(tf, work, binary):
    api = MockAPI(KEY, SECRET)
    url = api.start()
    try:
        data_sources(tf, work, api, url, binary)
        workspace = lambda name: f'resource "tally_workspace" "example" {{\n  name = "{name}"\n}}\n'
        lifecycle(tf, work, api, url, binary, "workspace", workspace("Before"), [workspace("After")], "ws1")
        folder = lambda name: f'resource "tally_folder" "example" {{\n  workspace_id = "work1"\n  name = "{name}"\n}}\n'
        lifecycle(tf, work, api, url, binary, "folder", folder("Before"), [folder("After")], "work1/folder1")
        lifecycle(tf, work, api, url, binary, "form", form_config(), [form_config("PUBLISHED"), form_config("PUBLISHED", True), form_config("PUBLISHED", True, True)], "form1")
        seed_form(api)
        webhook = lambda suffix: 'variable "signing_secret" {\n  type = string\n  sensitive = true\n}\nresource "tally_webhook" "example" {\n  form_id = "form1"\n  url = "https://example.invalid/' + suffix + '"\n  event_types = ["FORM_RESPONSE"]\n  enabled = true\n' + ('  signing_secret_wo = var.signing_secret\n  signing_secret_version = 1\n' if suffix == "after" else "") + '}\n'
        lifecycle(tf, work, api, url, binary, "webhook", webhook("before"), [webhook("after")], "form1/hook1")
        api.form = None
        invite = lambda email: f'resource "tally_invite" "example" {{\n  organization_id = "org1"\n  email = "{email}"\n  workspace_ids = ["work1"]\n}}\n'
        lifecycle(tf, work, api, url, binary, "invite", invite("one@example.invalid"), [invite("two@example.invalid")], "org1/invite1")
        observed = {normalized(method, path) for method, path in api.requests}
        require(observed == OPERATIONS, f"operation table differs: missing={sorted(OPERATIONS - observed)}, unexpected={sorted(observed - OPERATIONS)}")
    finally:
        api.stop()


def main():
    require((ROOT / "go.mod").is_file() and (ROOT / ".goreleaser.yml").is_file(), "run from the provider repository root")
    terraform_111 = os.environ["TALLY_TERRAFORM_111"]
    terraform_115 = os.environ["TALLY_TERRAFORM_115"]
    with tempfile.TemporaryDirectory(prefix="tally-check-") as tmp:
        work = Path(tmp)
        home = work / "home"
        home.mkdir()
        env = {"PATH": os.environ["PATH"], "HOME": str(home), "CGO_ENABLED": "0", "GOTOOLCHAIN": "local", "GOCACHE": str(work / "go-cache"), "GOMODCACHE": str(work / "go-mod"), "GOBIN": str(work / "go-bin")}
        check_tests(env)
        binary = binaries(work, env)
        preview(work, env)
        for name, tf in (("1.11.0", terraform_111), ("1.15.9", terraform_115)):
            version_work = work / name
            version_work.mkdir()
            run_cli(tf, version_work, binary)
            print(f"Terraform {name}: all provider checks passed")
    print("Provider tests, documentation, and release preview passed")


if __name__ == "__main__":
    try:
        main()
    except (KeyError, OSError, RuntimeError, ValueError, subprocess.TimeoutExpired) as error:
        print(f"check-provider failed: {error}", file=sys.stderr)
        sys.exit(1)
