### Release Notes – v0.3.0

This release tidies the navigation, extends the form for new tasks and adds a dark mode.

- **New**
  - Dark mode: the app follows the setting of your system or browser.
  - New tasks can have a priority and notes. Notes are added to those of a selected template.
  - The station search also starts with Enter, and choosing a result or entering a stream URL sets the type to `radio`. Previously the search did nothing until the type was selected.

- **Changed behavior**
  - Unorganised, Templates, Context, History and Version are in the new "More" menu of the navigation. "New task" is highlighted as a button.
  - The page "Actions" is gone, because the task lists offer the same actions for each task. Its address `/tasks/action` leads to the open tasks.
  - The music fields of the task forms are collapsed unless the task has a station.
  - The player is only visible if there is a station to play. Its buttons show whether music is playing and whether it is muted.

- **Upgrade notes**
  - Scripts that use `POST /tasks/submit` continue to work.
