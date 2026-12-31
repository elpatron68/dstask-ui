# Security Policy

## Supported versions

Only the [latest release](https://github.com/elpatron68/dstask-ui/releases/latest) gets security updates. Please update before you report a problem, and check whether it still exists.

## Reporting a vulnerability

**Please do not open a public issue.** Use the private form on GitHub instead: [Report a vulnerability](https://github.com/elpatron68/dstask-ui/security/advisories/new). Only you and the maintainers can read the report.

Helpful details are:

- the version of dstask-web, your operating system and browser
- what an attacker needs, for example a login, access to the network or a click on a link
- the steps to reproduce the problem, and what an attacker gains

Remove your own passwords, tokens and tasks from the report first.

## What happens next

dstask-web is maintained in spare time, so there are no guaranteed response times. If the problem is confirmed, it is fixed in a new release, and the release notes describe it. You are welcome to say whether you want to be named there.

## What is not a vulnerability

- [Plugins](docs/plugins.md) and the commands in `config.yaml` run with the rights of the user. Anyone who can change files in `~/.dstask-ui` controls the app.
- Without HTTPS, others in the same network can read the connection. The [README](README.md#https-with-tailscale) describes how to use HTTPS.
- Logged in users can play audio streams from addresses in the local network.
