---
title: loft
lang: en
description: The loft/1.0 protocol, reference implementation and deployment guides for private networks over TLS.
image: https://a3app.github.io/loft/brand/png/github-social-preview.png
---

# loft

**English** · [Русский](README_ru.md) · [中文](README_zh.md)

loft is a private overlay network that uses TLS 1.3. You can use it to access a lab network remotely, manage servers or connect two sites. It multiplexes streams over GET, WebSocket, HTTP/2, QUIC or HTTP/3 and can recover from brief outages and packet loss.

The current protocol version is **loft/1.0**. You can share connection settings using **`loft://`** links.

This site documents the protocol. The [repository](https://github.com/a3app/loft) contains the reference node and clients, released under the Apache License 2.0. The repository’s `VERSION` file records the software version.

## How it works

```mermaid
flowchart LR
    subgraph Client["loft client"]
        App["SSH · browser · curl"] --> In["SOCKS5 / TUN"]
        In --> Mux["mux Open / Data / Close / Dgram"]
        Mux --> Seal["ChaCha20-Poly1305"]
        Seal --> Front["get · ws · h2 · quic · h3"]
    end
    Front -->|"TLS 1.3 HTTPS"| Edge["CDN / reverse proxy"]
    Edge --> Node["loft-node"]
    Node --> Dest["lab · fleet · site"]
```

1. Applications send traffic through a local SOCKS5 proxy or TUN interface. `Holder` keeps both available when the client switches transports.
2. A multiplexer combines the streams into one session. In addition to TLS, loft can encrypt frames with ChaCha20-Poly1305, AES-256-GCM or AEGIS-128L. The `get` transport always uses ChaCha20-Poly1305.
3. With an HTTPS transport, a CDN or reverse proxy can forward requests to the node.
4. If both sides enable `hold` and the connection drops, the node retains the session for `gap_hold_ms` (8 seconds by default). If the client sends a new `0x02` message with the same `instance_id` within that period, it can resume the streams without reopening the TCP connections.

## Documentation

| Document | Contents |
|--|--|
| [protocol.md](protocol.md) | Protocol specification for client and node implementers. |
| [architecture.md](architecture.md) | Source tree and component responsibilities. |
| [code-tour.md](code-tour.md) | How a connection works, with source references and a glossary. |
| [guide.md](guide.md) | Building, configuring and running loft, including installation on Debian. |
| [panel-api.yaml](panel-api.yaml) | HTTP API for loft-panel (`/api/`, OpenAPI 3.1). Bearer tokens start with `lpt_`. |
| [panel-names.md](panel-names.md) | Obtaining a free subdomain, renewing a lease and deploying the registry. |
| [yandex-cdn.md](yandex-cdn.md) | Setting up Yandex Cloud CDN. |
| [ndms.md](ndms.md) | KeeneticOS: OpkgTun, priorities, panel auth. |
| [mikrotik.md](mikrotik.md) | RouterOS 7: container, SOCKS, policy routing. |
| [ios.md](ios.md) | iOS: Packet Tunnel, Personal VPN. |
| [android.md](android.md) | Android: VpnService. |
| [sailfish.md](sailfish.md) | Sailfish OS: ConnMan overlay, loft-front. The OMP package targets Aurora OS. |
| [share.md](share.md) | Importing connections from `loft://` links, `.loft` files and QR codes. A file can contain multiple connections. |
| [aurora.md](aurora.md) | Packaging the Sailfish OS client for Aurora OS. |
| [codeql.md](codeql.md) | Why the project dismissed the CodeQL alerts for SSTP, Trojan, mask and probe. |

| Also | |
|--|--|
| [../README.md](../README.md) | Overview |
| [../server/README.md](../server/README.md) | loft-node |
| [../server/debian/README.md](../server/debian/README.md) | Installer and `.deb` |
| [../clients/README.md](../clients/README.md) | CLI, Windows, macOS, Keenetic, MikroTik, iOS, Android, Sailfish OS |
| [brand/README.md](brand/README.md) | Brand guidelines |

[Download](https://github.com/a3app/loft/releases/latest) · [Source](https://github.com/a3app/loft)
