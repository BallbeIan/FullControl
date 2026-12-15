# FullControl agent

Runs on a Windows PC and answers the phone app over HTTPS.

## Build (from any OS with Go installed)

```
cd agent
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -X main.version=0.5" -o dist/fullcontrol-agent.exe .
```

## Run

`fullcontrol-agent.exe [-port 8443] [-config <folder>] [-dry-run]`

`-dry-run` logs power actions instead of doing them, so the phone app can be tried without switching anything off.

First run creates `%AppData%\FullControl\` with `token.txt`, `cert.pem` and `key.pem`, then prints the token and the
certificate SHA-256 fingerprint. Every request needs `Authorization: Bearer <token>`; the phone should also pin the
fingerprint (the certificate is self-signed).

## Endpoints

All need the token.

- `GET /ping` returns `{"ok":true}`
- `GET /info` returns PC name, OS, architecture, agent version, uptime in seconds and `capabilities` (e.g. `["power"]`),
  which the app uses to switch controls on or off
- `POST /power/<lock|sleep|restart|shutdown>` answers `{"ok":true,"action":...}` straight away and acts 0.7 s later (so the
  reply gets out before the PC goes down). `405` for a non-POST, `404` for an unknown action, `501` where unsupported
  (anything but Windows). Lock uses `LockWorkStation`, sleep uses `SetSuspendState`, restart and shutdown run
  `shutdown.exe /f /t 0` (`/f` closes apps that would otherwise block it).

## Tests

`go test ./...` covers the token requirement, every action, bad requests and the capability list, using a fake power
backend. The real Windows calls have not been run on a Windows PC yet.

## Status

Tested on Linux only (and the `-dry-run` chain from the app). The Windows build compiles but the real lock / sleep /
restart / shutdown calls have not been run on a Windows PC yet. QR pairing and running as a Windows service are not
written yet.
