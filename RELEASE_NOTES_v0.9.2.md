### Release Notes – v0.9.2

This release updates the libraries that dstask-web uses. There are no new features.

- **Security**
  - `golang.org/x/crypto`, `golang.org/x/net` and `github.com/gomarkdown/markdown` are updated to versions without the vulnerabilities reported by Dependabot. As far as we know, none of them could be used for an attack on dstask-web.
  - [SECURITY.md](https://github.com/elpatron68/dstask-ui/blob/v0.9.2/SECURITY.md) describes how to report a vulnerability privately.

- **For developers**
  - Building from source now needs Go 1.25 or newer, before it was Go 1.22. The programs of this release do not need Go.
