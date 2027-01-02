# loft · RouterOS

**English** · [Русский](README_ru.md) · [中文](README_zh.md)

The MikroTik **RouterOS 7** client runs the Linux `loft` command-line tool in a RouterOS `/container`. It is distributed as a container image rather than a MikroTik `.npk` package.

Protocol: [docs/protocol.md](../../docs/protocol.md). Integration: [docs/mikrotik.md](../../docs/mikrotik.md). UX: [design/DESIGN.md](design/DESIGN.md). Prototype: [design/index.html](design/index.html).

## Features

| | |
|--|--|
| SOCKS5 `172.31.20.2:1080` | Available with or without TUN once the container is `running` and the log shows `socks5`. The proxy has no password. To disable it, set `listen.socks5: off` or use the local web interface, where you can also change the port. |
| LAN page `http://172.31.20.2:8090/` | Status, member key, node URL, **RouterOS uplink** (`ether1`, `lte1`, …). Writes YAML and `uplink.rsc`. |
| LAN gateway | After `tun up` appears in the log, run `policy.rsc` to route traffic from the listed LAN addresses through the `loft` table. |
| Fronts | The client binds GET, WS, H2, QUIC and H3 to `veth-loft` (`loft -if 172.31.20.1`) to keep tunnel traffic out of the overlay. |

RouterOS routes packets using mangle rules, routing tables and address lists. The loft client handles the tunnel transport.

## Supported devices

| | |
|--|--|
| Runs | arm, arm64, x86 / CHR — RB5009, hAP ax²/ax³, CCR2004+, CHR |
| Does not run | mipsbe / mmips / smips — hEX, hAP lite, and most entry-level models |

Use RouterOS 7.12 or later with the `container` package. Enable `device-mode container=yes` and confirm once with Reset. Check the disk name with `/disk/print`. The usual name is `disk1`.

## Layout

```
clients/MikroTik/
  README.md          this file
  design/            UX spec and HTML walkthrough
  pack/              Dockerfile, client.yaml, check/install/policy/uplink/uninstall.rsc
  Makefile           linux loft + docker save
```

## Install

Download `loft-mikrotik-<ver>-<arch>.tar` for your device from GitHub Releases. Choose amd64 for CHR or x86, or the appropriate ARM build (arm64 or armv7). You can also build the image locally with Docker.

```bash
make -C clients/MikroTik image GOARCH=arm64   # or arm | amd64
```

Upload the release archive or local `pack/loft-linux-<arch>.tar` as `<disk>/loft/loft.tar`. Set `token` to the member key and `url` to the node URL in `pack/client.yaml`. Upload it as `<disk>/loft/data/client.yaml`.

Open New Terminal on the router and follow these steps.

1. `pack/check.rsc`
2. `pack/install.rsc` (edit `:local disk`)
3. Wait for `/container/print` to show `status=stopped`, then run `/container/start loft`.
4. In `http://172.31.20.2:8090/`, enter the member key, node URL and WAN interface. If the interface changed, run `/import disk1/loft/data/uplink.rsc`.
5. Set the SOCKS proxy to `172.31.20.2:1080`. To use the router as a gateway, wait for `tun up` in the log before running `pack/policy.rsc`.

To remove the container, run `pack/uninstall.rsc`. The YAML file stays on disk.

## Scope limits

The project does not ship a vendor `.npk` package, add a native “Add loft” option in Winbox or run loft-node as an HTTPS origin on the router. RouterOS provides its own SSTP, WireGuard and IPsec clients.
