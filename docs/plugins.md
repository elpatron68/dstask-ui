# Plugins for sources

A plugin connects dstask-web with a service that is not built in. It is a program in any language: it reads one JSON object from standard input and writes one to standard output. [`examples/plugins/todotxt.py`](../examples/plugins/todotxt.py) is a complete example for [todo.txt](https://github.com/todotxt/todo.txt) files.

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

You can try a plugin without the app:

```bash
echo '{"protocol":1,"operation":"list","fields":{"file":"~/todo.txt"}}' | python3 examples/plugins/todotxt.py
```
