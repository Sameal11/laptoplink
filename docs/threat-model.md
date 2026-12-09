# Threat model

Scope: one user, one laptop, one or two phones, Tailscale as the network. This covers the
laptoplink agent, its PAM module and the Phase 0 services it sits beside. It is a design-level
model; the checklist in section 14 of the guide is how each control gets verified.

## Assets

| Asset | Why it matters |
| --- | --- |
| Access to the unlocked desktop session | Everything the logged-in user can do |
| Agent CA private key (`~/.local/share/laptoplink/ca.key`) | Whoever holds it can mint client certificates that the agent accepts |
| Device registry (`registry.db`) | Decides which certificates, approval keys and permissions are valid |
| Phone approval key (Android Keystore) | Produces the fingerprint-gated proofs for unlock and sensitive actions |
| Phone transport key | Authenticates the phone's mTLS connection without a fingerprint |
| Files under the configured `allow` and `sensitive` roots | Personal data the phone may read or write |
| Login password, GNOME keyring contents, LUKS passphrase | Not handled by laptoplink; must keep working independently |
| SSH keys, RDP password | Remote shell and screen access |
| Tailscale account | Controls which devices are on the private network |

## Trust boundaries

```mermaid
flowchart TB
  subgraph Internet["Untrusted: internet, other LAN hosts"]
    X["anyone not on the tailnet"]
  end
  subgraph Tailnet["Semi-trusted: your tailnet (hosted coordination)"]
    P["phone"]
    O["other tailnet devices"]
  end
  subgraph Laptop["Laptop"]
    FW["nftables + bind to tailscale0"]
    subgraph UserSpace["Your user account: trusted as one unit"]
      A["agentd"]
      S["pam.sock"]
      Q["any process you run"]
    end
    R["root: PAM module, sshd"]
  end
  X -. blocked .-> FW
  P --> FW --> A
  O --> FW
  R -- "UNLOCK line, SO_PEERCRED uid check" --> S --> A
  Q -- "same uid: can reach pam.sock" --> S
```

1. **Internet to laptop:** no router forwarding; guarded ports accepted only on `tailscale0`
   and loopback, dropped elsewhere.
2. **Tailnet to agent:** mutual TLS with a pinned private CA. Being on the tailnet is not enough;
   a certificate issued at pairing is required, plus a per-device permission.
3. **Phone to approval:** sensitive actions need a fresh fingerprint-signed proof, not just the
   transport certificate.
4. **Root to user:** the PAM module (root) trusts only a socket whose listener is owned by the
   user being authenticated, and sends nothing but the user name and a number.
5. **User to user-space processes:** the agent and your own programs share one uid and are not
   separated from each other (see residual risks).

## Threats and controls

| # | Threat | Control | Gap |
| --- | --- | --- | --- |
| T1 | Phone stolen while locked | Approval key needs a strong-class fingerprint; transport key alone cannot do sensitive actions or unlock | Transport-only permissions (for example `ping`, `status`, `media`, `clipboard`, `notifications`) stay usable until you revoke |
| T2 | Phone stolen while unlocked | Each sensitive action and each unlock needs a new fingerprint; revoke from the laptop | Non-sensitive actions work until revoked |
| T3 | Attacker on the same LAN or internet | Ports guarded by nftables, services bound to `tailscale0`, mTLS with pinned CA | RDP listens on all interfaces; its protection is the firewall rule, so a missing or unloaded rule exposes it |
| T4 | Rogue device on the tailnet | Certificate and permission required for every agent call; recommended Tailscale ACL limits the phone to the laptop and listed ports | SSH and RDP rely on their own credentials; an over-broad ACL widens the reachable set |
| T5 | Replay of a captured unlock | Random 32-byte nonce, 30 s expiry, single use, bound to device, session and purpose | None known in the design |
| T6 | Forged unlock from another device | Signature checked against the stored approval public key of the device the nonce was issued to | None known |
| T7 | Malicious app on the phone | Keys are non-exportable in the Keystore; approval key needs a fingerprint | A compromised phone OS can still misuse the transport key |
| T8 | Fake pairing (token guessing or reuse) | 16-byte random token, single use, 2-minute life, five bad tokens in a minute invalidate all tokens; QR carries the CA fingerprint so the phone pins the right CA | A QR shown on a screen others can see, within its 2 minutes, can be used by them: pair in private |
| T9 | Man in the middle during pairing | Phone trusts only a chain containing a CA whose SHA-256 matches the scanned value | Depends on the QR being the one you generated |
| T10 | Lost phone still enrolled | `agentctl devices revoke <id>` takes effect immediately; remove the device in the Tailscale admin console | You must notice and act |
| T11 | Revoked device on an open connection | Registry lookup on every call | Verified by the hardening checklist, not by design alone |
| T12 | Other local user on the laptop reaching `pam.sock` or `admin.sock` | Sockets live under `/run/user/<uid>/` owned by you; the module checks the listener uid | Root can always read everything |
| T13 | Fake `pam.sock` planted by another user | `SO_PEERCRED` uid must equal the target uid, else `PAM_AUTHINFO_UNAVAIL` | Same-uid processes are not excluded and can answer `OK` (R1) |
| T14 | Agent or PAM bug locks you out | `auth sufficient` as the default mode, fixed timeout, every error falls through to the password; `agentctl unlock disable`; root TTY and live USB recovery | `auth required` mode can lock you out if the phone is unavailable |
| T15 | Phone unreachable or Android kills the app | Module waits at most `timeout + 2 s`, then the password prompt appears | Availability only, not security |
| T16 | Path traversal through the file service | Resolve symlinks and `..` before checking; deny wins over allow; `sensitive` roots need a fingerprint; read-only by default; every access logged | Symlinks created after a check are a classic race; the implementation must resolve at open time |
| T17 | Arbitrary command execution through `commands` | Only commands listed in `config.toml`; unsafe ones need a fingerprint; no free-form input | The config file is a trusted input; anyone who can edit it can add a command |
| T18 | Stolen `ca.key` | File permissions in your home directory; rotate the CA ([runbook](recovery-runbook.md)) | Disk theft without LUKS exposes it |
| T19 | Brute-forced SSH or RDP | SSH keys only, password login off, root login off, Tailscale-only reach; long unique RDP password | A leaked SSH key or RDP password still works from any tailnet device the ACL allows |
| T20 | Audit trail tampering | Events go to journald with device id, action and result | Your own user can usually clear its own user journal; not tamper-proof |
| T21 | Notifications or clipboard leaking secrets to a phone | Separate `notifications` and `clipboard` permissions, off unless granted | Granted permissions expose that content to the phone |

## Residual risks

These remain even when everything above works.

- **R1: Same-user processes can speak to `pam.sock`, and can replace it.** The module checks that
  the listener has your uid, not that it is the real agent. A process running as your user can
  (a) connect and send `UNLOCK`, which only triggers a challenge on your phone that you must still
  approve with a fingerprint, and (b) because it owns the socket directory, delete `pam.sock` and
  bind its own listener that answers `OK`, which would unlock the lock screen without the phone.
  Malware running as your user is therefore enough to defeat the phone check for lock-screen
  unlock (not the password path). Anything running as your user can already act inside an
  unlocked session, and `auth sufficient` was never meant to defend against it; do not treat the
  phone as protection against a compromised user account. Root-owned sockets are not an option
  because the agent runs as you.
- **R2: GNOME keyring.** The login keyring is unlocked by your password at login. A phone-only
  unlock of the lock screen does not unlock a keyring that is still locked, and the first login
  after boot must use the password.
- **R3: LUKS.** A phone fingerprint cannot unlock disk encryption at boot. Without full-disk
  encryption, `ca.key`, SSH keys and the registry are readable by anyone with the disk.
- **R4: Tailscale account compromise.** Whoever controls your Tailscale account can add devices
  and change ACLs. They still need a laptoplink client certificate for the agent, but SSH, RDP
  and Syncthing then depend on their own credentials only. Turn on two-factor authentication on
  the identity provider and review the device list.
- **R5: Hosted coordination.** Tailscale's coordination server sees metadata (which devices exist,
  addresses, when they are online) and distributes keys; traffic is end-to-end WireGuard, falling
  back to Tailscale relays only when direct paths fail. An outage cuts access away from home.
  Headscale is the self-hosted alternative and is out of scope for now.
- **R6: Phone compromise at OS level.** A rooted or malware-infected phone can use the transport
  key silently; only fingerprint-gated actions stay protected, and only while the Keystore and
  biometric stack are trustworthy.
- **R7: Password still works.** In convenience mode the password remains a full alternative, so
  laptoplink adds convenience, not strength. Only `auth required` makes it a second factor.
- **R8: Root on the laptop** is out of scope: root can read the agent's keys and edit PAM.
- **R9: GNOME Desktop Sharing mirrors a logged-in session only;** there is no remote view at the
  login screen.
- **R10: Shutdown strands you.** After poweroff the laptop is unreachable (wake-on-LAN does not
  cross Tailscale). Prefer lock and suspend.

## Review triggers

Revisit this model when: a new permission or plugin is added, the PAM mode changes from
`sufficient` to `required`, the PAM socket protocol changes, Headscale replaces hosted Tailscale,
or a second user is added to the laptop.
