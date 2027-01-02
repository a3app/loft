# loft · Sailfish OS

**English** · [Русский](README_ru.md) · [中文](README_zh.md)

The Sailfish OS client uses **ConnMan** to manage a single VPN connection. The QML app manages profiles and displays connection status. `loft-front` runs the session, and `connman-vpnd` manages the TUN interface.

OMP packages the Sailfish client for Aurora OS: [`aurora/`](aurora/) (`app.loft.aurora`). Sailfish RPM: [`sailfish/`](sailfish/) (`harbour-loft`).

Protocol: [docs/protocol.md](../../docs/protocol.md). Integration: [docs/sailfish.md](../../docs/sailfish.md). Aurora flavor: [docs/aurora.md](../../docs/aurora.md). Import URI: [docs/share.md](../../docs/share.md). Plan: [PLAN.md](PLAN.md). UX: [design/DESIGN.md](design/DESIGN.md). Prototype: [design/index.html](design/index.html). [ConnMan plugin](connman/README.md).

The QML app is in this directory. Run `make front` to cross-compile the helper.

## Scope

| On the phone | Role |
|--------------|------|
| loft (get / ws / h2 / quic / h3 / l3) | One ConnMan connection for the loft overlay. |
| SSTP | SSTP uses PPP over TLS and obtains an IP address through IPCP. See `internal/sstp`. |
| VLESS | Paste a `vless://` link. |
| Trojan | Paste a `trojan://` link. See `internal/trojan`. |
| Local SOCKS5 proxy | ConnMan disables SOCKS5. If the app cannot start a ConnMan session, it tries `loft-front` with SOCKS5 on `127.0.0.1:1080`. |
| OpenVPN, IPsec, WireGuard | Configure these protocols under Settings → VPN. |

ConnMan allows one active VPN connection. You can save multiple loft profiles and switch between them.

The client must route traffic to the transport endpoints outside the tunnel to prevent a routing loop.

## Layout

```
clients/Sailfish/
  README.md          this file
  PLAN.md            build phases
  design/            UX spec and HTML mock
  qml/               Silica GUI (thin paste host)
  src/               C++ QProcess → loft-front
  connman/           VPN plugin, loft-connman, notify script
  settings/          Settings → Networking type Loft
  sailfish/          harbour-loft desktop and spec
  aurora/            app.loft.aurora desktop and spec (OMP)
  CMakeLists.txt     -DLOFT_OS=sailfish|aurora
  ../go/cmd/loft-core
```

The session is [`loft-front`](../go/cmd/loft-core/), same helper the macOS app launches. There is no gomobile bind. iOS/Android keep `clients/mobile`.

## Requirements

| | Sailfish | Aurora |
|--|----------|--------|
| OS | Sailfish OS 4.x / 5.x | Aurora OS 5.x |
| GUI | Qt 5 / QML Silica, Sailfish SDK | Qt 5 / QML Silica, Aurora SDK |
| App id | `harbour-loft` | `app.loft.aurora` |
| Helper | `loft-front` `linux/arm64` (`make front`) | same binary, rebuilt if glibc differs |
| CMake | `-DLOFT_OS=sailfish` | `-DLOFT_OS=aurora` (auto if `auroraapp` is found) |

`make front` builds only for Linux arm64. Other architectures need a separate helper build. The i486/x86_64 emulator is for testing QML only.

## Build

```bash
make front          # Go cross: bin/loft-front (linux/arm64, CGO off)
# Sailfish SDK → open clients/Sailfish, -DLOFT_OS=sailfish
# Aurora IDE  → open clients/Sailfish, -DLOFT_OS=aurora
# or, with SDK on PATH:
#   sfdk build          # Sailfish
#   mb2 build           # Aurora (auroraapp present)
```

System type name: **Loft**. Protocol: **loft** / **LOFT**.
