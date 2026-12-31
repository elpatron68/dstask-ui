# Contributing

Thank you for your interest in dstask-web. Bug reports, ideas, plugins, documentation and code are all welcome.

## Reporting problems and ideas

Open an [issue](https://github.com/elpatron68/dstask-ui/issues). For a bug, please include:

- the versions of dstask-web and dstask, your operating system and browser. "More" → "Version" shows the version of dstask
- what you did, what you expected and what happened
- the messages of the app from its terminal window

**Remove tokens, passwords, names and addresses of private servers and the texts of your tasks first.** Never attach `~/.dstask-ui/sources.yaml`: it contains your access data.

**Do not describe security problems in a public issue.** [SECURITY.md](SECURITY.md) describes how to report them privately.

## Connecting another service

Most services can be connected with a [plugin](docs/plugins.md), in any language and without changing dstask-web. You can publish it in your own repository. For a service that many people use, open an issue first to discuss whether it should be built in.

## Setup

You need Git, [Go](https://go.dev/dl/) 1.25 or newer and [dstask](https://github.com/naggie/dstask). Python 3 is optional and used for the tests of the example plugins.

```bash
git clone https://github.com/elpatron68/dstask-ui.git
cd dstask-ui
go build -o bin/dstask-web ./cmd/dstask-web   # Windows: -o bin/dstask-web.exe
```

There is no frontend build step: HTML, CSS and JavaScript are Go templates.

## Testing safely

**Never try out changes with your real tasks.** The app changes and commits to `~/.dstask`, and a sync pushes to its remote. Use a throwaway home directory:

```bash
T=$(mktemp -d) && git init "$T/.dstask"
HOME="$T" DSTWEB_USER=test DSTWEB_PASS=test ./bin/dstask-web -listen 127.0.0.1:18080
```

In PowerShell:

```powershell
$T = Join-Path $env:TEMP "dstask-test-$(Get-Random)"; git init "$T\.dstask"
$env:USERPROFILE = $T; $env:HOME = $T; $env:DSTWEB_USER = 'test'; $env:DSTWEB_PASS = 'test'
.\bin\dstask-web.exe -listen 127.0.0.1:18080
```

Use a new PowerShell window for this and close it afterwards, because the variables stay set.

The same applies to sources: completing an imported task closes the real issue. Use a test account or a test repository.

## Making a change

1. For larger changes, open an issue first, so that you do not work in vain.
2. Create a branch from `master`.
3. Add tests. They must not need network access, contact real services or leave files in the repository.
4. Run all checks:
   ```bash
   go vet ./...
   go test ./...
   go install honnef.co/go/tools/cmd/staticcheck@latest && staticcheck ./...
   ```
   Tests that need dstask are skipped if it is not installed.
5. Update the `README.md` if endpoints, settings or the behaviour change.
6. Open a pull request against `master`, and describe what changes for users and how you tested it.

CI runs the tests on Linux and Windows, and on Linux also with Go 1.25, so do not use newer features of Go. The tests on macOS only run after the merge, because computers for them are scarce. If your change concerns macOS, please test it there and say so in the pull request.

[AGENTS.md](AGENTS.md) describes the structure of the code, the conventions and known pitfalls. It is written for coding agents, but is just as useful for people.

### Commit messages

Write them in English, with a prefix: `feat:`, `fix:`, `docs:`, `test:`, `ci:` or `refactor:`. Example: `fix: keep the sort order while filtering`. [RELEASE.md](RELEASE.md) describes how releases are made.

### Language

User interface, messages, documentation and new comments are in English. Some older comments are still German.

### AI tools

You may use them. You are responsible for what you submit: read it, understand it and test it.

## License

Your contribution is published under the [MIT License](LICENSE) of this project.
