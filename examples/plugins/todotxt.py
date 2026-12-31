#!/usr/bin/env python3
"""Plugin for dstask-web that imports the tasks of a todo.txt file.

It needs only Python 3. See docs/plugins.md for the installation and the protocol.

A task is identified by its text without completion mark, priority, completion
and creation date.
If you change this text in the file, it becomes a new task.
"""
import datetime
import hashlib
import json
import os
import re
import sys
import tempfile

DATE = r"\d{4}-\d{2}-\d{2}"


def describe(request):
    return {
        "protocol": 1,
        "name": "todo.txt",
        "help": "Imports the open tasks of a todo.txt file. The first +project becomes the project.",
        "help_url": "https://github.com/todotxt/todo.txt",
        "fields": [{"id": "file", "label": "Path of the file", "required": True, "key": True}],
    }


def read(request):
    path = os.path.expanduser(request["fields"]["file"])
    with open(path, encoding="utf-8", newline="") as f:
        return path, f.read().splitlines(keepends=True)


def parse(line):
    text = line.strip()
    if not text:
        return None
    done = text.startswith("x ")
    text = re.sub(r"^x (%s )?" % DATE, "", text)
    text = re.sub(r"^\([A-Z]\) ", "", text)
    created = re.match(r"(%s) " % DATE, text)
    text = re.sub(r"^%s " % DATE, "", text)
    text = re.sub(r"(^|\s)pri:[A-Z](?=\s|$)", "", text).strip()
    due = re.search(r"(?:^|\s)due:(%s)(?=\s|$)" % DATE, text)
    project = re.search(r"(?:^|\s)\+(\S+)", text)
    return {
        "id": hashlib.sha256(text.encode()).hexdigest()[:32],
        "title": re.sub(r"(^|\s)(due:%s|\+\S+)(?=\s|$)" % DATE, "", text).strip() or text,
        "project": project.group(1) if project else "",
        "due": due.group(1) if due else "",
        "created": created.group(1) if created else "",
        "done": done,
    }


def items(request, wanted):
    found = {}
    path, lines = read(request)
    for line in lines:
        item = parse(line)
        # Of several equal tasks, an open one counts
        if item and wanted(item) and (item["id"] not in found or not item["done"]):
            item["list"] = os.path.basename(path)
            found[item["id"]] = item
    return {"items": list(found.values())}


def list_items(request):
    return items(request, lambda item: not item["done"])


def get(request):
    ids = {item["id"] for item in request["items"]}
    return items(request, lambda item: item["id"] in ids)


def set_done(request):
    path, lines = read(request)
    found = False
    for i, line in enumerate(lines):
        item = parse(line)
        if not item or item["id"] != request["item"]["id"]:
            continue
        found = True
        line = line.lstrip()
        if item["done"] == request["done"]:
            continue
        if request["done"]:
            priority = re.match(r"\(([A-Z])\) ", line)
            text = line[4:] if priority else line
            body = text.rstrip("\r\n")
            mark = " pri:" + priority.group(1) if priority else ""
            lines[i] = "x %s %s%s%s" % (datetime.date.today(), body, mark, text[len(body):])
        else:
            line = re.sub(r"^x (%s )?" % DATE, "", line)
            priority = re.search(r"\spri:([A-Z])(?=\s|$)", line)
            if priority:
                line = "(%s) " % priority.group(1) + line[:priority.start()] + line[priority.end():]
            lines[i] = line
    if not found:
        raise ValueError("the task is no longer in the file")
    # Replaces the file in one step, so that a failure does not damage it
    path = os.path.realpath(path)
    fd, temporary = tempfile.mkstemp(dir=os.path.dirname(path))
    try:
        with os.fdopen(fd, "w", encoding="utf-8", newline="") as f:
            f.writelines(lines)
        os.chmod(temporary, os.stat(path).st_mode & 0o777)
        os.replace(temporary, path)
    except BaseException:
        os.unlink(temporary)
        raise
    return {"done": request["done"]}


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
