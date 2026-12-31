### Release Notes – v0.6.0

This release imports issues and tasks from other services and completes them there when you complete the task.

- **Sources**
  - "More" → "Sources" connects GitHub, GitLab, Gitea, Forgejo and Codeberg, and CalDAV servers such as OpenTodo or Nextcloud. Own servers are supported.
  - Open issues assigned to you become tasks, with text, link, project and due date. You can also import all issues of selected repositories. CalDAV sources import the open tasks of all lists.
  - A preview shows what will be imported. Nothing is changed before you activate the source.
  - When you complete a task, its issue is closed about 30 seconds later. Reopening works in the same way, and changes in the source are applied to the task. You can switch off reporting back for each source.
  - Sources are checked every 15 minutes, or immediately with "Sync now".
  - Several computers that share a task repository do not import an issue twice.
  - Own servers may use a self-signed certificate if you accept it when adding the source.

- **Fixes**
  - On Windows, `~` and variables such as `%USERPROFILE%` in the `repos` setting are now replaced. Before, `~/.dstask`, as in the example configuration, led to a directory with the literal name `%USERPROFILE%`.

- **Documentation**
  - The README now describes the installation from releases, all settings and the sources.

- **Upgrade notes**
  - If you use `~` or `%NAME%` in `repos` on Windows, the app now uses the intended directory. Tasks that you created with an older version may be in a directory named `%USERPROFILE%` below the directory where you started the app.
  - Tokens and passwords of the sources are stored in `~/.dstask-ui/sources.yaml` on this computer only, not in the task repository. Set up each source on every computer that should sync it.
  - Imported tasks are part of your task repository and are synced to its remote. Keep this in mind for issues of private projects.

- **Known limitations**
  - Apart from completing and reopening, changes to tasks are not written back, and new tasks are not created in the source.
  - Importing was not tested with a real Nextcloud server.
  - Google Tasks and Microsoft To Do are not supported yet.
