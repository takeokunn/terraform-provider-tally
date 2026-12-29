from concurrent.futures import ThreadPoolExecutor
import hashlib
import json
import os
from pathlib import Path
import platform
import re
import shlex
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
HEADER = "tally-check-header-value-2d95a0"
PASSWORD = "tally-check-form-password-c614fe"
PASSPHRASE = "tally-check-throwaway-passphrase"
WRITE_ONLY = {"signing_secret": SECRET, "header_value": HEADER, "form_password": PASSWORD}
MARKERS = (KEY, *WRITE_ONLY.values())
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
CLIENT_ONLY_OPERATIONS = {"PATCH /forms/{formId}/questions/{questionId}", "GET /forms/{formId}/blocks"}


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def no_secrets(data, where):
    for marker in MARKERS:
        require(marker.encode() not in data, f"secret appeared in {where}")


def run(args, cwd, env, allowed=(0,), stdin=b""):
    result = subprocess.run(args, cwd=cwd, env=env, input=stdin, stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=1200)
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
    require("TestTransport/operation_table" in passed, "client operation table test did not run")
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


def verify_release(tmp, dist, terraform_path, env, public_key, fingerprint):
    release = f"https://github.com/takeokunn/terraform-provider-tally/releases/download/v{VERSION}"
    registry = f"https://registry.terraform.io/v1/providers/takeokunn/tally/{VERSION}/download"
    name = f"terraform-provider-tally_{VERSION}"
    assets = {f"{release}/{path.name}": str(path) for path in dist.iterdir() if path.is_file()}
    assets[f"{release}/{name}_manifest.json"] = str(ROOT / "terraform-registry-manifest.json")
    mirror = tmp / "mirror"
    packed = mirror / "registry.terraform.io" / "takeokunn" / "tally"
    packed.mkdir(parents=True)
    for osname in ("linux", "darwin"):
        for arch in ("amd64", "arm64"):
            archive = dist / f"{name}_{osname}_{arch}.zip"
            shutil.copy2(archive, packed / archive.name)
            document = tmp / f"registry_{osname}_{arch}.json"
            document.write_text(json.dumps({"os": osname, "arch": arch, "filename": archive.name, "shasum": hashlib.sha256(archive.read_bytes()).hexdigest(), "download_url": f"{release}/{archive.name}", "shasums_url": f"{release}/{name}_SHA256SUMS", "shasums_signature_url": f"{release}/{name}_SHA256SUMS.sig", "protocols": ["6.0"], "signing_keys": {"gpg_public_keys": [{"ascii_armor": public_key.read_text()}]}}))
            assets[f"{registry}/{osname}/{arch}"] = str(document)
    tools = tmp / "bin"
    tools.mkdir()
    config = tmp / "terraformrc"
    config.write_text('provider_installation {\n  filesystem_mirror {\n    path = ' + json.dumps(str(mirror)) + '\n    include = ["registry.terraform.io/takeokunn/tally"]\n  }\n}\n')
    curl = f"#!{sys.executable} -IB\nimport shutil, sys\n_, url, _, output = sys.argv[1:]\nshutil.copyfile({assets!r}[url], output)\n"
    terraform_shim = f"#!/bin/sh\nTF_CLI_CONFIG_FILE={shlex.quote(str(config))} exec {shlex.quote(terraform_path)} \"$@\"\n"
    for tool, content in (("curl", curl), ("terraform", terraform_shim)):
        (tools / tool).write_text(content)
        (tools / tool).chmod(0o700)
    run(["bash", str(ROOT / "scripts/verify-release.sh"), VERSION], ROOT, {**env, "PATH": f"{tools}{os.pathsep}{env['PATH']}", "TMPDIR": str(tmp), "TALLY_RELEASE_PUBLIC_KEY": str(public_key), "TALLY_RELEASE_FINGERPRINT": fingerprint})


def signed_release(dist, config, terraform_path, env):
    with tempfile.TemporaryDirectory(prefix="tg-", dir="/tmp") as directory:
        tmp = Path(directory)
        keyring = tmp / "gnupg"
        keyring.mkdir(mode=0o700)
        gpg_env = {**env, "GNUPGHOME": str(keyring)}
        gpg = ["gpg", "--batch", "--pinentry-mode", "loopback", "--passphrase-fd", "0"]
        try:
            run([*gpg, "--quick-generate-key", "tally-check <check@example.invalid>", "rsa3072", "sign", "never"], ROOT, gpg_env, stdin=PASSPHRASE.encode())
            listing = run(["gpg", "--batch", "--with-colons", "--list-secret-keys"], ROOT, gpg_env).stdout.decode()
            fingerprint = next(line.split(":")[9] for line in listing.splitlines() if line.startswith("fpr:"))
            public_key = tmp / "public.asc"
            public_key.write_bytes(run(["gpg", "--batch", "--armor", "--export", fingerprint], ROOT, gpg_env).stdout)
            run([str(Path(env["GOBIN"]) / "goreleaser"), "release", "--snapshot", "--config", str(config)], ROOT, {**gpg_env, "GPG_PASSPHRASE": PASSPHRASE})
            verify_release(tmp, dist, terraform_path, env, public_key, fingerprint)
        finally:
            run(["gpgconf", "--kill", "all"], ROOT, gpg_env)


def preview(work, env, terraform_path):
    dist = work / "distribution"
    config = work / "goreleaser.yml"
    config.write_text("dist: " + json.dumps(str(dist)) + "\nsnapshot:\n  version_template: " + VERSION + "\n" + (ROOT / ".goreleaser.yml").read_text())
    version_pin = "github.com/goreleaser/goreleaser/v2@" + GORELEASER_VERSION
    require(version_pin in (ROOT / ".github/workflows/release.yml").read_text(), "release and preview GoReleaser versions differ")
    run(["go", "install", version_pin], ROOT, env)
    signed_release(dist, config, terraform_path, env)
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


def type_name(kind):
    if isinstance(kind, str):
        return kind
    constructor, element = kind
    return constructor if constructor == "object" else f"{constructor}({type_name(element)})"


def object_fields(kind):
    if isinstance(kind, str):
        return {}
    constructor, element = kind
    return element if constructor == "object" else object_fields(element)


def expected_rows(name, kind, mode):
    yield name, [type_name(kind), mode]
    for child, child_kind in object_fields(kind).items():
        yield from expected_rows(f"{name}.{child}", child_kind, "computed")


def document_schema(schema):
    for schema_key, folder, expected in (("resource_schemas", "resources", RESOURCES), ("data_source_schemas", "data-sources", DATA_SOURCES)):
        actual = schema[schema_key]
        require(set(actual) == {"tally_" + name for name in expected}, f"{schema_key} type mismatch")
        files = {file.stem for file in (ROOT / "docs" / folder).glob("*.md")}
        require(files == expected, f"{folder} document set mismatch")
        for name in expected:
            text = (ROOT / "docs" / folder / f"{name}.md").read_text()
            rows = re.findall(r"^\| `([a-z0-9_.]+)` \| (.+?) \|$", text, re.MULTILINE)
            documented = {attribute: columns.split(" | ") for attribute, columns in rows}
            block = actual["tally_" + name]["block"]
            require(not block.get("block_types"), f"{folder}/{name}: blocks are not documented")
            expected_attributes = {}
            for attribute, spec in block["attributes"].items():
                mode = "required" if spec.get("required") else "optional, computed" if spec.get("optional") and spec.get("computed") else "optional" if spec.get("optional") else "computed"
                expected_attributes.update(expected_rows(attribute, spec["type"], mode))
            require(len(rows) == len(documented), f"{folder}/{name} repeats an attribute")
            require(set(documented) == set(expected_attributes), f"{folder}/{name} attributes differ: {set(documented) ^ set(expected_attributes)}")
            for attribute, (kind, mode) in expected_attributes.items():
                columns = documented[attribute]
                require(len(columns) == 2 and columns[0] == kind, f"{folder}/{name}: {attribute} type differs")
                require(columns[1].split(", write-only")[0] == mode, f"{folder}/{name}: {attribute} mode differs")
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
    env = {"PATH": os.environ["PATH"], "HOME": str(home), "TF_CLI_CONFIG_FILE": str(config), "TF_IN_AUTOMATION": "1", "TALLY_TEST_API": api_url, "TALLY_API_KEY": KEY, **{f"TF_VAR_{variable}": value for variable, value in WRITE_ONLY.items()}}
    write_config(directory, content)
    require(json.loads(run([tf, "version", "-json"], directory, env).stdout)["terraform_version"] == work.name, "unexpected Terraform version")
    run([tf, "init", "-input=false", "-no-color"], directory, env)
    return directory, env


def scan_plan(plan):
    with zipfile.ZipFile(plan) as bundle:
        names = bundle.namelist()
        require("tfplan" in names, "saved plan lacks its plan entry")
        for name in names:
            no_secrets(bundle.read(name), "saved plan")


def tf_run(tf, directory, env, *args, allowed=(0,)):
    color_option = ["-no-color"] if args[0] in ("plan", "apply", "destroy", "import") else []
    plan = directory / "saved.tfplan"
    plan_option = [f"-out={plan}"] if args[0] == "plan" else []
    result = run([tf, args[0], *color_option, *plan_option, *args[1:]], directory, env, allowed)
    if args[0] == "plan" and (result.returncode != 1 or plan.exists()):
        scan_plan(plan)
        plan.unlink()
    for state in directory.glob("terraform.tfstate*"):
        if state.is_file():
            no_secrets(state.read_bytes(), "Terraform state")
    return result


def stable(tf, directory, env):
    tf_run(tf, directory, env, "plan", "-input=false", "-detailed-exitcode")


def converge(tf, directory, env, missed):
    result = tf_run(tf, directory, env, "plan", "-input=false", "-detailed-exitcode", allowed=(0, 2))
    require(result.returncode == 2, missed)
    tf_run(tf, directory, env, "apply", "-input=false", "-auto-approve")
    stable(tf, directory, env)


def change(tf, directory, env, content):
    write_config(directory, content)
    converge(tf, directory, env, "intentional change was not detected")


def lifecycle(tf, work, api, url, binary, name, initial, changes, import_id, drifts=()):
    directory, env = terraform(tf, work, name, initial, url, binary)
    tf_run(tf, directory, env, "apply", "-input=false", "-auto-approve")
    stable(tf, directory, env)
    for field, drift in drifts:
        drift()
        converge(tf, directory, env, f"external change to {name} {field} was not detected")
    tf_run(tf, directory, env, "state", "rm", f"tally_{name}.example")
    tf_run(tf, directory, env, "import", "-input=false", f"tally_{name}.example", import_id)
    stable(tf, directory, env)
    for config in changes:
        change(tf, directory, env, config)
    tf_run(tf, directory, env, "destroy", "-input=false", "-auto-approve")
    result = tf_run(tf, directory, env, "state", "list")
    require(not result.stdout.strip(), f"{name} remained in state after destroy")


def ephemeral_variable(name):
    return f'variable "{name}" {{\n  type = string\n  ephemeral = true\n}}\n'


def form_config(status="DRAFT", extra_block=False, password=False):
    blocks = [{"uuid": "11111111-1111-4111-8111-111111111111", "type": "FORM_TITLE", "groupUuid": "11111111-1111-4111-8111-111111111111", "groupType": "FORM_TITLE", "payload": {"title": "Example"}}]
    if extra_block:
        blocks.append({"uuid": "22222222-2222-4222-8222-222222222222", "type": "TEXT", "groupUuid": "22222222-2222-4222-8222-222222222222", "groupType": "TEXT", "payload": {"html": "Hello"}})
    content = 'resource "tally_form" "example" {\n  workspace_id = "work1"\n  status = ' + json.dumps(status) + '\n  blocks_json = jsonencode(' + json.dumps(blocks) + ')\n'
    if password:
        content += '  password_wo = var.form_password\n  password_version = 1\n'
        return ephemeral_variable("form_password") + content + '}\n'
    return content + '}\n'


def seed_form(api):
    api.form = {"id": "form1", "workspaceId": "work1", "name": "Example", "status": "DRAFT", "blocks": [{"uuid": "11111111-1111-4111-8111-111111111111", "type": "FORM_TITLE", "groupUuid": "11111111-1111-4111-8111-111111111111", "groupType": "FORM_TITLE", "payload": {"title": "Example"}}], "settings": {}}


def data_sources(tf, work, api, url, binary):
    seed_form(api)
    api.webhook = {"id": "hook1", "formId": "form1", "url": "https://example.invalid/hook", "eventTypes": ["FORM_RESPONSE"], "isEnabled": True, "signingSecret": None, "httpHeaders": []}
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


def unverified_form(tf, work, api, url, binary):
    directory, env = terraform(tf, work, "unverified-form", form_config(password=True), url, binary)
    start = len(api.requests)

    def writes(method):
        return sum(request[0] == method and request[1].startswith("/forms") for request in api.requests[start:])

    def refused(*args, operation="read"):
        sent = len(api.requests)
        result = tf_run(tf, directory, env, *args, "-input=false", "-auto-approve", allowed=(1,))
        output = b" ".join(result.stderr.split())
        require(f"Unverified form is not {operation}".encode() in output, f"{' '.join(args)} did not refuse the unverified form")
        require(len(api.requests) == sent, f"{' '.join(args)} sent a request for the unverified form")

    api.deny_form_reads = 1
    result = tf_run(tf, directory, {**env, "TF_LOG": "TRACE"}, "apply", "-input=false", "-auto-approve", allowed=(1,))
    require(b"terraform state rm" in b" ".join(result.stderr.split()), "the failed create lacks recovery steps")
    refused("apply")
    refused("apply", "-refresh-only")
    refused("apply", "-refresh=false", operation="deleted")
    tf_run(tf, directory, env, "untaint", "tally_form.example")
    refused("destroy")
    refused("destroy", "-refresh=false", operation="deleted")
    require(writes("POST") == 1, "the unverified form was created again")
    tf_run(tf, directory, env, "state", "rm", "tally_form.example")
    tf_run(tf, directory, env, "import", "-input=false", "tally_form.example", "form1")
    converge(tf, directory, {**env, "TF_LOG": "TRACE"}, "the password was not planned after import")
    tf_run(tf, directory, env, "destroy", "-input=false", "-auto-approve")
    require(api.form is None and writes("DELETE") == 1, "the recovered form was not deleted")


def webhook_failure_config(suffix):
    return 'resource "tally_webhook" "example" {\n  form_id = "form1"\n  url = "https://example.invalid/' + suffix + '"\n  event_types = ["FORM_RESPONSE"]\n  enabled = true\n  external_subscriber = "subscriber1"\n}\n'


def form_failure_config(status):
    return form_config(status).replace('  status = ', '  settings_json = jsonencode({ isClosed = false })\n  status = ')


# Each resource: configuration, its values before and after an update, and the response
# objects that verification reads, as (path, selector, fields).
FAILURE_RESOURCES = {
    "workspace": (
        lambda name: f'resource "tally_workspace" "example" {{\n  name = "{name}"\n}}\n', ("Before", "After"),
        [("/workspaces/ws1", lambda body: [body], ("id", "name"))],
    ),
    "folder": (
        lambda name: f'resource "tally_folder" "example" {{\n  workspace_id = "work1"\n  name = "{name}"\n}}\n', ("Before", "After"),
        [("/workspaces/work1/folders", lambda body: body, ("id", "workspaceId", "name", "parentId"))],
    ),
    "form": (
        form_failure_config, ("DRAFT", "PUBLISHED"),
        [
            ("/forms/form1", lambda body: [body], ("id", "workspaceId", "name", "status", "blocks", "settings")),
            ("/forms/form1", lambda body: [body["settings"]], ("isClosed",)),
        ],
    ),
    "webhook": (
        webhook_failure_config, ("before", "after"),
        [("/webhooks", lambda body: body["webhooks"], ("id", "formId", "url", "eventTypes", "isEnabled", "externalSubscriber"))],
    ),
    "invite": (
        lambda name: f'resource "tally_invite" "example" {{\n  organization_id = "org1"\n  email = "{name}@example.invalid"\n  workspace_ids = ["work1"]\n}}\n', ("one", "two"),
        [
            ("/organizations/org1/invites", lambda body: body, ("id", "organizationId", "email")),
            ("/workspaces", lambda body: body["items"], ("invites",)),
            ("/workspaces", lambda body: [invite for item in body["items"] for invite in item["invites"]], ("id", "email", "workspaceIds")),
        ],
    ),
}


def omit(path, select, field, mode, method="GET"):
    def answer(actual_method, actual_path, status, body):
        if (actual_method, actual_path) == (method, path) and status < 300:
            for item in select(body):
                if mode == "null":
                    item[field] = None
                elif field in item:
                    del item[field]
        return status, body
    return answer


def deny(*paths):
    return lambda method, path, status, body: (403, {}) if method == "GET" and (not paths or path in paths) else (status, body)


def hide_invite(method, path, status, body):
    if method == "GET" and path == "/organizations/org1/invites":
        return status, []
    if method == "GET" and path == "/workspaces":
        for item in body["items"]:
            item["invites"] = []
    return status, body


def after(write, answer):
    written = False

    def fault(method, path, status, body):
        nonlocal written
        written = written or method == write
        return answer(method, path, status, body) if written else (status, body)
    return fault


def resource_failures(tf, work, name, mode, binary):
    failed = []
    config, (before, changed), reads = FAILURE_RESOURCES[name]
    api = MockAPI(KEY, SECRET)
    current = before
    url = api.start()
    try:
        directory, env = terraform(tf, work, f"failure-{name}-{mode}", config(before), url, binary)

        def reset(value=before):
            for state in directory.glob("terraform.tfstate*"):
                state.unlink()
            api.workspace = api.folder = api.form = api.webhook = api.invite = api.fault = None
            if name == "webhook":
                seed_form(api)
            write_config(directory, config(value))
            return len(api.requests)

        def apply():
            return tf_run(tf, directory, env, "apply", "-input=false", "-auto-approve", allowed=(0, 1))

        def writes(start):
            return [f"{method} {path}" for method, path in api.requests[start:] if method != "GET"]

        def instance():
            path = directory / "terraform.tfstate"
            found = json.loads(path.read_text())["resources"] if path.exists() else []
            return found[0]["instances"][0] if found else None

        def managed():
            # The status is None only without a resource; an invitation may be kept without an ID.
            found = instance()
            return (found["attributes"]["id"], found.get("status", "ok")) if found else (None, None)

        def marked():
            found = instance()
            return found is not None and found["attributes"].get("creation_unverified") is True

        def refused(result):
            return result.returncode == 1 and b"is not read" in b" ".join(result.stderr.split())

        def planned(result):
            text = b" ".join(result.stdout.split()).decode()
            for phrase in ("must be replaced", "is tainted, so must be replaced", "will be created", "will be updated in-place", "No changes"):
                if phrase in text:
                    return phrase
            return "no plan"

        def summary(result):
            errors = re.findall(r"Error: (.+)", result.stderr.decode())
            return f"exit {result.returncode} {errors}"

        def report(label, kept, start, *facts):
            sent = writes(start)
            print(f"{'ok  ' if kept else 'FAIL'} {name} {label}: {'; '.join(facts)}; writes={sent}", flush=True)
            if not kept:
                failed.append(f"{name} {label}")

        def established():
            # A converged object serves the next case; only a changed one is created again.
            nonlocal current
            write_config(directory, config(current))
            if api.fault or managed() == (None, None) or apply().returncode != 0:
                current = before
                reset()
                require(apply().returncode == 0, f"{name} was not created")

        def reported(result):
            return result.returncode == 1 or re.search(rb"Warning: Unable to ", result.stdout) is not None

        def creation(label, fault, separate_plan=False, extra="", identified=True):
            start = reset()
            write_config(directory, config(before).removesuffix("}\n") + extra + "}\n")
            api.fault = after("POST", fault)
            first = apply()
            api.fault = None
            state = managed()
            unverified = marked()
            facts = [summary(first), f"state={state}", f"unverified={unverified}"]
            if separate_plan:
                facts.append(f"plan: {planned(tf_run(tf, directory, env, 'plan', '-input=false', '-detailed-exitcode', allowed=(0, 1, 2)))}")
            sent = len(api.requests)
            second = apply()
            kept = [line.split()[0] for line in writes(start)] == ["POST"] and reported(first) and state[1] is not None and (state[0] is not None) == identified and managed()[0] == state[0]
            if first.returncode == 1:
                kept = kept and unverified and refused(second) and len(api.requests) == sent
            report("create, " + label, kept, start, *facts, f"next apply: {planned(second)} {summary(second)}", f"state={managed()}")

        def update(label, fault):
            nonlocal current
            established()
            start = len(api.requests)
            current = changed if current == before else before
            write_config(directory, config(current))
            api.fault = after("POST" if name == "invite" else "PATCH", fault)
            first = apply()
            api.fault = None
            state = managed()
            second = apply()
            sent = [line.split()[0] for line in writes(start)]
            kept = sent == ["DELETE", "POST"] if name == "invite" else set(sent) == {"PATCH"}
            present = managed()[1] is not None and (managed()[0] is not None or marked())
            report("update, " + label, kept and reported(first) and present, start, summary(first), f"state={state}", f"next apply {planned(second)} {summary(second)}", f"state={managed()}")

        def refresh(label, fault):
            established()
            known = managed()[0]
            start = len(api.requests)
            api.fault = fault
            first = apply()
            api.fault = None
            report("refresh, " + label, not writes(start) and managed()[0] == known, start, f"{planned(first)} {summary(first)}", f"state={managed()}")

        def replaced(label, fault):
            # A null subscriber reads as an external change, so Terraform replaces the webhook.
            established()
            start = len(api.requests)
            api.fault = fault
            first = apply()
            api.fault = None
            kept = planned(first) == "must be replaced" and [line.split()[0] for line in writes(start)] == ["DELETE", "POST"]
            report("refresh, " + label, kept, start, f"{planned(first)} {summary(first)}", f"state={managed()}")

        def accepted(label, status, body, listed):
            # Only 204 confirms a sent invitation; another success status leaves the outcome unknown.
            start = reset()

            def fault(method, path, actual, result):
                if method == "POST":
                    return status, body
                return (actual, result) if listed else hide_invite(method, path, actual, result)

            def diagnostic(result):
                return " ".join(result.stderr.decode().split())

            api.fault = after("POST", fault)
            first = apply()
            state = managed()
            once = writes(start) == ["POST /organizations/org1/invites"]
            second = apply()
            api.fault = None
            sends = 1 if listed else 2
            kept = first.returncode == 1 and once and state == (None, None) and second.returncode == 1 and writes(start) == ["POST /organizations/org1/invites"] * sends and managed() == (None, None)
            report("create, " + label, kept, start, summary(first), f"state={state}", f"first={diagnostic(first)}", f"next apply {summary(second)}", f"second={diagnostic(second)}", f"state={managed()}")

        def unknown(label, fault):
            start = reset()
            api.fault = fault
            first = apply()
            api.fault = None
            state = managed()
            once = len(writes(start)) == 1
            guided = b"import" in first.stderr.lower()
            second = apply()
            # The provider cannot recognize an object whose ID it never saw, so a second
            # apply is reported only. Invitations are found again by their recipient.
            kept = first.returncode == 1 and state[0] is None and once and guided and (name != "invite" or len(writes(start)) == 1)
            report("create, " + label, kept, start, summary(first), f"state={state}", f"next apply {summary(second)}", f"state={managed()}")

        def unlisted(label):
            # The invitation stays absent from both lists through the second apply.
            start = reset()
            api.fault = after("POST", hide_invite)
            first = apply()
            state = managed()
            unverified = marked()
            sent = len(api.requests)
            second = apply()
            api.fault = None
            kept = first.returncode == 1 and state[0] is None and state[1] is not None and unverified and refused(second) and len(api.requests) == sent and writes(start) == ["POST /organizations/org1/invites"] and marked()
            report("create, " + label, kept, start, summary(first), f"state={state}", f"unverified={unverified}", f"next apply {summary(second)}", f"state={managed()}")

        def replaced_unrefreshed(label, fault):
            # A documented limitation: without a refresh, the replacement is created
            # before the provider refuses to delete the unverified object.
            start = reset()
            write_config(directory, config(before).removesuffix("}\n") + "  lifecycle {\n    create_before_destroy = true\n  }\n}\n")
            api.fault = after("POST", fault)
            first = apply()
            api.fault = None
            state = managed()
            unverified = marked()
            second = tf_run(tf, directory, env, "apply", "-refresh=false", "-input=false", "-auto-approve", allowed=(0, 1))
            methods = [line.split()[0] for line in writes(start)]
            objects = len(json.loads((directory / "terraform.tfstate").read_text())["resources"][0]["instances"])
            kept = first.returncode == 1 and unverified and methods == ["POST", "POST"] and second.returncode == 1 and b"is not deleted" in b" ".join(second.stderr.split()) and objects == 2
            report("create, " + label, kept, start, summary(first), f"state={state}", f"next apply {summary(second)}", f"state={managed()}")

        def replaced_unlisted(label):
            # While the invitation stays unlisted, the preflight cannot stop the replacement.
            start = reset()
            write_config(directory, config(before).removesuffix("}\n") + "  lifecycle {\n    create_before_destroy = true\n  }\n}\n")
            api.fault = after("POST", hide_invite)
            first = apply()
            state = managed()
            unverified = marked()
            second = tf_run(tf, directory, env, "apply", "-refresh=false", "-input=false", "-auto-approve", allowed=(0, 1))
            api.fault = None
            methods = [line.split()[0] for line in writes(start)]
            kept = first.returncode == 1 and state[0] is None and unverified and methods == ["POST", "POST"] and second.returncode == 1
            report("create, " + label, kept, start, summary(first), f"state={state}", f"next apply {summary(second)}", f"state={managed()}")

        # The recovery steps of docs/index.md. The configurations that look an object up
        # are read from that document, so the steps run as written.
        import_id = {"workspace": "{}", "folder": "work1/{}", "webhook": "form1/{}", "invite": "org1/{}", "form": "{}"}
        address = f"tally_{name}.example"
        looked_up = []

        def lookup():
            if not looked_up:
                section = (ROOT / "docs" / "index.md").read_text().split("\n### Looking up an object\n")[1]
                blocks = re.findall(r"```hcl\n(.*?)```", section, re.S)
                require(len(blocks) == 6, "the lookup configurations changed")
                text = blocks[0] + blocks[1 + ("workspace", "folder", "webhook", "invite", "form").index(name)]
                for placeholder, value in (("<workspace_id>", "work1"), ("<form_id>", "form1"), ("<organization_id>", "org1"), ("<email>", f"{before}@example.invalid")):
                    text = text.replace(placeholder, value)
                looked_up.append(terraform(tf, work, f"lookup-{name}-{mode}", "", url, binary))
                (looked_up[0][0] / "main.tf").write_text(text)
            output = tf_run(tf, *looked_up[0], "plan", "-input=false").stdout.decode()
            require("Changes to Outputs:" in output, "the lookup plan shows no output")
            entries = [dict(re.findall(r'(\w+)\s+= "([^"]*)"', entry)) for entry in re.findall(r"\{([^{}]*)\}", output.split("Changes to Outputs:")[1])]
            # Pick the entry that matches the configuration, as the document says.
            key, value = {"workspace": ("name", before), "folder": ("name", before), "webhook": ("url", f"https://example.invalid/{before}"), "invite": ("email", f"{before}@example.invalid"), "form": ("name", "Example")}[name]
            return [entry["id"] for entry in entries if entry.get(key) == value]

        def preview():
            return tf_run(tf, directory, env, "plan", "-input=false", "-detailed-exitcode", allowed=(0, 1, 2)).returncode

        def forget():
            if instance() is not None:
                tf_run(tf, directory, env, "state", "rm", address)

        def adopt(found):
            write_config(directory, config(before))
            if len(found) != 1:
                return False
            imported = tf_run(tf, directory, env, "import", "-input=false", address, import_id[name].format(found[0]), allowed=(0, 1))
            if imported.returncode != 0:
                return False
            # An imported form has no settings_json in state, so the first plan updates it.
            if name == "form" and preview() == 2:
                if planned(tf_run(tf, directory, env, "plan", "-input=false", "-detailed-exitcode", allowed=(0, 2))) != "will be updated in-place" or apply().returncode != 0:
                    return False
            return preview() == 0 and managed()[0] == found[0]

        def methods(start):
            # The update that follows a form import is not a second creation.
            return [line.split()[0] for line in writes(start) if (name, line.split()[0]) != ("form", "PATCH")]

        def recovery(label, fault, present=True, identified=True):
            start = reset()
            api.fault = after("POST", fault)
            apply()
            api.fault = None
            unverified = marked()
            object_id = managed()[0]
            stopped = refused(apply())
            shown = tf_run(tf, directory, env, "show").stdout
            if not present:
                setattr(api, name, None)
            found = lookup()
            forget()
            if present:
                recovered = adopt(found)
            else:
                sent = len(writes(start))
                previewed = preview() == 2 and len(writes(start)) == sent
                recovered = previewed and not found and apply().returncode == 0 and not marked() and preview() == 0
            posts = methods(start)
            # The ID found matches the one in state, unless the state has none.
            matched = (object_id is not None and object_id.encode() in shown and (not present or found == [object_id])) if identified else object_id is None
            kept = unverified and stopped and matched and recovered and posts == ["POST"] * (1 if present else 2)
            report("recovery, " + label, kept, start, f"found={found}", f"state={managed()}")

        def recovery_unlisted(label):
            # Applying again while the invitation is still unlisted sends it a second time.
            start = reset()
            api.fault = after("POST", hide_invite)
            apply()
            found = lookup()
            forget()
            previewed = preview() == 2 and len(writes(start)) == 1
            apply()
            api.fault = None
            kept = not found and previewed and writes(start) == ["POST /organizations/org1/invites"] * 2
            report("recovery, " + label, kept, start, f"found={found}", f"state={managed()}")

        def recovery_without_refresh(label, fault, entries, listed=True):
            start = reset()
            write_config(directory, config(before).removesuffix("}\n") + "  lifecycle {\n    create_before_destroy = true\n  }\n}\n")
            api.fault = after("POST", fault)
            apply()
            if listed:
                api.fault = None
            second = tf_run(tf, directory, env, "apply", "-refresh=false", "-input=false", "-auto-approve", allowed=(0, 1))
            api.fault = None
            counted = len(json.loads((directory / "terraform.tfstate").read_text())["resources"][0]["instances"])
            shown = tf_run(tf, directory, env, "show").stdout
            found = lookup()
            forget()
            removed = instance() is None
            recovered = adopt(found)
            posts = methods(start)
            kept = second.returncode == 1 and counted == entries and (b"deposed" in shown) == (entries == 2) and removed and recovered and posts == ["POST"] * entries
            report("recovery, " + label, kept, start, f"entries={counted}", f"found={found}", f"state={managed()}")

        def lost_unlisted(label):
            # The first response is lost and the invitation stays absent from both lists.
            start = reset()
            lost = False

            def fault(method, path, status, body):
                nonlocal lost
                if method == "POST" and not lost:
                    lost = True
                    return None
                return hide_invite(method, path, status, body)

            api.fault = after("POST", fault)
            first = apply()
            state = managed()
            once = len(writes(start)) == 1
            second = apply()
            api.fault = None
            kept = first.returncode == 1 and state[0] is None and once and len(writes(start)) == 2 and second.returncode == 1 and marked()
            report("create, " + label, kept, start, summary(first), f"state={state}", f"next apply {summary(second)}", f"state={managed()}", f"unverified={marked()}")

        denied = omit("/workspaces", lambda body: [body], "name", mode, "POST") if name == "workspace" else deny("/workspaces") if name == "invite" else deny()
        if mode == "null":
            creation("verification failed", denied, True)
            creation("verification failed, create_before_destroy", denied, True, "  lifecycle {\n    create_before_destroy = true\n  }\n")
            update("verification denied", deny())
            unknown("response lost", lambda method, path, status, body: None if method == "POST" else (status, body))
            if name == "invite":
                creation("organization list denied", deny(), identified=False)
                update("workspace list denied", denied)
                unlisted("absent from both lists")
        elif name == "workspace":
            creation("response name missing", denied)
        collections = {"workspace": "/workspaces", "folder": "/workspaces/work1/folders", "form": "/forms", "webhook": "/webhooks"}
        if name in collections:
            unknown(f"response id {mode}", omit(collections[name], lambda body: [body], "id", mode, "POST"))
        for path, select, fields in reads:
            for field in fields:
                if (field, mode) == ("parentId", "null"):
                    continue
                label = f"{path} {field} {mode}"
                fault = omit(path, select, field, mode)
                if name != "workspace":
                    creation(label, fault, identified=path != "/organizations/org1/invites")
                update(label, fault)
                if (field, mode) == ("externalSubscriber", "null"):
                    replaced(label, fault)
                else:
                    refresh(label, fault)
        if mode == "null":
            if name != "invite":
                replaced_unrefreshed("verification failed, create_before_destroy, refresh=false", denied)
            else:
                lost_unlisted("response lost, absent from both lists")
                replaced_unlisted("absent from both lists, create_before_destroy, refresh=false")
                for status, body in ((200, {}), (202, None)):
                    accepted(f"response status {status}", status, body, True)
                    accepted(f"response status {status}, absent from both lists", status, body, False)
        if mode == "null":
            recovery("verification failed", denied)
            recovery("verification failed, object absent", denied, present=False)
            if name != "invite":
                recovery_without_refresh("create_before_destroy, refresh=false", denied, 2)
            else:
                recovery("organization list denied", deny(), identified=False)
                recovery_unlisted("applied again while unlisted")
                recovery_without_refresh("create_before_destroy, refresh=false, listed", denied, 1)
                recovery_without_refresh("create_before_destroy, refresh=false, absent from both lists", hide_invite, 2, listed=False)
        if name == "form":
            start = reset()
            write_config(directory, form_config(password=True))
            api.fault = after("POST", omit("/forms/form1", lambda body: [body["settings"]], "password", mode))
            first = apply()
            api.fault = None
            state = managed()
            unverified = marked()
            sent = len(api.requests)
            second = apply()
            kept = first.returncode == 1 and state[0] is not None and unverified and refused(second) and len(api.requests) == sent and writes(start) == ["POST /forms"]
            report(f"create, password {mode}", kept, start, summary(first), f"state={state}", f"next apply {summary(second)}", f"state={managed()}")
            start = reset()
            write_config(directory, form_config())
            require(apply().returncode == 0, "form was not created")
            write_config(directory, form_config(password=True))
            api.fault = after("PATCH", omit("/forms/form1", lambda body: [body["settings"]], "password", mode))
            first = apply()
            api.fault = None
            state = managed()
            sent = len(writes(start))
            second = apply()
            methods = [line.split()[0] for line in writes(start)]
            kept = first.returncode == 1 and state[0] is not None and methods.count("POST") == 1 and "DELETE" not in methods and managed()[0] == state[0]
            report(f"update, password {mode}", kept, start, summary(first), f"state={state}", f"next apply {planned(second)} {summary(second)}", f"next apply writes={writes(start)[sent:]}", f"state={managed()}")
        reset()
    finally:
        api.stop()
    return failed


def failure_matrix(tf, work, binary):
    parts = [(name, mode) for name in FAILURE_RESOURCES for mode in ("null", "missing")]
    with ThreadPoolExecutor(len(parts)) as pool:
        results = pool.map(lambda part: resource_failures(tf, work, *part, binary), parts)
        failed = [case for cases in results for case in cases]
    require(not failed, "failure handling differs: " + "; ".join(failed))


def run_cli(tf, work, binary):
    api = MockAPI(KEY, SECRET)
    url = api.start()
    try:
        data_sources(tf, work, api, url, binary)
        workspace = lambda name: f'resource "tally_workspace" "example" {{\n  name = "{name}"\n}}\n'
        lifecycle(tf, work, api, url, binary, "workspace", workspace("Before"), [workspace("After")], "ws1", [("name", lambda: api.workspace.update(name="Drifted"))])
        folder = lambda name: f'resource "tally_folder" "example" {{\n  workspace_id = "work1"\n  name = "{name}"\n  allow_children_move = true\n}}\n'
        lifecycle(tf, work, api, url, binary, "folder", folder("Before"), [folder("After")], "work1/folder1", [("name", lambda: api.folder.update(name="Drifted"))])
        lifecycle(tf, work, api, url, binary, "form", form_config(), [form_config("PUBLISHED"), form_config("PUBLISHED", True), form_config("PUBLISHED", True, True)], "form1")
        unverified_form(tf, work, api, url, binary)
        seed_form(api)
        secrets ='  signing_secret_wo = var.signing_secret\n  signing_secret_version = 1\n  headers_wo = { "X-Tally-Check" = var.header_value }\n  headers_version = 1\n'
        webhook = lambda suffix: (ephemeral_variable("signing_secret") + ephemeral_variable("header_value") if suffix == "after" else "") + 'resource "tally_webhook" "example" {\n  form_id = "form1"\n  url = "https://example.invalid/' + suffix + '"\n  event_types = ["FORM_RESPONSE"]\n  enabled = true\n' + (secrets if suffix == "after" else "") + '}\n'
        webhook_drifts = [("url", lambda: api.webhook.update(url="https://example.invalid/drifted")), ("isEnabled", lambda: api.webhook.update(isEnabled=False))]
        lifecycle(tf, work, api, url, binary, "webhook", webhook("before"), [webhook("after")], "form1/hook1", webhook_drifts)
        api.form = None
        invite = lambda email: f'resource "tally_invite" "example" {{\n  organization_id = "org1"\n  email = "{email}"\n  workspace_ids = ["work1"]\n}}\n'
        lifecycle(tf, work, api, url, binary, "invite", invite("one@example.invalid"), [invite("two@example.invalid")], "org1/invite1")
        failure_matrix(tf, work, binary)
        unsent = [variable for variable, value in WRITE_ONLY.items() if value not in api.received]
        require(not unsent, f"write-only values never reached the API: {unsent}")
        observed = {normalized(method, path) for method, path in api.requests}
        expected = OPERATIONS - CLIENT_ONLY_OPERATIONS
        require(observed == expected, f"operation table differs: missing={sorted(expected - observed)}, unexpected={sorted(observed - expected)}")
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
        preview(work, env, terraform_115)
        for name, tf in (("1.11.0", terraform_111), ("1.15.9", terraform_115)):
            version_work = work / name
            version_work.mkdir()
            run_cli(tf, version_work, binary)
            print(f"Terraform {name}: all provider checks passed")
    print("Provider tests, documentation, and signed release preview passed")


if __name__ == "__main__":
    try:
        main()
    except (KeyError, OSError, RuntimeError, ValueError, subprocess.TimeoutExpired) as error:
        print(f"check-provider failed: {error}", file=sys.stderr)
        sys.exit(1)
