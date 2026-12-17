# FullControl agent

Runs on a Windows PC and answers the phone app over HTTPS. Windows only (it uses Windows APIs directly).
Installed, it is a Windows **service** that starts at boot (as SYSTEM, so status, power and commands work before anyone
signs in). Screen, mouse, keyboard and locking need a desktop, which a service does not have, so the service keeps a
**helper** (a second copy of the same .exe, `fullcontrol-agent.exe helper`) running inside the active console session. It
moves to the sign-in/lock screen desktop when that is in front. The helper listens only on 127.0.0.1 and answers only
requests carrying a secret the service generates at start and keeps in a folder only administrators can read.

## Build (from any OS with Go installed)

```
cd agent
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H=windowsgui -X main.version=1.5" -o dist/fullcontrol-agent.exe .
```

## Installer (what users get)

`agent/installer/fullcontrol.iss` (Inno Setup) packages the program as `FullControl-agent-Setup-<version>.exe`: installs to
`C:\Program Files\FullControl`, runs `fullcontrol-agent.exe install -quiet` (service, firewall rule, token), adds Start menu
entries (**FullControl**, uninstall), lists the app in Windows Settings > Apps, and offers to show the pairing QR
code at the end. Uninstalling runs `uninstall -purge -quiet`. Running the installer again over an installed copy updates it and
keeps the token, so phones stay paired. The program carries the icon, publisher and version (made by `go-winres` from
`agent/winres/`, run before `go build`); the release workflow builds, signs (SignPath, when configured) and publishes it.
Build by hand on Windows: `go install github.com/tc-hib/go-winres@latest`, `go-winres make --product-version=1.0 --file-version=1.0`,
build the exe into `dist\fullcontrol-agent.exe`, then `iscc /DAppVersion=1.0 agent\installer\fullcontrol.iss`.

## Install as a service (without the installer)

Double-click the .exe and choose Yes, or from an administrator terminal:

- `fullcontrol-agent.exe install [-port 8443] [-quiet]` copies itself to `C:\Program Files\FullControl`, creates the token and
  certificate in `C:\ProgramData\FullControl` (SYSTEM and administrators only), adds a firewall rule that allows only the
  local subnet and Tailscale (100.64.0.0/10, fd7a:115c:a1e0::/48), registers the `FullControlAgent` service (automatic
  start, restarts itself after a crash) and starts it. Running it again updates in place and keeps the pairing.
- `fullcontrol-agent.exe status` (or `pair`) shows whether it is running and the pairing QR code. Double-clicked it opens a
  window with the QR code; in a terminal it draws the code with block characters and also prints the details to type by hand
  and and nothing else. The code holds the addresses (local and Tailscale), port, token and certificate
  fingerprint; because the phone reads the fingerprint straight off the PC's screen it needs no manual comparison.
- `fullcontrol-agent.exe uninstall [-purge]` removes the service, firewall rule and program (`-purge` also deletes the
  token and certificate).

CI runs this whole cycle on a Windows runner and checks that commands run as SYSTEM and the screen comes back through
the helper. Not yet tried: the lock/sign-in screen, fast user switching, and multiple monitors.

## The app window

Opening **FullControl** (Start menu, or double-clicking the program) shows a window with three tabs: **This PC** (is the agent
running, version, port, addresses, set up or uninstall, open the log), **Pair a phone** (the QR code) and **Updates** (looks when
it opens, installs on a click). It asks Windows for administrator permission when it opens, because the token it needs for the
QR code is readable only by administrators. The window is a Microsoft Edge WebView2 view (part of Windows 10 and 11) showing a
page served by the program itself on a random local port: only reachable from this PC, with a secret in the address, and with
the Host and Origin headers checked (`gui.go`, `gui_test.go`). Without WebView2 it falls back to an Edge app window. The old
terminal commands (`install`, `uninstall`, `status`, `pair`, `update`) still work.

## Speed test

`GET /speedtest?kb=256` returns that many KB of incompressible data. The app's **Speed** readout times five `/ping`s and one
such download and shows delay and plain Mbit/s next to the stream's pictures/s. The agent log's `screen stream ended` line
also reports how long handing each picture to the network took. Together they tell a slow network from a slow stream.

## Updating

`fullcontrol-agent.exe update` (Start menu: **Check for FullControl updates**) asks github.com which release is the newest
non-pre-release (where `.../releases/latest` redirects), and if it is newer than this agent asks "Install it now?". On yes it
asks for administrator permission, downloads `FullControl-agent-Setup-<version>.exe` and its `.sha256` from that release over
HTTPS, checks the checksum, and runs the installer detached with a progress window; the installer stops the service, replaces
the program, starts it again, and keeps the token so paired phones stay paired. `-check` only reports; `-yes` skips the question.
Safety: only this repository's releases, HTTPS only (redirects to non-HTTPS are refused), size limits, checksum must match, a
person confirms. The checksum is published next to the installer, so it catches a bad download but not a tampered release: once
this installation is code-signed, an update that is not validly signed is refused (`update_windows.go`). CI runs the whole
cycle against the real releases (install 1.0, update to the latest, check version and token).

## Run in the foreground

`fullcontrol-agent.exe [-port 8443] [-config <folder>] [-dry-run] [-pairing-png <file>]`

`-dry-run` pretends: power actions, commands and mouse/keyboard input are only logged, and the screen is a moving test
pattern. The phone app can be tried without anything actually happening.

First run creates `%AppData%\FullControl\` with `token.txt`, `cert.pem` and `key.pem`, then prints the token and the
certificate SHA-256 fingerprint. Every request needs `Authorization: Bearer <token>`; the phone should also pin the
fingerprint (the certificate is self-signed).

## Endpoints

All need the token. `/info` lists what this agent can do in `capabilities` (`power`, `commands`, `screen`), which the app
uses to switch controls on or off.

- `GET /ping` returns `{"ok":true}`
- `GET /info` returns PC name, OS, architecture, agent version, uptime in seconds, `capabilities` and `macs` (the hardware addresses of its connected network cards, for Wake-on-LAN) and `addresses` (its IPv4 addresses now; the apps keep them, and if a PC stops answering at its saved address they try these, its name, and finally search the home network for the PC by its certificate fingerprint)
- `POST /power/<lock|sleep|restart|shutdown>` answers `{"ok":true,"action":...}` straight away and acts 0.7 s later (so the
  reply gets out before the PC goes down). Lock uses `LockWorkStation`, sleep `SetSuspendState`, restart and shutdown
  `shutdown.exe /f /t 0` (`/f` closes apps that would otherwise block it).
- `POST /run` with `{"command":"...","shell":"powershell","timeoutSeconds":30}` runs the command with PowerShell (`"shell":"cmd"`, the default when left out, uses `cmd.exe /C`; agents 1.26 and newer list `powershell` in `capabilities`) in the user's home folder and
  returns `{"output","exitCode","timedOut","truncated"}`. Output (stdout and stderr together, UTF-8) is cut at 256 KB; the
  timeout is at most 300 s. A timed-out command's own child processes are not killed.
- `GET /screen?width=1280&quality=60` returns one JPEG of the primary monitor, scaled down to `width` (never up), with the
  mouse pointer drawn in. Seen from the sign-in/lock screen too when the service's helper runs as SYSTEM.
- `GET /screen/stream?width=1280&quality=60&fps=30` is the live view: one connection, pictures one after another, each a
  4-byte big-endian length then that many bytes of JPEG. The PC keeps capturing while the last picture is sent and drops
  pictures the phone is too slow for, so what arrives is the newest; a picture identical to the last is not resent (except one
  every 2 seconds as a keep-alive). The scaling is a multi-core integer box filter (`scale.go`), about 9 ms for a 4K screen. At
  the end of a stream the log (`agent.log`) shows pictures a second and the capture and encode time per picture. With `ack=1` the phone acknowledges pictures (`POST /screen/ack?id=<X-Stream-Id header>&n=<received>`) and the PC keeps at most
  `window` (default 3) unacknowledged: without that, a link slower than the stream makes pictures queue up in buffers and the
  phone shows the screen seconds late (measured: 80 pictures behind without acks, 3 with). The PC also adapts to the link: it times each
  picture from being sent to being acknowledged, and if that is over 300 ms it makes the following ones smaller and rougher
  (width and JPEG quality, down to about half the width and quality 22), growing them back when it is under 120 ms
  (test: a 2.4 Mbit/s link gave pictures averaging 1.4 s old at full size, 0.3 s adapted). Shrinking is off unless a client asks for `adapt=1` (the phone app does not: quality stays as chosen), `window=N`
  sets how many pictures may be unacknowledged (default 8; in addition no more than about 48 KB may be unacknowledged, so a big picture is the only one in flight and the phone never shows a screen that is already old). Older apps
  (1.0) ask for `/screen` one picture at a time; app 1.1 falls back to that for agents without `/screen/stream`.
- `POST /input` takes one event as JSON: `{"type":"click","x":0.5,"y":0.5,"button":"left","double":false}` (x, y are
  fractions of the screen), `move`, `down` and `up` (a mouse button pressed and let go, with `button`: that is a drag; a button left down is let go after 20 s), `{"type":"scroll","dy":3}` (positive scrolls down), `{"type":"text","text":"hello"}`,
  `{"type":"key","key":"c","modifiers":["ctrl"]}` (named keys: enter, esc, backspace, tab, delete, space, arrows, home,
  end, pageup, pagedown, win, f1 to f12). Uses `SendInput`; Windows refuses input into windows running as administrator
  unless the agent is elevated too. Two left clicks within 0.7 s and about 3% of the screen of each other land on exactly the same spot, so two taps on a phone count as a double click.
- `GET /clipboard` returns `{"text":"...","truncated":false}`, the text on the PC's clipboard (`""` if it holds no text; cut at 1 MB), and `POST /clipboard` with `{"text":"..."}` puts text there (`413` over 1 MB). Text only. Line endings are converted (`\n` on the phone side, `\r\n` on Windows). The text is never written to the log, only its length. In service mode the signed-in desktop's helper answers, like the screen. Agent 1.28 and newer (`"clipboard"` in `capabilities`).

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

## Wake-on-LAN

The phone and iPad apps can switch on a PC that is asleep or off: the agent reports its network cards' hardware (MAC) addresses in
`/info` while it is running, the app keeps them, and when the PC is offline its screen shows **Wake up this PC**, which broadcasts a
"magic packet" on the local network (UDP, ports 9 and 7). It only reaches PCs on the same network as the phone (not through Tailscale,
which doesn't carry broadcasts). The PC has to be set up for it:

- Windows: the FullControl window has **Prepare for Wake-on-LAN** (or run `fullcontrol-agent wake-setup` as administrator). It turns
  Fast Startup off and switches on "Wake on Magic Packet" for each connected network card.
- The PC's BIOS/UEFI must have "Wake on LAN" (or "Power on by PCI-E") switched on, which no program can do. A wired connection is
  needed; Wi-Fi rarely wakes a PC.

## Security notes

The agent runs as SYSTEM, so a token holder can run anything on the PC (that is what the app is for). What protects it:

- **Token and pinned certificate.** Every route needs the 256-bit token; the phone only talks to the certificate it was paired with.
  Pairing is by the QR code shown at the PC. Anyone who gets the token (a photo of the QR code, say) controls the PC: keep it private.
  If someone else may have seen the code, use **Create a new code** in the FullControl window (Pair a phone) or run
  `fullcontrol-agent rotate-token` as administrator: the token is replaced and the service restarts, so the old token stops
  working at once and every phone has to scan the new code.
- **The settings folder** (`C:\ProgramData\FullControl`, with the token and key) is created with permissions for SYSTEM and
  Administrators only. If it already exists and isn't owned by one of those (an ordinary user made it first) or is a link, it is
  replaced, with its contents, before anything is put in it. The same check runs every time the service starts.
- **Paths come from Windows**, not from environment variables: Program Files, ProgramData and the System32 tools (`icacls`,
  `powershell`, ...) are never looked up through settings a normal program of the user could change.
- **Updates** are downloaded into that locked folder, checked against the release's checksum and, once the installed program is
  code-signed, only accepted if signed by the same publisher.
- **Commands** run at most 4 at a time; one that runs out of time takes everything it started with it. The log only records
  what kind of command ran (its first word and length), never the whole command, which may hold a password.
- **The screen helper** that runs in the user's session has SYSTEM's identity but none of its privileges (restricted token).
- **Limits for strangers:** at most 128 connections, small headers, idle and handshake timeouts, no log lines for failed handshakes,
  and a log file capped at 1 MB (the older half is `agent.log.1`).
- Test-only settings (`FULLCONTROL_UPDATE_BASE`, `FULLCONTROL_GUI_URLFILE`) exist only in builds made with `-tags testhooks`.
