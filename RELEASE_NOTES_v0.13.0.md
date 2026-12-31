### Release Notes – v0.13.0

This release lets you log out.

- **Log out**
  - "More" → "Log out" ends your login in this browser and stops the radio. Other browsers and devices stay logged in.
  - The second screen now always shows its button "Log out".

- **Login page**
  - Browsers now show the login page of the app instead of their own password dialog, and you stay logged in for 30 days. After the update, you may have to log in once.
  - Scripts such as `curl -u` can still use Basic Auth.

- **Update**
  - If you use the automatic start, download the new version and run it with `service install`, see the [README](https://github.com/elpatron68/dstask-ui/blob/v0.13.0/README.md#start-automatically). Your settings and tasks stay.
