#!/usr/bin/env bash
# phase0-setup.sh - Phase 0 of the laptoplink guide (sections 5, 8, 9, 10):
# Tailscale, OpenSSH (Tailscale address only), gnome-remote-desktop (RDP),
# Syncthing and GSConnect. None of this needs any laptoplink code.
#
# Run as your normal user (it uses sudo where needed). It is safe to run again.
#
#   scripts/phase0-setup.sh --dry-run          print what would happen, change nothing
#   scripts/phase0-setup.sh                    do it
#   scripts/phase0-setup.sh --with-nftables    also load deploy/nftables/laptoplink.nft
#
# Environment:
#   RDP_USER      RDP username (default: rdpuser)
#   RDP_PASSWORD  RDP password. If unset you are asked for it, silently.
#                 (grdctl only accepts it as an argument, so it is briefly visible
#                 to other local users in `ps`. It is never printed by this script.)
#   ALLOW_NO_AUTHORIZED_KEYS=1
#                 apply the sshd drop-in even though ~/.ssh/authorized_keys has no
#                 key (SSH password login is turned off, so you could not log in
#                 over SSH).
set -euo pipefail

DRY_RUN=0
WITH_NFT=0
SCRIPT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
REPO_DIR=$(cd "$SCRIPT_DIR/.." && pwd)
SSHD_DROPIN=/etc/ssh/sshd_config.d/laptoplink.conf
GRD_DIR="$HOME/.local/share/gnome-remote-desktop"
GSCONNECT_UUID=gsconnect@andyholmes.github.io
WARNINGS=()

usage() {
  sed -n '2,/^set -euo/p' "$0" | sed '$d' | sed 's/^# \{0,1\}//'
}

for arg in "$@"; do
  case "$arg" in
    --dry-run) DRY_RUN=1 ;;
    --with-nftables) WITH_NFT=1 ;;
    -h | --help) usage; exit 0 ;;
    *) echo "unknown option: $arg" >&2; usage >&2; exit 2 ;;
  esac
done

if [ "$(id -u)" -eq 0 ]; then
  echo "Do not run this as root. Run it as your normal user; it calls sudo itself." >&2
  echo "(gnome-remote-desktop, Syncthing and GSConnect are per-user settings.)" >&2
  exit 1
fi

say()  { printf '\n==> %s\n' "$*"; }
note() { printf '    %s\n' "$*"; }
warn() { printf 'WARNING: %s\n' "$*" >&2; WARNINGS+=("$*"); }
die()  { printf 'ERROR: %s\n' "$*" >&2; exit 1; }

# run CMD...: print it (dry run) or execute it.
run() {
  if [ "$DRY_RUN" -eq 1 ]; then
    printf '  [dry-run] %s\n' "$(printf '%q ' "$@")"
  else
    "$@"
  fi
}

# soft CMD...: like run, but a failure is a warning, not fatal.
soft() {
  if [ "$DRY_RUN" -eq 1 ]; then
    run "$@"
  elif ! "$@"; then
    warn "command failed: $(printf '%q ' "$@")"
  fi
}

have() { command -v "$1" >/dev/null 2>&1; }

if [ "$DRY_RUN" -eq 0 ]; then
  have sudo   || die "sudo is required"
  have pacman || die "this script is for Arch Linux (pacman not found)"
else
  echo "DRY RUN: nothing will be changed; commands are only printed."
fi

# ---------------------------------------------------------------------------
say "1/7 Packages (guide sections 5, 8, 9, 10)"
run sudo pacman -S --needed tailscale openssh gnome-remote-desktop openssl \
  syncthing gnome-shell-extension-gsconnect

# ---------------------------------------------------------------------------
say "2/7 Tailscale (section 5)"
run sudo systemctl enable --now tailscaled.service
TS_IP=""
if have tailscale; then
  TS_IP=$(tailscale ip -4 2>/dev/null | head -n1 || true)
fi
if [ -z "$TS_IP" ]; then
  if [ "$DRY_RUN" -eq 1 ]; then
    run sudo tailscale up
    TS_IP="100.x.y.z"
    note "(using the placeholder $TS_IP below; the real address is known after 'tailscale up')"
  else
    note "Tailscale is not logged in yet. 'tailscale up' prints a login URL; open it and sign in."
    sudo tailscale up
    TS_IP=$(tailscale ip -4 | head -n1 || true)
    [ -n "$TS_IP" ] || die "no Tailscale IPv4 address after 'tailscale up'"
  fi
else
  note "already up: Tailscale IPv4 is $TS_IP"
fi

# ---------------------------------------------------------------------------
say "3/7 OpenSSH on the Tailscale address only (section 8)"
SSH_CONF=$(printf '# Managed by laptoplink scripts/phase0-setup.sh\nListenAddress %s\nPasswordAuthentication no\nPermitRootLogin no\n' "$TS_IP")

AUTH_KEYS="$HOME/.ssh/authorized_keys"
SSH_OK=1
if [ ! -s "$AUTH_KEYS" ] && [ "${ALLOW_NO_AUTHORIZED_KEYS:-0}" != 1 ]; then
  warn "$AUTH_KEYS has no key. Skipping the sshd change: it would turn off password login and leave you no way in over SSH. Add your phone's public key, then run this script again (or set ALLOW_NO_AUTHORIZED_KEYS=1)."
  SSH_OK=0
fi
if [ -r /etc/ssh/sshd_config ] && ! grep -Eqi '^[[:space:]]*Include[[:space:]]+/etc/ssh/sshd_config\.d/' /etc/ssh/sshd_config; then
  warn "/etc/ssh/sshd_config has no 'Include /etc/ssh/sshd_config.d/*.conf' line, so the drop-in would be ignored. Add that line at the top of sshd_config."
fi

if [ "$SSH_OK" -eq 1 ]; then
  if [ "$DRY_RUN" -eq 1 ]; then
    note "would write $SSHD_DROPIN:"
    printf '%s\n' "$SSH_CONF" | sed 's/^/      | /'
    run sudo sshd -t
    run sudo systemctl enable --now sshd.service
    run sudo systemctl restart sshd.service
  else
    TMP=$(mktemp)
    trap 'rm -f "$TMP"' EXIT
    printf '%s\n' "$SSH_CONF" >"$TMP"
    if sudo test -f "$SSHD_DROPIN" && sudo cmp -s "$TMP" "$SSHD_DROPIN"; then
      note "$SSHD_DROPIN is already up to date"
    else
      BACKUP=""
      if sudo test -f "$SSHD_DROPIN"; then
        BACKUP="$SSHD_DROPIN.bak.$(date +%Y%m%d%H%M%S)"
        sudo cp -a "$SSHD_DROPIN" "$BACKUP"
        note "backed up the existing file to $BACKUP"
      fi
      sudo install -m 644 -o root -g root "$TMP" "$SSHD_DROPIN"
      if ! sudo sshd -t; then
        echo "sshd -t rejected the configuration; restoring the previous state." >&2
        if [ -n "$BACKUP" ]; then sudo cp -a "$BACKUP" "$SSHD_DROPIN"; else sudo rm -f "$SSHD_DROPIN"; fi
        die "sshd configuration invalid; sshd was NOT restarted"
      fi
      note "sshd -t passed"
      sudo systemctl enable --now sshd.service
      sudo systemctl restart sshd.service
      note "sshd restarted, now listening on $TS_IP only"
    fi
  fi
fi

# ---------------------------------------------------------------------------
say "4/7 RDP with gnome-remote-desktop (section 8)"
RDP_USER=${RDP_USER:-rdpuser}
CRT="$GRD_DIR/rdp-tls.crt"
KEY="$GRD_DIR/rdp-tls.key"
run mkdir -p "$GRD_DIR"
if [ -s "$CRT" ] && [ -s "$KEY" ]; then
  note "TLS certificate already exists: $CRT"
else
  if [ "$DRY_RUN" -eq 1 ]; then
    run openssl req -new -newkey rsa:4096 -days 720 -nodes -x509 \
      -subj "/CN=$(hostname)" -out "$CRT" -keyout "$KEY"
    run chmod 600 "$KEY"
  else
    (umask 077 && openssl req -new -newkey rsa:4096 -days 720 -nodes -x509 \
      -subj "/CN=$(hostname)" -out "$CRT" -keyout "$KEY" 2>/dev/null)
    chmod 600 "$KEY"
  fi
fi
run grdctl rdp set-tls-cert "$CRT"
run grdctl rdp set-tls-key "$KEY"

if [ "$DRY_RUN" -eq 1 ]; then
  printf '  [dry-run] grdctl rdp set-credentials %s <password from RDP_PASSWORD or a silent prompt; never printed>\n' "$RDP_USER"
else
  RDP_PW=${RDP_PASSWORD:-}
  if [ -z "$RDP_PW" ] && [ -t 0 ]; then
    read -r -s -p "Choose an RDP password for user '$RDP_USER' (long and unique, not echoed): " RDP_PW
    echo
    read -r -s -p "Repeat it: " RDP_PW2
    echo
    [ "$RDP_PW" = "$RDP_PW2" ] || die "passwords do not match"
    unset RDP_PW2
  fi
  if [ -z "$RDP_PW" ]; then
    warn "no RDP password given (set RDP_PASSWORD or run on a terminal); RDP credentials were not set."
  else
    grdctl rdp set-credentials "$RDP_USER" "$RDP_PW" || warn "grdctl set-credentials failed (is a GNOME session running?)"
  fi
  unset RDP_PW RDP_PASSWORD
fi
soft grdctl rdp disable-view-only
soft grdctl rdp enable
soft systemctl --user enable --now gnome-remote-desktop.service
soft grdctl status
note "gnome-remote-desktop listens on 3389 on ALL interfaces; the nftables step keeps it Tailscale-only."

# ---------------------------------------------------------------------------
say "5/7 Syncthing user service (section 9)"
run systemctl --user enable --now syncthing.service
note "Web UI: http://127.0.0.1:8384 (set a GUI password). Share only a dedicated folder such as ~/Sync/Phone."

# ---------------------------------------------------------------------------
say "6/7 GSConnect (section 10)"
if [ "$DRY_RUN" -eq 1 ]; then
  run gnome-extensions enable "$GSCONNECT_UUID"
elif have gnome-extensions; then
  gnome-extensions enable "$GSCONNECT_UUID" \
    || warn "could not enable $GSCONNECT_UUID yet. After a re-login run: gnome-extensions enable $GSCONNECT_UUID (and check that it lists your GNOME version as supported)."
else
  warn "gnome-extensions not found; enable $GSCONNECT_UUID in the Extensions app."
fi

# ---------------------------------------------------------------------------
say "7/7 nftables firewall (section 5) - optional"
NFT_FILE="$REPO_DIR/deploy/nftables/laptoplink.nft"
if [ "$WITH_NFT" -eq 1 ]; then
  [ -f "$NFT_FILE" ] || die "missing $NFT_FILE"
  run sudo nft -c -f "$NFT_FILE"
  run sudo nft -f "$NFT_FILE"
  note "Loaded now, not persistent. See the header of $NFT_FILE for loading it at boot."
else
  note "Skipped. To load it: scripts/phase0-setup.sh --with-nftables"
  note "or: sudo nft -c -f $NFT_FILE && sudo nft -f $NFT_FILE"
fi

# ---------------------------------------------------------------------------
if [ "${#WARNINGS[@]}" -gt 0 ]; then
  say "Warnings"
  for w in "${WARNINGS[@]}"; do note "- $w"; done
fi

cat <<CHECKLIST

==> Manual steps still needed
  [ ] Phone: install Tailscale, sign in with the SAME account, enable always-on VPN,
      exclude it from battery optimisation.
  [ ] Tailscale admin console: add an ACL so the phone reaches only this laptop on
      ports 22, 3389, 7443 and 1714-1764 (and 22000 if you use Syncthing over Tailscale).
  [ ] Put your phone's SSH public key (Termux or ConnectBot) in ~/.ssh/authorized_keys.
  [ ] Check: ss -tlnp | grep -E ':(22|3389|7443) ' (SSH should show $TS_IP, not 0.0.0.0).
  [ ] Load the nftables rules (--with-nftables) and make them persistent; test after a reboot.
  [ ] Phone: RDP client (Microsoft Remote Desktop or aFreeRDP) to <laptop MagicDNS name>:3389.
  [ ] Syncthing: set a GUI password; on each device use address tcp://$TS_IP:22000
      and turn off global discovery and relaying; share only ~/Sync/Phone.
  [ ] GSConnect: install the KDE Connect app on the phone; add the laptop by its Tailscale IP.
  [ ] Port-scan the laptop from a non-Tailscale network: nothing should be open.
CHECKLIST
