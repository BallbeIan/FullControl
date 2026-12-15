# Contributing to FullControl

Bug reports and pull requests are welcome. Open an [issue](../../issues) for bugs; for larger changes please open one first
to talk it through.

## Layout

- `app/`: the Android app (Kotlin, Jetpack Compose). `./gradlew lint testDebugUnitTest assembleDebug` (JDK 17, Android SDK).
- `agent/`: the Windows agent and service (Go, standard library plus a few small modules). It only builds for Windows:
  `cd agent && GOOS=windows go vet ./...`. Its tests run on a Windows machine, which is what `.github/workflows/build.yml` does.
- `agent/installer/`: the Inno Setup script for the Windows installer.
- `tools/make-icons.py`: draws the icon and writes every copy of it.

## Before you open a pull request

- Keep the change focused, and add or update a test where there is one to add.
- CI must pass: it builds the app, runs the agent's tests on Windows (including installing the agent as a real service),
  and drives the agent with the app's networking code.
- Security matters here: the agent can control a PC. Anything touching authentication, the certificate pinning, the firewall
  rule or what the service runs needs extra care and a clear explanation in the pull request.
- Report security problems privately through GitHub's "Report a vulnerability" on the Security tab, not as a public issue.

By contributing you agree your work is released under the MIT licence (see `LICENSE`).
