#!/usr/bin/env python3
"""Template of a dstask-web plugin for a web service with a REST API.

The service is invented. Copy this file and adapt the parts marked with ADAPT.
It needs only Python 3. See docs/plugins.md for the installation and the protocol.

The API of the invented service:
  GET   /api/tasks?state=open&page=1   a list of tasks, empty after the last page
  GET   /api/tasks/ID                  one task, or status 404
  PATCH /api/tasks/ID                  changes {"done": true}, answers with the task
"""
import json
import sys
import urllib.error
import urllib.parse
import urllib.request

MAX_PAGES = 100


def describe(request):
    # ADAPT: name, help and settings. Never change the "key" fields later
    return {
        "protocol": 1,
        "name": "Example service",
        "help": "Create an API token in the settings of the service.",
        "help_url": "https://example.com/settings/tokens",
        "fields": [
            {"id": "server", "label": "Server, such as https://tasks.example.com", "required": True, "key": True},
            {"id": "token", "label": "API token", "required": True, "secret": True},
        ],
    }


class NoRedirect(urllib.request.HTTPRedirectHandler):
    """urllib would send the token to the server that a redirect names."""

    def redirect_request(self, *args):
        return None


def call(request, method, path, body=None):
    """Sends a request to the service and returns the decoded answer."""
    fields = request["fields"]
    server = urllib.parse.urlsplit(fields["server"].rstrip("/"))
    local = server.hostname in ("localhost", "127.0.0.1")
    if server.scheme != "https" and not (server.scheme == "http" and local):
        raise ValueError("the server must start with https://")
    call = urllib.request.Request(
        server.geturl() + path,
        method=method,
        data=None if body is None else json.dumps(body).encode(),
        # ADAPT: how the service expects the token
        headers={"Authorization": "Bearer " + fields["token"], "Content-Type": "application/json"},
    )
    try:
        with urllib.request.build_opener(NoRedirect).open(call, timeout=30) as response:
            return json.loads(response.read())
    except urllib.error.HTTPError as e:
        if e.code in (401, 403):
            raise ValueError("the service rejects the token, or it lacks a permission") from None
        raise


def to_item(task):
    # ADAPT: names of the properties. The ID must never change
    return {
        "id": str(task["id"]),
        "title": task["title"],
        "body": task.get("text") or "",
        "url": task.get("url") or "",
        "due": task.get("due") or "",
        "done": task["done"],
    }


def task_path(item):
    return "/api/tasks/" + urllib.parse.quote(item["id"], safe="")


def list_items(request):
    # All pages or an error: an incomplete list looks as if tasks were gone
    items = {}
    for page in range(1, MAX_PAGES + 1):
        tasks = call(request, "GET", "/api/tasks?state=open&page=%d" % page)
        if not tasks:
            return {"items": list(items.values())}
        for task in tasks:
            # A task may appear twice if the list changes between two pages
            items[str(task["id"])] = to_item(task)
    raise ValueError("the service returned too many pages")


def get(request):
    items = []
    for item in request["items"]:
        try:
            items.append(to_item(call(request, "GET", task_path(item))))
        except urllib.error.HTTPError as e:
            if e.code != 404:  # Only leave out what does not exist anymore
                raise
    return {"items": items}


def set_done(request):
    task = call(request, "PATCH", task_path(request["item"]), {"done": request["done"]})
    return {"done": task["done"]}


def main():
    # Bytes, because Python on Windows does not use UTF-8 for text by default
    request = json.loads(sys.stdin.buffer.read())
    operations = {"describe": describe, "list": list_items, "get": get, "set_done": set_done}
    try:
        answer = operations[request["operation"]](request)
    except Exception as e:
        answer = {"error": str(e) or type(e).__name__}
    sys.stdout.buffer.write(json.dumps(answer).encode())


main()
