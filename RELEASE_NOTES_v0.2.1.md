### Release Notes – v0.2.1

This release repairs the radio player and makes the task lists more compact.

- **Fixes**
  - The station entered in the "New task" form is saved. Previously it was ignored.
  - Stations saved in the edit form no longer start silent.
  - Music continues when you open another page, after a short interruption, and stops when its task is stopped, completed or removed.
  - Stations that the built-in proxy cannot fetch, such as detektor.fm, are now requested directly by the browser.
  - A station can be removed from a task by selecting "(none)".
  - New tasks no longer inherit the station of an earlier task with the same ID.
  - The entries of the navigation no longer overlap.

- **New**
  - The play button of the player plays the station of a running task, and the 🎵 in the task list plays the station of its task.
  - Saving a changed station for a running task starts it immediately.
  - Tags, projects and task titles in the lists are links.
  - An active dstask context is shown above the task lists and can be cleared there.

- **Changed behavior**
  - Task lists have fewer columns and fit on phone screens. Start/stop and done are direct buttons; the other actions are in the "…" menu.
  - Messages appear above the content, in colour.
  - Resolved tasks no longer show action buttons. They never worked, because dstask gives resolved tasks no ID.

- **Upgrade notes**
  - Stations entered in the "New task" form of earlier versions were not saved. Please enter them again.
  - If the browser requests a station directly, the station sees the browser's IP address instead of the server's.

- **Development**
  - New endpoint `GET /music/active` returns the station of a running task.
  - Release tags skip the macOS test if the same commit already passed CI on `master`.
