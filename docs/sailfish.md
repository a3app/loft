# loft on Sailfish OS

**English** · [Русский](sailfish_ru.md) · [中文](sailfish_zh.md)

This guide describes how loft integrates with ConnMan on Sailfish OS. Catalog: [clients/Sailfish/](../clients/Sailfish/). Plan: [clients/Sailfish/PLAN.md](../clients/Sailfish/PLAN.md). Prototype: [clients/Sailfish/design/index.html](../clients/Sailfish/design/index.html). Protocol: [protocol.md](protocol.md). Import URI: [share.md](share.md).

OMP packages this client for Aurora OS: [aurora.md](aurora.md), [`clients/Sailfish/aurora/`](../clients/Sailfish/aurora/).

The repository includes the QML app and the ConnMan plugin. The Dist workflow does not build the graphical client.

---

## 1. Client components

Sailfish OS manages the TUN interface through ConnMan. Only one VPN connection can be active at a time. The QML app saves the YAML configuration and asks ConnMan to connect. `loft-front` handles the network protocols.

```
apps
  → tun owned by connman-vpnd
      → ConnMan loft plugin  (harbour-loft or app.loft.aurora)
          → loft-front
              → loft  (get|ws|h2|quic|h3|l3)
              → SSTP  TLS + PPP, IP from IPCP
              → VLESS / Trojan
                  → exclude server IP from the tun
```

The QML app saves the input as `client.yaml` and asks ConnMan to connect over D-Bus (`net.connman.vpn`). It accepts loft, SSTP, VLESS and Trojan. Use the system VPN settings for OpenVPN.

The `loft-connman` helper calls exec to run `loft-front -tun NAME -tun-noexec`. ConnMan applies the address, DNS settings and routes supplied by the notify script.

Sailfish OS is based on GNU/Linux and runs the same `loft-front` executable as the macOS client. The bindings in `clients/mobile` are unnecessary.

## 2. TUN

Once the session is established, the plugin passes the settings from loft Status or SSTP IPCP negotiation to ConnMan.

| Status | ConnMan |
|--------|---------|
| `ip` | IPv4 address with a fixed `255.255.255.0` mask |
| `gateway` | Peer address (`ifconfig_remote`) |
| `mtu` | `tun_mtu` (default 1280) |
| `dns` | nameservers |
| `trusted_ip` | Server address from `--host` or the connection URL |

The plugin passes the server address to ConnMan to keep the transport outside TUN. The notification script supplies IPv4 and DNS settings. It does not configure IPv6 or translate application zones into ConnMan routes.

ConnMan manages the system routes. If the app falls back to SOCKS5, only applications configured to use the proxy send traffic through it.

## 3. Switching networks

On a network change, `loft-front` reopens GET sockets with the same session ID. Other standalone mux transports can resume with `0x02` and the same `instance_id`. SSTP reconnects and renegotiates PPP.

The macOS and command-line clients handle network changes the same way. No additional protocol capability is required.

## 4. Identifiers

| | Sailfish | Aurora |
|--|----------|--------|
| App | `harbour-loft` | `app.loft.aurora` |
| Helper | `loft-front` in the RPM | same |
| VPN client | `loft-connman` (ConnMan Task) | same |
| ConnMan type | `loft` | `loft` |
| VPN connection name | **Loft** | **Loft** |
| URL scheme | `loft` | `loft` |
| SDK | Sailfish SDK (`sfdk`) | Aurora SDK (`mb2`) |
| CMake | `-DLOFT_OS=sailfish` | `-DLOFT_OS=aurora` |

Build `loft-front` for **linux/arm64**. The interface uses Qt 5 and QML with Silica components. If the static executable is incompatible with glibc, rebuild it in the target OS’s Build Engine.

## 5. Packaging and fallback mode

If the ConnMan connection cannot be started, the app tries to start `loft-front` with a SOCKS5 proxy on `127.0.0.1:1080`.

macOS `loft-priv` does not ship in the RPM. ConnMan creates the TUN interface.
