# ConnMan plugin · loft

**English** · [Русский](README_ru.md) · [中文](README_zh.md)

This guide covers the loft plugin’s ConnMan interface and installation paths.

`connman-vpnd` manages the TUN interface. This plugin registers type **loft**, starts `loft-connman`, and reports the overlay IP address, DNS settings and MTU through the notification script. `loft-front` attaches to the named TUN interface (`-tun NAME -tun-noexec`) and does not configure addresses or routes.

## Components

| File | Role | Install |
|------|------|---------|
| `loft-plugin.c` | ConnMan VPN driver. Type name `loft`. | `%{_libdir}/connman/plugins-vpn/loft.so` |
| `loft-connman.c` | VPN client: spawn loft-front and pass STATUS fields to the script as environment variables. | `%{_libexecdir}/harbour-loft/loft-connman` (Aurora: `app.loft.aurora`) |
| `loft-script.c` | D-Bus notify `ss a{ss}` (OpenVPN contract). | `%{_libdir}/connman/scripts/loft-script` |
| `loft.conf` | `[VPNBinary]` User/Group. | `/etc/connman/vpn-plugin/loft.conf` |
| `../settings/*.qml` | Settings → Networking type **Loft**. | `%{_datadir}/sailfish-vpn/loft/` |

The plugin passes `Host`, `Loft.Token`, `Loft.URL`, `Loft.Type`, `Loft.Path`, `Loft.CDN`, `Loft.User` and `Loft.SNI` to the helper. The helper accepts `Loft.Config` as `--config` but does not read the file.

To prevent a routing loop, ConnMan uses `Host` or `--host` as `trusted_ip` and routes traffic to that endpoint outside the tunnel before changing the default route.

The GUI never opens `/dev/net/tun`. The `.so` compiles against the Sailfish or Aurora SDK (`connman-devel`). Dist does not build it on macOS.

Plan: [../PLAN.md](../PLAN.md). Integration: [../../../docs/sailfish.md](../../../docs/sailfish.md).
