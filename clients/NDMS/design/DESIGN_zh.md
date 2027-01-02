# loft · Keenetic 面板

[English](DESIGN.md) · [Русский](DESIGN_ru.md) · **中文**

交互原型：[`index.html`](index.html)。品牌：[`brand/`](../../../docs/brand/)。集成说明：[docs/ndms_zh.md](../../../docs/ndms_zh.md)。

局域网管理面板用于管理 loft、VLESS 和 Trojan 会话，并将配置保存为 YAML 文件。连接优先级、策略和 DNS 路由在 Keenetic 中设置。

---

## 1. 产品

每个 loft、VLESS 或 Trojan 配置都有独立的 OpkgTun 接口，在 Keenetic 中单独列出。多个连接可以同时保持在线。Keenetic 根据优先级和策略选择主路由及故障时的备用路由。

**配置步骤**

1. 登录 Keenetic 网页后台。
2. 打开 `http://<lan-ip>:8090/`。如果会话已过期，请重新登录 Keenetic。登录成功后浏览器会返回面板。
3. 添加连接：`loft://`、`vless://` 或 `trojan://` 链接、手动填写，或导入文件。
4. 在 Keenetic 中打开**网络规则 → 连接优先级**，将连接加入策略。在 **DNS 路由**中指定哪些域名的流量使用该连接。

面板沿用 Keenetic 的管理员密码。SSTP 连接由 Keenetic 内置客户端管理。

## 2. 界面

| 界面 | 内容 |
|------|------|
| 登录 | 检查 Keenetic 会话。401 → 原生 `/` 带 `return=`。 |
| 连接 | 列表：灯、名称、类型 · 传输方式 · OpkgTunN、状态标签（在线 / 错误 / 关闭）、开关。按钮：导入、添加。有新包时，顶部出现“可用 X · 更新”条，点开进入“软件包”。 |
| 状态 | 每个连接：状态、覆盖网络 IP / 网关、MTU、节点（roster 中“另有 N 个备用”）、当前传输方式、协商的 QUIC 模式、流量。停止、传输方式（打开该连接的“高级”标签）、“Keenetic 优先级”。 |
| 连接 · loft | 名称；类型切换 loft / VLESS / Trojan；模式切换 **链接 / 手动**，与桌面客户端一致。链接：`loft://` 地址。手动：访问密钥、地址和端口、连接方式（GET · WS · H2 · QUIC · H3 · L3）、路径。**高级**标签：传输方式 get / ws / h2 / quic / h3 / l3 用勾选开关（尝试顺序由 loft 决定，`select: auto`），quic、h3、l3 的 **QUIC 模式**（关闭 / BBR / 固定速率，带 ↑ 和 ↓ Mbit/s；节点通过 Status 确认模式），当前传输方式以及双方支持的功能（`caps`）。保存、返回、删除。 |
| 连接 · VLESS | 沿用相同的表单。链接：`vless://`。手动：UUID、地址和端口、安全 TLS / REALITY、传输 TCP / XHTTP、TLS 主机名、TLS 指纹、公钥、short ID、Vision。 |
| 连接 · Trojan | 沿用相同的表单。链接：`trojan://`。手动：密码、地址和端口、安全 TLS / REALITY、传输 TCP / XHTTP、TLS 主机名、TLS 指纹、公钥、short ID。 |
| 导入 | 拖入或选择一个或多个文件（`client.yaml`、`.loft`、`.vpn`、二维码图片），或粘贴文本。在下一个空闲 OpkgTun 上新建连接。 |
| 日志 | 所有连接的最近 80 行，行首带名称。密钥仅显示一部分。 |
| 软件包 | 显示架构、已安装版本和可用版本。自动更新和手动更新均使用构建时指定的渠道。面板下载对应架构的 `.ipk`，验证 SHA-256 校验值，用 `opkg` 安装软件包，然后重启会话。 |

## 3. Keenetic 原生界面

原型展示了 Keenetic 在 `:80` 端口提供的两个原生管理页面。

- **其他连接**为每个连接单独显示一行（Loft Home 对应 OpkgTun0，VLESS NL 对应 OpkgTun1）。行内开关将 NDM 接口设为 `up`。面板的“启动”按钮会先建立会话，再由 `ndmc` 将接口设为 `up`。
- **优先级：** 策略示例（“笔记本”：Loft Home → VLESS NL，ISP 关闭；“电视”：VLESS NL → ISP），以及分流在 DNS 路由里的提示。

面板不修改优先级、策略和 DNS 路由。节点下发的路由配置不在路由器上应用。

后续版本可在概览页添加指向 `:8090` 的卡片。卡片的接入方式取决于固件版本，配置表单仍位于局域网管理面板中。

## 4. 页面

原型沿用 `lanui` v2 的设计，支持查看连接、导入和编辑 loft、VLESS 和 Trojan 配置、查看日志及更新软件包。Keenetic 页面（`web/index.html`）显示 OpkgTun 名称和连接优先级入口，使用 Keenetic 管理员会话登录。MikroTik 页面（`clients/go/lanui`）提供 WAN 接口设置和 `uplink.rsc`。

## 5. 视觉

原型沿用 macOS 版的配色（Ink #1A1714、Lamp #E8B84A、Paper #E8DFD2）和 Avenir Next 字体。Keenetic 管理页面保留浅色背景。

字体：标题 Demi，正文 Regular，密钥 SF Mono。连接成功时指示灯亮起，发生错误时显示红色，断开后变为灰色。

语言是下拉选择：English、Русский、中文。原型中是 English / Русский。

底栏显示监听地址：`http://192.168.1.1:8090/` — 只在 LAN。

## 6. 文案

字段名称与桌面客户端一致（`clients/macOS/lang`）。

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

## 7. 电脑上的安装器

本节描述的是原型。[Mac 安装向导](../README_zh.md)已内置软件包，支持通过网页或 SSH 安装。

原型：[`install.html`](install.html)。安装程序运行在管理员的电脑上，独立于 `:8090` 管理页面和 Keenetic 组件。

它在局域网找到 Keenetic，用网页管理密码登录，按这台路由器的架构安装 Entware `.ipk`（`aarch64-3.10`、`armv7-3.2` soft-float、`mipsel-3.4` soft-float），文件来自 `a3app/loft` 最新发布，并核对 `.sha256`。

它不下载 Keenetic 固件组件。OPKG 或 TUN/TAP 没开时，界面要求先在组件集里打开再回来。还没有 Entware 时，操作者选择 NAND，或 Keenetic 已经分好区的 EXT4 磁盘。安装器不分区，也不写连接优先级。升级留下 OpkgTun0…OpkgTun15。

| 界面 | 内容 |
|------|------|
| 开始 | loft 1.0.76。KeeneticOS 5.0+、OPKG、TUN/TAP、同一局域网。 |
| 路由器 | 型号、LAN 地址、KeeneticOS、架构。不支持 4.x 版本。可手动输入地址。 |
| 密码 | 网页管理密码。访客账号无法登录。无需另设 loft 密码。 |
| 检查 | 系统、OPKG、TUN/TAP、Entware、ipk 文件名。 |
| Entware 位置 | 仅当 OPKG 组件已开、还没有 Entware 目录。NAND 或 USB EXT4。 |
| 安装 | 下载 ipk 和 `.sha256`，核对摘要，`opkg install`，`S99loft`。 |
| 完成 | 打开 `http://<lan>:8090/`。优先级留在 Keenetic。 |
| 局域网中未发现设备 | 同一网络，或手填地址。 |
| 密码被拒 | 请使用管理员账号登录。 |
| 缺少组件 | OPKG 或 TUN/TAP 没开。 |
| KeeneticOS 4 | 策略里的 OpkgTun 从 5.0 才有。 |
| 已安装 | 1.0.35 → 1.0.76，接口保留。 |
