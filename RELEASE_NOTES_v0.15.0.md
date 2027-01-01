### Release Notes – v0.15.0

This release supports the Raspberry Pi and adds a help text on the command line.

- **Raspberry Pi**
  - New download `dstask-web-linux-armv6` for systems with 32 bits. With a 64-bit system, use `dstask-web-linux-arm64`. `dpkg --print-architecture` shows `arm64` if the system has 64 bits.
  - On Linux with ARM64, the app now installs dstask by itself, too. dstask has no download for these systems, so the app uses the 32-bit version if it runs on your computer. Otherwise it shows how to build dstask.
  - Tested on a Raspberry Pi 4 with a 64-bit system. Reports about other models and 32-bit systems are welcome.

- **Command line**
  - `dstask-web help` shows all commands and options, and `dstask-web version` shows the version.
  - Unknown commands, such as a typing error in `service install`, are errors now. Before, they started the app.

- **Update**
  - If you use the automatic start, download the new version and run it with `service install`, see the [README](https://github.com/elpatron68/dstask-ui/blob/v0.15.0/README.md#start-automatically). Your settings and tasks stay.
