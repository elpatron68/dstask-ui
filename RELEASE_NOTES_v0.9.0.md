### Release Notes – v0.9.0

This release adds plugins for further sources and makes the task lists easier to filter.

- **Plugins**
  - A plugin connects a service that is not built in. It is a program in any language that exchanges JSON with the app, and appears as a type under "More" → "Sources".
  - Put it into `~/.dstask-ui/plugins/` or enter its command under `plugins` in `config.yaml`. Plugins cannot be installed or changed in the browser.
  - [docs/plugins.md](https://github.com/elpatron68/dstask-ui/blob/v0.9.0/docs/plugins.md) describes how to write one. There is an [example](https://github.com/elpatron68/dstask-ui/blob/v0.9.0/examples/plugins/todotxt.py) in Python for todo.txt files, and a [template](https://github.com/elpatron68/dstask-ui/blob/v0.9.0/examples/plugins/webservice.py) for web services.
  - **A plugin runs with your user rights and receives the access data that you enter for it. Only install plugins that you trust.**

- **Task lists**
  - The matches appear while you type or change a filter.
  - The new filter "Source" shows the tasks of one source, or those that were not imported.

- **Radio stations**
  - The previous stations are shown side by side in the music form. The ✕ next to a name removes the station from the list; tasks with this station keep it.

- **Tailscale**
  - Example scripts for [Windows](https://github.com/elpatron68/dstask-ui/blob/v0.9.0/examples/tailscale/start.ps1) and [Linux and macOS](https://github.com/elpatron68/dstask-ui/blob/v0.9.0/examples/tailscale/start.sh) start the app together with `tailscale serve`. They refuse to serve the app with the default password.

- **Contributing**
  - [CONTRIBUTING.md](https://github.com/elpatron68/dstask-ui/blob/v0.9.0/CONTRIBUTING.md) describes how to report problems, test safely and propose changes.

- **Known limitations**
  - On Windows, a script such as the Python example needs an entry in `config.yaml`; the plugin folder only accepts `.exe` files.
  - Tags in the filter field, such as `+github`, only match when they are complete.
  - The script for Linux and macOS was only tested on Linux with a simulated Tailscale.
