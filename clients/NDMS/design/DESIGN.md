# loft · Keenetic panel

**English** · [Русский](DESIGN_ru.md) · [中文](DESIGN_zh.md)

Interactive prototype: [`index.html`](index.html). Brand: [`brand/`](../../../docs/brand/). Integration: [docs/ndms.md](../../../docs/ndms.md).

The local web panel manages loft, VLESS and Trojan sessions and saves their settings in YAML. Use the Keenetic interface to configure connection priorities, policies and DNS routes.

---

## 1. Product

Each named connection has its own OpkgTun interface and appears separately in Keenetic. Multiple loft, VLESS and Trojan connections can run at once. Keenetic uses priorities and policies to choose the active route and a fallback if the connection fails.

**Setup steps**

1. Sign in to the Keenetic web interface as an administrator.
2. Open `http://<lan-ip>:8090/`. If the session has expired, sign in to Keenetic again. The browser will return to the panel.
3. Add a connection using a `loft://`, `vless://` or `trojan://` link, manual fields, or an imported file.
4. In Keenetic, open **Network rules → Connection priorities** and assign the connection to a policy. Use **DNS-based routes** to direct traffic for selected domains through it.

The panel uses your existing administrator password. Configure SSTP in Keenetic’s built-in client.

## 2. Screens

| Screen | Contents |
|--------|------|
| Gate | Checking Keenetic session. 401 → stock `/` with `return=`. |
| Connections | List: lamp, name, kind · front · OpkgTunN, state tag (up / error / off), on/off switch. Buttons: Import, Add. When a newer package is out, an “Available X · Update” strip on top opens Package. |
| Status | Per connection: state, overlay IP / gateway, MTU, node (with “N more in reserve” from the roster), live front, agreed QUIC mode, bytes. Stop, Fronts (opens the connection on Advanced), “Keenetic priorities”. |
| Connection · loft | Name; type segment loft / VLESS / Trojan; mode segment **Link / Manual** as in the desktop clients. Link: `loft://` address. Manual: access key, host and port, how to connect (GET · WS · H2 · QUIC · H3 · L3), path. Tab **Advanced**: fronts get / ws / h2 / quic / h3 / l3 as on/off ticks (loft picks the try order, `select: auto`), **QUIC mode** for quic, h3 and l3 (Off / BBR / Fixed rate with ↑ and ↓ Mbit/s; the node agrees in Status), live front and intersection with `caps`. Save, Back, Delete. |
| Connection · VLESS | The same form accepts a link or manual settings. Link: `vless://`. Manual: UUID, host and port, security TLS / REALITY, transport TCP / XHTTP, TLS host name, TLS fingerprint, public key, short ID, Vision. |
| Connection · Trojan | The same form accepts a link or manual settings. Link: `trojan://`. Manual: password, host and port, security TLS / REALITY, transport TCP / XHTTP, TLS host name, TLS fingerprint, public key, short ID. |
| Import | Drop or pick one or more files (`client.yaml`, `.loft`, `.vpn`, a QR picture) or paste text. Creates a new connection with the next free OpkgTun. |
| Journal | Last 80 lines from all connections, prefixed by name. Keys are shortened. |
| Package | Shows the architecture and the installed and available versions. Automatic and manual updates use the channel selected at build time. The panel downloads the matching `.ipk`, verifies its SHA-256 checksum, installs it with `opkg` and restarts the sessions. |

## 3. Keenetic interface

The prototype shows two pages of the standard Keenetic interface on port `:80`.

- **Other connections** lists each connection separately (Loft Home = OpkgTun0, VLESS NL = OpkgTun1). The switch sets the NDM interface state to `up`. The panel’s Start button starts the session first, then `ndmc` sets the interface to `up`.
- **Priorities:** example policies (“Laptops”: Loft Home → VLESS NL, ISP off; “TV”: VLESS NL → ISP), plus a note that split routing lives in DNS-based routes.

The panel never writes priorities, policies, or DNS-based routes. Node route profiles are not applied on the router.

A future version may add a dashboard card linking to `:8090`. The link can vary by firmware version. Settings remain in the local panel.

## 4. Page

The prototype follows the `lanui` v2 design for connections, imports, editing loft, VLESS and Trojan profiles, logs and updates. Keenetic has its own page (`web/index.html`) with OpkgTun names and a link to connection priorities. It uses the Keenetic administrator session. The MikroTik page (`clients/go/lanui`) includes the WAN interface and `uplink.rsc`.

## 5. Visual design

The prototype uses the macOS app’s palette and typeface (Ink #1A1714, Lamp #E8B84A, Paper #E8DFD2 and Avenir Next). The Keenetic interface retains its light background.

Type: headings Demi, body Regular, keys SF Mono. Connected = lamp on. Error = red lamp. Off = stone.

The language menu offers English, Russian and Chinese. The prototype supports English and Russian.

Listen address shown in the footer: `http://192.168.1.1:8090/` — LAN only.

## 6. Copy

Field names come from the desktop clients (`clients/macOS/lang`).

| EN | RU | 中文 |
|----|----|----|
| Checking Keenetic session… | Проверяем сессию Keenetic… | 正在检查 Keenetic 会话… |
| Connections | Подключения | 连接 |
| Link / Manual | Ссылка / Вручную | 链接 / 手动 |
| loft:// address | Адрес loft:// | loft:// 地址 |
| Access key | Ключ доступа | 访问密钥 |
| How to connect | Как подключаться | 连接方式 |
| vless:// link | Ссылка vless:// | vless:// 链接 |
| Every enabled connection keeps its session up. Keenetic priorities pick which one carries traffic. | Все включённые подключения остаются активными. Выбор маршрута зависит от приоритетов Keenetic. | 所有已启用的连接都会保持在线。Keenetic 根据优先级决定使用哪条连接传输流量。 |
| Split routing and fallback live in Keenetic | Раздельная маршрутизация и запасной канал — в Keenetic | 分流和故障转移由 Keenetic 管理 |
| SSTP is the stock Keenetic client | SSTP — штатный клиент Keenetic | SSTP 使用 Keenetic 自带的客户端 |

## 7. Desktop installer

This section describes the prototype. The [Mac setup wizard](../README.md) includes the installation packages and offers both web and SSH installation.

Prototype: [`install.html`](install.html). The installer runs on the administrator’s computer, independently of Keenetic and the web panel on `:8090`.

It finds a Keenetic on the LAN, signs in with the web-admin password, and installs the Entware `.ipk` for that router’s architecture (`aarch64-3.10`, `armv7-3.2` soft-float, `mipsel-3.4` soft-float) from the latest `a3app/loft` release after the `.sha256` check.

It does not download Keenetic firmware components. If OPKG or TUN/TAP is off, the screen says to turn them on in the component set and come back. If Entware is missing, the operator picks NAND or an EXT4 disk Keenetic has already prepared. The installer does not partition disks and does not write connection priorities. An upgrade leaves OpkgTun0…OpkgTun15 in place.

| Screen | Contents |
|--------|------|
| Start | loft 1.0.73. KeeneticOS 5.0+, OPKG, TUN/TAP, one LAN. |
| Router | Model, LAN address, KeeneticOS, arch. Version 4.x is unsupported. Users can enter the address manually. |
| Password | Web-admin password. Guest is refused. No second loft password. |
| Check | OS, OPKG, TUN/TAP, Entware, ipk name. |
| Where Entware | Only when the OPKG component is on and Entware is absent. NAND or USB EXT4. |
| Install | Fetch the ipk and `.sha256`, check the digest, `opkg install`, `S99loft`. |
| Done | Open `http://<lan>:8090/`. Priorities stay in Keenetic. |
| Not on the LAN | Same network, or type the address. |
| Password refused | An administrator account is required. |
| Component missing | OPKG or TUN/TAP off. |
| KeeneticOS 4 | OpkgTun in policies needs 5.0. |
| Already installed | 1.0.35 → 1.0.73, interfaces kept. |
