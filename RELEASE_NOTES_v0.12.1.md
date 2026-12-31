### Release Notes – v0.12.1

This release fixes forms that lost your input after an error.

- **Fixes**
  - If a task or template could not be saved, for example because of an invalid due date, the form came back empty. It now keeps everything that you entered, including tags, notes and the radio station. This applies to creating and editing.
  - A summary that consists only of spaces now shows a message in the form instead of a plain error page.

- **Update**
  - If you use the automatic start, download the new version and run it with `service install`, see the [README](https://github.com/elpatron68/dstask-ui/blob/v0.12.1/README.md#start-automatically). Your settings and tasks stay.
