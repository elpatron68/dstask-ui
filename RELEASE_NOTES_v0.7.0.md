### Release Notes – v0.7.0

This release makes it easier to choose a radio station for a task.

- **Radio stations**
  - The forms for new and existing tasks offer all stations that you have used before under "Previous stations". Selecting one fills in name and address.
  - "Remove from this list" removes a station from the selection. Tasks with this station keep it.
  - The field "Type" is gone: a task has a station if there is an address. "Remove station from task" removes it when you save.

- **Upgrade notes**
  - The list is part of the task repository and is synced. v0.6.0 and older drop it when they change stations, so update the app on all your computers.
  - Scripts that send the edit form: `music_type` is ignored, and an empty `music_url` removes the station. Without `music_url`, the station does not change.

- **Known limitations**
  - A station that was replaced on a task before this update is only listed if another task still has it.
