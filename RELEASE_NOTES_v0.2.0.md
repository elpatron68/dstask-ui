### Release Notes – v0.2.0

This release catches up with current dstask versions and fixes several bugs in task lists and editing. It requires dstask 1.2 or newer; an outdated or missing dstask is updated automatically where possible.

- **New**
  - Filters: overdue, this/next week, this/next month, date range, with or without due date, several priorities, excluded tags (`-tag`), wildcard tags (`+team:*`, `-*` for untagged) and project names with spaces.
  - History page: shows the latest changes and undoes one or several of them.
  - Closing notes: `done + note` adds a note when completing a task, also for batch actions.
  - Unorganised list: tasks without tags and project, regardless of the active context.
  - dstask version check at startup: if dstask is missing or older than 1.2, v1.4.0 is downloaded from the official GitHub releases, verified and installed to `~/.dstask-ui/bin` for the app only.

- **Fixes**
  - Task lists no longer hide tasks when one of them contains the word "export".
  - Editing a task can change the summary and remove tags, project, due date and notes.
  - Templates: deleting works, and editing no longer creates a duplicate.
  - A context with several parts is no longer stored as a single tag.
  - Project names with spaces are no longer stored with quotes.
  - Notes such as `2` or `+tag` are no longer read as task ID or tag.
  - The page with the links of a task (`/tasks/{id}/open`) works.

- **Changed behavior**
  - dstask now evaluates the filters. "Overdue" includes tasks due today, "until" and "from" (previously "before" and "after") include the given day, and tags match exactly: use `+tea*` instead of `+tea` to find `team`.
  - Undo across a sync merge is refused with a message.
  - With `gitAutoSync`, an undo is synced as well.

- **Upgrade notes**
  - To disable the automatic installation of dstask, set `dstaskAutoUpdate: false` or `DSTWEB_DSTASK_AUTOUPDATE=false`. Your own dstask installation is never changed.
  - dstask provides no download for Linux and Windows on ARM64. Please update it there yourself, e.g. with `go install github.com/naggie/dstask/cmd/dstask@v1.4.0`.
  - Project names that were stored with quotes are corrected when you edit and save the task.

- **Development**
  - Integration tests run the real dstask binary; CI uses dstask v1.4.0.
