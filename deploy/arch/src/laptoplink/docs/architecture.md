# Architecture

One agent on the laptop, one app on the phone, connected over Tailscale with mutual TLS. The
agent is the only component with a custom protocol. Remote desktop, SSH and file sync are
existing services on the same private network and do not pass through the agent, which is why
Phase 0 works before any laptoplink code exists.

## Components

```mermaid
flowchart LR
  subgraph Phone["Android phone"]
    App["laptoplink app<br/>Kotlin + Compose"]
    KS[("Android Keystore<br/>transport key<br/>approval key (fingerprint)")]
    TSP["Tailscale app"]
    Ext["RDP client, SSH client,<br/>Syncthing, KDE Connect"]
    App --- KS
  end

  subgraph Net["Tailscale (WireGuard, hosted coordination)"]
    TSN{{"tailscale0 / 100.x.y.z"}}
  end

  subgraph Laptop["Arch laptop"]
    subgraph User["runs as your user"]
      Agent["agentd<br/>gRPC + mTLS :7443<br/>CA, registry, plugins"]
      Ctl["agentctl"]
      Data[("~/.local/share/laptoplink<br/>ca.*, server.*, registry.db")]
      GRD["gnome-remote-desktop :3389"]
      Sync["Syncthing :22000"]
      GSC["GSConnect :1714-1764"]
    end
    SSHD["sshd :22<br/>(root, Tailscale address)"]
    subgraph Root["loaded by root"]
      PAM["pam_laptoplink.so<br/>(gdm-password)"]
    end
    NFT["nftables<br/>guarded ports only on tailscale0"]
    Sock(["$XDG_RUNTIME_DIR/laptoplink/<br/>pam.sock, admin.sock"])
  end

  App -- "gRPC / mTLS" --> TSP
  Ext --> TSP
  TSP <--> TSN
  TSN --> NFT --> Agent
  NFT --> SSHD
  NFT --> GRD
  NFT --> Sync
  NFT --> GSC
  PAM -- "UNLOCK line over pam.sock" --> Sock --> Agent
  Ctl -- "admin.sock" --> Sock
  Agent --- Data
```

| Component | Runs as | Job |
| --- | --- | --- |
| `agentd` | your user (systemd user unit `laptoplink-agent.service`) | Local CA, device registry (SQLite), pairing, mTLS gRPC on the `tailscale0` address (default port 7443), plugins, audit log to journald. Needs your session for D-Bus. |
| `agentctl` | your user | Pairing QR, device list/revoke/permissions, unlock on/off, status, logs. Talks to the agent over `admin.sock`. |
| `pam_laptoplink.so` | root, inside the login or lock-screen process | Does nothing but send one line to the agent's `pam.sock` and map the answer to a PAM result. |
| Android app | phone | Pairing, holds the two Keystore keys, fingerprint-signed approvals, remote and file launchers. |
| Tailscale | both | Private network. Hosted coordination server, direct WireGuard paths when possible. |
| nftables | root | Second layer: guarded ports accepted only on `tailscale0` and loopback. |

Only the PAM module runs as root, and the user-owned socket is verified with `SO_PEERCRED` so
the module only trusts a listener owned by the user being authenticated.

## Network

- Nothing is forwarded on the router; services bind to the Tailscale address (agent, SSH) or are
  firewalled to it (RDP, which listens on all interfaces).
- The agent looks up the `tailscale0` address at start and retries until it exists, because a
  user service cannot be ordered after `tailscaled`.
- The server certificate lists the MagicDNS name, short hostname, `localhost` and the Tailscale
  IPs as SANs, so the phone can connect by name.

## Unlock flow

```mermaid
sequenceDiagram
  autonumber
  participant GDM as GNOME lock screen
  participant PAM as pam_laptoplink.so (root)
  participant AG as agentd (user)
  participant PH as Phone app
  participant KS as Keystore approval key

  GDM->>PAM: gdm-password stack: pam_sm_authenticate
  PAM->>PAM: pam_get_user, getpwnam_r
  PAM->>AG: connect /run/user/UID/laptoplink/pam.sock
  PAM->>PAM: SO_PEERCRED: peer uid == target uid?
  PAM->>AG: "UNLOCK user 10\n"
  alt unlock disabled (agentctl unlock disable)
    AG-->>PAM: "UNAVAILABLE ...\n" at once
  else a phone is connected
    AG->>PH: ChallengeEvent (32-byte nonce, session id, 30 s) on Auth/Subscribe
    PH->>KS: BiometricPrompt, sign "laptoplink/v1 unlock device session nonce"
    KS-->>PH: ECDSA signature (after fingerprint)
    PH->>AG: Auth/Respond(nonce, signature)
    AG->>AG: verify signature, nonce fresh and unused, device not revoked, has unlock permission
    AG-->>PAM: "OK\n" (or "DENY reason\n")
  end
  alt OK
    PAM-->>GDM: PAM_SUCCESS (screen unlocks)
  else DENY
    PAM-->>GDM: PAM_AUTH_ERR (password prompt)
  else no phone, timeout, error
    PAM-->>GDM: PAM_AUTHINFO_UNAVAIL (password prompt)
  end
```

The module waits at most `timeout` seconds (default 10, clamped to 1..30) plus a small margin and
never longer than `timeout + 2` seconds. With `auth sufficient` every result other than success
falls through to the normal password prompt. See [pairing-protocol.md](pairing-protocol.md)
section 7 for the socket protocol.

## Pairing flow

```mermaid
sequenceDiagram
  autonumber
  actor U as You
  participant CTL as agentctl
  participant AG as agentd
  participant PH as Phone app
  participant KS as Android Keystore

  U->>CTL: agentctl pair --name "My phone"
  CTL->>AG: create token (admin.sock)
  AG-->>CTL: laptoplink://pair?v=1&host=...&port=...&ca=SHA256&token=...
  CTL-->>U: QR code (token: single use, 2 minutes)
  U->>PH: scan QR
  PH->>KS: create transport key and approval key
  PH->>AG: TLS, trusting only a CA whose SHA-256 equals the scanned value
  PH->>AG: Pairing/Pair(token, CSR for transport key, approval public key, name)
  AG->>AG: check and destroy token, verify CSR signature
  AG->>AG: sign client certificate, store device in registry
  AG-->>PH: device id, client certificate, CA certificate, permissions
  AG->>AG: audit event "pair"
  Note over PH,AG: Later connections use mTLS with the transport key. Sensitive actions also need a fresh fingerprint-signed approval.
```

## Per-request checks

Every gRPC call except `Pairing/Pair` goes through one interceptor, so plugins never handle
security:

1. the client certificate chains to the agent's CA;
2. its serial is in the registry and the device is not revoked;
3. the device holds the permission the method needs
   (`ping`, `status`, `unlock`, `power`, `media`, `clipboard`, `notifications`, `files`,
   `files:write`, `commands`, `shell`);
4. for sensitive methods, a fingerprint-signed approval over a fresh nonce and the method name;
5. an audit event is written, then the handler runs.

## State on disk

| Path | Content |
| --- | --- |
| `~/.config/laptoplink/config.toml` | Port, listen interface, hostname, SANs, default permissions, unlock settings, file allow/deny lists, saved commands |
| `~/.local/share/laptoplink/` | `ca.crt`, `ca.key`, `server.crt`, `server.key`, `registry.db` |
| `$XDG_RUNTIME_DIR/laptoplink/` | `pam.sock`, `admin.sock` (recreated on each start) |
| `journalctl --user -u laptoplink-agent` | Audit log |

## Existing tools in the picture

| Need | Tool | Path |
| --- | --- | --- |
| Screen | gnome-remote-desktop (RDP) | phone RDP client to `<name>:3389`, Tailscale only |
| Terminal and on-demand files | OpenSSH / SFTP | keys only, bound to the Tailscale address |
| Folder sync | Syncthing | device-ID certificates, addresses `tcp://<tailscale-ip>:22000` |
| Notifications, clipboard, media, remote input | GSConnect | KDE Connect app, add the laptop by Tailscale IP |

Assumption: `agentctl` reaches the agent through `admin.sock`; the admin socket's wire format is
internal to `agent/` and `agentctl/` and is not described here.
