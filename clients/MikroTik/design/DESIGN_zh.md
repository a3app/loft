# loft · RouterOS 走查

[English](DESIGN.md) · [Русский](DESIGN_ru.md) · **中文**

交互原型：[`index.html`](index.html)。品牌：[`brand/`](../../../docs/brand/)。集成说明：[docs/mikrotik_zh.md](../../../docs/mikrotik_zh.md)。

原型展示了在 Winbox → New Terminal 中配置客户端的步骤，以及位于 `http://172.31.20.2:8090/` 的局域网管理页面。RouterOS 管理 mangle 规则、路由表和地址列表，loft 容器负责维护会话。

管理页面将配置更改保存到本地 YAML 文件。

---

## 1. 产品

`loft` 容器使用一个虚拟以太网接口（`172.31.20.2/24`）。首次启动时即可使用 SOCKS5。请等日志中出现 `tun up` 后再启用局域网网关。

**配置步骤**

1. 在 New Terminal 粘贴 `check.rsc`。
2. 把 `loft.tar` 和 `client.yaml` 放到磁盘。
3. 粘贴 `install.rsc`，等到 `stopped`，启动容器。
4. 打开 `http://172.31.20.2:8090/` — 成员密钥、节点 URL、**RouterOS 出口**（`ether1`、`lte1`、`pppoe-out1`）。
5. 若改了出口：在 New Terminal `/import disk1/loft/data/uplink.rsc`。
6. 将笔记本电脑的 SOCKS 代理设为 `172.31.20.2:1080`。
7. 日志中出现 `tun up` 后，运行 `policy.rsc` 为局域网地址列表应用路由策略。

客户端在容器中运行，无需单独的 `.npk` 软件包，也不会在 Winbox 的“接口 / VPN”中添加条目。SSTP 和 WireGuard 仍由 RouterOS 提供。

## 2. 屏幕

| 屏幕 | 内容 |
|--------|------|
| 检查 | 主机名、版本、`architecture-name`、额外包 `container`、`device-mode`、磁盘。如有任何一项检查失败，请暂停安装。 |
| 文件 | `<disk>/loft/loft.tar` 和 `<disk>/loft/data/client.yaml`。密钥和节点 URL 在 YAML 里。 |
| 容器 | 名称 `loft`、veth-loft、`start-on-boot`、日志。状态 `running`。 |
| SOCKS | 启用 SOCKS5 后，等日志中出现 `socks5`，再将浏览器或 SSH 客户端的代理设为 `172.31.20.2:1080`。 |
| 面板 :8090 | 状态、密钥、URL、传输方式、**出口**。写 `client.yaml` 和 `uplink.rsc`。可选 `listen.http_pass`。 |
| 网关 | `policy.rsc`：表 `loft`，0/0 经 172.31.20.2，列表 `loft-lan`，mangle 跳过 `172.31.20.0/24`。日志中出现 `tun up` 后才显示。 |
| 日志 | `/log print where topics~"container"` 的最后几行。日志不包含密钥。 |

简化界面（默认）：检查 → 文件 → 容器 → 面板。网关在第二组。

出口设置填写 RouterOS 的 WAN 接口名称。留空时使用默认路由表。容器内的客户端根据网关地址选择虚拟以太网接口 `veth-loft`。

## 3. RouterOS 界面

原型保留 Winbox 的标准布局。Container、Files 和 New Terminal 页面展示了 loft 容器、虚拟以太网接口和路由表配置。

Winbox 的 VPN 页面列出系统自带的 SSTP、WireGuard、IPsec 和 L2TP，不显示 loft。

## 4. 视觉设计

界面沿用 macOS 版的配色（Ink #1A1714、Lamp #E8B84A、Paper #E8DFD2）和 Avenir Next 字体。Winbox 窗口保留浅灰色背景。

标题使用 Demi，正文使用 Regular，密钥使用 SF Mono。L 标志与 macOS 版相同，尺寸为 96 × 96，主体颜色为 Stone。容器启动时，指示灯由 Slate 变为 Lamp。

底栏显示当前地址或文件路径：LAN 页是 `http://172.31.20.2:8090/`，SOCKS 是 `SOCKS 172.31.20.2:1080`，连接页是 `/data/client.yaml · /data/uplink.rsc`。

## 5. 文案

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
