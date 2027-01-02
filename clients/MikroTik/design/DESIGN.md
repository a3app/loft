# loft · RouterOS walkthrough

**English** · [Русский](DESIGN_ru.md) · [中文](DESIGN_zh.md)

Interactive prototype: [`index.html`](index.html). Brand: [`brand/`](../../../docs/brand/). Integration: [docs/mikrotik.md](../../../docs/mikrotik.md).

The prototype shows the setup steps in Winbox → New Terminal and the local web interface at `http://172.31.20.2:8090/`. RouterOS manages mangle rules, routing tables and address lists. The loft container maintains the session.

The web interface saves configuration changes to a local YAML file.

---

## 1. Product

The `loft` container uses one virtual Ethernet interface (`172.31.20.2/24`). SOCKS5 starts on first boot. Enable the LAN gateway only after `tun up` appears in the log.

**Setup steps**

1. Paste `check.rsc` in New Terminal.
2. Copy `loft.tar` and `client.yaml` on the disk.
3. Paste `install.rsc`, wait for `stopped` and start the container.
4. Open `http://172.31.20.2:8090/` — member key, node URL, **RouterOS uplink** (`ether1`, `lte1`, `pppoe-out1`).
5. If uplink changed: `/import disk1/loft/data/uplink.rsc` in New Terminal.
6. Set the laptop’s SOCKS proxy to `172.31.20.2:1080`.
7. After `tun up` appears in the log, apply `policy.rsc` to the LAN address list.

The client uses a container and has no separate `.npk` package or entry under Interfaces / VPN in Winbox. RouterOS continues to provide SSTP and WireGuard.

## 2. Screens

| Screen | Contents |
|--------|------|
| Check | Identity, version, `architecture-name`, extra package `container`, `device-mode`, disks. Stop before install if any of those fail. |
| Files | `<disk>/loft/loft.tar` and `<disk>/loft/data/client.yaml`. Token and node URL live in the YAML. |
| Container | Name `loft`, veth-loft, `start-on-boot`, logging. Status `running`. |
| SOCKS | If SOCKS5 is enabled, wait for `socks5` to appear in the log. Set the browser or SSH client to use `172.31.20.2:1080`. |
| Panel :8090 | Status, key, URL, front, **uplink**. Writes `client.yaml` and `uplink.rsc`. Optional `listen.http_pass`. |
| Gateway | `policy.rsc`: table `loft`, 0/0 via 172.31.20.2, list `loft-lan`, mangle skip `172.31.20.0/24`. Hidden until `tun up`. |
| Log | Last lines from `/log print where topics~"container"`. No key material. |

Simple view (default): Check → Files → Container → Panel. Gateway behind the second group.

The uplink setting names the WAN interface in RouterOS. Leave it blank to use the default routing table. The container selects its virtual Ethernet interface (`veth-loft`) by gateway address.

## 3. RouterOS interface

The prototype retains the standard Winbox layout. Container, Files and New Terminal show the named container, its virtual Ethernet interface and the routing table that the administrator configures.

The standard VPN section in Winbox lists SSTP, WireGuard, IPsec and L2TP. It does not list loft.

## 4. Visual design

The interface uses the same palette and font as the macOS app (Ink #1A1714, Lamp #E8B84A, Paper #E8DFD2 and Avenir Next). The Winbox frame retains its light grey background.

Headings use Demi, body text uses Regular and keys use SF Mono. The 96 × 96 L logo matches the macOS app. Its Stone outline surrounds an indicator that changes from Slate to Lamp when the container starts.

Footer shows the live path: `http://172.31.20.2:8090/` on the LAN page, `SOCKS 172.31.20.2:1080` on SOCKS, `/data/client.yaml · /data/uplink.rsc` on Connection.

## 5. Copy

| EN | RU | 中文 |
|----|----|----|
| Loft | Loft | Loft |
| Check this board | Проверка платы | 检查这款设备 |
| Extra packages are vendor-only; loft ships as a container image | Дополнительные пакеты выпускает MikroTik. Клиент loft поставляется в виде образа контейнера | 附加软件包只能由 MikroTik 发布。loft 以容器镜像提供。 |
| SOCKS is ready | SOCKS готов | SOCKS 已就绪 |
| RouterOS uplink interface | Исходящий интерфейс RouterOS | RouterOS 上行接口 |
| Gateway after tun up | Шлюз после tun up | TUN 启动后启用网关 |
| Do not run policy.rsc without TUN | Не запускайте policy.rsc без TUN | 未启用 TUN 时，请勿运行 policy.rsc |
| SSTP is the stock RouterOS client | SSTP — штатный клиент RouterOS | SSTP 使用 RouterOS 自带的客户端 |
