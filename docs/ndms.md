# loft on KeeneticOS

**English** · [Русский](ndms_ru.md) · [中文](ndms_zh.md)

This guide describes how the loft client integrates with KeeneticOS. Client: [clients/NDMS/](../clients/NDMS/). Plan: [clients/NDMS/PLAN.md](../clients/NDMS/PLAN.md). Prototype: [clients/NDMS/design/index.html](../clients/NDMS/design/index.html). Protocol: [protocol.md](protocol.md).

You need KeeneticOS 5.0 or later, the OPKG and TUN/TAP components, and Entware on NAND or an EXT4-formatted USB drive. Run `make -C clients/NDMS ipk` for aarch64 or `make -C clients/NDMS ipk-all` for all supported architectures. Each `loft-ndms-<version>-{aarch64,armv7,mipsel}.ipk` package comes with a `.sha256` checksum file. Install the package with `opkg` and open `http://<lan>:8090/`.

If the macOS wizard needs to prepare Entware or TUN/TAP before connecting over SSH, it signs in to the KeeneticOS API over HTTPS. The Mac must trust the router’s certificate, and the certificate must be valid for the local IP address you entered. If the router cannot meet these requirements, install the components and Entware manually, then run the wizard again.

---

## 1. Packet flow

KeeneticOS routes packets according to connection priorities, policies and DNS routes. The loft client handles the tunnel transport.

```
LAN host
  → Keenetic policy
      → OpkgTun0  (NDM interface, description Loft)
          → loft TUN  (no default route)
              → loft  get|ws|h2|quic|h3
                  → TLS 1.3 → CDN or node
```

Each connection (loft, VLESS or Trojan) has a separate interface such as OpkgTun0 or OpkgTun1. All enabled connections remain active. Keenetic selects one according to the configured priorities. SSTP uses the built-in Keenetic client.

## 2. OpkgTun

KeeneticOS 5.0+ maps Entware TUN/TAP into NDM (`OpkgTun` / `OpkgTap`) and allows those interfaces in connection policies and static routes.

The example shows the `ndmc` commands for `OpkgTun0` with the default MTU. Replace `<overlay-ip>` with the assigned address. Before `up` the client also adds routes for the endpoints and any configured segments.

```
interface OpkgTun0
interface OpkgTun0 description "Loft"
interface OpkgTun0 security-level public
interface OpkgTun0 ip address <overlay-ip> 255.255.255.255
interface OpkgTun0 ip global auto
interface OpkgTun0 ip mtu 1280
interface OpkgTun0 ip tcp adjust-mss pmtu
interface OpkgTun0 up
system configuration save
```

Configure routes with `ndmc`. Avoid running `ip route` from the shell because NDM rebuilds the routing tables and overwrites manual changes.

The client first asks `ndmc` to create the persistent interface, then opens `opkgtunN`. NDM manages routing. Loft does not install a default route or enable the kill switch.

## 3. Split routing

Configure split routing in the Keenetic web interface.

- Under **Connection priorities**, add Loft to the main policy or a named policy.
- Assign **policies to devices or segments**. For example, route phones through Loft and IoT devices through your ISP.
- For **DNS routes**, select Loft as the gateway for the domain list.

By default, the router ignores the lists the controller publishes through `use:`. An operator can enable them explicitly.

## 4. Preventing routing loops

A `0/0` policy through Loft also sends GET/WS traffic to the CDN or node through the tunnel. Before the interface comes `up`, route the endpoint addresses through the ISP interface, as you would for a WireGuard endpoint. Desktop clients exclude these addresses from TUN. On Keenetic, loft uses `ndmc` to create host routes for them.

## 5. Panel authentication

For direct access at `http://<lan>:8090/`, the daemon checks the browser’s session cookie at `/auth`. On KeeneticOS 5 and later it uses the router’s private IPv4 address. For older or unidentified firmware it uses the configured loopback URL (default `http://127.0.0.1/auth`).

The daemon accepts HTTP 200 even if the response omits the role. It rejects guest and read-only accounts. If the session has expired, sign in again through Keenetic. The RCI URL defaults to `http://127.0.0.1:79/rci/show/ip/route`.

If KeeneticOS 5.2 returns the `x-ndw4-authenticate` header, the panel uses the one-time token supplied during redirection.

## 6. Integration with KeeneticOS

At startup, `S99loft` tries to add `/apps/loft/` to the generated nginx configuration. If successful, nginx checks the Keenetic session and proxies requests to `127.0.0.1:8090`. If the router regenerates the configuration, restart the service to restore the path. Direct access on port 8090 remains available.
