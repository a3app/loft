# loft on RouterOS

**English** · [Русский](mikrotik_ru.md) · [中文](mikrotik_zh.md)

This guide covers the loft container for MikroTik routers. Catalog: [clients/MikroTik/](../clients/MikroTik/). Prototype: [clients/MikroTik/design/index.html](../clients/MikroTik/design/index.html). Protocol: [protocol.md](protocol.md).

Download `loft-mikrotik-<ver>-<arch>.tar` (amd64, arm64 or armv7) from GitHub Releases, or pull `ghcr.io/a3app/loft-mikrotik:<ver>` or `:latest`. For a local build use `make -C clients/MikroTik image GOARCH=arm64`. Other accepted values are `amd64` and `arm` (ARMv7).

---

## 1. Packet flow

RouterOS routes packets using mangle rules, routing tables and address lists. The loft client handles the tunnel transport.

```
LAN host
  → SOCKS 172.31.20.2:1080            (always, after socks5)
  → [tun up] mangle list loft-lan
      → table loft → 172.31.20.2
          → loft TUN
              → loft  get|ws|h2|quic|h3  on veth-loft
                  → TLS 1.3 → CDN or node
```

RouterOS provides its own SSTP, WireGuard, IPsec and L2TP clients. The loft container runs separately from the VPN clients listed in Winbox.

## 2. Container setup

Install the `container` package on RouterOS 7.12 or later (arm, arm64, x86 or CHR). Set `device-mode container=yes` once, then press Reset. On CHR, power the virtual machine off and on again. Use a disk such as `disk1` for `root-dir` and `tmpdir`. Never use NAND for these directories.

For the archive installation, copy the image to `disk1/loft/loft.tar` and the edited `clients/MikroTik/pack/client.yaml` to `disk1/loft/data/client.yaml`. Run `check.rsc` and then `install.rsc` from the same directory in the RouterOS terminal. Change `:local disk` if needed. The following list summarizes the resulting configuration.

```
/interface/veth        veth-loft  172.31.20.2/24  gw 172.31.20.1
/interface/bridge      br-loft
/ip/address            172.31.20.1/24 on br-loft
/ip/firewall/nat       masquerade src 172.31.20.0/24
/container             name=loft  mount /data  file=loft.tar
```

The container starts with `loft -c /data/client.yaml -if 172.31.20.1`. The `-if` option specifies the veth gateway address. loft selects the interface whose subnet contains that address. RouterOS preserves the name `veth-loft` inside the container, so there is no `eth0`. The management page at `http://172.31.20.2:8090/` saves settings to the YAML file. The image is built from scratch and contains a CA certificate store and a statically linked Linux binary, `loft`.

## 3. SOCKS without TUN

With `listen.socks5: 0.0.0.0:1080`, the SOCKS5 proxy at `172.31.20.2:1080` works even without TUN. Clients on the LAN can use a browser, curl or SSH with `-o ProxyCommand`. RouterOS itself has no built-in SOCKS client. The proxy requires no password. If you only need the gateway, set `listen.socks5: off` or disable the proxy on the management page. You can also change the port there. Restart the container to apply either change.

If you use only SOCKS, do not run `policy.rsc`.

## 4. Gateway mode

Some RouterOS containers lack `/dev/net/tun`. Configure the following rules only after `tun up` appears in the log.

- Set the default route in table `loft` to use `172.31.20.2` as the gateway.
- Set the LAN prefix in the `loft-lan` address list.
- In the mangle prerouting chain, match the source list and destinations satisfying `!172.31.20.0/24` and `dst-address-type=!local`. Use mark-routing to apply the `loft` mark. Without `!local`, traffic to the router’s DNS, WebFig and Winbox services would enter the tunnel.

The default route on RouterOS stays unchanged. Without TUN, routing 0/0 through the container would create a loop because its default gateway is the RouterOS veth gateway.

**Choose `nat` or `route`.** Inside the container, loft routes 0/1 and 128/1 through TUN. Without a separate return route, replies to LAN hosts would go back into TUN. Set `listen.gateway` in `client.yaml` and `:local mode` in `policy.rsc` to the same mode. Both modes use table 176, whose default route goes through the veth gateway.

| | `nat` (default) | `route` |
|--|--|--|
| RouterOS | masquerade `loft-lan` → `br-loft` (rule `loft-lan-nat`) | no masquerade |
| loft | One rule selects table 176 for packets from `172.31.20.2`. SOCKS and the management page can then reply to hosts outside `loft-lan` (other VLANs, VPN clients or forwarded ports). | Two rules select table 176 for packets leaving TUN and for replies from `172.31.20.2` (SOCKS and the management page). |
| Source addresses in the container | `172.31.20.1` for every LAN host | Each host’s original address |
| When to use | The container does not need to identify individual hosts | The container needs to distinguish LAN hosts or you plan to allow access from the overlay to the LAN |

On a Keenetic VPN server, the equivalent setting is “NAT for clients”. Use `route` only on a dedicated gateway. On a Linux host with IP forwarding enabled, this rule would allow other overlay members to route traffic through the host. If loft uses `nat` and RouterOS uses `route`, LAN clients lose internet access. SOCKS continues to work.

## 5. Management page and WAN interface

Set `listen.http: 0.0.0.0:8090` to enable the management page. It shows the connection status and lets you configure the key, URL, transport and uplink. To require a password, set `listen.http_pass`. The page does not use Winbox cookies.

For **Uplink**, enter the RouterOS WAN interface name (`ether1`, `lte1` or `pppoe-out1`). The container always binds transport connections to `veth-loft`. Saving the settings creates `/data/uplink.rsc`. Run the following command to import it.

```
/import disk1/loft/data/uplink.rsc
```

The rule routes traffic from `172.31.20.0/24` through the selected interface using table `loft-wan`. Clearing Uplink removes the rule and restores use of the main table.

## 6. Preventing routing loops

The LAN policy for `0/0` could send loft’s GET/WS connections to the node back into the container. To prevent this, loft binds transport connections to `veth-loft` (`-if 172.31.20.1`) and the mangle rule skips `172.31.20.0/24`. With `kill_switch: false` in YAML, loft still installs two routes covering the default address range inside the container’s network namespace. These routes let the container act as a gateway.

## 7. Supported hardware

| | |
|--|--|
| Runs | arm, arm64, x86, x86_64 — RB5009, hAP ax²/ax³, CCR2004+, CHR |
| Does not run | mipsbe / mmips / smips — hEX, hAP lite, most entry-level models |

Choose the archive that matches `architecture-name` in `/system/resource`. Use the armv7 build for `arm`, the `arm64` build for ARM64 and the `amd64` build for x86 and x86_64.

## 8. Package contents

The image contains the loft client only. It does not install a MikroTik `.npk` package, add a VPN type to Winbox, run loft-node on the router or modify WebFig.
