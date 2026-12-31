### Release Notes – v0.9.1

**This release fixes a security problem. Please update.**

- **Security**
  - The music proxy passed on any web page as if it were a part of the app. If you clicked a prepared link to your own dstask-web while you were logged in, code of a stranger could run there and read or change your tasks. The proxy now only passes on audio and video streams. All versions from v0.1.5.2 to v0.9.0 are affected.
  - Addresses of Git repositories that Git would read as an option or as a command are refused. Only logged in users could enter them.
  - Links could lead from the app to other sites after an action. Redirects now stay in the app.
  - Passwords and tokens in the address of a repository no longer appear in the log.
  - Radio stations no longer get the address of the page that you have open.
  - Other sites can no longer show the app in a frame, and cookies are marked as secure when the app is used with HTTPS.

- **Reporting security problems**
  - You can now report them [privately](https://github.com/elpatron68/dstask-ui/security/advisories/new) on GitHub.

- **Upgrade notes**
  - If a station does not play anymore, look for `/music/proxy refused` in the log and open an issue. The player still tries a direct connection.
  - If the address of your task repository contains a password or token, old logs of the app may contain it. Delete them, or replace the token.
