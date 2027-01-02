# AGENTS.md

Guidance for coding agents working on **dstask-web**, a Go web UI for the
[dstask](https://github.com/naggie/dstask) CLI with a per-task radio player.
See `README.md` for user documentation, `CONTRIBUTING.md` for contributors, `docs/plugins.md` for
plugins, `SECURITY.md` for reports of vulnerabilities and `RELEASE.md` for releases.

## Commands

```bash
go build -o bin/dstask-web ./cmd/dstask-web   # bin/ is git-ignored
go test ./...
go test ./internal/server -run TestFlash      # single package / test
go vet ./...
staticcheck ./...                             # enforced in CI
```

Run build, tests, vet and staticcheck before calling a change done. CI tests on
Linux, Windows and macOS (only on `master`, not for pull requests) with Go 1.26, which also builds the releases, plus Linux
with **Go 1.25**, the minimum version in `go.mod`: do not use newer language or
library features, and no dependencies that need a newer Go. `govulncheck ./...` shows whether
known vulnerabilities concern the app.

## Layout

| Path | Purpose |
|---|---|
| `cmd/dstask-web/` | Entry point: config, users, startup checks, HTTP server; command line and its help text in `usage.go` |
| `internal/server/server.go` | Base layout, all routes (`routes()`), flash, CSRF token, auto sync |
| `internal/server/csrf.go` | Cross-origin check for state-changing requests |
| `internal/server/security.go` | Security headers, `localURL` for redirects, types that the music proxy passes on |
| `internal/server/tasklist.go` | Shared handler for all task lists |
| `internal/server/actions.go` | Arguments for task actions, history page, undo |
| `internal/server/batch.go` | Actions and changes for several selected tasks |
| `internal/server/help.go` | Help page; its filter examples are tested with dstask |
| `internal/server/messages.go` | Texts of the messages after actions |
| `internal/dstask/phases.go`, `internal/server/time.go` | Time spent on tasks: calculated from the Git history of the directory `active`, never stored |
| `internal/dstask/corrections.go` | Corrections of these times: one new file each in `time/` of the task repository, never changed, so that syncs cannot conflict |
| `internal/server/drafts.go` | Input of task and template forms after an error, in memory only |
| `internal/service/`, `cmd/dstask-web/service.go` | `dstask-web service`: automatic start with systemd, launchd and the Task Scheduler. Tests must only record the commands: never register anything on the computer of the user |
| `internal/version/`, `internal/server/updatecheck.go` | Version of the app, daily check for a new release |
| `internal/server/phone.go` | CSS for phones and touch screens. Classes: `wide` is hidden on phones, `phone` is only shown there |
| `internal/server/links.go` | Links from tasks, tags and projects to the edit page and filtered lists |
| `internal/server/taskmusic.go` | Station of a task: saving from the forms, player tokens |
| `internal/server/status.go` | `/status` for monitoring. Needs no login: never add names, addresses, messages or versions |
| `internal/server/autosync.go` | Background sync after changes, reports failures once |
| `internal/server/now.go`, `connect.go`, `login.go` | Second screen for phones, QR code, login and logout (browsers get the login page, scripts Basic Auth) |
| `internal/server/pwa.go` | Manifest, icons and service worker of the second screen; files served without login |
| `internal/server/sources.go`, `sourcelogin.go` | Setup page and schedule of the sources, login on the page of a service |
| `internal/server/navigation.go` | Replaces only `#page` while music plays, so that the player survives |
| `internal/server/filter.go` | Turns the filter form into dstask operators; dstask does the filtering |
| `internal/server/render.go` (`#filterForm`), `tasklist.go` | Filter while typing: requests with `X-Live-Filter` get only `#results`, without flash, log or context |
| `internal/server/taskedit.go` | Turns edit forms into `dstask modify` operators and field changes |
| `internal/server/render.go` | Task, project and plain-text list rendering, pagination |
| `internal/server/util.go` | Parsing dstask output, filters, sorting, due dates, Markdown |
| `internal/dstask/` | Runs the `dstask` binary; Git remote/clone/upstream; startup checks |
| `internal/source/` | Sync with issue trackers and CalDAV (`forge.go`, `gitlab.go`, `google.go` with `oauth.go`, `caldav.go`, `ical.go`): providers, rules (`sync.go`), tokens and state in `~/.dstask-ui` |
| `internal/source/plugin.go` | Plugins: finds and runs external programs as sources |
| `examples/` | Example plugins (`plugins/`, covered by tests) and start scripts for Tailscale |
| `internal/config/` | `~/.dstask-ui/config.yaml`, `DSTWEB_*` overrides, path expansion |
| `internal/auth/` | Basic Auth (bcrypt), signed session cookies, username in the request context |
| `internal/music/` | Stations by task UUID in `.dstask/music-map.yaml` |
| `internal/ui/` | In-memory command log per user (footer) |

HTML, CSS and JS are Go string templates. There is no frontend build step; keep it that way.

## Conventions

- Call dstask through `Runner.Run`, always with a timeout and separate arguments,
  never through a shell. It sets `HOME`/`USERPROFILE` to select the user's repo.
- Get the user with `auth.UsernameFromRequest(r)`; never take it from request input.
- Check `Err`, `ExitCode` and `TimedOut` on every `Result`.
- After every successful change of tasks, templates or stations call `s.autoSync(username)`. Record commands
  for the footer with `s.cmdStore.Append`.
- After a POST: `s.setFlash(...)`, then redirect with `http.StatusSeeOther`.
  If a task or template form fails, use `s.formFailed(...)` instead, which keeps the input. New fields belong in `fillForm`.
- Redirect to addresses from requests only through `localURL`. Answers of other servers must never reach the
  browser as a page of this app, see `streamType`. Log addresses of repositories only with `dstask.RedactURL`.
- Start pages with `s.page(r)`, a copy of the layout for the user of the request.
- Use `html/template` escaping. Return `template.HTML` only for sanitized content.
- CSRF: `crossOriginProtection` (`csrf.go`) covers all routes, but only for unsafe
  methods. Never change state in a GET handler; check for POST/PUT/DELETE. Forms need no
  token (`/tasks/batch` still checks one additionally). Add new mutating routes to
  `TestMutatingRoutesRejectCrossOrigin`.
- Use `filepath` for paths and keep Windows working.
- Use the CSS variables of the layout (`var(--bg)`, …) for colours, never fixed values:
  they carry the dark mode.
- New logs, errors, UI text and docs are in English. Some older comments and
  messages are still German.
- Run `gofmt` on new files. Several existing files are not gofmt-clean; do not
  mix mass reformatting into functional changes.

## Pitfalls

- `dstask modify` cannot change the summary, and `dstask note` only appends. Edits of
  summary and notes go through `UpdateTaskFields`, which edits the task YAML and commits
  it with Git itself.
- dstask treats unknown commands as text filters and still exits with 0. There is no
  `delete` (use `remove`) and no `export` (list commands print JSON without a TTY).
- Free text passed to dstask can be read as ID, operator or command. Use `taskActionArgs` for
  notes; it adds a leading space that prevents this.
- `dstask undo N` fails at merge commits and can stop halfway. Use `Runner.Undo`.
- Pass each operator as its own argument and add no quotes. Attributes are only removed
  by explicit operators: `-tag`, `-project:x`, `due:none`.
- Cover new commands in `dstask_integration_test.go`, which runs the real binary.
- `internal/dstask/update.go` pins the dstask release that is installed automatically.
  When changing `updateVersion`, update the checksums and the version in `ci.yml` too.
- dstask output varies (JSON, wrapped JSON, plain text). Reuse the parsers in
  `util.go`, and extend `util_test.go` when changing them.
- Flash text also carries the `__MUSIC_START__name|url|id=…|vol=…` and
  `__MUSIC_STOP__|id=…` tokens, which the layout's JavaScript parses. Change both sides together.
- Stations belong to task UUIDs, never to task numbers: dstask reuses numbers and assigns them
  separately on each computer. Use `loadMusic` and `updateMusic`, which convert old files.
- The list of previous stations (`internal/music/stations.go`) hides entries instead of deleting them, because older versions drop the list and merges must survive that.
- dstask can only merge tasks. For the station file, Git calls this program during a sync
  (`merge-stations`, see `internal/dstask/stations.go`), so use `Runner.Sync`, never `Run(…, "sync")`.
  Commits that only contain stations are hidden in the history and not counted by `Runner.Undo`.
- Syncs run in the background of other requests. Code that writes to the task repository without
  `Runner.Run` must hold `Runner.Lock`, which is not reentrant. List new writing dstask commands in
  `changingCommands` (`internal/dstask/autosync.go`).
- The UUID of an imported task is calculated from type, server and item ID (`Config.TaskUUID`). Changing that imports
  everything twice. For CalDAV, the server is only scheme and host. Change calendar objects line by line (`todo.setDone`): other programs keep data in them. Sources write task files with `Runner.ChangeTaskFiles`, never with dstask arguments: their text is foreign.
- Never use `InsecureSkipVerify`. An accepted certificate is stored in the source (`certificate.go`), and providers get their HTTP client from `Config.client`.
- A provider must return a complete list or an error, and tests must never contact a real service.
- While music plays, pages are exchanged without a reload. Scripts inside `#page` run again each
  time: no global `let`/`const` and no listeners on `document` there.
- `renderMarkdown` sanitizes the rendered HTML with bluemonday. Keep that step last;
  the Markdown library's own `SkipHTML`/`Safelink` flags are not sufficient.
- `config.Load` creates the config file if it is missing. In tests pass a path
  below `t.TempDir()`.
- `backlog.md` and the README roadmap are partly outdated; check the code first.

## Plugins

A plugin is an external program that answers one JSON request per start (`describe`, `list`, `get`,
`set_done`). `docs/plugins.md` defines the protocol; read it before you write or change anything here.

**Writing a plugin** needs no change of the Go code:

- Start from `examples/plugins/webservice.py` (REST API) or `todotxt.py` (file), and go through the
  checklist under "Testing" in `docs/plugins.md`. Prefer a plugin to a new built-in source.
- `list` returns everything or an error, never a part. IDs never change. `set_done` may be repeated.
- Read and write UTF-8 bytes; only the answer goes to stdout. Send tokens only to the server of the
  service, not to the target of a redirect. Never put tokens into arguments, messages or logs.
- Try it with single requests on stdin first, then in the app with a throwaway home (see below).
  Do not contact a real service or complete real items unless the user has agreed.
- Plugins in `examples/` use only the standard library of Python and are tested against a local
  server or file, see `plugin_examples_test.go` and `sources_plugin_test.go`.

**Changing the interface** (`internal/source/plugin.go`):

- Commands come only from files on the computer (plugin directory, `config.yaml`), never from the web
  interface or from request input. Never download plugins or start them through a shell.
- Existing plugins must keep working: only add optional properties. Anything else needs a new
  `pluginProtocol` version that still accepts the old one.
- Output of a plugin is foreign: keep the limits for time and size, validate every property, and hide
  secret fields in messages (`withoutSecrets`). An invalid answer is an error, never an empty list.
- The name of a plugin and its `key` fields are part of `Config.Key`, and thus of the task UUIDs.
- Update `docs/plugins.md`, both examples and `plugin_test.go` together. The first Python block of the
  documentation is run by a test.

## Testing safely

Never test against the real `~/.dstask`: the app changes and commits to it, and
sync pushes to its remote. Use a throwaway home:

```bash
export PATH="$(go env GOPATH)/bin:$PATH"   # if dstask was installed with go install
T=$(mktemp -d) && git init "$T/.dstask"
HOME="$T" DSTWEB_USER=test DSTWEB_PASS=test ./bin/dstask-web -listen 127.0.0.1:18080
```

In unit tests use `httptest`, `newTestServer` and `t.TempDir()`. Tests must not
leave files in the repository or need network access.

## Commits and releases

- Prefix messages with `feat:`, `fix:`, `docs:`, `test:`, `ci:` or `refactor:`
  (details in `RELEASE.md`).
- Pushing a `v*` tag publishes a GitHub release. Never push tags unless asked.
- Never commit credentials or a personal `config.yaml`; the one in the repo is an example.
- Update `internal/server/help.go` when a feature that it explains changes.
- Update `README.md` when endpoints, configuration or environment variables change.
