### Release Notes – v0.11.0

This release adds a help page and clearer messages.

- **Help**
  - "More" → "Help" explains tasks, filters, batch actions, context, undo, radio stations, sync, sources and the second screen. The filter of the task lists links to its section.

- **Messages**
  - After an action, the message tells what happened to which task, for example "Task completed: Buy milk" instead of "Task action applied". "Undo" names the change that it takes back.
  - Common errors are explained, for example open checkboxes in the notes, an invalid due date or a task that no longer exists.
  - Batch actions tell how many tasks were changed, and the reason if one of them failed.

- **Fixes**
  - Slashes in the title of a new task or template were removed: "TCP/IP" became "TCP IP". Existing titles are not corrected; you can edit them.
  - The page of a task that is no longer open leads back to the list instead of a plain error page.

- **Tailscale**
  - The [example script for Windows](https://github.com/elpatron68/dstask-ui/blob/v0.11.0/examples/tailscale/start.ps1) now expects the program as `%LOCALAPPDATA%\Programs\dstask-web\dstask-web.exe`. Use `-Bin PATH` for another place.
