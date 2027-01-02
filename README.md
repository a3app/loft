<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/brand/svg/loft-mark-on-dark.svg">
  <img src="docs/brand/svg/loft-mark.svg" alt="loft" width="96">
</picture>

# loft

**Private networking over TLS for macOS, Windows, Android and Linux**

[![CI](https://img.shields.io/github/actions/workflow/status/a3app/loft/test.yml?label=ci)](https://github.com/a3app/loft/actions/workflows/test.yml)
[![Release](https://img.shields.io/github/v/release/a3app/loft)](https://github.com/a3app/loft/releases)
[![Downloads](https://img.shields.io/github/downloads/a3app/loft/total)](https://github.com/a3app/loft/releases)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)
![Platform](https://img.shields.io/badge/platform-macOS%20%7C%20Windows%20%7C%20Android%20%7C%20Linux-blue)

**English** · [Русский](README_ru.md) · [中文](README_zh.md)

<p align="center">
<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/brand/platforms/macos-on-dark.svg">
  <img src="docs/brand/platforms/macos.svg" width="24" height="24" align="absmiddle" alt="macOS">
</picture>
<strong>macOS</strong>
<a href="https://github.com/a3app/loft/releases/download/v1.0.72/loft-macos-1.0.72-arm64.dmg">arm</a>
·
<a href="https://github.com/a3app/loft/releases/download/v1.0.72/loft-macos-1.0.72-amd64.dmg">Intel</a>
&emsp;&emsp;
<img src="docs/brand/platforms/windows.svg" width="24" height="24" align="absmiddle" alt="Windows">
<strong>Windows</strong>
<a href="https://github.com/a3app/loft/releases/download/v1.0.72/loft-windows-1.0.72-amd64-portable.zip">x86-64</a>
·
<a href="https://github.com/a3app/loft/releases/download/v1.0.72/loft-windows-1.0.72-386-portable.zip">x86</a>
·
<a href="https://github.com/a3app/loft/releases/download/v1.0.72/loft-windows-1.0.72-arm64-portable.zip">arm64</a>
</p>
<p align="center">
<img src="docs/brand/platforms/android.svg" width="24" height="24" align="absmiddle" alt="Android">
<strong>Android</strong>
<a href="https://github.com/a3app/loft/releases/download/v1.0.72/loft-android-1.0.72.apk">Android</a>
·
<a href="https://github.com/a3app/loft/releases/download/v1.0.72/loft-androidtv-1.0.72.apk">Google TV</a>
&emsp;&emsp;
<img src="docs/brand/platforms/linux.svg" width="24" height="24" align="absmiddle" alt="Linux">
<strong>Linux</strong>
<a href="https://github.com/a3app/loft/releases/download/v1.0.72/loft-clients-1.0.72-linux-arm64.tar.gz">arm64</a>
·
<a href="https://github.com/a3app/loft/releases/download/v1.0.72/loft-clients-1.0.72-linux-amd64.tar.gz">amd64</a>
</p>

</div>

---

**loft** connects devices and networks over TLS. The clients support VLESS, Trojan, SSTP and the loft protocol.

You can use loft on unstable networks and on networks that restrict outbound connections to HTTPS or inspect traffic with deep packet inspection (DPI). The client can resume a session after a brief outage or a network change.

The loft protocol multiplexes application streams over GET, WebSocket, HTTP/2, QUIC or HTTP/3. Depending on the transport, you can deploy the node behind a CDN, reverse proxy or TLS terminator.

The current protocol version is **loft/1.0**. Use **`loft://`** links to share connection settings or set `kind: loft` in YAML.

This repository contains the [protocol specification](docs/protocol.md), the reference node, a web administration panel, desktop and Android apps, and command-line tools for Linux and macOS. The software version is `1.0.72`.

## Contents

- [Operators](#operators)
- [Download](#download)
- [App](#app)
- [Panel](#panel)
- [How it works](#how-it-works)
- [Repository](#repository)
- [Build](#build)
- [Support](#support)
- [License](#license)

## Operators

Use loft to reach a lab network remotely, manage a group of servers or connect two sites. The client sends a TLS ClientHello similar to a browser’s. If an intermediary rewrites the handshake, the connection fails. A request without a valid member key reaches the configured website.

## Download

Download the builds from the [latest GitHub release](https://github.com/a3app/loft/releases/latest). Each filename includes the version number, as in `loft-macos-1.0.72-arm64.dmg`.

### Clients

| | Apple Silicon / arm64 | Intel / amd64 |
|--|--|--|
| <picture><source media="(prefers-color-scheme: dark)" srcset="docs/brand/platforms/macos-on-dark.svg"><img src="docs/brand/platforms/macos.svg" width="20" height="20" align="absmiddle" alt=""></picture> macOS app | [DMG](https://github.com/a3app/loft/releases/download/v1.0.72/loft-macos-1.0.72-arm64.dmg) | [DMG](https://github.com/a3app/loft/releases/download/v1.0.72/loft-macos-1.0.72-amd64.dmg) |
| <picture><source media="(prefers-color-scheme: dark)" srcset="docs/brand/platforms/macos-on-dark.svg"><img src="docs/brand/platforms/macos.svg" width="20" height="20" align="absmiddle" alt=""></picture> macOS CLI | [tar.gz](https://github.com/a3app/loft/releases/download/v1.0.72/loft-clients-1.0.72-darwin-arm64.tar.gz) | [tar.gz](https://github.com/a3app/loft/releases/download/v1.0.72/loft-clients-1.0.72-darwin-amd64.tar.gz) |
| <img src="docs/brand/platforms/linux.svg" width="20" height="20" align="absmiddle" alt=""> Linux CLI | [tar.gz](https://github.com/a3app/loft/releases/download/v1.0.72/loft-clients-1.0.72-linux-arm64.tar.gz) | [tar.gz](https://github.com/a3app/loft/releases/download/v1.0.72/loft-clients-1.0.72-linux-amd64.tar.gz) |
| <img src="docs/brand/platforms/android.svg" width="20" height="20" align="absmiddle" alt=""> Android | [phone APK](https://github.com/a3app/loft/releases/download/v1.0.72/loft-android-1.0.72.apk) · [TV APK](https://github.com/a3app/loft/releases/download/v1.0.72/loft-androidtv-1.0.72.apk) | Same universal APKs |
| <img src="docs/brand/platforms/windows.svg" width="20" height="20" align="absmiddle" alt=""> Windows | [arm64 zip](https://github.com/a3app/loft/releases/download/v1.0.72/loft-windows-1.0.72-arm64-portable.zip) | [x86-64 zip](https://github.com/a3app/loft/releases/download/v1.0.72/loft-windows-1.0.72-amd64-portable.zip) · [x86 zip](https://github.com/a3app/loft/releases/download/v1.0.72/loft-windows-1.0.72-386-portable.zip) |
| <img src="docs/brand/platforms/windows.svg" width="20" height="20" align="absmiddle" alt=""> Windows setup | — | [x64](https://github.com/a3app/loft/releases/download/v1.0.72/loft-windows-1.0.72-x64-setup.exe) · [x86](https://github.com/a3app/loft/releases/download/v1.0.72/loft-windows-1.0.72-x86-setup.exe) |
| iOS | [Source code](clients/iOS/) (in development) | No prebuilt package |

### Routers

| | ARM | x86 / MIPS |
|--|--|--|
| <picture><source media="(prefers-color-scheme: dark)" srcset="docs/brand/platforms/mikrotik-on-dark.svg"><img src="docs/brand/platforms/mikrotik.svg" width="20" height="20" align="absmiddle" alt=""></picture> MikroTik | [arm64 tar](https://github.com/a3app/loft/releases/download/v1.0.72/loft-mikrotik-1.0.72-arm64.tar) · [armv7 tar](https://github.com/a3app/loft/releases/download/v1.0.72/loft-mikrotik-1.0.72-armv7.tar) | [amd64 tar](https://github.com/a3app/loft/releases/download/v1.0.72/loft-mikrotik-1.0.72-amd64.tar) |
| <img src="docs/brand/platforms/keenetic.svg" width="20" height="20" align="absmiddle" alt=""> Keenetic | [aarch64 ipk](https://github.com/a3app/loft/releases/download/v1.0.72/loft-ndms-1.0.72-aarch64.ipk) · [armv7 ipk](https://github.com/a3app/loft/releases/download/v1.0.72/loft-ndms-1.0.72-armv7.ipk) | [mipsel ipk](https://github.com/a3app/loft/releases/download/v1.0.72/loft-ndms-1.0.72-mipsel.ipk) |

### Node

| | Apple Silicon / arm64 | Intel / amd64 |
|--|--|--|
| <img src="docs/brand/platforms/linux.svg" width="20" height="20" align="absmiddle" alt=""> Linux | [tar.gz](https://github.com/a3app/loft/releases/download/v1.0.72/loft-node-1.0.72-linux-arm64.tar.gz) · [deb](https://github.com/a3app/loft/releases/download/v1.0.72/loft-node_1.0.72_arm64.deb) | [tar.gz](https://github.com/a3app/loft/releases/download/v1.0.72/loft-node-1.0.72-linux-amd64.tar.gz) · [deb](https://github.com/a3app/loft/releases/download/v1.0.72/loft-node_1.0.72_amd64.deb) |

### Panel

| | Apple Silicon / arm64 | Intel / amd64 |
|--|--|--|
| <img src="docs/brand/platforms/linux.svg" width="20" height="20" align="absmiddle" alt=""> Linux | [tar.gz](https://github.com/a3app/loft/releases/download/v1.0.72/loft-panel-1.0.72-linux-arm64.tar.gz) · [deb](https://github.com/a3app/loft/releases/download/v1.0.72/loft-panel_1.0.72_arm64.deb) | [tar.gz](https://github.com/a3app/loft/releases/download/v1.0.72/loft-panel-1.0.72-linux-amd64.tar.gz) · [deb](https://github.com/a3app/loft/releases/download/v1.0.72/loft-panel_1.0.72_amd64.deb) |

## App

On macOS, use the menu bar to connect, switch between saved profiles or import settings from a `loft://` link or a `.loft` file. The SOCKS5 proxy and TUN interface run locally.

| Status | Connections |
|:--:|:--:|
| <img src="docs/img/macos/en-status.png" alt="loft status window" width="400"> | <img src="docs/img/macos/en-connections.png" alt="Named connections" width="400"> |

On Android, loft uses `VpnService` and appears as a single VPN in system settings. You can save multiple profiles and import them from `loft://` links or `.loft` files. APKs from GitHub include an updater. Google Play handles updates for store builds. The Android TV app uses the same engine with a Leanback interface.

| Home | Connections |
|:--:|:--:|
| <img src="docs/img/android/en-home.png" alt="loft Android home" width="240"> | <img src="docs/img/android/en-conns.png" alt="loft Android connections" width="240"> |

<img src="docs/img/android/en-tv.png" alt="loft on Android TV" width="640">

The Windows client runs in the tray on Windows 7 SP1 and later (x86 and x64) and Windows 10/11 on ARM. For a portable copy, extract the `-portable.zip` file and run `loft-portable/loft.exe`. If the tunnel service is missing, the client offers to install it when you connect using TUN. Update the client, core and service together.

## Panel

Use the [web panel](server/panel/) to set up a loft server without editing configuration files by hand. You can manage the node, networks, members, IP addresses, upstream connections, domains, DNS records, certificates, mail, packages and panel accounts.

<img src="docs/img/panel/en-overview.png" alt="loft-panel overview" width="800">

## How it works

```mermaid
flowchart LR
    subgraph Client["loft client"]
        App["SSH · browser · curl"] --> In["SOCKS5 / TUN"]
        In --> Mux["mux Open / Data / Close / Dgram"]
        Mux --> Seal["AEAD (optional)"]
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

| Document | Contents |
|--|--|
| [docs/protocol.md](docs/protocol.md) | Protocol specification for client and node implementers. |
| [docs/architecture.md](docs/architecture.md) | Source tree and component responsibilities. |
| [docs/code-tour.md](docs/code-tour.md) | How a connection works, with source references and a glossary. |
| [docs/guide.md](docs/guide.md) | Building, configuring and running loft, including installation on Debian. |
| [docs/panel-api.yaml](docs/panel-api.yaml) | HTTP API for loft-panel (`/api/`, OpenAPI 3.1). Bearer tokens start with `lpt_`. |
| [docs/panel-names.md](docs/panel-names.md) | Obtaining a free subdomain, renewing a lease and deploying the registry. |
| [docs/yandex-cdn.md](docs/yandex-cdn.md) | Setting up Yandex Cloud CDN. |
| [docs/ndms.md](docs/ndms.md) | KeeneticOS Entware client (OpkgTun). [clients/NDMS/](clients/NDMS/). |
| [docs/mikrotik.md](docs/mikrotik.md) | RouterOS 7 container client. Source: [clients/MikroTik/](clients/MikroTik/). |
| [docs/ios.md](docs/ios.md) | iOS Packet Tunnel client. Source: [clients/iOS/](clients/iOS/). |
| [docs/android.md](docs/android.md) | Android VpnService client. Source: [clients/Android/](clients/Android/). |
| [docs/sailfish.md](docs/sailfish.md) | Sailfish OS ConnMan client. Source: [clients/Sailfish/](clients/Sailfish/). The OMP package targets Aurora OS. |
| [docs/aurora.md](docs/aurora.md) | Packaging the Sailfish OS client for Aurora OS. |
| [docs/share.md](docs/share.md) | Import URI `loft://` and `.loft` files (one or several connections). |
| [docs/codeql.md](docs/codeql.md) | Why the project dismissed the CodeQL alerts for SSTP, Trojan, mask and probe. |

## Repository

```
docs/             protocol, architecture, guide
docs/brand        mark and icons
internal/         wire, mux, crypto, transport, overlay
server/           loft-node (controller or relay)
server/panel      loft-panel web admin
clients/go        loft, loft-front, loft-probe, loft-bench
lab/              test environments (panel-dev)
clients/macOS     menu-bar app (launches loft-front)
clients/NDMS      Entware / OpkgTun (loft-ndms)
clients/MikroTik  RouterOS 7 container (image + .rsc)
clients/iOS       Packet Tunnel (thin host + appex)
clients/Android   VpnService (thin Java host)
clients/Windows   tray client (Win7 SP1+, Win32 + loft-service)
clients/Sailfish  ConnMan overlay (Silica; Aurora is the OMP RPM)
clients/mobile    shared Go engine (gomobile bind)
```

## Build

Install Go 1.26.0 or later and run the following commands from the repository root.

```bash
make test
make node       # ./loft-node
make client     # dist/clients/go/loft
make macos BUMP=0  # dist/clients/macOS/Loft.app
make macos-dmg BUMP=0  # dist/clients/macOS/loft-macos-<ver>-{arm64,amd64}.dmg
make macos-dmgs BUMP=0  # both arm and intel DMGs (CI)
make android    # dist/clients/Android/loft.app + loft-tv.app + loft-gtv.app + APKs
make ios        # dist/clients/iOS/loft.app (macOS) + iphonesimulator/loft.app
make windows    # dist/clients/Windows/x64 and x86
make dist       # node tarballs/.deb + CLI archives
```

Pushing a `vX.Y.Z` tag matching `VERSION` starts the Dist workflow. It tests the code and publishes Linux node and panel packages, CLI archives, ad hoc signed macOS DMGs, Windows installers and ZIPs, MikroTik images and Keenetic Entware packages to GitHub Releases. Android and Android TV APKs require both signing secrets. Dist also requests a documentation update on pkg.go.dev. A manual run without a release tag only uploads workflow artifacts.

The files under `server/configs/` and `clients/go/configs/` are templates. First [configure the network, member keys and TLS](docs/guide.md). Start the controller with a node secret in `LOFT_TOKEN` and a prepared data directory.

```bash
./loft-node -c server/configs/server.yaml -dir /var/lib/loft
```

On the client, set `token` to the member key, set the outbound URL and path, and choose a transport enabled on the node. To test SOCKS5 alone, omit `listen.tun`. Run curl in a second terminal.

```bash
./dist/clients/go/loft -c clients/go/configs/client.yaml
curl --proxy socks5h://127.0.0.1:1080 https://example.com
```

Debian package and installer: [server/debian/README.md](server/debian/README.md).

## Support

Donations help fund independent development of the loft protocol, node and clients.

| | Network | Address |
|--|--|--|
| Bitcoin | Bitcoin | `bc1q3q8vzxta0yegvwkgth44a0n2ee8d9kjtjs738t` |
| Ethereum | Ethereum | `0xEfBF2e1C8B76B6033ab00199Bdf36671ed0Dba3A` |
| Tether | Ethereum (USDT ERC-20) | `0xEfBF2e1C8B76B6033ab00199Bdf36671ed0Dba3A` |
| TRON | TRON | `TQq2CGEZ7rTE7RqA6rhh2H8j24qdUqd5Jx` |
| Tether | TRON (USDT TRC20) | `TQq2CGEZ7rTE7RqA6rhh2H8j24qdUqd5Jx` |
| Litecoin | Litecoin | `ltc1qq93zr9pjst9fy732qjuy0pltze4x4llcv30w79` |
| Zcash | Zcash (transparent) | `t1RCtApkwLxjuG2dmR7SdnHSVR1Xrx2c6Bk` |

ETH and USDT ERC-20 share an Ethereum address. TRX and USDT TRC20 share a TRON address. For USDT, check the network in the table before sending. See [SUPPORT.md](SUPPORT.md) for details.

## License

[Apache License 2.0](LICENSE). You can implement loft/1.0 using the [protocol specification](docs/protocol.md).

macOS, iOS, App Store, Android, Google TV, Windows, Linux, MikroTik, Keenetic and Sailfish are trademarks of their owners. Linux® is the registered trademark of Linus Torvalds in the U.S. and other countries. loft is not affiliated with them.
