# FullControl agent

Runs on a Windows PC and answers the phone app over HTTPS.

## Build (from any OS with Go installed)

```
cd agent
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o dist/fullcontrol-agent.exe .
```

## Run

`fullcontrol-agent.exe [-port 8443] [-config <folder>]`

First run creates `%AppData%\FullControl\` with `token.txt`, `cert.pem` and `key.pem`, then prints the token and the
certificate SHA-256 fingerprint. Every request needs `Authorization: Bearer <token>`; the phone should also pin the
fingerprint (the certificate is self-signed).

## Endpoints

- `GET /ping` returns `{"ok":true}`
- `GET /info` returns PC name, OS, architecture, agent version and uptime in seconds

## Status

Tested on Linux only (all behaviour except uptime, which is Windows-only and returns -1 elsewhere). The Windows build
compiles but has not been run on a Windows PC yet. QR pairing, running as a Windows service and the power actions are
not written yet.
