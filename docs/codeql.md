# Reviewing CodeQL alerts

**English** · [Русский](codeql_ru.md) · [中文](codeql_zh.md)

GitHub runs the default CodeQL queries for Go on `main`. The notes below explain protocol requirements and how Loft handles authentication. A `codeql[<rule>]` comment marks a documented exception in the source. Review each new alert separately.

Document the protocol requirement or trust model before suppressing an alert. Keep the query enabled in `.github/codeql/codeql-config.yml`. Leave new alerts from the same rule in the overlay code open for review.

## SSTP MS-CHAPv2 (MD4, DES)

`internal/sstp/mschapv2.go`. Windows SSTP authenticates with MS-CHAPv2 ([RFC 2759](https://www.rfc-editor.org/rfc/rfc2759)). The NT hash is MD4 of the UTF-16LE password. The challenge response uses DES. Windows requires both algorithms for interoperability. After Status, Loft uses ChaCha20-Poly1305, AES-256-GCM or AEGIS-128L for overlay traffic.

## SSTP CHAP-MD5

`internal/sstp/ppp.go`. PPP CHAP ([RFC 1994](https://www.rfc-editor.org/rfc/rfc1994)) is MD5(id || password || challenge). This applies only to PPP authentication over SSTP on Windows.

## Trojan password hash (SHA-224)

`internal/trojan/proto.go`. The Trojan wire identifier is `hex(SHA224(password))`. This identifier is specific to Trojan and plays no role in deriving Loft member keys. The client sends this identifier only after a successful TLS or REALITY handshake. It rejects `http://`, `security=none` and empty, repeated or unknown security modes before connecting.

## Verifying the roster and address lists

Both downloads use `fetchManifest` in `internal/transport/roster_fetch.go`. The client verifies the HTTPS certificate and hostname and rejects redirects. HTTP is allowed only if the controller key is already pinned. The client always checks the Ed25519 signature, including on first use.

## Certificate verification in mask mode

`internal/transport/mask.go`. The client uses TLS record sizes from the decoy server to determine padding. It skips certificate verification for that connection. Overlay authentication relies on `lt_` and `pbk`.

## Certificate verification in loft-probe

`clients/go/cmd/loft-probe/probes.go`. The probe checks whether the destination completes a TLS handshake. This establishes reachability only. For HTTPS probes, `-insecure` has the same effect.

## HTTP diagnostics in loft-probe

CodeQL traced a possible flow from `authKey` in `internal/xtls/reality.go` to `printResults`. The probe never reads this session key. HTTP results show the scheme, host, port, numeric status and timings. The probe omits credentials, URL paths, queries, fragments, reason phrases, headers and response bodies. Errors appear as categories.

## Using the KeeneticOS API

The macOS installer uses the challenge response required by KeeneticOS. MD5 is an intermediate step in that protocol. The installer sends the response only over verified HTTPS, rejects redirects and does not store the password or intermediate digest.

## Loft member keys

The panel generates each member key from 24 random bytes. The node uses SHA-256 to identify that key in its configuration. Keep the generated key when copying a profile. Never substitute a human-chosen password.
