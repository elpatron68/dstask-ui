# dstask-web + 🎵 

## A lean Web UI for dstask plus radio stream player per task

[![Build](https://github.com/elpatron68/dstask-ui/actions/workflows/ci.yml/badge.svg)](https://github.com/elpatron68/dstask-ui/actions/workflows/ci.yml)
[![CodeQL](https://github.com/elpatron68/dstask-ui/actions/workflows/codeql-analysis.yml/badge.svg)](https://github.com/elpatron68/dstask-ui/actions/workflows/codeql-analysis.yml)
[![Staticcheck](https://github.com/elpatron68/dstask-ui/actions/workflows/staticcheck.yml/badge.svg)](https://github.com/elpatron68/dstask-ui/actions/workflows/staticcheck.yml)
[![Codecov](https://codecov.io/gh/elpatron68/dstask-ui/branch/master/graph/badge.svg)](https://codecov.io/gh/elpatron68/dstask-ui)
![Go Version](https://img.shields.io/github/go-mod/go-version/elpatron68/dstask-ui)
![License](https://img.shields.io/github/license/elpatron68/dstask-ui)
![Release](https://img.shields.io/github/v/release/elpatron68/dstask-ui)
![Downloads](https://img.shields.io/github/downloads/elpatron68/dstask-ui/total)
![Last commit](https://img.shields.io/github/last-commit/elpatron68/dstask-ui)
![Issues](https://img.shields.io/github/issues/elpatron68/dstask-ui) ![PRs](https://img.shields.io/github/issues-pr/elpatron68/dstask-ui)
![Made with Go](https://img.shields.io/badge/Made%20with-Go-00ADD8?logo=go&logoColor=white)

A lightweight web UI to operate *[dstask](https://github.com/naggie/dstask)* from the browser. It is a single program for Linux, macOS and Windows, can show your tasks on a phone, and imports issues and tasks from other services.

**Contents:** [Getting started](#getting-started) · [Features](#features) · [Radio stations](#radio-stations) · [Sync](#sync) · [Second screen](#second-screen) · [Sources](#sources-issues-and-tasks-of-other-apps) · [Configuration](#configuration) · [Troubleshooting](#troubleshooting) · [Build from source](#build-from-source) · [Endpoints](#endpoints) · [Security](#security)

## Getting started

### Requirements
- `git`, with your name and email address configured (see [Troubleshooting](#troubleshooting))
- `dstask` 1.2 or newer. If it is missing or too old, the app downloads a suitable version for its own use on most systems, see below.

### Install
Download the program for your system from the [latest release](https://github.com/elpatron68/dstask-ui/releases/latest):

| System | File |
|---|---|
| Windows | `dstask-web-windows-amd64.exe`, or `dstask-web-windows-arm64.exe` for ARM |
| macOS | `dstask-web-darwin-arm64` (Apple silicon) or `dstask-web-darwin-amd64` (Intel) |
| Linux | `dstask-web-linux-amd64` or `dstask-web-linux-arm64` |
| Raspberry Pi | `dstask-web-linux-arm64` if `dpkg --print-architecture` shows `arm64`, otherwise `dstask-web-linux-armv6` |

The programs are not signed. On Linux and macOS, make the file executable with `chmod +x`. If macOS refuses to start it, run `xattr -d com.apple.quarantine` with the file name once. You can also [build it from source](#build-from-source).

### Start
Choose your own password and start the program; the user name is `admin` unless you set `DSTWEB_USER`.

```bash
# Linux/macOS
export DSTWEB_PASS='your-password'
./dstask-web-linux-amd64
```

```powershell
# Windows
$env:DSTWEB_PASS = 'your-password'
.\dstask-web-windows-amd64.exe
```

Then open <http://localhost:8080/> and log in. Without `DSTWEB_PASS`, the password is `admin`, and only this computer can reach the app. Use `-listen 127.0.0.1:3000` for another port; `dstask-web help` shows all commands and options. To save password and settings permanently, see [Configuration](#configuration). The app can also [start automatically](#start-automatically).

### Start automatically
Run the downloaded program once with `service install`, for example:

```bash
./dstask-web-linux-amd64 service install          # Linux, macOS
```

```powershell
.\dstask-web-windows-amd64.exe service install    # Windows
```

This copies the program to the usual place for programs of a single user, starts it, and starts it again whenever you log in. It needs no administrator rights and changes nothing in your tasks and settings.

| System | Program | Started by | Messages |
|---|---|---|---|
| Linux | `~/.local/bin/dstask-web` | systemd (`~/.config/systemd/user/dstask-web.service`) | `journalctl --user -u dstask-web` |
| Windows | `%LOCALAPPDATA%\Programs\dstask-web\dstask-web.exe` | Task Scheduler (`dstask-web`), without a window | `dstask-web.log` in the same directory |
| macOS | `~/.local/bin/dstask-web` | launchd (`~/Library/LaunchAgents/io.github.elpatron68.dstask-web.plist`) | `~/Library/Logs/dstask-web.log` |

- **Password:** if `config.yaml` contains no user yet, the command takes the password from `DSTWEB_PASS` or asks for one, and saves its hash there. After that, the app no longer uses `DSTWEB_USER` and `DSTWEB_PASS`.
- **Settings:** use `config.yaml`, see [Configuration](#configuration). Variables from your terminal do not apply here.
- **Update:** download the new version and run it with `service install` again. This ends the old version, replaces it and starts the new one. The notice about a new version contains the link and the command for your computer.
- **State:** `service status`
- **Remove:** `service uninstall`. The program, your settings and your tasks stay.
- **Address already in use:** end a dstask-web that still runs in a terminal first.
- **Linux:** to start the app with the computer, even if you are not logged in, run `loginctl enable-linger` once. The sync can then only use an SSH key without a passphrase.
- **macOS:** this follows the documentation of launchd, but **has not been tested on a Mac yet**. If macOS refuses to start the downloaded program, see [Install](#install). Reports are welcome.

The app runs as your user and not as a service of the whole system, because it needs your tasks, your Git settings and your access to the Git remote.

### First-start behavior (setup flow)
- **dstask binary check**: The binary is taken from `config.yaml` or discovered via PATH. If it is missing or older than 1.2, the app downloads dstask v1.4.0 from the official GitHub releases, verifies its checksum and installs it to `~/.dstask-ui/bin` for its own use. Your existing installation is not changed.
  - Disable this with `dstaskAutoUpdate: false` or `DSTWEB_DSTASK_AUTOUPDATE=false`.
  - There is no dstask for Linux on ARM64. The app installs the 32-bit version instead, which runs on a Raspberry Pi, but not on every ARM64 computer.
  - Without a suitable download (such as Windows on ARM64) or without network access, an outdated dstask is used with a warning in the log. If dstask is missing, the server opens the releases page and shows installation instructions (see Troubleshooting).
- **`.dstask` repo check**: For each user (per `repos`) we check whether the `.dstask` directory exists.
  - If missing: the app tries to initialize the `dstask` repository non-interactively (auto-answer "y"). This creates the local structure only; no Git remote is configured.
  - The home page shows whether a `.git` repo is present and whether a remote is configured.
- **No Git repo present** (`~/.dstask/.git` missing): the home page shows a form to clone a remote (`POST /sync/clone-remote`) into `~/.dstask`.
- **Git repo present but no remote**: the home page and `POST /sync` show a form to set `remote origin` (`POST /sync/set-remote`).
- **First sync**: an empty remote, such as a new GitHub repository without README, receives your tasks. A new local repository without tasks takes over the tasks of the remote. Otherwise the local branch is linked with the branch of the same name, or with the default branch of the remote (e.g., `main`).

## Features

- **Task lists**: next, open, active, paused, resolved and unorganised tasks, with sortable columns, priorities, tags and highlighted overdue tasks
- **Pages**: select below a list how many tasks a page shows (25 to 500). Each browser remembers its own selection
- **Actions**: start, stop, complete (also with a closing note), add notes and remove, for one or several tasks at once
- **Batch edit**: add and remove tags, and set project, priority and due date of all selected tasks
- **Create and edit**: summary, project, tags, priority, due date and notes (Markdown). A new task can be started at once, without searching for it in the list
- **Filters**: by tag (`+tag`, `-tag`, `+team:*`, `-*` for untagged), project, one or more priorities, due date (overdue, this/next week or month, range, no due date) and text. dstask evaluates them, so they behave as on the command line and are combined with the active context. You can also select a tag from a menu. The list shows the matches while you type. With [sources](#sources-issues-and-tasks-of-other-apps), you can also filter by source. Click a tag or project in a list to filter by it
- **Context**: show, set and clear it; an active context is shown above the lists
- **Templates**: create, edit and delete templates, and create tasks from them
- **Undo**: roll back the last action with the button in the navigation, or several changes at once on the history page
- **Time**: how long your tasks were active, calculated from the history of dstask, with sums for tasks, projects and days, and a CSV download. Times can be corrected if you forgot to stop a task. Corrections are small files in the directory `time` of the task repository, and are synced
- **Links**: addresses in summaries and notes are clickable; "Open URLs" lists all of a task
- **[Radio stations](#radio-stations)**: a station for each task, which starts and stops with it
- **[Sync](#sync)** with a Git remote after every change, including the stations
- **[Second screen](#second-screen)**: active and next tasks on a phone or tablet, which can install it as an app
- **[Sources](#sources-issues-and-tasks-of-other-apps)**: import issues from GitHub, GitLab, Gitea, Forgejo and Codeberg, and tasks from Google Tasks and CalDAV servers such as OpenTodo or Nextcloud. [Plugins](docs/plugins.md) connect further services
- **Several users**, each with their own task repository if you [configure](#configuration) it
- **Phones**: all pages adapt to small screens. Lists show a card for each task, "Filters" opens the menus next to the filter field, and "More" contains the remaining pages
- **Help**: "More" → "Help" explains filters, batch actions and the other features in the app
- **Starts by itself** when you log in, if you [install it](#start-automatically) as a service
- **Update check**: the home page tells you when a new version is available, see [Configuration](#configuration)
- **Command log**: the footer shows the latest dstask commands
- Dark mode, following the setting of your system

## Radio stations
A task can have a radio station that plays while the task is active.

1. Open "+ New task" or the edit page of a task, and open "Music (radio station)".
2. Under "Previous stations", select a station that you have used before. Or enter a name and click "Search". The search uses the public directory [Radio Browser](https://www.radio-browser.info/). Select a result, or enter the address of a stream yourself.
3. Start the task: the player appears at the bottom right. Volume and mute are remembered for each task.

"Remove station from task" removes it when you save. The station stays in the list of previous stations until you click the ✕ next to its name.

The browser gets the stream through the app (`/music/proxy`), because many stations do not allow a direct connection. If that does not work, it tries a direct connection. The play button offers the station of the active task.

## Sync
- If a Git remote is configured, the app syncs in the background about two seconds after every change of tasks, templates or stations. If that fails, for example because you are offline, the next page shows a message, and the next change tries again. Set `autoSync: false` to sync only with the button.
- The "Sync" button on the home page runs `dstask sync` immediately.
- Radio stations are synced as well. If two computers changed stations, the app merges them; if both changed the same setting, such as the volume, the computer that syncs last wins. This only works for a sync started in the app: `dstask sync` on the command line cannot merge stations.
- Common Git hints (e.g., missing upstream) are displayed with guidance.

## Second screen
Use a phone or tablet next to your computer: `/now` shows the active tasks with their notes and the next tasks, with large buttons to start, stop and complete them. It refreshes every five seconds.

1. Start the app with your own password and a network address: `listen: ":8080"` or `-listen :8080`.
2. Open "More" → "Connect phone" and scan the QR code. It contains the address and your user name, not the password.
3. Log in once. The device stays logged in for 30 days, unless you change the password.

The connection is not encrypted, so only do this in a network that you trust, or use HTTPS as described below. Music plays on the device where you start it; the second screen does not control it.

### HTTPS with Tailscale
With HTTPS, a phone can install the second screen as an app and keeps the display on while it is open. [Tailscale](https://tailscale.com/) is a VPN between your own devices that also provides a valid certificate. The app stays invisible to the rest of your network.

1. Install Tailscale on the computer and on the phone, and log in to the same account on both.
2. Start dstask-web with your own password (`DSTWEB_PASS` or a user in `config.yaml`), but without a network address, so that it listens on `127.0.0.1:8080`. **The app cannot detect Tailscale, so it does not refuse the default password here.**
3. Run `tailscale serve --bg 8080` on the computer. The first time, Tailscale may ask you to enable HTTPS certificates. It then prints the address, such as `https://my-pc.my-tailnet.ts.net`.
4. Open this address on the computer, log in, and choose "More" → "Connect phone". The QR code now contains the HTTPS address.
5. Scan it with the phone and log in. Then install the app: in Chrome on Android with "Install app" or "Add to home screen" in the menu, on an iPhone or iPad with "Share" → "Add to Home Screen".

`tailscale serve status` shows the current setup, and `tailscale serve reset` removes everything that Tailscale serves on this computer. Do not use `tailscale funnel`: it makes the app available to the whole internet. Note that the certificate makes the name of your computer and tailnet public in the certificate transparency logs, but not the app.

Instead of steps 2 and 3, you can use an example script that starts the app and `tailscale serve` together and ends both with Ctrl+C: [`start.sh`](examples/tailscale/start.sh) for Linux and macOS, [`start.ps1`](examples/tailscale/start.ps1) for Windows. Copy it and adapt the settings at the top. It refuses to serve the app with the default password, and does not change a permanent setup made with `--bg`.

```bash
BIN=~/.local/bin/dstask-web ./start.sh
```

```powershell
powershell -ExecutionPolicy Bypass -File .\start.ps1
```

`start.ps1` expects the program as `%LOCALAPPDATA%\Programs\dstask-web\dstask-web.exe`, the usual place for programs of a single user. Use `-Bin PATH` if it is somewhere else.

The scripts can also set environment variables of the app. **A password in a script is stored in plain text: everyone who can read the file or a copy of it can log in.** Prefer a `passwordHash` in `config.yaml`, or let the script ask for the password at each start; both scripts contain a line for this.

The computer must be on. If it cannot be reached, the installed app says so and reconnects by itself.

## Sources: issues and tasks of other apps
"More" → "Sources" imports open issues from **GitHub**, **GitLab** and **Gitea, Forgejo or Codeberg**, and tasks from **Google Tasks** and **CalDAV** servers such as **OpenTodo** or **Nextcloud Tasks**. By default, only issues assigned to you are imported; you can also select repositories to import all of their issues. The app checks them every 15 minutes and after you complete a task. If a server cannot be reached, it tries again after a minute.

1. Create an access token. The page "Sources" links to the right place:
   - GitHub: the link opens a form with the permission already filled in. A fine-grained token needs "Issues: Read and write" for your repositories; it only covers repositories of one owner. A classic token needs the scope `repo`, or `public_repo` for public repositories only.
   - GitLab: the link opens a form with the scope `api` already filled in. If you do not want to close issues from here, `read_api` is sufficient.
   - Gitea, Forgejo, Codeberg: "Settings" → "Applications", with read access to repositories and write access to issues.
   - OpenTodo: the owner switches on CalDAV under "Settings" → "Integrations" → "Calendars" → "CalDAV apps". Create an app password there; the user name is your email address. You can restrict the password to some of your lists.
   - Nextcloud: "Settings" → "Security" → "Create new app password".
2. Enter it under "Sources". You see a preview first; nothing is changed before you confirm it, and the source is not active until then.

What is synced:
- Title, due date, link and text of an issue become a task with the name of the repository as project and a tag such as `github`. Later, only title and due date follow the issue, until you change them in dstask. Notes, tags, project and priority are yours.
- If an issue is closed or reopened, so is its task.
- **If you complete a task, its issue is closed about 30 seconds later, visible to everybody who can see the issue.** Until then you can undo it. You can switch this off for each source.
- If you remove a task, the issue stays as it is and is not imported again.

Tasks from CalDAV work the same way, with the name of their list as project and the tag `caldav`. All task lists of the account are imported. Repeating tasks and tasks of read-only lists follow the source, but completing them here changes nothing there. A completed repeating task is reopened as soon as the source shows its next date. Priorities, tags, reminders and subtask relations are not imported, and they are kept in the source.

**Other services:** [plugins](docs/plugins.md) connect further services. A plugin is a program that you install yourself. It runs with your user rights and receives the access data that you enter for it, so only install plugins that you trust. To write your own, follow the [guide](docs/plugins.md#your-first-plugin); there is an [example](examples/plugins/todotxt.py) for todo.txt files and a [template](examples/plugins/webservice.py) for web services.

**Google Tasks** needs a client of your own, because Google only lets registered programs read your tasks. This is free and has to be done once:

1. Open [Google Cloud: personal mode](https://console.cloud.google.com/auth/overview/personal) with the Google account that contains your tasks. Create a new project, select "Desktop app", accept the terms and download the JSON file. This is only possible once.
2. Enable the [Google Tasks API](https://console.cloud.google.com/apis/library/tasks.googleapis.com) for the same project.
3. Under "Sources", select the type "Google Tasks" and the JSON file, and log in to Google. This only works in a browser on the computer that runs the app, at `http://localhost:8080`.

The tasks of all lists are imported, with the name of the list as project and the tag `google`. Subtasks become tasks of their own. A client in personal mode only works for the account that created it. If you did not use the source for six months or revoked the access in your Google account, choose "Log in again". You can use the same JSON file on several computers; keep it as safe as a password.

Pull requests and comments are not synced, and new tasks are not created in the source. If you use several computers with a common task repository, each needs its own setup under "Sources", but issues are not imported twice. Tokens and the Google client are stored unencrypted in `~/.dstask-ui/sources.yaml`, readable only by you, and never in the task repository. Servers must use HTTPS, except on this computer.

**Self-signed certificates:** If your computer does not trust the certificate of your own server, select "Accept a self-signed certificate" when you add the source. The app then accepts exactly this certificate, for this source only, and the preview shows its fingerprint for comparison. If the server gets another certificate, the sync stops before the token is sent, until you choose "Accept the current certificate" under "Sources". The name and the expiry date must be valid in any case. If your organization has its own certificate authority, it is better to install its root certificate in the operating system; then you do not need this option.

## Configuration
The settings are in `~/.dstask-ui/config.yaml` (Windows: `%USERPROFILE%\.dstask-ui\config.yaml`). The app creates the file at the first start. All fields are optional:

```yaml
listen: "127.0.0.1:8080"        # this computer only; ":8080" for all networks
autoSync: true                  # sync after each change if there is a remote
dstaskAutoUpdate: true          # install a suitable dstask if it is missing or too old
updateCheck: true               # look for a new version once a day
timeWarnHours: 10               # mark longer times of tasks, in case you forgot "stop"; 0 = off
# dstaskBin: "/usr/local/bin/dstask"   # default: search in PATH
users:                          # if empty, DSTWEB_USER and DSTWEB_PASS are used
  - username: "alice"
    passwordHash: "<bcrypt-hash>"
repos:                          # task repository of each user, default: ~/.dstask
  alice: "~/.dstask"
logging:
  level: "info"                 # debug | info | warn | error
# plugins:                      # further sources, see docs/plugins.md
#   todotxt: ["python3", "~/plugins/todotxt.py"]
ui:
  showCommandLog: true          # show the command footer
  commandLogMax: 200            # number of commands to keep per user
```

Environment variables have priority over the file, and `-listen` has priority over both:

| Variable | Meaning |
|---|---|
| `DSTWEB_USER`, `DSTWEB_PASS` | login if `users` is empty (default `admin`/`admin`) |
| `DSTWEB_LISTEN` | `listen` |
| `DSTWEB_DSTASK_BIN` | `dstaskBin` |
| `DSTWEB_DSTASK_AUTOUPDATE` | `dstaskAutoUpdate` (`true` or `false`) |
| `DSTWEB_UPDATE_CHECK` | `updateCheck` (`true` or `false`) |
| `DSTWEB_TIME_WARN_HOURS` | `timeWarnHours` |
| `DSTWEB_GIT_AUTOSYNC` | `autoSync` (`true` or `false`) |
| `DSTWEB_LOG_LEVEL` | `logging.level` |
| `DSTWEB_UI_SHOW_CMDLOG`, `DSTWEB_CMDLOG_MAX` | `ui.showCommandLog`, `ui.commandLogMax` |

To use the app from other devices, set `listen: ":8080"` and your own password. With the default password, the app refuses to start on a network address.

With several users, enter a repository for each of them. Users without an entry share the `~/.dstask` of the account that runs the app.

**Update check:** the app asks GitHub at the start and once a day for the latest release. It sends nothing about you or your tasks, not even your version; GitHub sees your IP address. Nothing is downloaded or installed: the home page and "More" → "Version" only show a link. Switch it off with `updateCheck: false`.

**Paths in `repos`** may lead to a `.dstask` directory or to the directory that contains it. `~` is your home directory, and environment variables such as `$HOME` are replaced, on Windows also `%USERPROFILE%`. In double quotes, YAML needs two backslashes: `"C:\\Users\\alice\\.dstask"`.

**Other files in `~/.dstask-ui`:** `sources.yaml` contains the tokens and passwords of your sources, `sources-state.json` their latest state, `session.key` keeps devices logged in, `bin` contains dstask if the app has installed it, and `plugins` your [plugins](docs/plugins.md). Do not share this directory. Radio stations are in the task repository (`.dstask/music-map.yaml`).

### Generate a bcrypt hash

With `htpasswd` (part of Apache; package `apache2-utils` on Debian and Ubuntu), enter the password when asked and use the part after the colon:

```bash
htpasswd -nBC 10 alice
```

Or with Go: save this as `mkbcrypt.go` in a directory with a Go module that has `golang.org/x/crypto`, such as a copy of this repository, and run `go run mkbcrypt.go`.

```go
package main
import (
    "fmt"
    "golang.org/x/crypto/bcrypt"
)
func main(){
    h,_ := bcrypt.GenerateFromPassword([]byte("your-password"), bcrypt.DefaultCost)
    fmt.Println(string(h))
}
```

Place the generated hash into `config.yaml` under `passwordHash`.

## Troubleshooting
- "your name and email are not set in Git": dstask records every change with Git. Run `git config --global user.name "Your Name"` and `git config --global user.email "you@example.com"` once.
- "cannot listen on 127.0.0.1:8080": another program uses the port. Stop it, or choose another address with `-listen` or `DSTWEB_LISTEN` (e.g., `127.0.0.1:3000`).
- "refusing to listen on :8080": the app would be reachable from the network with the default password. Set `DSTWEB_PASS` or a user in `config.yaml`, or use `listen: "127.0.0.1:8080"`. Configuration files created by v0.3.0 or older contain `listen: :8080`.
- "this computer does not trust the certificate of the server": see [Sources](#sources-issues-and-tasks-of-other-apps).
- `dstask` not found:
  - Install/Download `dstask` from `https://github.com/naggie/dstask/releases`, put it in your PATH (e.g., `/usr/local/bin/dstask` or `C:\\tools\\dstask.exe`) and make it executable.
  - Or set `DSTWEB_DSTASK_BIN` to the absolute path of the binary.
- "There is no tracking information for the current branch": the app sets the upstream itself if it can. Otherwise set it manually (adjust the branch as needed):

```bash
git -C "$HOME/.dstask" branch --set-upstream-to=origin/main main
```

## Build from source
You need Go 1.25 or newer.

```bash
# in the directory of the repository; on Windows: -o bin/dstask-web.exe
go build -o bin/dstask-web ./cmd/dstask-web
```

## Monitoring

`/status` shows without login whether the app works, for programs such as Uptime Kuma:

```json
{"status":"ok","checks":{"dstask":"ok","tasks":"ok","sync":"ok","sources":"ok"},"checked":"2027-01-01T12:00:00Z"}
```

| `status` | HTTP status | Meaning |
|---|---|---|
| `ok` | 200 | everything works |
| `degraded` | 200 | the latest sync with the Git remote (`sync`) or with a [source](#sources-issues-and-tasks-of-other-apps) (`sources`) failed; your tasks can still be used |
| `error` | 503 | dstask cannot be started (`dstask`), or a task repository cannot be read (`tasks`) |

Each check is `ok`, `failed` or `off`. The answer contains no names, addresses or error messages; those are in the log. It is at most 15 seconds old.

## Endpoints

- `/` home
- `/help` help page
- `/healthz` (answers `ok` while the app is running, without login)
- `/status` (state of the app as JSON, without login; see [Monitoring](#monitoring))
- `/next`, `/open`, `/active`, `/paused`, `/unorganised`, `/resolved` (plaintext)
  - HTML view: `?html=1` (e.g. `/open?html=1`)
  - Filters: `q` (tags, projects, text), `tag` (name of a tag, or `-*` for untagged tasks), `priority` (repeatable), `dueFilterType` with `dueFilterDate` and `dueFilterTo`, `source` (ID of a source, or `none` for tasks that were not imported)
    - pages: `page`, and `per_page` (1 to 500), which overrides the selection in the browser
    - without date: `overdue`, `this-week`, `next-week`, `this-month`, `next-month`, `none`, `any`
    - with date (inclusive): `on`, `before`, `after`, `between`
    - example: `/open?html=1&priority=P0&priority=P1&dueFilterType=this-week`
- `/tags`, `/projects`
- `/context` (GET shows, POST sets or clears with `none`)
- `/tasks/new` (form), `POST /tasks` (create)
  - Template support: `?template={id}` to pre-select a template
- `/tasks/{id}/edit` (GET form, POST update), `POST /tasks/modify` (change a task with dstask operators)
- `POST /tasks/{id}/{action}` with action in `{start,stop,done,remove,log,note}`; field `note` is required for `note` and optional for `done`
- `GET /tasks/{id}/open` (display URLs extracted from task summary/notes)
- `POST /tasks/submit` (task action by ID)
- `POST /tasks/batch` (apply `action` to the tasks `ids`: `start`, `stop`, `done`, `remove`, `note`, or `edit` with `addTags`, `removeTags`, `project`, `priority` and `due`; `none` removes project or due date)
- `/music/proxy?url=…` (server-side audio proxy with referer passthrough)
- `/music/search?q=…` (search for stations)
- `/music/map` (stations of all tasks)
- `POST /music/stations/forget` (remove the station with the address `url` from the list of previous stations)
- `/music/active` (GET station of a running task, 204 if there is none)
- `/music/tasks/{id}` (GET latest mapping, PUT updates from stream player; `{id}` is the UUID or the number of a task)
- `/templates` (GET list, POST create), `/templates/new` (form), `/templates/{id}/edit` (GET form, POST update), `POST /templates/{id}/delete`
- `/history` (latest changes with undo buttons)
- `POST /undo` (roll back the last action, or the latest `steps` changes; with `head`, only if that commit is still the latest)
- `/time` (how long tasks were active; `range=today|week|month|custom`, `from` and `to` as dates, `format=csv`), `/time/{uuid}/{start}` (GET form, POST correction of a time)
- `/now` (second screen: active and next tasks; POST start, stop, done)
- `/connect` (QR code that opens the second screen on a phone)
- `/manifest.webmanifest`, `/sw.js`, `/icon-*.png`, `/apple-touch-icon.png` (installable app, without login)
- `/sources` (GET list, POST add a source), `/sources/{id}/preview` (what an import would change), `POST /sources/{id}/{action}` with action in `{confirm,sync,pause,resume,close,token,login,fields,certificate,remove}`
- `/login`, `POST /logout` (session cookie for 30 days; scripts can use Basic Auth instead)
- `/sync` (GET info, POST run), `POST /sync/clone-remote` (clone a remote repository into a new or empty `.dstask`), `POST /sync/set-remote` (set `origin` of an existing repository)
- `/version`

### Command log footer

- Visible on all HTML views by default; shows last 5 dstask commands (time, context, command).
- "Show more" expands to 20; add `all=1` query to show all.
- Toggle persists via cookie: links toggle between hide/show.

## Windows specifics

- The server sets `HOME` and `USERPROFILE` based on `repos.<user>` so `dstask` can find its repo.
- Line endings are normalized (CRLF→LF) before rendering output.

## Security

- Login with a user name and a password (stored as bcrypt hash). A browser stays logged in for 30 days with a signed cookie; "More" → "Log out" ends this in that browser, not on other devices. Scripts such as `curl -u` can use Basic Auth
- By default only this computer can reach the app. The connection is not encrypted; for other devices use [HTTPS](#https-with-tailscale) or a network that you trust
- dstask is started without a shell, and text that you enter is not interpreted as a command
- [Plugins](docs/plugins.md) run with your user rights. They can only be set up with files on the computer, never in the browser
- The music proxy only passes on audio and video streams, never web pages
- Report security problems privately, see [SECURITY.md](SECURITY.md)
- Imported text is treated as foreign content, and HTML is sanitized before it is shown
- Timeouts: 5s for lists, 10s for mutating actions, 30s for sync
- CSRF protection: state-changing requests from other sites are rejected based on `Sec-Fetch-Site`/`Origin`. Behind a reverse proxy without HTTPS, forward the original `Host` header; otherwise the browser's `Origin` does not match and requests get a 403.

## Roadmap / Next steps

- Optional OIDC auth (e.g., Azure AD)

## Contributing

Bug reports, ideas, plugins and code are welcome. [CONTRIBUTING.md](CONTRIBUTING.md) describes how to report problems, test without touching your real tasks and propose changes.

## License

MIT License. See `LICENSE`.


