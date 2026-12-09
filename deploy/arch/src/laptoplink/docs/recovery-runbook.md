# Recovery runbook

Read this before you enable the PAM line, not after. Commands that change the system need root;
`$USER` means your normal login name. Device names such as `/dev/nvme0n1p2` are examples: check
yours with `lsblk` first.

Quick reference:

| Situation | First move |
| --- | --- |
| Phone lost or stolen | [1](#1-phone-lost-or-stolen): `agentctl devices revoke <id>` |
| Cannot unlock the laptop | [2](#2-locked-out-by-pam): TTY root shell, delete the PAM line |
| Agent will not start | [3](#3-agent-not-starting) |
| Tailscale down | [4](#4-tailscale-down) |
| New fingerprint enrolled on the phone | [5](#5-fingerprint-re-enrolled-on-the-phone): re-pair |
| CA key exposed or lost | [6](#6-rotating-the-ca) |

## Before you edit PAM (prevention)

1. Open a root shell on another TTY (Ctrl+Alt+F3, log in as root, leave it open). The TTY login
   service (`/etc/pam.d/login`) does not use `pam_laptoplink`, so it keeps working even if
   `gdm-password` is broken.
2. Have an Arch live USB ready.
3. Keep a copy: `sudo cp -a /etc/pam.d/gdm-password /root/gdm-password.orig`.
4. Add the line as `auth sufficient` (convenience mode) first. A missing, slow or crashing phone
   then falls through to the password.
5. Test with `pamtester gdm-password "$USER" authenticate` before logging out or locking.
6. Know the off switch: `agentctl unlock disable`.

## 1. Phone lost or stolen

Do these in order; the first two stop the phone from acting on the laptop.

```bash
agentctl devices list                  # find the device id
agentctl devices revoke <id>           # takes effect immediately, also on open connections
agentctl unlock disable                # optional: no phone unlock at all until you re-enable
```

Then:

1. Tailscale admin console: remove or disable the phone so it cannot reach SSH, RDP or Syncthing.
2. Remove the phone's public key from `~/.ssh/authorized_keys`.
3. Change the RDP password: `grdctl rdp set-credentials rdpuser '<new long password>'`
   (use your RDP username if it is not `rdpuser`).
4. Syncthing web UI (`http://127.0.0.1:8384`): remove the phone device. GSConnect: unpair it.
5. Check what it did: `journalctl --user -u laptoplink-agent --since "7 days ago"`
   (pair, connect, denied, approve, unlock, file, power and revoke events).
6. If you want the next phone to be able to unlock: `agentctl unlock enable`, then
   `agentctl pair --name "New phone"`.

The approval key never leaves the phone's secure hardware and needs a fingerprint, so a stolen
locked phone cannot approve unlocks or sensitive actions; the transport key can still do
non-sensitive calls (for example `ping`), which is why revoking comes first.

## 2. Locked out by PAM

Symptom: the lock screen or GDM login rejects your password, or hangs.

First try the cheap fixes on the lock screen: wait about `timeout` seconds (10 by default) and
type the password. With `auth sufficient` the password prompt always follows.

### Option A: root TTY (no reboot)

1. Press Ctrl+Alt+F3 (or F4) and log in as root. If you kept a root shell open, use it.
2. Look at the damage:

   ```bash
   grep -n laptoplink /etc/pam.d/*
   journalctl -b | grep -i pam_laptoplink | tail -n 30
   ```

3. Remove the line (a backup is kept as `gdm-password.bak`):

   ```bash
   sed -i.bak '/pam_laptoplink\.so/d' /etc/pam.d/gdm-password
   grep -n laptoplink /etc/pam.d/gdm-password || echo "line removed"
   ```

   Or restore the copy you made earlier: `cp -a /root/gdm-password.orig /etc/pam.d/gdm-password`.
4. Also switch the agent off, as your user (root does not have your session bus):

   ```bash
   sudo -u "<user>" XDG_RUNTIME_DIR=/run/user/$(id -u "<user>") agentctl unlock disable
   ```

5. Return to the graphical session with Ctrl+Alt+F1 or F2 and unlock with the password.
   Do not delete `/usr/lib/security/pam_laptoplink.so` as the fix: for an `auth required` line a
   missing module fails the whole stack.

If the lock screen itself is stuck, from the TTY run `loginctl unlock-session <session-id>`
(find it with `loginctl list-sessions`).

### Option B: live USB (cannot reach any TTY, or the root password is unknown)

1. Boot the Arch live USB.
2. If the disk is LUKS-encrypted, unlock it, then mount the root filesystem (example device
   names, adapt them):

   ```bash
   cryptsetup open /dev/nvme0n1p2 cryptroot       # skip if the disk is not encrypted
   mount /dev/mapper/cryptroot /mnt               # or: mount /dev/nvme0n1p2 /mnt
   mount /dev/nvme0n1p1 /mnt/boot                 # only if you need the chroot to see /boot
   ```

   With Btrfs subvolumes add the matching `-o subvol=@` option.
3. Remove the line, directly or in a chroot:

   ```bash
   sed -i.bak '/pam_laptoplink\.so/d' /mnt/etc/pam.d/gdm-password
   grep -rn laptoplink /mnt/etc/pam.d/ || echo "no references left"
   # optional, to reset the root or user password while you are here:
   arch-chroot /mnt passwd <user>
   ```

4. `umount -R /mnt && cryptsetup close cryptroot && reboot`.

### Afterwards

Find out why before re-adding the line: `journalctl -b | grep -i pam_laptoplink`, the
agent log (`journalctl --user -u laptoplink-agent`) and `pamtester`. Re-enable with
`agentctl unlock enable` once it behaves.

## 3. Agent not starting

PAM is not affected: if the agent is down, the socket is missing or refuses the connection and
the module returns `PAM_AUTHINFO_UNAVAIL` at once, so the password prompt appears.

```bash
systemctl --user status laptoplink-agent.service
journalctl --user -u laptoplink-agent -b --no-pager | tail -n 50
agentctl status
```

Check, in this order:

1. **Binary missing:** `ls -l ~/.local/bin/agentd` (or `/usr/bin/agentd` for the package);
   `make install` again.
2. **Config error:** run it in a terminal to see the message:
   `~/.local/bin/agentd`. Check the sections `[agent]`, `[unlock]`, `[files]` and
   `[[commands]]` in `~/.config/laptoplink/config.toml`. Move the file aside to start with
   defaults: `mv ~/.config/laptoplink/config.toml{,.bad}`.
3. **No `tailscale0` address yet:** the agent retries until the interface exists. Fix Tailscale
   ([4](#4-tailscale-down)).
4. **Port in use:** `ss -tlnp | grep 7443`; change `port` under `[agent]` or stop the other
   program (then re-pair, because the QR carries the port).
5. **No session or runtime dir:** the unit needs your user session. `echo $XDG_RUNTIME_DIR`
   should print `/run/user/<uid>`; start it from your logged-in graphical session.
6. **Data directory problems:** `ls -la ~/.local/share/laptoplink/`; the files `ca.crt`,
   `ca.key`, `server.crt`, `server.key`, `registry.db` must belong to you. Do not delete `ca.key`
   unless you intend to re-pair every phone ([6](#6-rotating-the-ca)).
7. **Start-limit hit after repeated failures:**
   `systemctl --user reset-failed laptoplink-agent.service && systemctl --user restart laptoplink-agent.service`.

## 4. Tailscale down

Symptoms: the phone cannot reach the laptop away from home; the agent waits for `tailscale0`.

```bash
sudo systemctl status tailscaled
tailscale status
sudo systemctl enable --now tailscaled
sudo tailscale up                  # prints a login URL if you are logged out
tailscale ip -4
```

- If the Tailscale address changed, SSH's `ListenAddress` is stale: rerun
  `scripts/phase0-setup.sh` (it rewrites `/etc/ssh/sshd_config.d/laptoplink.conf` and checks it
  with `sshd -t`), then restart the agent. Addresses of a node are normally stable.
- A hosted outage cannot be fixed from your side; use the laptop locally, or a LAN address if
  you added one (SSH listens on the Tailscale address only by default; add a second
  `ListenAddress` for your LAN address in the drop-in if you want a fallback, then `sudo sshd -t`
  and restart sshd).
- Unlock at the laptop is unaffected: the module times out and the password prompt appears.
- If the nftables rules block you by mistake: `sudo nft delete table inet laptoplink` removes
  them until the next load.

## 5. Fingerprint re-enrolled on the phone

Enrolling a new fingerprint invalidates the approval key in the Android Keystore (it is created
with invalidation on new enrolment). Symptom: the phone shows an error when asked to approve,
unlock and approvals fail, but password login still works.

1. On the laptop: `agentctl devices list`, then `agentctl devices revoke <old id>`.
2. `agentctl pair --name "My phone"` and scan the new QR in the app. The app creates new keys and
   a new device record.
3. Restore permissions if the defaults differ: `agentctl devices perms <new id> ping,status,unlock,...`.
4. Test: `pamtester gdm-password "$USER" authenticate` with `unlock` granted.

## 6. Rotating the CA

Do this when `ca.key` may have been exposed (for example, the disk was taken without LUKS) or is
lost. Every enrolled phone must be paired again, because their certificates chain to the old CA.

Assumption: the agent creates a new CA and server certificate on first start when the files are
missing (documented in `pairing-protocol.md`: "Created on first start"); there is no dedicated
rotate command.

```bash
agentctl devices list                          # note names and permissions
for id in <id1> <id2>; do agentctl devices revoke "$id"; done   # leaves an audit trail
agentctl unlock disable                        # until the new phone is paired

systemctl --user stop laptoplink-agent.service
cd ~/.local/share/laptoplink
mkdir -p ~/laptoplink-old-ca && chmod 700 ~/laptoplink-old-ca
mv ca.crt ca.key server.crt server.key ~/laptoplink-old-ca/
# keep registry.db for the revoked-device history, or move it too for a clean start
systemctl --user start laptoplink-agent.service
journalctl --user -u laptoplink-agent -n 20    # should report a new CA

agentctl pair --name "My phone"                # scan again; the QR carries the NEW CA fingerprint
agentctl devices perms <new id> <permissions>
agentctl unlock enable
```

Afterwards, if the old key was exposed, shred the backup once you are sure you do not need it:
`shred -u ~/laptoplink-old-ca/ca.key`. The old fingerprint in any old QR no longer matches, so old
QR codes are useless. Rotating the CA does not change SSH, RDP or Syncthing credentials; rotate
those separately if they might also be exposed.
