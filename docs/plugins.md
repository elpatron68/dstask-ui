# Plugins for sources

A plugin connects dstask-web with a service that is not built in. It is a program in any language: it reads one JSON object from standard input and writes one to standard output. There are two examples in Python, which need no further packages:

- [`todotxt.py`](../examples/plugins/todotxt.py) is a complete plugin for [todo.txt](https://github.com/todotxt/todo.txt) files.
- [`webservice.py`](../examples/plugins/webservice.py) is a template for services with a REST API: token, pages, errors.

**A plugin runs with your user rights and receives the access data that you enter for it. Only install plugins that you trust.** dstask-web never downloads plugins, and they cannot be installed or changed in the browser.

## Installation

Either put the program into `~/.dstask-ui/plugins/` with the name `dstask-web-source-NAME` (Windows: `dstask-web-source-NAME.exe`), executable on Linux and macOS. Or enter its command in `~/.dstask-ui/config.yaml`, which is necessary for scripts on Windows:

```yaml
plugins:
  todotxt: ["python3", "~/plugins/todotxt.py"]     # Windows: ["python", "C:/plugins/todotxt.py"]
```

The name may contain `a-z`, `0-9` and `-`. Each part of the command is passed as it is, without a shell; only `~` at the beginning is replaced by your home directory.

Restart the app. The plugin then appears under "Sources" as a type. If it does not, the log of the app says why.

Do not rename a plugin later: the name is part of the identity of the imported tasks, which would be imported again.

## Your first plugin

This plugin always returns the same task. Save it as `hello.py`:

```python
import json
import sys

request = json.loads(sys.stdin.buffer.read())
if request["operation"] == "describe":
    answer = {"protocol": 1, "name": "Hello", "read_only": True, "fields": []}
elif request["operation"] in ("list", "get"):
    answer = {"items": [{"id": "1", "title": "Hello from my plugin"}]}
else:
    answer = {"error": "not supported"}
sys.stdout.buffer.write(json.dumps(answer).encode())
```

1. Try it without the app. On Windows, use Git Bash or WSL for this command, or write the request to a file:
   ```bash
   echo '{"protocol":1,"operation":"list"}' | python3 hello.py
   ```
2. Add it to `config.yaml` as shown above, for example with the name `hello`, and restart the app. The log contains `plugin "hello" loaded: Hello`.
3. Under "Sources", select the type "Hello" and click "Connect and show preview". The preview shows the task; nothing is imported until you activate the source.
4. Now replace the fixed task: declare the settings that you need in `describe`, and read the tasks of your service in `list`. Then answer `get` with the current state of the requested items, remove `read_only`, and add `set_done`.

For a web service, start with a copy of `webservice.py` instead and adapt the marked parts.

**While you develop, protect your real tasks**: use a separate home directory for the app, as described in [CONTRIBUTING.md](../CONTRIBUTING.md#testing-safely).

## What the app does

| When | Requests |
|---|---|
| The app starts | `describe` |
| A source is added, or its settings are changed | `list` |
| Preview | `list`, then `get` for known items that are missing in the list |
| Sync: every 15 minutes, with "Sync now", and about 30 seconds after an imported task was completed or reopened | `list`, `get` as above, then `set_done` for each task that was completed or reopened |

The delay of 30 seconds allows the user to undo a mistake. Each request starts the program again, so keep nothing in memory between them.

- **New items** become tasks with title, due date and project. The address and the text become the notes, and the name of the plugin becomes a tag.
- **Later changes:** title and due date are taken over if the user has not changed them in the task. Notes, project and tags are only set at the import.
- **Completed on one side only:** the other side follows. `set_done` is only sent if the user has allowed it for the source.
- **Missing in `list` and `get`:** the task stays as it is.
- **Removed by the user:** the task does not come back, and the item is not changed.
- **An error** in `list` or `get` stops the sync without changing any tasks. A failed `set_done` is repeated with the next sync, so it must not do harm if the item already has the requested state.

## Protocol

The program is started once per request, without arguments. It has two minutes to answer (`describe`: 15 seconds) and may write up to 20 MB. Everything is UTF-8. Text on standard error appears in the log of the app, without the values of secret fields. Environment variables of dstask-web (`DSTWEB_…`) are not passed on.

Every request contains `protocol` (currently `1`) and `operation`, and all except `describe` contain the settings of the user in `fields`. Ignore unknown properties. If something goes wrong, answer with an error, which is shown to the user:

```json
{"error": "The password is wrong"}
```

### `describe`

Asks for the name and settings of the plugin.

```json
{"protocol": 1, "operation": "describe"}
```

```json
{
  "protocol": 1,
  "name": "Example",
  "help": "Create a token under Settings, API.",
  "help_url": "https://example.com/settings/api",
  "read_only": false,
  "fields": [
    {"id": "server", "label": "Server", "required": true, "key": true},
    {"id": "token", "label": "API token", "required": true, "secret": true}
  ]
}
```

| Property | Meaning |
|---|---|
| `help`, `help_url` | shown when adding the source; the address must start with `https://` |
| `read_only` | completed tasks cannot be reported; `set_done` is never called |
| `fields[].id` | `a-z`, `0-9` and `_`, starting with a letter |
| `fields[].secret` | entered as a password and never shown again |
| `fields[].key` | identifies the account, such as server and user name. Must be required and not secret, and cannot be changed later. Without key fields, a user can add the plugin only once. Do not change these fields in later versions, otherwise everything is imported again |

### `list`

Asks for **all** open items. If you cannot get all of them, for example because one of several pages fails, answer with an error: an incomplete list looks as if the missing items were gone.

```json
{"protocol": 1, "operation": "list", "fields": {"server": "example.com", "token": "…"}}
```

```json
{"items": [
  {"id": "4711", "title": "Buy milk", "body": "Text in **Markdown**", "url": "https://example.com/4711",
   "project": "home", "due": "2027-01-15", "created": "2026-12-31T10:00:00Z", "done": false}
]}
```

Only `id` and `title` are required.

| Property | Meaning |
|---|---|
| `id` | never changes and is unique for the account |
| `ref` | how you address the item, if the ID is not sufficient; may change. You get it back in later requests |
| `project` | project of the new task |
| `list` | shown in the preview instead of `ref` |
| `due`, `created` | a day (`2027-01-15`) or a time with time zone (`2027-01-15T10:00:00+01:00`) |
| `read_only` | completing the task is not reported for this item |
| `repeats` | a later due date is a new occurrence and reopens the task |

An empty list is `{"items": []}`.

### `get`

Asks for the current state of items that are no longer in the list. Answer like `list`, including completed items with `"done": true`. Leave out items that no longer exist; their tasks stay as they are.

```json
{"protocol": 1, "operation": "get", "fields": {}, "items": [{"id": "4711", "ref": "4711"}]}
```

### `set_done`

Completes or reopens an item. Confirm the new state after the service has accepted it.

```json
{"protocol": 1, "operation": "set_done", "fields": {}, "item": {"id": "4711", "ref": "4711"}, "done": true}
```

```json
{"done": true}
```

## Testing

You can try each request without the app:

```bash
echo '{"protocol":1,"operation":"list","fields":{"file":"~/todo.txt"}}' | python3 examples/plugins/todotxt.py
```

Do not enter real tokens in such a command: the shell keeps it in its history. Write the request to a file that only you can read, and use `python3 plugin.py < request.json`.

Before you publish a plugin, check these points:

- [ ] `list` returns all pages, or an error.
- [ ] IDs stay the same when an item is renamed, moved or completed.
- [ ] `get` returns completed items, and leaves out an item only if the service says that it does not exist. Other failures are errors.
- [ ] `set_done` works in both directions, and also if the item already has that state.
- [ ] A wrong token leads to an understandable error.
- [ ] Titles with umlauts and emoji arrive correctly, also on Windows.
- [ ] The token is only sent to the server of the service, with HTTPS, and not to the target of a redirect.
- [ ] Nothing but the answer is written to standard output.

## Troubleshooting

| Problem | Cause |
|---|---|
| The type does not appear | Look for `plugin "NAME" is not available` in the log. Common causes: the file is not executable, its name does not start with `dstask-web-source-`, the command is not found, or the app was not restarted |
| `the plugin did not answer with a JSON object` | Something else was written to standard output, such as a debug message. Use standard error instead |
| `the plugin failed (exit status 1)` | The program crashed. Its messages are in the log |
| `the plugin did not answer in time` | It needed more than two minutes, or waits for input. Set a time limit for requests to the service |
| `invalid or repeated ID` | An item is contained twice, often because the service moved it to another page between two requests |
| `the plugin did not confirm the change` | `set_done` must answer with the new state, such as `{"done": true}` |
| Broken umlauts on Windows | Python uses another encoding for text there. Read and write bytes, as in the examples |
| All tasks were imported a second time | The name of the plugin, a key field or the IDs have changed |
