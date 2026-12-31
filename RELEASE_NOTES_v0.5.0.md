### Release Notes – v0.5.0

This release turns your phone or tablet into a second screen and syncs every change automatically.

- **Second screen**
  - The new page `/now` shows the active tasks with their notes and the next tasks, with large buttons to start, stop and complete them. It refreshes every five seconds.
  - "More" → "Connect phone" shows a QR code that opens the page on your phone. The code contains the address and your user name, not the password.
  - Devices log in on a new login page and stay logged in for 30 days, unless you change the password. The login on the computer has not changed.
  - With HTTPS, phones can install the second screen as an app. The README describes how to do this with Tailscale.

- **Automatic sync**
  - If a remote repository is configured, every change of tasks, templates and stations is synced in the background about two seconds later.
  - If a sync fails, for example because you are offline, the next page says so. Your changes are kept and synced with the next change.
  - Changes made during a sync no longer fail.

- **Upgrade notes**
  - **Installations with a remote repository now sync automatically.** To sync only with the "Sync" button, set `autoSync: false` in `~/.dstask-ui/config.yaml`.
  - The former setting `gitAutoSync` is no longer used. Earlier versions wrote `gitAutoSync: false` to every new configuration file.
  - To use the second screen, the app needs your own password and must be reachable from the phone, either on a network address (`listen: ":8080"`) or through a VPN such as Tailscale.

- **Known limitations**
  - Changes made on other computers arrive with your next change or the "Sync" button.
  - The second screen does not control music. It plays on the device where you started it.
  - Without HTTPS, the connection between phone and computer is not encrypted. Only use it in a network that you trust.
