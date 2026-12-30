### Release Notes – v0.4.1

This release keeps the music playing while you change pages and repairs the first sync.

- **Fixes**
  - The radio station no longer pauses when you open another page, save a form or start another task with the same station. Reloading the page in the browser (F5) still interrupts it for a moment.
  - The first sync works with a new, empty remote repository, for example on GitHub. Previously it failed with "There is no tracking information for the current branch". The app now commits tasks that were not recorded yet and pushes them.
  - On another computer without tasks, the first sync takes over the tasks of the remote repository.
  - If the remote repository cannot be reached, or was not created from your tasks, the app says so.

- **Upgrade notes**
  - Create the remote repository without a README, or the first sync of existing tasks fails.
  - When upgrading from v0.3.0 or older, please read the upgrade notes of v0.4.0 first: the app may refuse to start with your existing configuration.

- **Known limitation**
  - Stations are stored by task number, and dstask assigns these numbers separately on each computer. If you sync several computers, a station can belong to the wrong task on another one.
