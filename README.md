# FullControl

Control your Windows PCs from your Android phone, over your local network or Tailscale.

**Status: early development (0.8).** For a Windows PC running the agent, the app can **lock, sleep, restart and shut it down**, **run
commands** and show its output, and show a **live view of the screen** you can tap to click, scroll and type on. Media
and volume is not built yet. The agent is Windows only. Install it only on PCs you own: anyone holding its token has full control of the PC.

## Install

Get the files from the [latest release](../../releases/latest):

1. **Phone:** download `FullControl-<version>.apk` on your Android phone (Android 10 or newer) and open it.
2. **Windows PC:** download `FullControl-agent-<version>.exe` and double-click it. Choose Yes to **install** it: it
   becomes a Windows service that starts when the PC boots, even before anyone signs in, and shows a **QR code**.
   In the phone app choose Add a PC, then Scan QR code: the PC is added with nothing to type. (Choose No to just run it
   once.) Windows SmartScreen may warn
   that the publisher is unknown, because the file is not code-signed: choose "More info", then "Run anyway".
   To show the QR code again or remove the agent, run the .exe again, or from an administrator terminal:
   `fullcontrol-agent.exe pair` / `status` / `uninstall`. The QR code contains the PC's secret token, so only show it to
   your own phone. The phone uses the camera only to scan it, and keeps no pictures.

Reach your PCs from anywhere by installing [Tailscale](https://tailscale.com) on the PC and the phone: it also starts
at boot, and the agent only accepts connections from your local network and Tailscale. A PC that is asleep or off
cannot be reached.

Each file has a matching `.sha256` checksum. The APK is signed with FullControl's own key (certificate SHA-256
`2ec1a2c812d25a70987ff559122de886402f0e8bbd319aefa04079431e0b057c`). If a Google Play version becomes available,
uninstall this one before installing it, because Play signs with a different key.

## Building from source

- **Android app:** copy `keystore.properties.example` to `keystore.properties` and fill it in (optional: without it the
  release build uses the debug key), then `./gradlew assembleRelease`. Needs JDK 17 and the Android SDK.
- **Windows agent:** see [agent/README.md](agent/README.md). Needs Go.

## Privacy

FullControl has no accounts, ads or analytics. The app talks only to the PCs you add, directly over your own network.
