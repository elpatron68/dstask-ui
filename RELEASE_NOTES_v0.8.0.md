### Release Notes – v0.8.0

This release adds Google Tasks as a source.

- **Google Tasks**
  - "More" → "Sources" imports the open tasks of all your Google lists, with notes, due date and the name of the list as project.
  - When you complete a task, it is completed in Google Tasks about 30 seconds later. Reopening works in the same way, and changes in Google are applied to the task.
  - Google only lets registered programs read your tasks. Create your own client in Google's "personal mode" once; it is free and needs no review. The page "Sources" and the README describe the steps.
  - If the login expires or you revoke it, "Log in again" renews it.

- **Fixes**
  - The notes popup in the task lists showed links with one letter per line. It is now as wide as its content and stays inside the window.

- **Upgrade notes**
  - The Google client and the login are stored in `~/.dstask-ui/sources.yaml` on this computer only. Set up the source on every computer that should sync it; you can use the same JSON file.

- **Known limitations**
  - Google Tasks can only be set up in a browser on the computer that runs the app, not on a phone.
  - Subtasks become tasks of their own.
  - Reopening tasks, subtasks and logging in again were only tested with a simulated Google server.
