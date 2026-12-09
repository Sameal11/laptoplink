# laptoplink

Control your Arch Linux laptop from your Android phone from anywhere: fingerprint-approved
unlock of the GNOME lock screen, remote desktop, SSH, file sharing and KDE Connect-style
features, all over a private Tailscale network. "laptoplink" is a placeholder name.

The project follows the guide in section order: **Phase 0** gets remote desktop, SSH, file
sync and GSConnect working with existing tools in one weekend, with none of this repository's
code. Then you build the one part that does not exist yet: secure pairing, fingerprint-signed
unlock and one app.

## Quick start

### Phase 0: existing tools only

Needs an Arch laptop with GNOME, a phone, and a Tailscale account.

```bash
scripts/phase0-setup.sh --dry-run        # read what it will do first
scripts/phase0-setup.sh                  # then do it (run as your user, not root)
scripts/phase0-setup.sh --with-nftables  # also load the Tailscale-only firewall rules
```

It installs and configures Tailscale, OpenSSH (listening on the Tailscale address only, keys
only), gnome-remote-desktop (RDP), Syncthing and GSConnect, then prints a checklist of manual
steps (phone apps, Tailscale ACL, SSH key). It is safe to run again. Use Phase 0 for a week
before deciding how much of the rest you need.

### Build the agent, CLI and PAM module

```bash
sudo pacman -S --needed base-devel git go protobuf grpcurl sqlite pam \
  openssl qrencode wl-clipboard playerctl tailscale syncthing gnome-remote-desktop
go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest
export PATH="$PATH:$(go env GOPATH)/bin"

make all          # proto + agent + pam
make test
make install      # agentd, agentctl -> ~/.local/bin, user unit -> ~/.config/systemd/user
systemctl --user enable --now laptoplink-agent.service
agentctl pair --name "My phone"      # shows the pairing QR code; scan it in the app
```

The fingerprint unlock is **not** switched on by `make install`. Read
[docs/recovery-runbook.md](docs/recovery-runbook.md) first, keep a root shell open on another
TTY, install the module with `sudo make -C pam install`, and add the single commented-out line
from [deploy/pam/laptoplink](deploy/pam/laptoplink) to `/etc/pam.d/gdm-password`. Test with
`pamtester gdm-password "$USER" authenticate` before you rely on it. `agentctl unlock disable`
is the off switch.

### Build the phone app

```bash
make android      # ./gradlew assembleDebug in android/
```

Needs the Android SDK (Android Studio) and a Gradle wrapper in `android/`; the target prints a
hint if the wrapper is missing.

## Layout

```text
agent/        Go daemon (agentd), runs as your user: CA, registry, pairing, gRPC, PAM socket
agentctl/     Go CLI: pair, devices list|revoke|perms, unlock status|enable|disable, status, logs
pam/          C PAM module (the only part loaded as root) and its tests
android/      Kotlin + Compose app (Gradle)
proto/        protobuf definitions: single source of truth for Go and Kotlin
deploy/       systemd user unit, PAM snippet, nftables rules, Arch PKGBUILD
scripts/      phase0-setup.sh, gen-proto.sh
docs/         architecture, threat model, pairing protocol, recovery runbook
go.work       Go workspace (agent + agentctl)
```

## Make targets

| Target | What it does |
| --- | --- |
| `make proto` | Regenerate Go code from `proto/` (`scripts/gen-proto.sh`). Generated code is committed. |
| `make agent` | Build `bin/agentd` and `bin/agentctl`. |
| `make pam` | Build `pam/pam_laptoplink.so` (needs the libpam development headers, package `pam` on Arch). |
| `make android` | Build the debug APK with Gradle. |
| `make test` | `go test` for both modules, then the PAM tests. |
| `make all` | `proto`, `agent`, `pam`. |
| `make install` | Install the binaries to `~/.local/bin` and the unit to `~/.config/systemd/user`. |
| `make clean` | Remove `bin/` and PAM build output. |

`make -C pam test` needs no libpam: it compiles against clearly labelled stub headers in
`pam/test/stub/` and talks to a fake agent written in Python 3.

## Documentation

- [docs/architecture.md](docs/architecture.md): components, network, unlock and pairing flows
- [docs/pairing-protocol.md](docs/pairing-protocol.md): byte-level contract between phone and agent
- [docs/threat-model.md](docs/threat-model.md): assets, boundaries, threats, residual risks
- [docs/recovery-runbook.md](docs/recovery-runbook.md): phone lost, locked out, agent or Tailscale down

## Status

- Phase 0 script, systemd unit, nftables rules, PAM snippet and PKGBUILD: written. Only
  `--dry-run`, `bash -n` and `nft -c` have been exercised so far (see below).
- PAM module: written and unit-tested against a fake agent using stub headers. It has not yet
  been built against the real libpam, nor tried in a real login or lock-screen flow.
- Agent, `agentctl` and the Android app: developed in parallel; see their own directories for
  progress. The PKGBUILD has not been built in a clean Arch container.
- The hardening checklist in section 14 of the guide is the release gate; none of it is ticked
  yet.

## Licence

No licence has been chosen yet and none is granted by this repository. Choose one before
publishing (open decision in the guide). Writing your own plugins keeps the licence your
choice; GSConnect and KDE Connect are GPL, and forking the KDE Connect Android app would make
your app GPL too. Add a `LICENSE` file and update `license=` in `deploy/arch/PKGBUILD` when you
decide.

Never commit signing keystores, `.env` files or certificates.

## First build on your machine (read this once)

This tree was written and tested in a sandbox without access to the Go module proxy or Maven, so two things
are left for your first build:

1. **Go dependencies.** Run `go mod tidy` in `agent/` and `agentctl/` to create `go.sum`. The SQLite driver is
   `github.com/ncruces/go-sqlite3` (pure Go, no cgo). To use `modernc.org/sqlite` instead, change the two
   blank imports in `agent/internal/registry/registry.go` and the driver name passed to `sql.Open`.
2. **Android app.** It has never been compiled. Open `android/` in Android Studio (or run `gradle wrapper`
   there, then `make android`) and fix any small compile errors. `app/src/test` holds JVM unit tests for the
   CSR builder, signed-message format and QR payload parser.

Example config: `deploy/config.example.toml`.
