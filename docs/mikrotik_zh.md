# 在 RouterOS 上运行 loft

[English](mikrotik.md) · [Русский](mikrotik_ru.md) · **中文**

本文介绍如何在 MikroTik 路由器上以容器方式运行 loft。目录：[clients/MikroTik/](../clients/MikroTik/)。原型：[clients/MikroTik/design/index.html](../clients/MikroTik/design/index.html)。协议：[protocol_zh.md](protocol_zh.md)。

从 GitHub Releases 下载 `loft-mikrotik-<ver>-<arch>.tar`（amd64、arm64 或 armv7），或拉取 `ghcr.io/a3app/loft-mikrotik:<ver>` 或 `:latest`。本地构建使用 `make -C clients/MikroTik image GOARCH=arm64`。其他可选值为 `amd64` 和 `arm`（ARMv7）。

---

## 1. 数据包转发流程

RouterOS 根据 mangle 规则、路由表和地址列表转发数据包。loft 客户端负责隧道传输。

```
LAN 主机
  → SOCKS 172.31.20.2:1080            （有 socks5 即可）
  → [tun up] mangle 列表 loft-lan
      → 表 loft → 172.31.20.2
          → loft TUN
              → loft  get|ws|h2|quic|h3  走 veth-loft
                  → TLS 1.3 → CDN 或节点
```

RouterOS 自带的 SSTP、WireGuard、IPsec 和 L2TP 客户端照常工作。loft 在容器中独立运行，不会出现在 Winbox 的 VPN 列表中。

## 2. 配置容器

在 RouterOS 7.12 或更高版本（arm、arm64、x86 或 CHR）上安装 `container` 扩展包。首次启用时，设置 `device-mode container=yes`，然后按下 Reset 键。使用 CHR 时，请关闭虚拟机后再开机。将 `root-dir` 和 `tmpdir` 放在 `disk1` 等磁盘上，切勿使用 NAND 闪存。

从压缩包安装时，将镜像上传到 `disk1/loft/loft.tar`，将编辑好的 `clients/MikroTik/pack/client.yaml` 上传到 `disk1/loft/data/client.yaml`。在 RouterOS 终端依次执行同一目录中的 `check.rsc` 和 `install.rsc`，必要时修改 `:local disk`。下方列出脚本生成的配置。

```
/interface/veth        veth-loft  172.31.20.2/24  gw 172.31.20.1
/interface/bridge      br-loft
/ip/address            172.31.20.1/24 在 br-loft
/ip/firewall/nat       masquerade src 172.31.20.0/24
/container             name=loft  mount /data  file=loft.tar
```

容器的启动命令为 `loft -c /data/client.yaml -if 172.31.20.1`。`-if` 指定 veth 网关地址，loft 根据该地址所在的子网选择接口。RouterOS 容器内的接口沿用 `veth-loft` 这个名称，因此没有 `eth0`。管理页面 `http://172.31.20.2:8090/` 将设置保存到 YAML 文件。镜像以 scratch 为基础，包含 CA 证书库和静态链接的 Linux 可执行文件 `loft`。

## 3. 在没有 TUN 的情况下使用 SOCKS

设置 `listen.socks5: 0.0.0.0:1080` 后，即使没有 TUN，也能通过 `172.31.20.2:1080` 使用 SOCKS5 代理。局域网内的设备可通过浏览器、curl 或带 `-o ProxyCommand` 参数的 SSH 连接代理。RouterOS 本身没有内置 SOCKS 客户端。代理无需密码即可访问。如果只需网关功能，请设置 `listen.socks5: off` 或在管理页面停用代理。也可以在该页面修改端口。重启容器后更改才会生效。

如果只使用 SOCKS，请勿运行 `policy.rsc`。

## 4. 网关模式

部分 RouterOS 容器中没有 `/dev/net/tun`。请等日志中出现 `tun up` 后再配置以下规则。

- 在路由表 `loft` 中将默认网关设为 `172.31.20.2`。
- 在地址列表 `loft-lan` 中填写局域网前缀。
- 在 mangle 的 prerouting 链中指定源地址列表，并将目标地址的匹配条件设为 `!172.31.20.0/24` 和 `dst-address-type=!local`。使用 mark-routing 添加 `loft` 标记。如果省略 `!local`，发往路由器自身的 DNS、WebFig 和 Winbox 流量也会进入隧道。

RouterOS 自身的默认路由保持不变。如果没有 TUN，将 0/0 指向容器会造成路由环路，因为容器的默认网关就是 RouterOS 的 veth 网关。

**选择 `nat` 或 `route` 模式。** 在容器内，loft 将 0/1 和 128/1 指向 TUN。如果没有单独的返回路由，发往局域网设备的响应会再次进入 TUN。`client.yaml` 中的 `listen.gateway` 和 `policy.rsc` 中的 `:local mode` 必须设为同一模式。两种模式都使用路由表 176，该表的默认路由指向 veth 网关。

| | `nat`（默认） | `route` |
|--|--|--|
| RouterOS | masquerade `loft-lan` → `br-loft`（规则 `loft-lan-nat`） | 不做 masquerade |
| loft | 一条规则让源地址为 `172.31.20.2` 的数据包查询路由表 176。这样，SOCKS 代理和管理页面就能响应来自 `loft-lan` 以外的请求，包括其他 VLAN、VPN 客户端和端口转发的请求。 | 两条规则分别让来自 TUN 的数据包和从 `172.31.20.2` 发出的响应（SOCKS 代理和管理页面）查询路由表 176。 |
| 容器内看到的源地址 | 所有局域网设备均为 `172.31.20.1` | 各设备原来的 IP 地址 |
| 适用场景 | 容器无需区分局域网设备 | 容器需要区分各台设备，或计划允许从覆盖网络访问局域网 |

Keenetic VPN 服务器中的对应设置为“NAT for clients”。请仅在专用网关上使用 `route`。如果普通 Linux 主机启用了 IP 转发，这条规则将允许覆盖网络中的其他成员通过该主机转发流量。如果 loft 使用 `nat` 而 RouterOS 使用 `route`，局域网设备将无法访问互联网，但 SOCKS 仍可使用。

## 5. 管理页面和 WAN 接口

设置 `listen.http: 0.0.0.0:8090` 可启用管理页面。在该页面可以查看连接状态，设置密钥和 URL，选择传输方式和上行接口。可通过 `listen.http_pass` 设置密码。管理页面不使用 Winbox 的 Cookie。

在**出口**一栏填写 RouterOS 的 WAN 接口名称（`ether1`、`lte1` 或 `pppoe-out1`）。容器始终将传输连接绑定到 `veth-loft`。保存设置后会生成 `/data/uplink.rsc`。请执行以下命令导入该文件。

```
/import disk1/loft/data/uplink.rsc
```

该规则让来自 `172.31.20.0/24` 的流量通过路由表 `loft-wan` 从指定接口发出。清空出口字段后，规则会被删除，流量重新使用主路由表。

## 6. 避免路由环路

将局域网的 `0/0` 指向容器时，loft 连接节点的 GET/WS 流量也可能被送回容器。为避免环路，loft 将传输连接绑定到 `veth-loft`（`-if 172.31.20.1`），mangle 规则则跳过 `172.31.20.0/24`。即使 YAML 中设置了 `kill_switch: false`，loft 仍会在容器的网络命名空间中添加两条合起来覆盖整个 IPv4 地址空间的路由，使容器能够充当网关。

## 7. 硬件兼容性

| | |
|--|--|
| 支持 | arm、arm64、x86、x86_64 — RB5009、hAP ax²/ax³、CCR2004+、CHR |
| 不支持 | mipsbe / mmips / smips — hEX、hAP lite 和大部分入门级机型 |

请根据 `/system/resource` 中的 `architecture-name` 选择压缩包。`arm` 对应 armv7，ARM64 对应 `arm64`，x86 和 x86_64 对应 `amd64`。

## 8. 软件包内容

镜像仅包含 loft 客户端。部署容器不会安装 MikroTik 的 `.npk` 包、在 Winbox 中添加 VPN 类型、在路由器上运行 loft-node 或修改 WebFig。
