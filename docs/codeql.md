# CodeQL exceptions

**English** · [Русский](codeql_ru.md) · [中文](codeql_zh.md)

GitHub CodeQL runs the default Go query suite on `main`. Some alerts concern code required by a protocol specification or code that uses a trust mechanism other than TLS certificate authorities. Each documented exception has a `codeql[<rule>]` comment immediately above the flagged line. The corresponding GitHub alert records the same reason for dismissal.

Document the protocol requirement or trust model before suppressing an alert. Keep the query enabled in `.github/codeql/codeql-config.yml`. Leave new alerts from the same rule in the overlay code open for review.

## SSTP MS-CHAPv2 (MD4, DES)

`internal/sstp/mschapv2.go`. Windows SSTP authenticates with MS-CHAPv2 ([RFC 2759](https://www.rfc-editor.org/rfc/rfc2759)). The NT hash is MD4 of the UTF-16LE password. The challenge response uses DES. Windows requires both algorithms for interoperability. After Status, Loft uses ChaCha20-Poly1305, AES-256-GCM or AEGIS-128L for overlay traffic.

## SSTP CHAP-MD5

`internal/sstp/ppp.go`. PPP CHAP ([RFC 1994](https://www.rfc-editor.org/rfc/rfc1994)) is MD5(id || password || challenge). This applies only to PPP authentication over SSTP on Windows.

## SSTP TLS 1.0 minimum

`internal/sstp/client.go`. Some Windows SSTP servers support only TLS 1.0 or 1.1. The client sets `MinVersion` to TLS 1.0 only for SSTP connections. Overlay transports require TLS 1.2 or later.

## Trojan password hash (SHA-224)

`internal/trojan/proto.go`. The Trojan wire identifier is `hex(SHA224(password))`. This identifier is specific to Trojan and plays no role in deriving Loft member keys.

## Certificate verification when fetching the roster

`internal/transport/roster_fetch.go`. The client authenticates the roster JSON by verifying the controller’s signature. It skips certificate verification for this download. Overlay authentication still uses `lt_` and `pbk`.

## Certificate verification in mask mode

`internal/transport/mask.go`. The client uses TLS record sizes from the decoy server to determine padding. It skips certificate verification for that connection. Overlay authentication relies on `lt_` and `pbk`.

## Certificate verification in loft-probe

`clients/go/cmd/loft-probe/probes.go`. The probe checks whether the destination completes a TLS handshake. This establishes reachability only. For HTTPS probes, `-insecure` has the same effect.

## loft-probe does not log `authKey`

CodeQL reports a possible data flow from `authKey` in `internal/xtls/reality.go` to `printResults`. The field holds the REALITY AEAD session key derived with HKDF. loft-probe never reads it. `Detail` contains the round-trip time, TLS information or HTTP response status.
