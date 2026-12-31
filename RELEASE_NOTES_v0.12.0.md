### Release Notes – v0.12.0

This release starts dstask-web automatically and tells you when a new version is available.

- **Start automatically**
  - `dstask-web service install` copies the program to its usual place, starts it, and starts it whenever you log in: with systemd on Linux, the Task Scheduler on Windows (without a window) and launchd on macOS. It needs no administrator rights.
  - To update, download a new version and run it with `service install` again. `service status` shows the state, and `service uninstall` removes the automatic start. Your settings and tasks stay.
  - If `config.yaml` contains no user yet, the command takes the password from `DSTWEB_PASS` or asks for one, and saves its hash. Variables such as `DSTWEB_PASS` do not apply to the automatic start.
  - The [README](https://github.com/elpatron68/dstask-ui/blob/v0.12.0/README.md#start-automatically) describes the details.

- **Update check**
  - The app asks GitHub at the start and once a day for the latest release. The home page and "More" → "Version" show a link if there is a newer one. Nothing is downloaded or installed.
  - The request contains nothing about you, your tasks or your version. Switch it off with `updateCheck: false` in `config.yaml` or `DSTWEB_UPDATE_CHECK=false`.
  - "More" → "Version" now also shows the version of dstask-web.

- **Other changes**
  - The option `-log FILE` writes the messages of the app to a file.

- **Known limitations**
  - The automatic start on macOS has not been tested on a Mac yet. Reports are welcome.
  - The programs are not signed, so Windows and macOS may warn you when you start a downloaded version for the first time.
