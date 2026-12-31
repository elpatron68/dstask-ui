### Release Notes – v0.10.0

This release changes several tasks at once.

- **Batch edit**
  - Select tasks in a list and choose the batch action "edit…" to add or remove tags, and to set project, priority and due date of all of them. Empty fields change nothing, and `none` removes project or due date.
  - The checkbox in the table header selects all tasks of the page.
  - Existing tags and projects are suggested while you type.

- **Batch actions**
  - After a batch action you return to the list with its filter. Before, you always returned to "Open".
  - The form only shows the fields that the selected action uses.

- **Known limitations**
  - Each changed task is a separate entry in the history. The button "Undo" only takes back the last one; "More" → "History" can undo several together.
