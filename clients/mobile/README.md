# loft · mobile engine

**English** · [Русский](README_ru.md) · [中文](README_zh.md)

This package implements session management in Go for **iOS Packet Tunnel** and **Android VpnService**. The phone and TV builds use the same Android AAR. Phase 6 of the iOS plan covers a possible tvOS build for Apple TV. The package uses protocol 1.0 and requires neither a GUI nor a separate `loft-front` process.

iOS catalog: [../iOS/](../iOS/). Android catalog: [../Android/](../Android/). Import URI: [docs/share.md](../../docs/share.md).

## Outbounds

One process, one system VPN row. YAML `outbounds[].type` picks the path:

| type | Wire | Inner IP | Packets |
|------|------|----------|---------|
| `get` `ws` `h2` `quic` `h3` | loft mux | Status overlay | gVisor → `Holder.Open` |
| `l3` | loft IP | Status overlay | H2 CONNECT IP pump |
| `sstp` | TLS + PPP (`internal/sstp`) | IPCP | L3 pump into `sstp.Session` |
| `vless` | VLESS TCP+TLS / REALITY / XHTTP (`internal/vless`) | synthetic / stack | gVisor → VLESS dial |
| `trojan` | Trojan TCP+TLS / REALITY / XHTTP (`internal/trojan`) | synthetic / stack | gVisor → Trojan dial |

Use the operating system’s built-in client for IKEv2. This package does not include WireGuard.

## API

```
NewEngine() *Engine
Start(yaml string) error
Stop()
InjectPacket([]byte) error  // IP from the OS
PullPacket() []byte         // IP to the OS; nil if empty
SetSink(PacketSink)         // exclusive with PullPacket
NotifyPathChange()          // Wi-Fi ↔ LTE from the OS
Snapshot() *Snapshot        // also Status(); IP/IP6, Prefix/Prefix6, Routes, FrontIPs
ParseShare(s) (yaml, error) // loft://, sstp://, vless://, trojan://, YAML, .loft, .vpn
ParseShareAll(s) (yaml, error) // same, every connection joined by ---
```

In full-tunnel mode `WatchPath` would see the overlay as the outbound network, so the platform adapter calls `NotifyPathChange` instead. GET replaces its HTTP/2 connection pool and keeps its session ID. Other standalone loft transports enter Park and resume with a new `0x02` and the same `instance_id`. Additional transports join an active GET session using `0x04` and the paths in Status. SSTP, VLESS and Trojan reconnect. If IPCP assigns a new IP address, the adapter reapplies the tunnel settings. GET allows 8 requests in flight by default (`inflight`), as in loft-front.

`Snapshot.FrontIPs` lists the addresses of the edge host and all outbound servers, including SSTP, VLESS and Trojan, separated by commas. Literal IP addresses are included directly. For hostnames, only IPv4 results are kept. The adapter excludes these addresses from tunnel routes to prevent routing loops.

## Language bindings

```bash
make ios        # build/Mobile.xcframework   (Xcode, iOS 15)
make android    # build/engine.aar           (NDK, API 24, 16 KiB pages)
make ios HIAE=1     # same, with HiAE inner cipher (`-tags hiae`)
```

From the repo root: `make mobile-ios` / `make mobile-android`.

Swift `PacketTunnelProvider` and Java `VpnService` pump packets and install routes/DNS from `Snapshot()`. Android calls `SetProtector` (`VpnService.protect`). iOS excludes front IPs in `NEPacketTunnelNetworkSettings`.

## OS minimums

| | Engine (this package) | GUI | Store upload |
|--|--|--|--|
| iOS | **15+** | **16+** | Xcode 26, iOS 26 SDK |
| Android | **API 24** (7.0) | **API 26** (8.0) | `targetSdk` **36** (Android 16) |

The app sets `minSdk` separately from `targetSdk`. Always-on VPN requires API 24. Notification channels for the foreground `VpnService` require API 26. Since August 31, 2026, [Google Play](https://support.google.com/googleplay/android-developer/answer/11926878?hl=en) has required new phone and tablet apps to target API 36 or later. Native arm64 `.so` libraries in apps targeting API 35 or later must support [16 KiB memory pages](https://developer.android.com/guide/practices/page-sizes).

Sources: `engine.go` (session), `packets.go` (IP pipe), `share.go` (QR / paste), `yaml.go`, `split.go` (hairpin hosts). Bind this package; do not ship a GUI from here.
