# FullControl agent

Runs on a Windows PC and answers the phone app over HTTPS. Windows only (it uses Windows APIs directly).
It must run as the signed-in user, not as a service: screen capture and mouse/keyboard input only work inside the user's
session.

## Build (from any OS with Go installed)

```
cd agent
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -X main.version=0.5" -o dist/fullcontrol-agent.exe .
```

## Run

`fullcontrol-agent.exe [-port 8443] [-config <folder>] [-dry-run]`

`-dry-run` pretends: power actions, commands and mouse/keyboard input are only logged, and the screen is a moving test
pattern. The phone app can be tried without anything actually happening.

First run creates `%AppData%\FullControl\` with `token.txt`, `cert.pem` and `key.pem`, then prints the token and the
certificate SHA-256 fingerprint. Every request needs `Authorization: Bearer <token>`; the phone should also pin the
fingerprint (the certificate is self-signed).

## Endpoints

All need the token. `/info` lists what this agent can do in `capabilities` (`power`, `commands`, `screen`), which the app
uses to switch controls on or off.

- `GET /ping` returns `{"ok":true}`
- `GET /info` returns PC name, OS, architecture, agent version, uptime in seconds and `capabilities`
- `POST /power/<lock|sleep|restart|shutdown>` answers `{"ok":true,"action":...}` straight away and acts 0.7 s later (so the
  reply gets out before the PC goes down). Lock uses `LockWorkStation`, sleep `SetSuspendState`, restart and shutdown
  `shutdown.exe /f /t 0` (`/f` closes apps that would otherwise block it).
- `POST /run` with `{"command":"...","timeoutSeconds":30}` runs the command with `cmd.exe /C` in the user's home folder and
  returns `{"output","exitCode","timedOut","truncated"}`. Output (stdout and stderr together, UTF-8) is cut at 256 KB; the
  timeout is at most 300 s. A timed-out command's own child processes are not killed.
- `GET /screen?width=1280&quality=60` returns a JPEG of the primary monitor (GDI), scaled down to `width`, with the mouse
  pointer drawn in. Sees nothing of the lock screen or UAC prompts.
- `POST /input` takes one event as JSON: `{"type":"click","x":0.5,"y":0.5,"button":"left","double":false}` (x, y are
  fractions of the screen), `move`, `{"type":"scroll","dy":3}` (positive scrolls down), `{"type":"text","text":"hello"}`,
  `{"type":"key","key":"c","modifiers":["ctrl"]}` (named keys: enter, esc, backspace, tab, delete, space, arrows, home,
  end, pageup, pagedown, win, f1 to f12). Uses `SendInput`; Windows refuses input into windows running as administrator
  unless the agent is elevated too.

Errors: `401` bad token, `400` bad request, `404` unknown route or action, `405` wrong method, `501` unsupported,
`503` screen not capturable.

## Tests

Windows only, so GitHub Actions runs them on a Windows machine (`go test ./...`): the token requirement on every route,
power actions with a fake backend, the real `cmd.exe` (output, exit codes, timeout), the screen scaler, input
validation, and real smoke tests of screen capture and mouse movement. A second CI job runs the phone app's networking
tests against the built agent in `-dry-run` mode. Locally on Linux you can only type-check: `GOOS=windows go vet ./...`.

## Status

Verified on a Windows CI machine, not yet on a real desktop with a person at it: lock, sleep, restart and shutdown are not
exercised by the tests (only their plumbing is), and CI has no display scaling or multiple monitors. Only the primary
monitor is shown. QR pairing is not written yet.
