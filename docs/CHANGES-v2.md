# v2 changes

## What is new
1. **More folders.** Default allowed folders: Desktop, Documents, Downloads, Music, Pictures, Sync. `~/Documents/Private`, `.ssh`, `.gnupg`, `.config` stay protected.
2. **Fingerprint rule for files** (`[files] approval`): `"locked"` (default) asks for a fingerprint only while the laptop screen is locked, `"always"` asks every time, `"never"` never (sensitive folders and uploads always ask).
3. **Unlock from the phone.** New Unlock button in Controls (fingerprint required). Runs `loginctl unlock-session`.
4. **Clipboard read** from the laptop now needs a fingerprint.
5. **Send links and files both ways.**
   - Phone to laptop: Share menu, "Send to laptop". Links open in the laptop browser (`[inbox] open_links`). Files go to `~/Downloads/LaptopLink` (fingerprint per file).
   - Laptop to phone: `agentctl send https://example.com` or `agentctl send ./photo.jpg`. The phone gets a notification; files are saved to Downloads/LaptopLink.
6. **App lock.** The app asks for fingerprint or screen lock on open and after 2 minutes in the background. Screenshots are blocked.

## After updating
- Your `~/.config/laptoplink/config.toml` is NOT changed by an update. Copy the new `[files]` and `[inbox]` sections from `deploy/config.example.toml`.
- Rebuild and restart the agent (`make agent`, install, `systemctl --user restart laptoplink-agent`), then rebuild the app. No re-pairing needed.
- A device needs `files` for the inbox and `unlock` plus `power` for the Unlock button (the defaults include them).

## Remote screen and terminal inside the app (replaces the external RDP/SSH launchers)
- **Screen:** the app shows the laptop desktop itself (a built-in VNC viewer). The data travels through the agent's paired, fingerprint-protected channel, so no VNC port needs to be reachable. Drag = move cursor, tap = click, long-press = right click, double-tap = double click, plus buttons for scroll, drag, Ctrl/Alt/Super, arrows and a typing box.
- **Terminal:** a real shell on the laptop in a pseudo-terminal, also through the agent (no sshd, no SSH keys). It runs with TERM=dumb: commands and output work, full-screen programs (vim, htop) do not.
- Both need your fingerprint each time you open them.

### One-time setup on the laptop (logged in to GNOME)
```bash
agentctl remote setup      # enables GNOME's VNC server, sets a random password, saves it for the agent
agentctl remote status
sudo nft -f deploy/nftables/laptoplink.nft    # now also guards port 5900 (Tailscale and loopback only)
agentctl devices list
agentctl devices perms <ID> ping,status,unlock,power,media,clipboard,notifications,files,remote,shell
```
`remote` is for the screen, `shell` for the terminal. Neither is granted by default. Leave out `shell` if you do not want a terminal on the phone.

Notes: the VNC password is stored in `~/.local/share/laptoplink/vnc.pass` (mode 0600). `grdctl` briefly shows it in the process list on your laptop. If `agentctl remote setup` reports a keyring error, unlock your keyring (log in normally) and run it again.

## Faster screen and VNC only when needed
- The viewer now asks the server for **ZRLE** compression (zlib tiles), usually many times smaller than raw pixels.
- The agent turns the VNC server **on only while the phone has the screen open** and off again when it closes (`[remote] manage_vnc = true`, default). It is also switched off whenever the agent starts or stops. `agentctl remote setup` now leaves it off.
- If it is still slow, check the Tailscale path: `tailscale status` should say `direct`, not `relay`. A relayed connection is much slower.

## v3: media and sound, Control Center, Arch package, new app layout

### Install as a real Arch application (no more running from source)
```bash
cd deploy/arch && makepkg -si      # or: make package
laptoplink enable                  # starts the agent at login
gnome-extensions enable laptoplink@local   # Quick Settings toggle (log out/in once if GNOME does not see it yet)
```
This installs the agent, `agentctl`, the PAM module, a "LaptopLink" launcher entry and icon, and the GNOME extension. The extension is untested on real GNOME; if it misbehaves, everything still works from the Control Center and `agentctl`.

### Control Center (on the laptop)
Open "LaptopLink" from the app menu, the Quick Settings tile, or http://127.0.0.1:7444 (loopback only, token protected). From there you can: see and revoke phones, edit each phone's permissions, create a pairing QR code, set which folders are allowed/sensitive, the file approval policy, the unlock switch, and send or receive files with the phone. Config edits are saved to `config.toml` (the old file is kept as `config.toml.bak`; comments are not preserved).

### Media and sound
New **Media** tab: now playing with seek, system volume and mute, microphone volume and mute, and pickers for the output (speakers/headphones) and input device. It uses `pactl` (PipeWire's pulse layer) and `playerctl`. The old slider only moved the player's own volume, which is why it felt broken.

### Files without a fingerprint every time
After one fingerprint the phone can browse allowed folders for `files.approval_minutes` (default 10). Sensitive folders and uploads still ask. Set `approval = "never"` to skip it entirely, or `"always"` for the old behavior. Sending files from the phone no longer asks (`inbox.require_approval = false`).

### New app layout
Bottom tabs: Home (status, lock/unlock, send files or links to the laptop), Media, Files, Remote, More (controls, settings). Material You colors on Android 12+.

### Updating
Merge the new `[ui]`, `[files]` and `[inbox]` keys from `deploy/config.example.toml` into your config, rebuild the app, and re-run `makepkg -si`. No re-pairing needed.

### Native window instead of the browser (v3.1)
`laptoplink` (and the app-menu icon) now opens a native GTK4/libadwaita window: phones, access, pairing QR, send/receive. It uses the same local API, runs only while the window is open, and needs no browser. `laptoplink web` still opens the browser version (it has the full settings page). It needs `python-gobject gtk4 libadwaita` (the package pulls them in). It is untested on real GNOME: if it fails, run `laptoplink-gtk` in a terminal and send me the error.
