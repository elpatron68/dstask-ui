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

A lightweight web UI to operate *[dstask](https://github.com/naggie/dstask)* from the browser. Implemented in Go, with Basic Auth, per-user repo mapping, and Windows support.
## Onboarding / Getting Started

This section walks you through installation, configuration, first launch, repo setup, and sync.

### Requirements
- Go >= 1.22
- `dstask` >= 1.2 installed (Linux/macOS via package manager; Windows e.g. `C:\tools\dstask.exe`)
- `git` installed (for the `.dstask` Git repository)

### Build
- See the Build section below. Quick start (Linux/macOS):

```bash
# from repository root
go mod tidy
mkdir -p bin
go build -o bin/dstask-web ./cmd/dstask-web
```

### Configuration (config.yaml)
- See the provided `config.yaml` for an example. Minimal setup (PATH autodetection):

```yaml
listen: "127.0.0.1:8080"
repos:
  admin: "~/.dstask"      # user -> HOME/.dstask
logging:
  level: "info"
# dstaskBin is optional; if omitted/empty, dstask is discovered via PATH
# dstaskBin: "/usr/local/bin/dstask"   # or on Windows: "C:\\tools\\dstask.exe"
# Place this file into `~/.dstask-ui/config.yaml` (Windows: `%USERPROFILE%\.dstask-ui\config.yaml`).
```
Command-line overrides: run `dstask-web -listen 127.0.0.1:3000` to force a listen address. The flag takes precedence over both `config.yaml` and the `DSTWEB_LISTEN` environment variable.

If a Git remote is configured, the app syncs in the background about two seconds after every change of tasks, templates or stations. If that fails, for example because you are offline, the next page shows a message, and the next change tries again. Set `autoSync: false` to sync only with the "Sync" button. The former setting `gitAutoSync` is no longer used.

#### Path specification and expansion rules

- **Home shortcut (`~/...`)**:
  - Linux/macOS: expanded to `$HOME/...`.
  - Windows: expanded to `%USERPROFILE%\\...` to keep configs portable across OSes.
- **Direct `.dstask` directory**:
  - If a repo path ends with `.dstask`, that directory is used directly (no extra appending).
- **Home directory path**:
  - If a repo path points to a user home (e.g., `~` or `C:\\Users\\alice`), the effective repo is `<HOME>/.dstask`.
- **Environment variables**:
  - All paths support env expansion (e.g., `$HOME`, `%USERPROFILE%`, `$APPDATA`).
- **Normalization**:
  - Paths are cleaned via platform-specific normalization.

Examples:

```yaml
repos:
  alice: "~/.dstask"              # portable; becomes %USERPROFILE%\\.dstask on Windows
  bob: "~"                        # resolves to <HOME> then <HOME>/.dstask is used
  carol: "C:\\Users\\carol\\.dstask"  # direct .dstask directory on Windows
  dave: "$HOME/.dstask"           # env var expansion on Linux/macOS
```

- Alternatively, set `DSTWEB_DSTASK_BIN` at runtime to override the `dstask` binary.
- `repos.<user>` may point to a HOME directory (then `HOME/.dstask` is used) or directly to the `.dstask` directory.
- `~` and environment variables are expanded.

### Start
```bash
export DSTWEB_USER=admin
export DSTWEB_PASS=admin
./bin/dstask-web
# Browser: http://localhost:8080/
```

Optional CLI override for the listen port:

```bash
./bin/dstask-web -listen 127.0.0.1:3000
```

Once signed in you can open **Tasks → New** to create a task and attach a radio stream:

1. Choose `music_type = radio` in the music fieldset.
2. Enter a station name and click **Search** to query the Radio Browser directory (first 20 matches are shown).
3. Pick a result to fill the URL automatically; submitting the form stores the mapping.
4. Starting the task triggers playback in the floating player (bottom-right). Volume & mute state persist per task across sessions.

### First-start behavior (setup flow)
- **dstask binary check**: The binary is taken from `config.yaml` or discovered via PATH. If it is missing or older than 1.2, the server downloads dstask v1.4.0 from the official GitHub releases, verifies its checksum and installs it to `~/.dstask-ui/bin` for its own use. Your existing installation is not changed.
  - Disable this with `dstaskAutoUpdate: false` or `DSTWEB_DSTASK_AUTOUPDATE=false`.
  - Without a suitable download (e.g. Linux on ARM64) or without network access, an outdated dstask is used with a warning in the log. If dstask is missing, the server opens the releases page and shows installation instructions (see Troubleshooting).
- **`.dstask` repo check**: For each user (per `repos`) we check whether the `.dstask` directory exists.
  - If missing: the app tries to initialize the `dstask` repository non-interactively (auto-answer "y"). This creates the local structure only; no Git remote is configured.
  - The home page shows whether a `.git` repo is present and whether a remote is configured.
- **No Git repo present** (`~/.dstask/.git` missing): the home page shows a form to clone a remote (`POST /sync/clone-remote`) into `~/.dstask`.
- **Git repo present but no remote**: the home page and `POST /sync` show a form to set `remote origin` (`POST /sync/set-remote`).
- **First sync**: an empty remote, such as a new GitHub repository without README, receives your tasks. A new local repository without tasks takes over the tasks of the remote. Otherwise the local branch is linked with the branch of the same name, or with the default branch of the remote (e.g., `main`).

### Sync
- The "Sync" button on the home page (or `POST /sync`) runs `dstask sync`.
- Radio stations are synced as well. If two computers changed stations, the app merges them; if both changed the same setting, such as the volume, the computer that syncs last wins. This only works for a sync started in the app: `dstask sync` on the command line cannot merge stations.
- Common Git hints (e.g., missing upstream) are displayed with guidance.

### Second screen
Use a phone or tablet next to your computer: `/now` shows the active tasks with their notes and the next tasks, with large buttons to start, stop and complete them. It refreshes every five seconds.

1. Start the app with your own password and a network address: `listen: ":8080"` or `-listen :8080`.
2. Open "More" → "Connect phone" and scan the QR code. It contains the address and your user name, not the password.
3. Log in once. The device stays logged in for 30 days, unless you change the password.

The connection is not encrypted, so only do this in a network that you trust, or use HTTPS as described below. Music plays on the device where you start it; the second screen does not control it.

#### HTTPS with Tailscale
With HTTPS, a phone can install the second screen as an app and keeps the display on while it is open. [Tailscale](https://tailscale.com/) is a VPN between your own devices that also provides a valid certificate. The app stays invisible to the rest of your network.

1. Install Tailscale on the computer and on the phone, and log in to the same account on both.
2. Start dstask-web with your own password (`DSTWEB_PASS` or a user in `config.yaml`), but without a network address, so that it listens on `127.0.0.1:8080`. **The app cannot detect Tailscale, so it does not refuse the default password here.**
3. Run `tailscale serve --bg 8080` on the computer. The first time, Tailscale may ask you to enable HTTPS certificates. It then prints the address, such as `https://my-pc.my-tailnet.ts.net`.
4. Open this address on the computer, log in, and choose "More" → "Connect phone". The QR code now contains the HTTPS address.
5. Scan it with the phone and log in. Then install the app: in Chrome on Android with "Install app" or "Add to home screen" in the menu, on an iPhone or iPad with "Share" → "Add to Home Screen".

`tailscale serve status` shows the current setup, and `tailscale serve reset` removes everything that Tailscale serves on this computer. Do not use `tailscale funnel`: it makes the app available to the whole internet. Note that the certificate makes the name of your computer and tailnet public in the certificate transparency logs, but not the app.

The computer must be on. If it cannot be reached, the installed app says so and reconnects by itself.

### Sources: issues and tasks of other apps
"More" → "Sources" imports open issues from **GitHub** and from **Gitea, Forgejo or Codeberg**, and tasks from **CalDAV** servers such as **OpenTodo** or **Nextcloud Tasks**. By default, only issues assigned to you are imported; you can also select repositories to import all of their issues. The app checks them every 15 minutes and after you complete a task.

1. Create an access token. The page "Sources" links to the right place:
   - GitHub: the link opens a form with the permission already filled in. A fine-grained token needs "Issues: Read and write" for your repositories; it only covers repositories of one owner. A classic token needs the scope `repo`, or `public_repo` for public repositories only.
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

Pull requests and comments are not synced, and new tasks are not created in the source. If you use several computers with a common task repository, each needs its own setup under "Sources", but issues are not imported twice. The token is stored unencrypted in `~/.dstask-ui/sources.yaml`, readable only by you, and never in the task repository. Servers must use HTTPS, except on this computer.

**Self-signed certificates:** If your computer does not trust the certificate of your own server, select "Accept a self-signed certificate" when you add the source. The app then accepts exactly this certificate, for this source only, and the preview shows its fingerprint for comparison. If the server gets another certificate, the sync stops before the token is sent, until you choose "Accept the current certificate" under "Sources". The name and the expiry date must be valid in any case. If your organization has its own certificate authority, it is better to install its root certificate in the operating system; then you do not need this option.

### Endpoints for setup/sync
- `POST /sync/clone-remote` – clone a remote repository into `~/.dstask` (new or empty directory).
- `POST /sync/set-remote` – set `remote origin` for an existing `.dstask` Git repository.
- `POST /sync` – run `dstask sync` (best-effort upstream auto-setup if needed).

### Troubleshooting
- "your name and email are not set in Git": dstask records every change with Git. Run `git config --global user.name "Your Name"` and `git config --global user.email "you@example.com"` once.
- "cannot listen on 127.0.0.1:8080": another program uses the port. Stop it, or choose another address with `-listen` or `DSTWEB_LISTEN` (e.g., `127.0.0.1:3000`).
- "refusing to listen on :8080": the app would be reachable from the network with the default password. Set `DSTWEB_PASS` or a user in `config.yaml`, or use `listen: "127.0.0.1:8080"`. Configuration files created by v0.3.0 or older contain `listen: :8080`.
- `dstask` not found:
  - Install/Download `dstask` from `https://github.com/naggie/dstask/releases`, put it in your PATH (e.g., `/usr/local/bin/dstask` or `C:\\tools\\dstask.exe`) and make it executable.
  - Or set `DSTWEB_DSTASK_BIN` to the absolute path of the binary.
- No upstream: set it manually (adjust branch as needed):

```bash
git -C "$HOME/.dstask" branch --set-upstream-to=origin/main main
```


## Features (MVP)

- Basic Auth (bcrypt or env fallback)
- Views: `next`, `open`, `active`, `paused`, `resolved`
- Taxonomy: `show-tags`, `show-projects`
- Context: show/set via `context` / `context none`
- Add tasks: `dstask add <summary +tags project: due:>`
- Actions: `start`, `stop`, `done`, `remove`, `log`, `note`
- Sync: `dstask sync`
- HTML list views via `?html=1` with action buttons
- Rich HTML tables (`?html=1`) with sortable columns, status/priority badges, tag pills, and overdue highlighting
- Recent dstask commands footer with timestamps (configurable, per-user)
- Enhanced New Task form: select existing project or enter new, pick tags or add new, date picker for due
- **Built-in stream player**: start radio streams tied to tasks, with per-task volume & mute persistence and browser playback controls
- **Automatic sync**: with a Git remote, every change is synced in the background (disable it with `autoSync: false`)
- Flash messages for success/error on actions
- Batch actions with multi-select (start/stop/done/remove/note)
- **Filters**: by tag (`+tag`, `-tag`, `+team:*`, `-*` for untagged), project, one or more priorities, due date (overdue, this/next week or month, range, no due date) and text. dstask evaluates them, so they behave as on the command line and are combined with the active context
- **Templates**: List, create, edit, and delete task templates; create tasks from templates
- **Undo**: Roll back the last action with the button in the navbar, or several changes at once on the history page
- **Quick filters**: click a tag or project in a list to filter by it; an active context is shown above the list
- **Closing notes**: Add a note when completing a task (`done + note` in the `…` menu), also for batch actions
- **Unorganised tasks**: List tasks without tags and project, regardless of the context
- **Open URLs**: Extract and display clickable URLs from task summaries and notes; automatic URL linkification in task lists

## Prerequisites

- Go >= 1.22
- `dstask` >= 1.2 installed (on Windows e.g. `C:\tools\dstask.exe`)
- Git for the `.dstask` repo

## Build

### Linux/macOS

```bash
# from repository root
go mod tidy
mkdir -p bin
go build -o bin/dstask-web ./cmd/dstask-web
```

### Windows

```powershell
# from repository root
go mod tidy
mkdir bin 2>$null
go build -o bin/dstask-web.exe ./cmd/dstask-web
```

## Run (simple, env fallback)

### Linux/macOS

```bash
export DSTWEB_USER=admin
export DSTWEB_PASS=admin
# optional: override dstask binary path if not in PATH
# export DSTWEB_DSTASK_BIN=/usr/local/bin/dstask
./bin/dstask-web
# Browser: http://localhost:8080/
```

### Windows

```powershell
$env:DSTWEB_USER='admin'
$env:DSTWEB_PASS='admin'
# optional: override dstask.exe path
# $env:DSTWEB_DSTASK_BIN='C:\tools\dstask.exe'
./bin/dstask-web.exe
# Browser: http://localhost:8080/
```

You can equally specify `.\bin	dstask-web.exe -listen 0.0.0.0:9000` on Windows.

Streams are proxied through `/music/proxy`, so browsers receive audio from the same origin and difficult referer/CORS requirements of public radio services are handled by the server. If the proxy cannot play a station, the browser requests it directly from the station. The play button offers the station of a running task.

## Configuration (`config.yaml`)

See the provided `config.yaml` for an example. Fields:

```yaml
# dstaskBin: "/usr/local/bin/dstask"      # optional; if omitted, PATH autodetection is used
listen: "127.0.0.1:8080"                  # this computer only; ":8080" for all networks
autoSync: true                             # sync after each change if there is a remote
users:                                      # optional; if empty, env fallback is used
  - username: "admin"
    passwordHash: "<bcrypt-hash>"           # bcrypt (e.g., cost 10)
repos:                                      # username -> HOME or direct .dstask
  admin: "~/.dstask"                       # or: "C:\\Users\\admin\\.dstask" on Windows
logging:
  level: "info"                             # debug | info | warn | error
ui:
  showCommandLog: true                      # show command footer by default
  commandLogMax: 200                        # ring buffer size per user
```
- Linux/macOS: if `dstask` is not in PATH, set `dstaskBin` (e.g. `/usr/local/bin/dstask`).
- You can override via env at runtime:
  - `DSTWEB_DSTASK_BIN` – absolute path to dstask
  - `DSTWEB_LISTEN` – listen address (e.g., `:8080` or `127.0.0.1:3000`)
  - `DSTWEB_LOG_LEVEL` – `debug|info|warn|error`
  - `DSTWEB_UI_SHOW_CMDLOG` – `true|false`
  - `DSTWEB_CMDLOG_MAX` – integer buffer size
- If `users` is missing/empty, `DSTWEB_USER`/`DSTWEB_PASS` are used.
- `repos` defines the workspace per user:
  - If the path is a HOME dir, `HOME/.dstask` is used.
  - If it points to `.dstask`, that directory is used directly.
- At runtime, `dstaskBin` can be overridden via `DSTWEB_DSTASK_BIN`.
- Listen address can be overridden via `DSTWEB_LISTEN` (e.g., `:8080` or `127.0.0.1:3000`).
- By default only this computer can reach the app (`127.0.0.1:8080`). To use it from other devices, set `listen: ":8080"` and your own password. With the default password `admin`, the app refuses to start on a network address.
- Automatic installation of dstask can be toggled via `dstaskAutoUpdate` or `DSTWEB_DSTASK_AUTOUPDATE` (`true|false`, default `true`).
- Automatic sync can be toggled via `autoSync` or the `DSTWEB_GIT_AUTOSYNC` environment variable (`true|false`, default `true`).
- Logging level can be overridden via `DSTWEB_LOG_LEVEL`.
- Command log UI can be overridden via `DSTWEB_UI_SHOW_CMDLOG` (true/false) and `DSTWEB_CMDLOG_MAX` (int).

### Generate a bcrypt hash

Recommended: small Go snippet (local, not part of this project):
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

```powershell
go run mkbcrypt.go
```

Place the generated hash into `config.yaml` under `passwordHash`.

## Prepare the `.dstask` repo
Initialize the Git repo in the user's `.dstask` directory. Either as configured via `repos.<user>` (if it points to `.dstask`) or under `<HOME>\.dstask`.

### Linux/macOS

```bash
# example: inside the .dstask directory
cd "$HOME/.dstask"
git init
git add .
git commit -m "init"
git remote add origin <REMOTE_URL>
git push -u origin master
```

### Windows

```powershell
# example: inside the .dstask directory
cd C:\Users\admin\.dstask
git init
git add .
git commit -m "init"
git remote add origin <REMOTE_URL>
git push -u origin master
```

If `/sync` shows “There is no tracking information for the current branch”, the upstream is missing:

```powershell
git branch --set-upstream-to=<remote>/<branch> master
# or on first push:
# git push -u origin master
```

## Endpoints

- `/` home
- `/next`, `/open`, `/active`, `/paused`, `/unorganised`, `/resolved` (plaintext)
  - HTML view: `?html=1` (e.g. `/open?html=1`)
  - Filters: `q` (tags, projects, text), `priority` (repeatable), `dueFilterType` with `dueFilterDate` and `dueFilterTo`
    - without date: `overdue`, `this-week`, `next-week`, `this-month`, `next-month`, `none`, `any`
    - with date (inclusive): `on`, `before`, `after`, `between`
    - example: `/open?html=1&priority=P0&priority=P1&dueFilterType=this-week`
- `/tags`, `/projects`
- `/context` (GET shows, POST sets or clears with `none`)
- `/tasks/new` (form), `POST /tasks` (create)
  - Template support: `?template={id}` to pre-select a template
- `POST /tasks/{id}/{action}` with action in `{start,stop,done,remove,log,note}`; field `note` is required for `note` and optional for `done`
- `GET /tasks/{id}/open` (display URLs extracted from task summary/notes)
- `POST /tasks/submit` (task action by ID)
- `POST /tasks/batch` (batch actions for selected IDs)
- `/music/proxy?url=…` (server-side audio proxy with referer passthrough)
- `/music/active` (GET station of a running task, 204 if there is none)
- `/music/tasks/{id}` (GET latest mapping, PUT updates from stream player; `{id}` is the UUID or the number of a task)
- `/templates` (GET list, POST create), `/templates/new` (form), `/templates/{id}/edit` (GET form, POST update), `POST /templates/{id}/delete`
- `/history` (latest changes with undo buttons)
- `POST /undo` (roll back the last action, or the latest `steps` changes; with `head`, only if that commit is still the latest)
- `/now` (second screen: active and next tasks; POST start, stop, done)
- `/connect` (QR code that opens the second screen on a phone)
- `/manifest.webmanifest`, `/sw.js`, `/icon-*.png`, `/apple-touch-icon.png` (installable app, without login)
- `/sources` (set up sources), `POST /sources/{id}/sync` (sync one source now)
- `/login`, `/logout` (session cookie for 30 days, as alternative to Basic Auth)
- `/version`, `/sync` (GET info, POST run)

### Command log footer

- Visible on all HTML views by default; shows last 5 dstask commands (time, context, command).
- "Show more" expands to 20; add `all=1` query to show all.
- Toggle persists via cookie: links toggle between hide/show.

## Windows specifics

- The server sets `HOME` and `USERPROFILE` based on `repos.<user>` so `dstask` can find its repo.
- Line endings are normalized (CRLF→LF) before rendering output.

## Security

- Basic Auth via bcrypt hashes or env fallback
- Whitelist of allowed `dstask` commands, no arbitrary CLI
- Timeouts: 5s for lists, 10s for mutating actions, 30s for sync
- CSRF protection: state-changing requests from other sites are rejected based on `Sec-Fetch-Site`/`Origin`. Behind a reverse proxy without HTTPS, forward the original `Host` header; otherwise the browser's `Origin` does not match and requests get a 403.

## Roadmap / Next steps

- Optional OIDC auth (e.g., Azure AD)
- Extended batch actions (add/remove tags, set priority/project/due)
- Task edit form (web variant of `modify` command)
- Projects/Tags convenience links (click project/tag to filter)
- Help page (display `usage.md` in app)

## License

MIT License. See `LICENSE`.


