# FullControl

Control your Windows PCs from your Android phone, over your local network or Tailscale.

**Status: early development (0.5).** The app stores your PCs, shows whether each is online, and can **lock, sleep, restart and
shut down** a Windows PC through the agent. Media and volume, commands and screen view have screens but only work on the
built-in **demo PCs** for now (add them from the home screen to look around). Install the agent only on PCs you own: it
lets anyone holding its token switch the PC off.

## Install

Get the files from the [latest release](../../releases/latest):

1. **Phone:** download `FullControl-<version>.apk` on your Android phone (Android 10 or newer) and open it.
2. **Windows PC:** download `FullControl-agent-<version>.exe` and run it. It prints a token and a certificate
   fingerprint, which the app will use to pair with it. Windows SmartScreen may warn that the publisher is unknown,
   because the file is not code-signed: choose "More info", then "Run anyway".

Each file has a matching `.sha256` checksum. The APK is signed with FullControl's own key (certificate SHA-256
`2ec1a2c812d25a70987ff559122de886402f0e8bbd319aefa04079431e0b057c`). If a Google Play version becomes available,
uninstall this one before installing it, because Play signs with a different key.

## Building from source

- **Android app:** copy `keystore.properties.example` to `keystore.properties` and fill it in (optional: without it the
  release build uses the debug key), then `./gradlew assembleRelease`. Needs JDK 17 and the Android SDK.
- **Windows agent:** see [agent/README.md](agent/README.md). Needs Go.

## Privacy

FullControl has no accounts, ads or analytics. The app talks only to the PCs you add, directly over your own network.
