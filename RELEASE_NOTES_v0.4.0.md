### Release Notes – v0.4.0

This release makes the default settings safer and explains errors at the first start.

- **Important: changed defaults**
  - The app listens on `127.0.0.1:8080` by default and is only available on your own computer. Previously it listened on all networks.
  - On a network address, the app refuses to start while someone could log in with the default password `admin`.

- **Upgrade notes**
  - Configuration files created by v0.3.0 or older contain `listen: :8080`. If you have not set your own password, the app no longer starts with them. Change one of the two in `~/.dstask-ui/config.yaml` (Windows: `%USERPROFILE%\.dstask-ui\config.yaml`):
    - For use on this computer only: `listen: 127.0.0.1:8080`
    - For use in your network: keep `listen: :8080` and add a user with your own password, or set `DSTWEB_USER` and `DSTWEB_PASS`.

- **Fixes**
  - The app no longer starts if another program uses the port. On Windows and macOS it started without an error, but the browser reached the other program.
  - If Git does not know your name and email, dstask cannot save changes. The app now says so and shows the commands that fix it, instead of only "Task action failed". It also warns at startup.
  - If dstask creates a task but cannot record the change, the radio station of the task is still saved, and the app says what happened.
  - Error messages are shown on all forms. Previously, the form for new tasks stayed empty without a message if creating the task failed.
