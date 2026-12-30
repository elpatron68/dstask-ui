### Release Notes – v0.4.2

This release makes radio stations work when you use dstask on several computers.

- **Fixes**
  - Stations belong to the task itself instead of its number. dstask assigns the numbers separately on each computer and reuses them, so a station could belong to the wrong task.
  - Changed stations are transferred with every sync. Previously they had to wait for the next change of a task.
  - Stations changed on two computers no longer block the sync. The app merges them. If both computers changed the same setting, such as the volume, the one that syncs last wins.
  - "Undo" only reverts changes of tasks and no longer resets stations.

- **Upgrade notes**
  - Existing stations are converted automatically when you first open a task list. Stations of tasks that no longer exist are removed.
  - v0.4.1 and older do not show converted stations. If you sync several computers, update all of them, and start the new version first on the computer where the stations belong to the right tasks.

- **Known limitation**
  - Stations are only merged if you sync in the app. `dstask sync` on the command line still stops if two computers changed the same station.
