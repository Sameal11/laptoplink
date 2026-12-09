# Pairing and approval protocol (v1)

This is the byte-level contract between the phone app and the agent. The Go code in
`agent/internal/{ca,pairing,authn,server}` and the Kotlin code in `android/.../{pairing,crypto,net}`
must both match it exactly.

## 1. Certificates

| Item | Algorithm | Notes |
| --- | --- | --- |
| Agent CA | ECDSA P-256, self-signed, 10 years, `CN=laptoplink CA (<hostname>)`, `IsCA`, `MaxPathLen 0` | Created on first start. Key never leaves the laptop. |
| Server leaf | ECDSA P-256, 1 year, EKU serverAuth | SANs: the MagicDNS name, the short hostname, `localhost`, every Tailscale IP, plus the config `extra_sans`. Re-issued when SANs change or 30 days before expiry. |
| Client leaf | ECDSA P-256, 2 years, EKU clientAuth | Subject `CN=<device uuid>`. Serial is random 128 bit and is stored in the registry as lowercase hex. |

The server sends its chain as **[leaf, CA]**, so a phone that has only the CA *fingerprint*
can still find and check the CA during pairing.

TLS 1.2 or newer (grpc-okhttp on Android offers 1.2 by default; Go picks 1.3 when the client supports it), ALPN `h2`. The server asks for a client certificate with
`VerifyClientCertIfGiven`: the handshake succeeds without one, but every method except
`Pairing/Pair` then fails with `UNAUTHENTICATED`.

## 2. QR payload

```
laptoplink://pair?v=1&host=<dns-or-ip>&port=<n>&ca=<sha256 hex of CA cert DER>&token=<base64url, no padding>
```

* `host` is the name the phone must connect to; it is always one of the server certificate SANs.
* `ca` is 64 lowercase hex characters: SHA-256 over the DER bytes of the CA certificate.
* `token` is 16 random bytes, base64url without padding, single use, valid 2 minutes.

## 3. Pairing call

1. The phone creates two Android Keystore keys (EC P-256):
   * **transport key** (alias `laptoplink_transport`): no user authentication, used to sign the TLS handshake.
   * **approval key** (alias `laptoplink_approval`): user authentication required for every use,
     biometric strong only, invalidated by new enrolment, StrongBox when available.
2. The phone connects to `host:port` with TLS, trusting **only** a chain in which one certificate has
   SHA-256 equal to the scanned `ca` value, and that CA signed the leaf and the leaf matches `host`.
3. It calls `Pairing/Pair` with:
   * `token` from the QR,
   * `csr_der`: a PKCS#10 request for the transport key, `ecdsa-with-SHA256`, subject `CN=<device name>`,
     no attributes. The agent verifies the CSR signature (proof of possession) and ignores the subject.
   * `approval_pubkey_der`: `PublicKey.getEncoded()` (X.509 SubjectPublicKeyInfo) of the approval key.
   * `device_name`.
4. The agent checks and destroys the token, issues the client certificate, stores the device, and returns
   `device_id` (UUID), `client_cert_der`, `ca_cert_der` and the granted `permissions`.
5. The phone stores `device_id`, the client certificate, the CA certificate, host and port in private storage.

Five bad tokens within one minute invalidate every outstanding token.

## 4. Normal connections

The phone builds its TLS context from: trust anchor = stored CA certificate, client key = transport key
(opaque Keystore handle), client chain = [client certificate]. Use gRPC over OkHttp with
keepalive (`keepAliveTime` 30 s, `keepAliveWithoutCalls` true). The agent accepts client pings
every 10 s or slower.

## 5. Signed proofs

Both unlock and sensitive-action approvals sign the same structure with the **approval key**,
using `SHA256withECDSA` (DER signature):

```
message = "laptoplink/v1\n" + purpose + "\n" + device_id + "\n" + session_id + "\n" + nonce
```

* `purpose` is `unlock` for unlock challenges, or `approve:` followed by the full gRPC method name,
  for example `approve:/laptoplink.v1.System/Poweroff`.
* `device_id` is the UUID returned at pairing, `session_id` and `nonce` come from the challenge
  (`nonce` is the raw 32 bytes, not base64). All text is UTF-8.

A nonce is valid for 30 seconds and can be used once. The agent rejects a nonce that is expired,
reused, issued to a different device, or issued for a different purpose.

On Android the signature must be produced inside `BiometricPrompt` using a
`CryptoObject(Signature)` initialised with the approval key, then `update(message)` and `sign()`.

### Unlock

1. Phone holds `Auth/Subscribe` open. The agent sends a `ChallengeEvent` when the PAM module asks.
2. After a fingerprint, the phone calls `Auth/Respond{nonce, signature_der}`. If the user cancels it
   calls `Auth/Respond{nonce, denied: true}`.
3. The agent checks the signature against the stored approval public key and answers the PAM module.

### Sensitive actions

1. Phone calls `Auth/BeginApproval{method}` and receives an `ApprovalChallenge`.
2. After a fingerprint the phone calls the real method with two metadata headers:

   | Header | Value |
   | --- | --- |
   | `x-approval-nonce` | standard base64 of the nonce |
   | `x-approval-sig` | standard base64 of the DER signature |

3. The agent verifies the proof before running the handler. Each proof works for one call.

Methods needing an approval: `System/Poweroff`, `System/Unlock`, `Clipboard/Get`, `Files/Upload`, `Inbox/Receive`,
`Files/List` and `Files/Download` for paths under a `sensitive` root (and for every allowed root while the screen is
locked, or always, depending on `files.approval`), and `Commands/Run` unless the command is marked `safe`.

## 6. Errors

| gRPC status | Meaning |
| --- | --- |
| `UNAUTHENTICATED` | No client certificate, unknown certificate, or revoked device |
| `PERMISSION_DENIED` | The device lacks the permission, or an approval is missing or invalid |
| `FAILED_PRECONDITION` | The feature is switched off (for example unlock disabled) |
| `NOT_FOUND`, `INVALID_ARGUMENT` | Normal request errors |

An approval failure uses `PERMISSION_DENIED` with a message starting `approval required` so the
phone can start the fingerprint flow and retry.

## 7. PAM socket protocol

The PAM module speaks one line each way over the Unix socket `/run/user/<uid>/laptoplink/pam.sock`:

```
> UNLOCK <user> <timeout-seconds>\n
< OK\n                    phone approved
< DENY <reason>\n         phone refused, signature invalid, or timed out
< UNAVAILABLE <reason>\n  feature disabled, no phone connected, or agent error
```

The module checks with `SO_PEERCRED` that the socket is served by the user being authenticated.
