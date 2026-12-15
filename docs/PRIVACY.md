# FullControl privacy policy

Publisher: quietloop. Last updated: 2026-12-15.

FullControl lets you control your own Windows PCs from your Android phone. It is built so that your data stays between your
phone and your PCs.

## What the app and agent do with data

- **No accounts, no servers, no analytics, no ads.** quietloop runs no server for FullControl and receives nothing from you.
  The app and the agent contain no tracking or crash-reporting code.
- **The phone app** talks only to the PCs you add, directly over your local network or Tailscale. It stores, on the phone
  only (in the app's private storage, excluded from backups): each PC's name, address, port, access token and certificate
  fingerprint, and the shortcuts you save. Removing a PC or uninstalling the app deletes them.
- **Update checks:** the phone app (when it opens, and when you tap Check for updates) and the Windows app (when it opens, and
  when you check) ask github.com which release of FullControl is the newest, and download it only when you choose to. GitHub
  sees the request the way it sees any download from a public page (your IP address); nothing about you, your PCs or your
  settings is sent.
- **Camera:** used only while you scan the agent's QR code to add a PC. Pictures are not saved or sent anywhere.
- **The Windows agent** runs on your PC and answers requests from phones that hold its token. It keeps its token, certificate and
  a log of its activity (including which commands were run) in `C:\ProgramData\FullControl`, readable only by administrators. When you use the phone app it
  sends that phone what you ask for: the PC's name and uptime, command output, and pictures of the screen. These travel
  encrypted (TLS 1.3) directly between the PC and the phone.

## Who can control a PC

Anyone holding a PC's token and able to reach it on your network or Tailscale can control that PC, in the same way you can.
The token is in the QR code the agent shows: only show it to your own phone, and uninstall the agent (which deletes the
token) if a phone is lost.

## Third parties

None receive data from FullControl, except that github.com serves the update checks and downloads described above. If you use Tailscale to reach your PCs, Tailscale's own privacy policy applies to that
connection. The app's QR scanner and the agent use open-source libraries listed in the source code; none of them send data
anywhere.

## Contact

Questions or concerns: open an issue at https://github.com/BallbeIan/FullControl/issues
