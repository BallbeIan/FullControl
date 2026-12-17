# FullControl

Control your Windows PCs from your Android phone, over your local network or Tailscale.

<p align="center"><img src="docs/images/icon.png" width="128" alt="FullControl icon"></p>

**FullControl** lets you control your Windows PCs from your Android phone: **lock, sleep, restart and shut them down**,
**run commands** and read their output, and open a **live view of the screen** that you can tap to click, scroll and type
on. It works over your local network or [Tailscale](https://tailscale.com), with no account and no server in between.

The Windows part is a small service that starts with the PC (even before anyone signs in), so a PC is reachable whenever it
is on and online. Every request is encrypted (TLS 1.3) and needs the PC's secret token; the phone pins the PC's certificate.
Install the agent only on PCs you own: anyone holding a PC's token has full control of that PC.

## Install

Get the files from the [latest release](../../releases/latest):

1. **Phone:** download `FullControl-<version>.apk` on your Android phone (Android 10 or newer) and open it.
2. **Windows PC (10 or 11, 64-bit):** download `FullControl-agent-Setup-<version>.exe` and run it. It installs the agent as a
   Windows service that starts when the PC boots, adds a Start menu entry **FullControl** (the app window), and opens it so you can pair a phone with a **QR code**.
3. **Pair:** in the phone app choose **Add a PC**, then **Scan QR code**. The PC is added with nothing to type. To show the
   code again later, open **FullControl** from the Start menu and go to **Pair a phone**. It contains the PC's secret token, so only show it
   to your own phone. The camera is used only for this scan, and no pictures are kept.

To update the phone app, open it and tap **Check for updates** at the bottom of the home screen (it also tells you when one is available); Android asks you to confirm the install, and the first time sends you to the setting that allows FullControl to install apps. To update the agent later, open **FullControl** from the Start menu and go to the **Updates** tab (your phone stays paired). To remove the agent, uninstall **FullControl agent** in Windows Settings, Apps. That also deletes its token, so phones that were
paired with it stop working. To reach your PCs away from home, install [Tailscale](https://tailscale.com) on the PC and the phone;
the agent accepts connections only from your local network and Tailscale. A PC that is asleep or off cannot be reached.

Each file has a matching `.sha256` checksum. The APK is signed with FullControl's own key (certificate SHA-256
`2ec1a2c812d25a70987ff559122de886402f0e8bbd319aefa04079431e0b057c`). If a Google Play version becomes available,
uninstall this one before installing it, because Play signs with a different key.

### Windows SmartScreen

Until the installer is code-signed (see [Code signing policy](#code-signing-policy)), Windows SmartScreen may say the publisher
is unknown. Choose **More info**, then **Run anyway**, and compare the file's SHA-256 with the `.sha256` file on the release.

### iPad and iPhone

Download `FullControl-<version>-unsigned.ipa` from the [latest release](https://github.com/BallbeIan/FullControl/releases/latest) and install it
with a sideloading tool such as [AltStore](https://altstore.io) or [Sideloadly](https://sideloadly.io), which sign it with your own Apple ID.
With a free Apple ID the app stops opening after 7 days and has to be installed again (a paid developer account removes that limit).
It does the same as the Android app (QR pairing, screen view, power, commands) except that it has no built-in updater: install the newer
`.ipa` over it. The source is in `ios/` (open it with `xcodegen generate`, see `ios/project.yml`). This version has been built and unit-tested
in an iPad simulator but not yet tried on a real iPad.

## Not done yet

- Real hardware testing so far is limited to Windows build machines in CI; please report problems with specific hardware
  (multiple monitors, high-DPI screens, the sign-in screen) as issues.
- Media keys and volume, and a log of remote actions on the PC.
- The agent shows the main monitor only, and cannot send input to UAC prompts.

## Code signing policy

Free code signing for the Windows installer and program is provided by [SignPath.io](https://signpath.io), with the certificate
from the [SignPath Foundation](https://signpath.org), once the project's application is approved. Until then releases are
unsigned. Signed releases are built only by the GitHub Actions workflow in this repository from a tagged commit
(`.github/workflows/release.yml`); each signing request is approved by the maintainer.

- **Maintainer, committer and approver:** quietloop (GitHub: BallbeIan).
- **Privacy:** see [docs/PRIVACY.md](docs/PRIVACY.md). FullControl sends no data to quietloop or anyone else.

## Building from source

- **Android app:** copy `keystore.properties.example` to `keystore.properties` and fill it in (optional: without it the
  release build uses the debug key), then `./gradlew assembleRelease`. Needs JDK 17 and the Android SDK.
- **Windows agent and installer:** see [agent/README.md](agent/README.md). Needs Go (and Inno Setup for the installer).

## Wake relay (waking a PC from away)

A sleeping PC can only be woken by a Wake-on-LAN packet sent on its own network, so the phone cannot do it over Tailscale. The
**wake relay** is a tiny program (Linux, amd64 or arm64) for a machine at home that is always on, such as a Proxmox host, a Raspberry Pi or a
Debian/Ubuntu container. The phone asks it over the VPN, with a secret token, and it sends the packet on the home network. It can do
nothing but send wake packets.

1. The relay machine must be on the same network as your PCs and reachable from the phone (install Tailscale on it).
2. As root on it: `curl -fsSL https://github.com/BallbeIan/FullControl/releases/latest/download/install-relay.sh | sh`
   (it checks the download's SHA-256, installs a systemd service `fullcontrol-relay` on port 9443 and shows a QR code).
   If the machine is a Proxmox host, run it on the host itself or in a container whose network is bridged to the same network as the PCs.
3. In the app: **This app > Wake relay > Scan the relay's QR code**. From then on **Wake up this PC** also asks the relay.
4. The PC itself still needs Wake-on-LAN switched on (the Windows window has "Prepare for Wake-on-LAN").

`fullcontrol-relay pair` shows the code again, `fullcontrol-relay new-token` replaces the token (then scan again). Source in `relay/`.

## Security

The phone app asks for the phone's own screen lock (PIN, pattern, password or fingerprint) before it opens, keeps the PC tokens
encrypted with a key from the Android Keystore, and hides the PC's screen and commands from screenshots and the recent-apps view. The
agent's protections are described in `agent/README.md` (Security notes). If a pairing code may have been seen by someone else, create
a new one in the FullControl window on the PC.

## Privacy

FullControl has no accounts, ads or analytics. The app talks only to the PCs you add, directly over your own network. Full policy: [docs/PRIVACY.md](docs/PRIVACY.md).

## Licence

[MIT](LICENSE), copyright quietloop. Contributions are welcome, see [CONTRIBUTING.md](CONTRIBUTING.md).
