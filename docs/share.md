# Import links and files

**English** · [Русский](share_ru.md) · [中文](share_zh.md)

The client reads import links locally. Importing a link does not start a session, send the URL to the node or change the loft/1.0 wire protocol.

A `loft://` link describes one connection. The `get`, `ws`, `h2`, `h3` and `quic` query parameters specify its transports. If none are present, the client uses `type` and the URI path to create a single outbound. A YAML file with the `.loft` extension can contain multiple connections and MAY combine any supported types (`loft`, `sstp`, `vless` and `trojan`). See [§8](#8-loft-file).

Protocol: [protocol.md](protocol.md). iOS UX: [clients/iOS/design/DESIGN.md](../clients/iOS/design/DESIGN.md). Android UX: [clients/Android/design/DESIGN.md](../clients/Android/design/DESIGN.md). macOS UX: [clients/macOS/design/DESIGN.md](../clients/macOS/design/DESIGN.md). Sailfish UX: [clients/Sailfish/design/DESIGN.md](../clients/Sailfish/design/DESIGN.md).

---

## 1. Format detection

The client checks data from QR codes, the clipboard, images and files in the following order.

1. Remove leading and trailing whitespace and any UTF-8 byte order mark (BOM) at the start.
2. A `loft://routes/` link imports a route profile through Lists ([§9](#9-route-profiles)).
3. `loft://` → [§2](#2-loft).
4. `vless://` → VLESS share ([§5](#5-vless)).
5. `trojan://` → Trojan share ([§6](#6-trojan)).
6. `sstp://` → SSTP share ([§7](#7-sstp)).
7. YAML that has `token:` / `password:` / `outbounds:` / `connections:` → import as `.loft` ([§8](#8-loft-file)). YAML `kind: routes` is [§9](#9-route-profiles), not a connection.
8. Reject the input if no format matches.

These rules apply to live QR scans, images from Photos or Files, `.txt`, `.loft` and YAML files, and pasted text.

Encode the URI or YAML as UTF-8 in the QR code. Error correction level **M** is sufficient. A typical `loft://` link fits in a version 10 QR code. If several profiles exceed the QR code capacity, share them as a file.

---

## 2. loft://

Canonical loft address:

```
loft://<token>@<host>[:port][/path][?query][#name]
```

Clients emit and accept `loft://`.

Percent-encode `token` and `name` according to RFC 3986. Do not use `application/x-www-form-urlencoded` for the fragment. The default port is 443. Enclose IPv6 addresses in square brackets.

The scheme identifies the connection type (`loft`). The host and port are part of the authority component (for example, `example.com:443`). Query parameters specify the path for each transport. Only the legacy format uses `type` to select a transport. A connection might appear in the list as `loft · get · cdn.example.com`.

| Part | Maps to `client.yaml` |
|------|------------------------|
| scheme `loft` | `kind: loft` |
| `token` (userinfo) | `token` (`lt_…`) |
| `host`[:`port`] | Node address. GET can also use a CDN specified by `edge`. |
| `/path` | Legacy format. The outbound `path`. Ignored when `get=` / `ws=` / `h2=` are present |
| `#name` | connection display name; if empty, use `host` |

### Query parameters

| Key | Values | Default | YAML |
|-----|--------|---------|------|
| `get` | HTTP path | `/static/v3/build` when the key is present and empty | GET outbound |
| `ws` | HTTP path | `/api/v1/sync` when present and empty | WS outbound |
| `h2` | HTTP path | `/api/v1/tunnel` when present and empty | H2 outbound |
| `h3` | HTTP path | `/api/v1/tunnel` when present and empty | H3 outbound |
| `quic` | empty flag | — | QUIC outbound (no path) |
| `type` | `get` `ws` `h2` `quic` `h3` `l3` | `get` | one outbound, only when none of `get`/`ws`/`h2`/`h3`/`quic` is present |
| `cdn` | profile name (`yandex`, …) | omit | outbound `cdn` |
| `edge` | HTTP or HTTPS URL, or a hostname (defaults to HTTPS) | omit | client `edge`, GET only |
| `fp` | TLS fingerprint (`chrome`, …) | `chrome` | outbound `fingerprint` |
| `scheme` | `https` `http` `wss` `ws` | from the front | scheme of `url` |
| `pbk` | node X25519 public, base64url or hex, 32 bytes | omit | outbound `mask_pub` |

Each of `get`, `ws`, `h2`, `h3` and `quic` enables the corresponding transport. An empty `get=` selects the default GET path. Specifying several parameters creates several outbounds for the same connection (`select: auto`). After Status, the node’s transport list takes precedence.

Default `scheme`: `ws` → `wss`; everything else → `https`.

For WebSocket, include the path in `url`. For GET, H2 and H3, keep the origin in `url` and set `path` separately. QUIC ignores the path. The importer omits port 443 for HTTPS and WSS.

`edge` adds a preferred GET endpoint. The original node remains available as a fallback. If the edge URL has no path or its path is `/`, the client uses the GET path of the original connection. Other transports keep their URLs. Without a GET outbound, `edge` has no effect.

The `cdn` parameter names a legacy profile. The node setting `edge: plain|tight` selects the GET profile advertised in Status. Clients that do not recognize `edge` ignore it and connect to `host`.

Omit `insecure_skip_verify`, `header_budget`, and `inflight`. The client uses its usual defaults. Do not put the member key in a query parameter.

Unknown query keys MUST be ignored (forward compatible). An unknown `type` is an error.

### Examples

One connection, several transports:

```
loft://lt_REPLACE_WITH_MEMBER_KEY@example.com:443/?get=/static/v3/build&ws=/api/v1/sync&h2=/api/v1/tunnel&quic&fp=chrome#bob
```

Try the CDN first for GET and keep the node as a fallback.

```
loft://lt_REPLACE_WITH_MEMBER_KEY@loft.example.com:444/?get=/static/v3/build&ws=/api/v1/sync&h2=/api/v1/tunnel&quic&edge=https://cdn.example.com#Home
```

The client tries `https://cdn.example.com` with `/static/v3/build` first. The fallback GET address is `https://loft.example.com:444`. The `ws`, `h2` and `quic` transports use `loft.example.com:444` throughout.

GET on a CDN (old form, still accepted):

```
loft://lt_REPLACE_WITH_MEMBER_KEY@cdn.example.com/static/v3/build?type=get&cdn=yandex&fp=chrome#Home
```

becomes:

```yaml
name: Home
kind: loft
token: "lt_REPLACE_WITH_MEMBER_KEY"
select: auto
outbounds:
  - name: Home
    type: get
    cdn: yandex
    url: https://cdn.example.com
    path: /static/v3/build
    fingerprint: chrome
```

WebSocket:

```
loft://lt_REPLACE_WITH_MEMBER_KEY@app.example.com/api/v1/sync?type=ws&fp=chrome#Office
```

→ `url: wss://app.example.com/api/v1/sync`.

QUIC, no path:

```
loft://lt_REPLACE_WITH_MEMBER_KEY@app.example.com:443?type=quic#Fast
```

→ `url: https://app.example.com:443`.

### Export

When you share a connection, the client generates a `loft://` link with a query parameter for each loft transport. To share several connections or a mix of connection types, export a `.loft` file ([§8](#8-loft-file)). The link contains the member key. Display it only on the device and never log it.

iOS registers URL scheme `loft`. Android registers the same intent filter. Sailfish (and Aurora) registers `x-scheme-handler/loft`. A tap on `loft://…` in Messages opens the app and offers import.

---

## 3. Camera and file

| Source | API |
|--------|-----|
| QR code scanned with the camera (iOS) | `AVCaptureMetadataOutput` object type QR. `NSCameraUsageDescription`. |
| Photo | Select an image with `PHPicker` on iOS, Photo Picker on Android or the Open dialog on macOS. The client reads the QR code from the image. |
| File | The client reads QR codes from images and checks other files (`public.plain-text`, YAML, `.loft`, `.vpn`) using the rules in §1. |

After recognizing a link, the client displays the **name**, **kind**, **transport** and **host** for confirmation. It hides the token. Saving writes the credentials to Keychain and the YAML configuration to the App Group. Tap Connect separately to start the session.

---

## 4. Import behavior

Import links complement `.loft` files. They require no new Hello or Status capability or mux command. The client reads a link once and does not poll it for subscription updates.

---

## 5. VLESS

The client accepts standard VLESS links. The connection type is `vless`. Transport is the VLESS `type` / `security`. Supported: TCP+TLS, REALITY, Vision (`xtls-rprx-vision`), XHTTP. List subtitle: `vless · reality · host.example.com`.

```
vless://<uuid>@<host>[:port]?security=…&sni=…&type=…&flow=…&pbk=…&sid=…&fp=…#Name
```

Parse with the same rules as `internal/vless` (`ParseURL`): `security` `tls` / `xtls` / `reality`, `type` (`tcp`, `xhttp`), `flow` containing `vision`, `pbk` / `sid` imply Reality. Default port 443.

The editor has two views of that same share, as in v2rayN / NekoBox / Hiddify / 3x-ui:

- **Link** — one `vless://` line (paste from a panel or Telegram).
- **Manual** — address, port, UUID, TLS/REALITY, TCP/XHTTP, then the fields that mode needs (SNI, fingerprint, `pbk` / `sid`, Vision, XHTTP path/Host).

Manual mode generates a `vless://` link. A pasted link that this version does not support (`ws`, `grpc`, `kcp`) stays intact until the user switches to Manual.

On iOS and Android, VLESS uses the same system VPN configuration as loft. The shared engine starts the VLESS client in `clients/mobile/engine.go`.

---

## 6. Trojan

The client accepts standard Trojan links from trojan-gfw and Xray. The connection type is `trojan`. Password is the URI userinfo. Supported: TCP+TLS, REALITY, XHTTP stream-one, UDP ASSOCIATE. WS, gRPC and kcp are unsupported. List subtitle: `trojan · reality · host.example.com`.

```
trojan://<password>@<host>[:port]?security=…&sni=…&type=…&pbk=…&sid=…&fp=…#Name
```

The Go client (`internal/trojan.ParseURL`) defaults to TLS on port 443. It accepts `security=tls`, `security=xtls` (an alias for TLS) and `security=reality`. Setting `pbk` or `sid` selects REALITY. The client rejects `http://`, `security=none` and empty, repeated or unknown `security` values. The supported transports are `type=tcp` and `type=xhttp`. The `allowInsecure=1` option skips certificate verification but still requires encryption. Vision is available only with VLESS.

On iOS and Android, Trojan uses the same system VPN configuration as loft. The implementation is in `internal/trojan`.

---

## 7. SSTP

SSTP uses the same system VPN configuration as loft. The connection type is `sstp`. Transport is TLS + PPP. List subtitle: `sstp · tls · vpn.example.com`. Code: `internal/sstp`. SSTP support is independent of the loft/1.0 capabilities.

```
sstp://<user>:<password>@<host>[:port][/path]?sni=…&pap=1#Name
```

Default port **443**. Default path empty (the client uses the usual SSTP Connect URI). `user` and `password` are percent-encoded. Query `sni` is TLS ServerName; `pap=1` allows PAP/CHAP-MD5 (default is MSCHAPv2 only).

YAML mapping (same as macOS export):

```yaml
name: Office
kind: sstp
username: alice
password: "secret"
outbounds:
  - name: Office
    type: sstp
    url: https://vpn.example.com
```

The client also accepts a `.vpn` file containing a JSON object with host, user and password. When the network changes, SSTP reconnects and IPCP may assign a new IP address.

---

## 8. `.loft` file

The iOS, Android, macOS and Sailfish apps share this YAML format. **Keep the file private. It contains connection credentials.**

The client accepts two layouts.

### One connection

This layout follows `client.yaml` with the optional field `kind`. Omit `kind` and infer it from `outbounds[].type` (`get`/`ws`/`h2`/`quic`/`h3`/`l3` → `loft`, `sstp` → `sstp`, `vless` → `vless`, `trojan` → `trojan`).

```yaml
name: Home
kind: loft
token: "lt_REPLACE_WITH_MEMBER_KEY"
select: auto
outbounds:
  - name: cdn
    type: get
    url: https://cdn.example.com
    path: /static/v3/build
```

### Several connections

Top-level `connections:` is a list. Each item is one connection of any kind. One file MAY mix loft, SSTP, VLESS, and Trojan.

```yaml
connections:
  - name: Home
    kind: loft
    token: "lt_REPLACE_WITH_MEMBER_KEY"
    select: auto
    outbounds:
      - name: cdn
        type: get
        url: https://cdn.example.com
        path: /static/v3/build
  - name: Office
    kind: sstp
    username: alice
    password: "secret"
    outbounds:
      - name: Office
        type: sstp
        url: https://vpn.example.com
  - name: Travel
    kind: vless
    outbounds:
      - name: Travel
        type: vless
        url: vless://11111111-2222-4333-8444-555555555555@de1.example.com:443?security=tls&sni=de1.example.com
  - name: Edge
    kind: trojan
    password: secret
    outbounds:
      - name: Edge
        type: trojan
        url: trojan://secret@de1.example.com:443?security=tls&sni=de1.example.com
```

A document MUST NOT combine a top-level `token:` / `outbounds:` with a non-empty `connections:`.

The client saves each imported connection as a separate profile. On phones, only one tunnel can be active at a time. On macOS, several sessions can run concurrently.

### Export

| What is selected | File |
|------------------|------|
| One connection, one front | QR / paste `loft://` (or `sstp://` / `vless://` / `trojan://`) |
| One connection, several transports | `Name.loft` (single document) |
| The selected connection | `Name.loft` (single document) |
| Several or all connections | `Family.loft` (`connections:`) |

To export a connection on iOS or Android, use the button next to its status indicator or press and hold the connection in the list. On macOS, use the row’s context menu. Settings MAY also offer an option to export all connections.

Each entry shows the **connection type · transport · host**.

---

## 9. Route profiles

The client stores signed address lists (§10.3) as a SplitStore JSON document (`src=op`). This document represents a **route profile**. The connection importer MUST reject it. Otherwise, the empty token in `loft://routes` could create a connection named `routes`.

```
loft://routes/<base64url(SplitJSON)>
```

`ParseRoutes` also accepts the SplitJSON object itself and YAML:

```yaml
kind: routes
name: RU direct
dns: 77.88.8.8
src: op
zones:
  - id: local
    name: Local
    builtin: true
services:
  - id: ru
    name: Russia
    zone: local
    src: op
    cidrs: ["5.255.255.0/24"]
    domains: ["yandex.ru"]
```

Another supported YAML form uses `kind: routes` and a `profile:` field containing the same base64url-encoded data. In Lists, **+ Import profile** adds the profile to the catalog without switching the active profile. A profile received from the operator during a session (`lists_inline`) replaces the read-only `op` entry.
