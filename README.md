# LaptopLink

Control your Arch Linux laptop from your Android phone, from anywhere, over a private
[Tailscale](https://tailscale.com) network. One app, no RDP, SSH, Syncthing or KDE Connect app needed.

> **Status:** early, personal project. 

## Features

| Feature | How it works |
| --- | --- |
| **Pairing** | QR code from the laptop, local certificate authority, mutual TLS |
| **Unlock / lock** | Fingerprint-signed approval; PAM module on the GNOME lock screen (fails closed) |
| **Files** | Browse and download allowed folders (Desktop, Documents, Downloads, Music, Pictures), upload, sensitive folders always ask, one fingerprint opens a 10-minute window |
| **Send and receive** | Phone to laptop (files, photos, links) and laptop to phone, both directions |
| **Remote screen** | Built-in VNC viewer in the app (ZRLE), tunnelled through the agent; VNC is on only while a session is open |
| **Terminal** | Shell in a pseudo-terminal through the agent (text only: no vim or htop yet) |
| **Media and sound** | Now playing with seek, system volume and mute, microphone, output and input device pickers |
| **Laptop control** | Suspend, shut down, clipboard in both directions, saved commands, notification mirror |
| **Laptop side** | Web Control Center, native GTK window, GNOME Quick Settings tile, Arch package |

## How it works

```
Phone app (Kotlin, Compose)  --gRPC over mutual TLS-->  agentd (Go, runs as your user)
        |                         Tailscale only                |-- plugins: media, audio, files, inbox,
   Keystore keys                                                |            power, remote, clipboard, ...
   fingerprint approvals                                        |-- SQLite device registry, journald audit
                                                                `-- Unix socket <-- pam_laptoplink.so (root)
```

Each phone holds two keys. The **transport key** secures the connection and works in the background.
The **approval key** lives in the Android Keystore, needs a fingerprint for every use, and signs
single-use proofs (30-second nonce) for sensitive actions: unlock, shell, remote screen,
clipboard read, sensitive folders, uploads and power.

More detail: [`docs/architecture.md`](docs/architecture.md), [`docs/pairing-protocol.md`](docs/pairing-protocol.md),
[`docs/threat-model.md`](docs/threat-model.md), [`docs/recovery-runbook.md`](docs/recovery-runbook.md).

## Requirements

- Arch Linux with GNOME (Wayland), `systemd --user`
- A Tailscale account on both devices
- Android 10+ phone with a fingerprint sensor
- Build tools: `go`, `protobuf`, `base-devel`, JDK 17 and the Android SDK (for the app)
- Runtime: `pam`, `libnotify`, `libpulse` (`pactl`), `playerctl`, `wl-clipboard`, `gnome-remote-desktop`, `python-gobject`, `gtk4`, `libadwaita`

## Install (laptop)

```bash
git clone https://github.com/<your-user>/laptoplink.git
cd laptoplink
make test                       # optional
cd deploy/arch && makepkg -fsi  # or: make package
laptoplink enable               # start the agent at login
gnome-extensions enable laptoplink@local
```

Use `-f` with `makepkg`, or it reinstalls an old package file. If pacman reports that
`/usr/lib/security/pam_laptoplink.so` already exists, install with `--overwrite` on that path.

Optional but recommended: load the firewall rules (`deploy/nftables/laptoplink.nft`) and set a
Tailscale ACL so only your phone can reach the agent port (7443).

### PAM (unlock from phone)

Edit PAM carefully. Keep a root shell open in another TTY, change one file, test with
`pamtester gdm-password $USER authenticate`, and keep a live USB for recovery.
See [`docs/recovery-runbook.md`](docs/recovery-runbook.md).

## Use

1. Open the **LaptopLink** window (`laptoplink`) or run `laptoplink web` for the browser Control Center.
2. Pair a phone: Pair tab, give it a name, choose its access, scan the QR code in the app.
3. For the remote screen run `agentctl remote setup` once.
4. Grant `shell` and `remote` only to phones that need them.

Useful commands:

```bash
agentctl pair --name "My phone"
agentctl devices list
agentctl devices revoke <id>
agentctl devices perms <id> ping,status,unlock,power,media,clipboard,notifications,files
agentctl send https://example.com   # send a link to the phone
agentctl send ./photo.jpg           # send a file to the phone
laptoplink on | off | toggle | status
journalctl --user -u laptoplink-agent   # audit log
```

## Build the Android app

```bash
make android                  # debug APK: android/app/build/outputs/apk/debug/
#./gradlew assembleDebug
# or: cd android && ./gradlew installDebug
```

To restyle the app, edit `ui/Theme.kt` and `ui/Common.kt` under
`android/app/src/main/java/dev/you/laptoplink/`. Screens are the `*Screen.kt` files; leave the `*ViewModel.kt` files alone.

## Configuration

`~/.config/laptoplink/config.toml`. A full example with comments is in
[`deploy/config.example.toml`](deploy/config.example.toml). Key sections: `[agent]`, `[unlock]`,
`[files]` (allowed and sensitive folders, approval mode, grant minutes), `[inbox]`, `[remote]`, `[ui]`.

## Repository layout

```
agent/      Go agent (agentd): gRPC services, plugins, registry, Control Center
agentctl/   Command-line tool
pam/        PAM module (C)
proto/      Protocol definitions (single source of truth)
android/    Android app (Kotlin, Compose)
deploy/     systemd unit, nftables, PAM sample, Arch PKGBUILD, desktop entry, GNOME extension, GTK window
docs/       Architecture, pairing, threat model, recovery, changelog
scripts/    Proto generation and helper scripts
```

## Security

- A phone that passes your fingerprint has your powers. Give each phone only the permissions it needs; `shell` and `remote` are off by default.
- Links sent from the phone open in your browser (`[inbox] open_links`). Only `http` and `https` links are accepted. Set it to `false` to be asked first.
- The Control Center token in `~/.local/share/laptoplink/ui.token` is readable by programs running as your user.
- Use Tailscale ACLs, disk encryption and a strong login password. Phone unlock does not replace them.
- Revoke a lost phone with `agentctl devices revoke <id>` and remove it in the Tailscale console.

Report security problems privately to the repository owner, not in a public issue.

## Roadmap

Security: laptop confirmation for new pairings, time-limited shell and remote access, lockout after
failed approvals, Control Center on a Unix socket, Keystore key attestation, certificate rotation,
systemd hardening, independent review.
Features: proximity lock, real terminal emulator, remote mouse and keyboard, Android Quick Settings
tile and widget, voice commands with a fixed set of safe actions, photo backup, clipboard sync, several laptops.

## Contributing

Issues and pull requests are welcome. Run `make test` and `gofmt -l agent agentctl` first.

## Licence

No licence has been chosen yet. Add a `LICENSE` file (for example MIT or Apache-2.0) before publishing.