import json
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import parse_qs, urlsplit


class MockServer(ThreadingHTTPServer):
    # Terraform connects in parallel; the default backlog of 5 drops connections.
    request_queue_size = 128


class MockAPI:
    def __init__(self, key, secret):
        self.key = key
        self.secret = secret
        self.requests = []
        self.received = set()
        self.workspace = None
        self.folder = None
        self.form = None
        self.webhook = None
        self.invite = None
        self.question = "Question"
        self.invite_sequence = 0
        self.deny_form_reads = 0
        self.fault = None

    def page(self, key, items, total_key="total"):
        return {key: items, "page": 1, "limit": 50, "hasMore": False, total_key: len(items)}

    def receive_webhook(self, body):
        headers = body.get("httpHeaders") or []
        self.received.update(header["value"] for header in headers)
        self.received.add(body.get("signingSecret"))
        return [{"name": header["name"], "value": "********"} for header in headers]

    def handle(self, method, path, query, body):
        self.requests.append((method, path))
        parts = path.strip("/").split("/")
        if path == "/users/me" and method == "GET":
            if query:
                return 400, {}
            return 200, {"id": "user1", "organizationId": "org1"}
        if path == "/organizations/org1/users" and method == "GET":
            return 200, []
        if path == "/organizations/org1/invites":
            if method == "GET":
                return 200, [self.invite] if self.invite else []
            if method == "POST":
                self.invite_sequence += 1
                self.invite = {"id": f"invite{self.invite_sequence}", "organizationId": "org1", "email": body["emails"], "workspaceIds": body["workspaceIds"]}
                return 204, None
        if len(parts) == 4 and parts[:3] == ["organizations", "org1", "invites"] and method == "DELETE":
            if not self.invite or self.invite["id"] != parts[3]:
                return 404, {}
            self.invite = None
            return 204, None
        if path == "/workspaces":
            if method == "GET":
                invited = []
                if self.invite and "work1" in self.invite["workspaceIds"]:
                    invited = [{"id": self.invite["id"], "email": self.invite["email"], "workspaceIds": self.invite["workspaceIds"]}]
                items = [{"id": "work1", "name": "Container", "invites": invited}]
                if self.workspace:
                    items.append({**self.workspace, "invites": []})
                return 200, self.page("items", items)
            if method == "POST":
                self.workspace = {"id": "ws1", "name": body["name"]}
                return 201, self.workspace
        if len(parts) == 2 and parts[0] == "workspaces":
            workspace = {"id": "work1", "name": "Container"} if parts[1] == "work1" else self.workspace
            if not workspace or workspace["id"] != parts[1]:
                return 404, {}
            if method == "GET":
                return 200, workspace
            if method == "PATCH" and parts[1] == "ws1":
                self.workspace["name"] = body["name"]
                return 204, None
            if method == "DELETE" and parts[1] == "ws1":
                self.workspace = None
                return 204, None
        if len(parts) >= 3 and parts[0] == "workspaces" and parts[1] in ("work1", "ws1") and parts[2] == "folders":
            if len(parts) == 3 and method == "GET":
                return 200, [self.folder] if self.folder and parts[1] == "work1" else []
            if len(parts) == 3 and method == "POST" and parts[1] == "work1":
                self.folder = {"id": "folder1", "workspaceId": "work1", "name": body["name"], "parentId": body.get("parentId")}
                return 201, self.folder
            if len(parts) == 4 and parts[1] == "work1" and parts[3] == "folder1" and self.folder:
                if method == "PATCH":
                    self.folder["name"] = body["name"]
                    if "parentId" in body:
                        self.folder["parentId"] = body["parentId"]
                    return 204, None
                if method == "DELETE":
                    self.folder = None
                    return 204, None
        if path == "/forms":
            if method == "GET":
                items = [self.form] if self.form else []
                if query.get("workspaceIds") and "work1" not in query["workspaceIds"]:
                    items = []
                return 200, self.page("items", items)
            if method == "POST":
                title = next(b["payload"]["title"] for b in body["blocks"] if b["type"] == "FORM_TITLE")
                self.form = {"id": "form1", "workspaceId": body["workspaceId"], "name": title, "status": body["status"], "blocks": body["blocks"], "settings": body.get("settings", {})}
                return 201, self.form
        if len(parts) >= 2 and parts[:2] == ["forms", "form1"]:
            if not self.form:
                return 404, {}
            if len(parts) == 2:
                if method == "GET":
                    if self.deny_form_reads:
                        self.deny_form_reads -= 1
                        return 403, {}
                    return 200, self.form
                if method == "PATCH":
                    self.form.update(body)
                    if body.get("settings", {}).get("password") is not None:
                        self.received.add(body["settings"]["password"])
                        self.form["settings"] = {**body["settings"], "password": "********"}
                    return 200, {"id": "form1"}
                if method == "DELETE":
                    self.form = None
                    return 204, None
            if len(parts) == 3 and parts[2] == "blocks":
                if method == "GET":
                    return 200, {"id": "form1", "name": self.form["name"], "blocks": self.form["blocks"]}
                if method == "PATCH":
                    self.form["blocks"] = body["blocks"]
                    if self.form["status"] == "BLANK" and any(block["type"].startswith("INPUT_") for block in body["blocks"]):
                        self.form["status"] = "DRAFT"
                    return 200, {}
            if len(parts) == 3 and parts[2] == "questions" and method == "GET":
                return 200, {"questions": [{"id": "question1", "formId": "form1", "title": self.question}], "hasResponses": False}
            if len(parts) == 4 and parts[2:] == ["questions", "question1"] and method == "PATCH":
                self.question = body["title"]
                return 200, {"id": "question1", "formId": "form1", "title": self.question}
            if len(parts) == 3 and parts[2] == "submissions" and method == "GET":
                return 200, {"submissions": [{"id": "submission1", "formId": "form1", "responses": [{"answer": self.secret}]}], "questions": [], "page": 1, "limit": 50, "hasMore": False, "totalNumberOfSubmissionsPerFilter": {"all": 1}}
            if len(parts) == 4 and parts[2:] == ["submissions", "submission1"] and method == "GET":
                return 200, {"submission": {"id": "submission1", "formId": "form1", "responses": [{"answer": self.secret}]}, "questions": []}
            if len(parts) == 4 and parts[2] == "analytics" and method == "GET":
                if parts[3] == "metrics":
                    return 200, {"visits": 1}
                if parts[3] in ("visits", "submissions"):
                    return 200, {"interval": 1, "data": {}}
                if parts[3] == "dimensions":
                    return 200, {"source": {}}
                if parts[3] == "drop-off":
                    return 200, {"stats": {}, "data": []}
        if path == "/webhooks":
            if method == "GET":
                items = [self.webhook] if self.webhook else []
                return 200, self.page("webhooks", items, "totalCount")
            if method == "POST":
                self.webhook = {"id": "hook1", "formId": body["formId"], "url": body["url"], "eventTypes": body["eventTypes"], "isEnabled": True, "externalSubscriber": body.get("externalSubscriber"), "signingSecret": "********" if body.get("signingSecret") is not None else None, "httpHeaders": self.receive_webhook(body)}
                return 201, {"id": "hook1"}
        if len(parts) == 2 and parts == ["webhooks", "hook1"] and self.webhook:
            if method == "PATCH":
                self.webhook.update({key: body[key] for key in ("url", "eventTypes", "isEnabled")})
                if "signingSecret" in body and body["signingSecret"] != "********":
                    self.webhook["signingSecret"] = "********" if body["signingSecret"] is not None else None
                if "httpHeaders" in body:
                    self.webhook["httpHeaders"] = self.receive_webhook(body)
                else:
                    self.receive_webhook(body)
                return 204, None
            if method == "DELETE":
                self.webhook = None
                return 204, None
        if path == "/webhooks/hook1/events" and method == "GET":
            return 200, self.page("events", [{"id": "event1", "payload": self.secret, "response": self.secret}], "totalNumberOfEvents")
        return 404, {"error": "unexpected mock request"}

    def start(self):
        api = self

        class Handler(BaseHTTPRequestHandler):
            def log_message(self, *_args):
                pass

            def dispatch(self):
                if self.headers.get("Authorization") != "Bearer " + api.key:
                    self.send_error(401)
                    return
                parsed = urlsplit(self.path)
                length = int(self.headers.get("Content-Length", "0"))
                try:
                    body = json.loads(self.rfile.read(length)) if length else {}
                    query = parse_qs(parsed.query, keep_blank_values=parsed.path == "/users/me")
                    status, result = api.handle(self.command, parsed.path, query, body)
                    if api.fault:
                        answer = api.fault(self.command, parsed.path, status, json.loads(json.dumps(result)))
                        if answer is None:
                            return
                        status, result = answer
                    data = b"" if result is None else json.dumps(result).encode()
                    self.send_response(status)
                    self.send_header("Content-Type", "application/json")
                    self.send_header("Content-Length", str(len(data)))
                    self.end_headers()
                    self.wfile.write(data)
                except Exception:
                    self.send_error(500)

            do_GET = do_POST = do_PATCH = do_DELETE = dispatch

        self.server = MockServer(("127.0.0.1", 0), Handler)
        self.thread = threading.Thread(target=self.server.serve_forever, daemon=True)
        self.thread.start()
        return f"http://127.0.0.1:{self.server.server_port}"

    def stop(self):
        self.server.shutdown()
        self.server.server_close()
        self.thread.join()
