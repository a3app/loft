# loft on iOS

**English** · [Русский](ios_ru.md) · [中文](ios_zh.md)

This guide describes the iPhone client and planned support for Apple TV (tvOS 17+). Catalog: [clients/iOS/](../clients/iOS/). Plan: [clients/iOS/PLAN.md](../clients/iOS/PLAN.md) (Apple TV is phase 6). Prototype: [clients/iOS/design/index.html](../clients/iOS/design/index.html). Protocol: [protocol.md](protocol.md). Import URI: [share.md](share.md).

The app source is in [`clients/iOS/`](../clients/iOS/). Run `make ios` to build the macOS launcher (`dist/clients/iOS/loft.app`) and the unsigned simulator app (`iphonesimulator/loft.app`). Double-click the launcher to start the `loft-ios` simulator. An IPA for a physical device requires the Packet Tunnel entitlement.

---

## 1. Two processes

iOS controls when a Personal VPN tunnel can run, including On Demand connections. Only one tunnel can be active at a time. The Go engine implements the transport protocols.

```
app (Safari, Mail, …)
  → UTUN owned by Network Extension
      → NEPacketTunnelProvider  (appex app.loft.ios.packet-tunnel)
          → clients/mobile
              → loft  (get|ws|h2|quic|h3|l3)
              → SSTP  TLS + PPP, IP from IPCP
              → VLESS / Trojan  (TCP / XHTTP)
                  → exclude server IP from the tunnel
```

The app (`app.loft.ios`) saves profiles in the shared App Group and calls `startVPNTunnel`. The extension handles loft, SSTP, VLESS and Trojan. For IKEv2, use the VPN client in Settings.

## 2. Packet Tunnel

The provider builds `NEPacketTunnelNetworkSettings` from the engine’s `Snapshot`.

| `Snapshot` | Network settings |
|--------|----------|
| `ip` / prefix | `NEIPv4Settings` with the assigned address and subnet mask. An invalid prefix falls back to /24. |
| overlay `gateway` | `tunnelRemoteAddress`, falling back to the assigned IP if the gateway is empty |
| `mtu` | Set `settings.mtu` only for positive values. |
| `dns` | `NEDNSSettings` |
| `routes`, `frontIPs` | Additional IPv4 routes and endpoint addresses to exclude |

The provider adds the IPv4 default route and valid prefixes from `routes` to `includedRoutes`. It adds each IPv4 address from `frontIPs` to `excludedRoutes` as a /32 so that connections to the servers stay outside the tunnel.

Hold sets `includeAllNetworks`. During an interruption, the extension can install IPv4 and IPv6 default routes into the tunnel, discard packets and keep the last known server IPv4 addresses reachable for reconnection.

## 3. Switching networks

When switching between Wi-Fi and cellular data, the extension calls `NotifyPathChange`. GET recreates its HTTP/2 connection pool and keeps its session ID. Other standalone mux transports resume with a new `0x02` handshake and the same `instance_id`. SSTP, VLESS and Trojan reconnect. If IPCP assigns a new address, the provider reapplies the tunnel settings.

The macOS and command-line clients handle network changes the same way. No additional protocol capability is required. The Packet Tunnel extension skips `WatchPath` because it would see the overlay as the outbound network.

## 4. Identifiers

| | |
|--|--|
| App | `app.loft.ios` |
| Packet Tunnel | `app.loft.ios.packet-tunnel` |
| App Group | `group.app.loft` |
| VPN type | Personal VPN (Packet Tunnel) |

Enable Network Extensions → Packet Tunnel and App Groups in the Apple Developer portal. TestFlight builds use the same identifiers.

The extension and `clients/mobile` require **iOS 15 or later**. The SwiftUI host app requires **iOS 16 or later**. App Store submissions use Xcode 26 and the iOS 26 SDK. The earliest deployment target this toolchain supports is iOS 15.

The app registers the `loft` URL scheme for `loft://…` links. Scan a QR code with the camera, select an image in Photos or Files, or open a `.loft` file with one or more connections. See [Import formats](share.md).

## 5. iOS limitations

Traffic from other apps goes through the system VPN. The iOS client has no local SOCKS5 listener.

The IPA omits the macOS components `loft-front` and `loft-priv`.
