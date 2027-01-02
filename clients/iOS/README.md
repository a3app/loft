# loft · iOS

**English** · [Русский](README_ru.md) · [中文](README_zh.md)

The iOS app manages profiles and displays connection status. A single Packet Tunnel extension runs the Go engine for loft, SSTP, VLESS and Trojan.

Protocol: [docs/protocol.md](../../docs/protocol.md). Integration: [docs/ios.md](../../docs/ios.md). Import URI: [docs/share.md](../../docs/share.md). Plan: [PLAN.md](PLAN.md). UX: [design/DESIGN.md](design/DESIGN.md). Prototype: [design/index.html](design/index.html).

This directory contains the SwiftUI screens (`HomeView` and `SettingsView` with Xcode Canvas `#Preview`) and the Packet Tunnel extension. First run `make -C ../mobile ios` to build the Go bindings. `ContentView` loads the YAML configuration.

## Scope

| On the phone | Role |
|--------------|------|
| loft (get / ws / h2 / quic / h3 / l3) | loft overlay. One `NEPacketTunnelProvider`. |
| SSTP | Same tunnel. TLS + PPP, IP from IPCP. Go `internal/sstp`. Import YAML `type: sstp` or `sstp://`. |
| VLESS | The same tunnel supports VLESS when loft is unavailable. Scan a QR code containing a `vless://` link or open it from a file. |
| Trojan | Import a `trojan://` link to use Trojan through the same Packet Tunnel. |
| Local SOCKS5 proxy | Other apps send traffic through the system VPN. A local SOCKS5 proxy is not provided. |
| IKEv2 and WireGuard | The app does not include these protocols. Configure IKEv2 under Settings → VPN. |

iOS allows one active Personal VPN connection. You can save multiple loft profiles and switch between them.

The client must route traffic to the transport endpoints outside the tunnel to prevent a routing loop.

## Layout

```
clients/iOS/
  README.md          this file
  PLAN.md            build phases (Apple TV = phase 6)
  design/            UX spec and HTML mock
  App/               SwiftUI host: HomeView + SettingsView (Canvas Previews) + YAML ContentView
  PacketTunnel/      Network Extension → clients/mobile
  Loft.xcodeproj
  ../mobile/         shared Go engine (iOS + Android)
```

The session is [`clients/mobile`](../mobile/) (`internal/` + inbound stack) linked into the appex. There is no `loft-front` process. macOS keeps the helper; iOS is in-process in the extension.

## Requirements

| | Version |
|--|--|
| Go engine (`clients/mobile`) | **iOS 15+** (Xcode 26 floor for App Store upload) |
| SwiftUI container | **iOS 16+** (`NavigationStack`, mock) |
| Store upload | Xcode 26+, iOS 26 SDK. Deployment 15 is the toolchain minimum. |

Packet Tunnel requires an entitlement from the Apple Developer Program. The app and its extension share profiles through the `group.app.loft` App Group. Both the device and simulator builds target arm64.

## Build

From the repository root (Xcode, Simulator SDK):

```bash
make ios                 # dist/clients/iOS/loft.app + iphonesimulator/loft.app
make -C clients/iOS sim  # create Simulator loft-ios once
make -C clients/iOS run  # open the macOS wrapper
```

The build creates a macOS launcher, `loft.app`, and an unsigned simulator app, `iphonesimulator/loft.app`. Double-click the launcher to start `loft-ios`, install the app and open it. Intermediate files go to `dist/clients/iOS/`, outside `clients/iOS/`. Device IPA and TestFlight builds are planned. See `~/Library/Logs/loft-ios-simulator.log` for the log.
