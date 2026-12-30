### Release Notes – v0.1.7

This release fixes two security issues. Updating is recommended, especially if you sync tasks with others or open the UI in your everyday browser.

- **Security**
  - Task notes: raw HTML in Markdown notes was rendered unfiltered, so scripts in a note could run in the browser (stored XSS). Rendered notes are now sanitized.
  - CSRF: other websites could trigger actions such as deleting tasks or changing the sync remote. State-changing requests from other origins are now rejected with 403.
  - Task actions (`/tasks/{id}/start|stop|done|remove|log`) no longer accept GET requests.

- **Fixes**
  - macOS: binaries start on macOS 26 again. Previous builds lacked the `LC_UUID` load command.
  - Status messages keep their type and text instead of showing texts like `success/Task created`.
  - Column sorting in `/open` and `/next` applies to all tasks, not just the current page.

- **Upgrade notes**
  - Scripts must use POST for task actions. Clients that send no `Origin` header, such as curl, otherwise keep working.
  - A reverse proxy without HTTPS must forward the original `Host` header; otherwise requests from the UI are rejected with 403.
  - Unknown tags such as `<name>` in notes are no longer displayed unless written in backticks. Stored notes are not changed.
  - The macOS binaries now require macOS 12 or newer.

- **Development**
  - Releases are built with Go 1.26; Go 1.22 remains the minimum for building from source.
  - GitHub Actions updated to Node 24 versions; pull requests no longer run every workflow twice.
  - Added `AGENTS.md` and tests for flash messages, note sanitizing and CSRF protection.
