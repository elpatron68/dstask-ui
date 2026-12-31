#!/usr/bin/env bash
# Starts dstask-web and makes it available to your own devices with "tailscale serve".
# Ctrl+C ends both. Copy this file and adapt the settings; see "HTTPS with Tailscale" in the README.
#
# On Linux, allow your user to use "tailscale serve" once:
#   sudo tailscale set --operator="$USER"
set -euo pipefail

# ---- Settings ----
BIN="${BIN:-dstask-web}"        # program, or its path such as "$HOME/bin/dstask-web"
PORT="${PORT:-8080}"            # local port of the app
HTTPS_PORT="${HTTPS_PORT:-443}" # port of the HTTPS address; another one such as 8443 if 443 is in use

# ---- Optional: environment variables of the app ----
# SECURITY: a password in this file is readable by everyone who can read the file, its
# backups and copies. Better: a user with a passwordHash in ~/.dstask-ui/config.yaml.
# If you use it anyway: chmod 700 this file, use the password nowhere else, never commit it.
# export DSTWEB_USER='alice'
# export DSTWEB_PASS='your-password'
# Or enter the password at each start, without storing it:
# read -rsp 'Password for dstask-web: ' DSTWEB_PASS; echo; export DSTWEB_PASS
#
# export DSTWEB_DSTASK_BIN="$HOME/bin/dstask"
# export DSTWEB_LOG_LEVEL='info'

# ---- Start ----
fail() { echo "$*" >&2; exit 1; }
for program in "$BIN" tailscale curl; do
  command -v "$program" >/dev/null || fail "$program was not found."
done
tailscale status >/dev/null || fail "Tailscale is not connected. Run: tailscale up"

# Only this computer can reach the app directly
"$BIN" -listen "127.0.0.1:$PORT" &
app=$!
trap 'kill "$app" 2>/dev/null || true; wait "$app" 2>/dev/null || true' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

ready=''
for _ in $(seq 60); do # a first start may download dstask
  kill -0 "$app" 2>/dev/null || fail "dstask-web did not start, see the message above."
  if curl -fs --noproxy '*' -o /dev/null "http://127.0.0.1:$PORT/healthz"; then ready=1; break; fi
  sleep 1
done
[ -n "$ready" ] || fail "dstask-web does not answer."
sleep 1 # if another program answered, the app has ended by now
kill -0 "$app" 2>/dev/null || fail "Another program uses port $PORT."

# The app cannot know that Tailscale makes it available to other devices
if curl -fs --noproxy '*' -o /dev/null -u "${DSTWEB_USER:-admin}:admin" "http://127.0.0.1:$PORT/version"; then
  fail "Refusing to serve dstask-web with the default password. Set your own first."
fi

if tailscale serve status 2>/dev/null | grep -Eq "proxy http://(127\.0\.0\.1|localhost):$PORT/?$"; then
  echo "Tailscale already serves port $PORT permanently (tailscale serve --bg):"
  tailscale serve status
  wait "$app"
else
  # Ends with this script. Never use "tailscale funnel": it opens the app to the internet
  tailscale serve --https="$HTTPS_PORT" "$PORT"
fi
