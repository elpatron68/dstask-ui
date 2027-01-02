### Release Notes – v0.16.0

This release improves the app on phones, makes long task lists easier to use, and adds a status page for monitoring.

- **Phones and tablets**
  - Task lists show a card for each task, with large buttons. Project and tags are visible now, too.
  - The navigation takes less space: some pages moved to "More" on phones, and "Filters" opens the filter menus.
  - Buttons, fields and links are larger on touch screens, and all pages fit on the screen.
  - The layout on computers stays as it is.

- **New tasks**
  - "Create and start" creates a task and marks it as active at once, including its radio station.
  - After "Create", the message offers to start or open the new task, so you do not have to search for it in the list.

- **Task lists**
  - New filter by tag: a menu next to the filter field shows your tags and "(no tags)". It can be combined with the other filters.
  - Select below a list how many tasks a page shows (25 to 500). Each browser remembers its own selection.

- **Monitoring**
  - `/status` shows without login whether the app works, for programs such as Uptime Kuma. It reports dstask, the tasks, the sync and the sources, but no names, addresses or error messages. See the [README](https://github.com/elpatron68/dstask-ui/blob/v0.16.0/README.md#monitoring).

- **Update**
  - If you use the automatic start, download the new version and run it with `service install`, see the [README](https://github.com/elpatron68/dstask-ui/blob/v0.16.0/README.md#start-automatically). Your settings and tasks stay.
