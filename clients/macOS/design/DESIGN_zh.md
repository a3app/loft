# Loft · macOS 客户端

[English](DESIGN.md) · [Русский](DESIGN_ru.md) · **中文**

常用操作可通过 macOS 菜单栏完成，主窗口用于管理连接和设置。标志、配色和 Avenir Next 字体：[`brand/`](../../../docs/brand/)。交互原型：[`index.html`](index.html)。协议：[docs/protocol_zh.md](../../../docs/protocol_zh.md)。

Swift 5 + AppKit 程序在 [`../Sources/`](../Sources/)。会话由安装在 `Loft.app/Contents/MacOS/` 的 Go 进程 `loft-front` 管理。`loft-front` 使用 Go 客户端发送 Hello（GET、WS、H2、QUIC、H3，协议 1.0）。SSTP 是同一 GUI 里单独的 PPP-over-HTTPS。VLESS 是第三种类型（TCP+TLS、REALITY、Vision、XHTTP）。VLESS 编辑器是 **链接**（`vless://`）或 **手动**（字段）；两种都写成 DuckSoft URI。后续计划以相同方式支持 Trojan 和 Shadowsocks。

---

## 1. 应用功能

客户端使用 1.0 版协议，在本机提供与 Go 命令行客户端相同的 SOCKS5 和 TUN 功能。凭证是成员访问密钥 `lt_…`。没有密码。

第一版支持密钥、经 `loft-front` 的出站 `get` / `ws` / `h2` / `quic` / `h3` / `l3`、多个**连接**（配置）、导入/导出 `.loft`、编辑配置、连接和断开、TUN 和 Hold。配置里的 `select: auto` 仍由 Go 命令行客户端处理。

每个连接都有一份命名的 `client.yaml` 配置和一个独立的会话。启用 `multi` 后，多个客户端实例可以共用一个密钥，每个实例有独立的 `instance_id`。

共用文件（所有 loft 应用）：`.loft` 里是 **一条或多条连接**，类型 `loft` / `sstp` / `vless` / `trojan` 可以混用。列表副标题是 **类型 · 传输 · 主机**。loft 地址是 `loft://`。规范：[docs/share_zh.md](../../../docs/share_zh.md)。

---

## 2. 接入协议（1.0）

客户端版本为 `1.0.75`，使用协议 `1.0`（Hello 中的版本号为 `0x0100`）。SOCKS 和 TUN 均在本机运行。根据协议，在存在流量过滤的网络中，客户端必须支持端点列表、伪装站点、证书伪装、**命名地址列表**和覆盖网络转发。

| 应用功能 | 协议实现 |
|--------|--------|
| 连接（配置，`.loft`） | 一份 `client.yaml` **或** `connections:` 下的一项：`kind`、`token` / 凭证、`outbounds`、`select`，可选 `bootstrap` / `controller_pub` / `fronts` / `lists_url` / `use` / `default` / `p2p` |
| 密钥 `lt_` + 48 hex | 身份验证数据块 `0x02` + HMAC；节点存 SHA-256 |
| URL + GET 路径 + 额外 mux 传输方式 | 一条连接：GET 出站 + Hello `fronts`（`ws` / `h2` / `quic` / `h3`）。`l3` 是另一条连接。 |
| 状态面板里的传输方式 | 根据 Hello 和 Status 共同支持的能力（`caps`）选出的当前出站连接 |
| Overlay IP | Status `ip`（以及 `mtu`、覆盖网络 `gateway`） |
| `select: auto` | 剩下的传输方式 → 下一条出站 → Status `replicas` → 端点列表 |
| 一条连接的 mux 传输方式 | 同一配置的传输方式共用一个会话。客户端在 Hello 中列出传输方式，从 Status 获取路径，再通过 0x04 添加连接。无论是否启用 `multi`，不同配置都使用独立的会话。 |
| Cap `multi` | 一把密钥，多个 `instance_id`。节点：`auth_already_online` / `auth_limit` |
| — | 客户端为每个配置保存 `instance_id`。如果该值为空，节点会分配一个标识符并由客户端保存。 |
| — | 在 `lease_hold` 内重连用新的 `0x02` |
| 关于：传输方式 / 伪装 | 客户端在 Hello 中声明的能力 |
| 伪装站点的 SNI | 名称来自 Status、端点列表或探测结果。通过 CDN 连接时保留 CDN 主机名。 |
| 端点列表 | 认证前 GET `{roster_path}`（`bootstrap`）；之后 Status `roster`。文件里没有密钥 |
| 分流 | 服务沿用所属区域的路由策略。客户端根据 `zone.def` 生成两组 CIDR 网段（`via` 和 `direct`）。界面暂不支持控制器下发的命名列表（`use:`）。 |
| Keenetic `.bat` / 本地添加 | 添加到区域的本地服务不会传给节点。loft-routes 里的目录文件是列表，不是区域。`source: me` / `repo`。 |
| TUN UDP | Cap `dgram`，mux `CmdDgram` |
| 到另一成员的覆盖网络 | Status `peers` hub\|mesh\|vlan。Cap `p2p` 可选；`p2p: false` = 仅通过中心节点中转 |

辅助进程（`loft-front`，成员，不是中继）的 Hello：配置打开的 mux 传输方式（`get` / `ws` / `h2` / `quic` / `h3`），加上 `status timers hello_caps reset dgram clockless ticket decoy mask roster resume lists`。`l3` 是单独会话。Cap `p2p` 仅在配置允许监听端口时启用。客户端不声明 `relay` 能力。`hub:*` 和 `ctl:1` 从不打开。启动时使用 `-type get`，通过 `-fronts` 指定 Hello 中的传输方式。如果 `-type` 的值是以逗号分隔的列表，客户端会依次尝试各个出站连接。

收到首个 Status 后，客户端只保留双方都支持的传输方式，并按本地优先级排序。如果 Status 不是 OK，则禁止多路复用。身份验证时，GET 请求返回 404 表示 `auth_bad_key`。

列表：Status `lists_serial` / `lists_hash` → `GET {lists_path}`（默认 `/static/v3/lists.json`），和端点列表同一把 Ed25519 密钥。SOCKS 匹配主机名；TUN 匹配 CIDR。命中多条：**drop，然后 direct，然后 via**。

断网保护、故障转移、选择 Packet Tunnel 或特权辅助程序以及重置路由都由本机管理，不属于协议协商的能力。

**AppKit 版按照原型设计，按区域配置分流。** 界面暂不支持 `bootstrap` / `controller_pub`；暂不获取控制器下发的命名列表；没有 `drop`。手动配置页提供 GET 和 mux 传输方式路径（`ws` / `h2` / `h3` / `quic`）。当前传输方式取自 STATUS `front=`。添加到系统路由表的其他 CIDR 网段由以下组件处理： loft-priv 的 `viaSets` / `bypassSets`（`--apply-split`）。完整的 `.loft` 文件已包含这些 YAML 字段。

---

## 3. 配置

每个连接都对应一个命名配置：类型（`loft` / `sstp` / `vless` / `trojan`）、凭据和出站连接。行的副标题是 类型 · 传输 · 主机（`loft · get · cdn.example.com`）。行上的上下文菜单：编辑 / 导出 `.loft`（选中的这条连接）/ 删除。全部导出成 `Family.loft`。

两种模式（设置 →“多个”，列表上同一个开关）：

| 模式 | 行为 |
|------|------|
| 单个连接（默认） | 切换配置时，客户端会关闭当前会话并重新握手。列表标出当前配置，弹窗中显示一个连接或断开按钮。 |
| 多个连接 | 每个配置都有独立的连接按钮和状态指示。启用一个配置不会影响其他连接。只要有一个活动会话，菜单栏指示灯就会亮起。各配置可共用 SOCKS 端口 `:1080` 或使用独立端口。 |
| 简化界面 | 主要页面仅显示名称和连接或断开按钮。关闭简化界面后可查看 IP 地址、传输方式、SOCKS、TUN 和流量图。所有设置均可正常使用。 |

`select: auto` 在 YAML 配置 **里面** 选出站。

| 哪里 | 文件 |
|------|------|
| 配置 | `~/Library/Application Support/loft/profiles/<id>.yaml` |
| 指针 | `~/Library/Application Support/loft/active`（仅适用于单连接模式） |
| 会话 | `~/Library/Application Support/loft/sessions/<id>`（多连接模式下的活动会话） |
| 偏好 | `~/Library/Application Support/loft/prefs.yaml`（`multi: true`，`split: true`） |
| 分流列表 | `~/Library/Application Support/loft/routes.txt`（先区域，后服务） |
| 密钥 | 钥匙串。保存之后，界面不再用常驻明文框显示密钥。 |

支持导入 `.loft` 和 `client.yaml` 文件。`.loft` 文件可以包含单个配置，也可以包含一个 `connections:` 列表，列表中可有一个或多个使用不同协议的连接。每一项都会生成独立的配置。单个连接可导出为 `Office.loft`，多个连接可导出为 `Family.loft`。导出前，客户端会提醒用户文件中包含访问密钥。

loft 地址栏是 `loft://<token>@host…`。查询键 `get=` / `ws=` / `h2=` / `h3=` / `quic` 是这条连接的额外传输方式。YAML `fronts:` 一样。`l3` 是另一条连接。

编辑：名称、二维码、类型，然后该类型的块。页签 **连接 / 高级**。loft 和 VLESS 共用分段控件 **链接 / 手动**，两个选项的图标分别为链接和铅笔。loft：粘贴 `loft://`，或密钥 / 主机 / 端口 / GET·WS·H2·QUIC·H3·L3 / 路径。两种都写入同一份配置。VLESS：粘贴 `vless://`，或地址 / 端口 / UUID / TLS·REALITY / TCP·XHTTP 以及该模式要的字段。两种都写成 `vless://`。可在“高级”选项卡中设置 SOCKS5、隧道和 DNS。此页面不显示会话状态和连接或断开按钮。

导入和导出连接时使用系统的 `NSOpenPanel` 和 `NSSavePanel`。原型中还提供了文件拖放区域和 YAML 预览，便于查看文件结构。

---

## 4. 路由 / TUN

设备只有一条默认路由。每个配置可以使用独立的 SOCKS 端口，但同一时间只有一个隧道可以接管默认路由。

| 什么 | 哪里 | 为什么 |
|------|------|--------|
| 全部流量 | **连接** | 允许此会话接管默认路由。仅使用 SOCKS 的连接不接管路由。同一时间只能有一个活动的 TUN 接口使用默认路由。 |
| 故障切换 | **客户端** | 如果当前使用默认路由的隧道断开，客户端会将路由切换到另一个活动的 TUN 接口。 |
| 没有 VPN 就不上网 | **客户端** | 最后一个 TUN 接口断开后，原来的默认路由仍保持禁用，避免设备通过本机公网 IP 地址访问网络。 |
| 分流 | **客户端** | 启用后，客户端会将配置列表中的路由添加到系统路由表。 |
| 共用 SOCKS | **客户端** | 所有活动配置共用 `:1080` 端口。启用分流时，客户端应用区域路由规则。关闭此选项后，每个配置使用独立的端口。 |
| 简化界面 | 客户端 | 弹出窗口、状态页、连接列表和编辑器只显示配置名称和连接或断开按钮。设置、分流和导入功能仍可使用。 |
| 重置路由 | 操作 | 恢复直接访问互联网的默认路由。启用断网保护后，弹窗和状态窗口都会显示该命令。 |

路由保护和故障切换对整台设备生效，避免各连接的路由策略相互冲突。

行为：

1. 路由、SOCKS 代理和菜单栏弹窗使用最近建立的 TUN 会话。连接列表按连接时间倒序排列。
2. 如果该会话中断且已启用故障切换，客户端会将上述三项切换到其余活动会话中最近建立的一个。
3. 如果所有 TUN 会话都已断开且已启用 Hold，客户端会阻止直接访问网络。指示灯变红并显示“路由已卡住”。弹窗和状态窗口都会显示“重置路由”。
4. 如果未启用 Hold，最后一个隧道断开时，客户端恢复原来的默认路由。设备可以再次通过自身的公网 IP 地址访问网络。

文案说 *路由*、*直连网络*、*重置*。不说「kill switch」和「盾」。

### 4.1 后端

客户端根据 macOS 版本自动选择隧道配置方式，用户无需设置。

| macOS | 引擎 | 为什么 |
|-------|------|--------|
| 10.13–10.14 | 特权助手（`SMJobBless`） | 带 Developer ID 的 Packet Tunnel 不可用：appex 只有 App Store。 |
| 10.15+ | Packet Tunnel，**system extension** | 从 Catalina 起，商店外的 Network Extension 只许 sysex。 |

不装单独的 SOCKS 助手。首次启用“全部流量”时，客户端会启动路由组件。

在 macOS 10.15 及以上版本中，只有系统扩展可以更改路由。如果用户拒绝启用扩展，TUN 将保持关闭，SOCKS 仍可使用。客户端不会另行安装特权辅助程序。

两种实现都通过同一个 `RouteEngine` 对象管理路由策略。

**助手（10.13–10.14）。** 应用打开 `utun`，在应用内运行网络协议栈。助手经 XPC：`ifconfig`、`route add/delete`、网关快照、Hold、重置。不读流量。第一次安装弹一次管理员对话框。

**Packet Tunnel（10.15+）。** System extension，entitlement `packet-tunnel-provider-systemextension`。第一次 TUN：激活 sysex 并保存配置。系统设置里这是一份网络配置；loft 界面里这是「路由」，配置名 `loft`。

路由策略与以下设置的对应关系 `NEPacketTunnelNetworkSettings`：

| 状态 | includedRoutes | excludedRoutes | provider |
|------|----------------|----------------|----------|
| loft 已连接，全部流量 | default | bypass（+ 传输方式主机） | 已启动 |
| loft 已连接，分流 | 经 Loft 转发的集合（`def` 为 true 的区域） | 绕过 Loft 的集合（`def` 为 false）+ 传输方式主机 | 已启动 |
| Hold，loft 已断开 | default（**丢弃**进入 utun 的数据包） | bypass | **保持运行** |
| 重置 / 断开时 Hold 关 | — | — | 停 |

使用 Network Extension 时，断开连接后的断网保护和直连路由都依赖隧道提供程序。该程序停止运行后，系统会恢复原来的默认路由。

如果将来发布 App Store 版，仍会使用 Packet Tunnel，并按商店要求打包为应用扩展或系统扩展。该版本不包含特权辅助程序。

---

## 5. 分流

设备上的所有连接共用一套路由规则，避免多个 TUN 会话为同一前缀设置相互冲突的路由。

**Block 区域与「阻止」方向。** 区域的方向三选一：经 Loft / 绕过 Loft / **阻止**。内置的 Block 区域（无列表）执行阻止；自建区域也可以。它的 CIDR 写入 utun，由客户端从 TUN 立即拒绝：TCP 回 RST，其他回 ICMP「不可达」。应用不必等超时。仅在隧道开启时生效。排除项不受此规则影响。策略行和区域编辑器显示「已阻止」，并说明「Loft 开启时，到此区域网络的连接会被立即拒绝，其域名也不解析」。

**域名与本地 DNS。** 服务可以包含网段、域名或两者。多个域名用空格分隔，每个域名都涵盖其子域名。隧道启用时，系统将 DNS 查询发送到 utun 上的内置解析器。对于“绕过 Loft”的区域，解析器在隧道外向本地 DNS 服务器查询。对于被阻止的域名，解析器立即返回 NXDOMAIN。其他查询转发到节点的 DNS 服务器。在“设置 → 路由 → 本地 DNS”中，可选择“系统”（默认使用连接前的网络 DNS）、“自定义地址”或 DoH。服务行显示网段和域名的数量，例如“2 个网段 · 3 个域名”。

**路由配置文件。** 每个配置文件包含路由区域、服务、排除项和本地 DNS 设置，同一时间只能启用一个。在“列表”顶部选择**配置文件 · RU 直连 ›**，即可打开**路由配置文件**页面。每行标明配置来源（“我的”“来自管理员 · Office · 今天已更新”或“来自链接”）。当前生效的配置带有对勾。选择其他配置即可切换。

带有“管理员”标记的配置文件由节点在会话期间下发（协议第 10.3 节，`lists_inline`）。客户端会自动更新这类配置。管理员的配置文件为**只读**，编辑字段已锁定，添加、删除、清空、导入和编辑区域等操作均隐藏。区域列表上方显示“管理员的配置文件只读：它由节点更新”。

选择**复制一份**可创建个人配置文件“RU 直连（副本）”并立即启用。副本中的服务会标为“我的”。选择 **+ 导入配置文件**可通过 `loft://routes/…` 链接或 `.loft` 文件添加配置文件，用户原有的规则保持不变。

**区域与服务。** 每个区域都有自己的路由策略：经 Loft 或绕过 Loft，外加可选的列表 URL。**服务**（名字 + CIDR）只属于一个区域。方向不是行上的字段。内置区域是 Local（绕过 Loft，未配置仓库，默认包含 LAN）和 Global（经 Loft，`global.bat`）。可通过区域编辑器添加其他区域。`global.bat`、`ru.bat`、`cn.bat` 来自 [a3app/loft-routes](https://github.com/a3app/loft-routes) 是目录，不是区域：用户可将文件地址设为区域的仓库地址。

**系统路由。** 客户端根据 `zone.def` 生成两组 CIDR 网段。`viaSets` 中的流量通过 utun 转发，`bypassSets` 中的流量使用原来的网关。loft-priv 仅应用发生变化的路由（`--apply-split` / `--clear-split`）。即使 0/1 路由已覆盖目标地址，客户端仍会添加经过 Loft 的路由，以免更具体的直连前缀（如局域网 `10/8` 或区域列表）优先匹配 Global 区域的地址。前缀相同时，经过 Loft 的路由优先。排除规则在另一组路由中创建例外，保留覆盖范围更广的前缀。TUN 启用时，loft-priv 会拒绝发往 `2000::/3` 的流量，使 Happy Eyeballs 选择经 Loft 传输的 IPv4 连接。

**协议列表**（控制器的命名集合，`use:` → via / direct / drop）将在后续版本中支持，不会单独显示为选项卡。以后的修订 **可以** 把控制器列表导入区域，不覆盖 `source: me`。

**分流开关。** 启用分流时，客户端会将各区域的路由添加到系统路由表。关闭分流时会移除这些路由，并保留区域设置。

**直连网关。** 在 TUN 接管 `0.0.0.0/0` 前，客户端会保存原来的网关，以便稍后恢复默认路由。分流时，“绕过 Loft”的路由使用同一个网关和更长的前缀。

隧道断开后，直连路由仍然有效。即使断网保护禁用了默认路由，局域网和地区网站的流量仍会通过原来的网关发送。没有活动的 TUN 接口时，客户端会移除“经 Loft”的路由。

| 路由 | 启用分流，隧道已连接 | 启用分流，隧道已断开 | 关闭分流 |
|----|-------------------|-------------------|--------|
| **经 Loft**（`zone.def` true） | 进 utun | 移除 | 撤 |
| **绕过 Loft**（`zone.def` false） | 原网关 | 原网关 | 移除 |
| 默认 | TUN / Hold | Hold 或直连 | 保持不变 |

启用分流时，如果默认路由仍指向系统网关，Loft 会保存该网关。如果 Loft 已接管默认路由，则使用上次连接时保存的网关。如果没有记录，Loft 会在下次接管默认路由时保存网关。

**共用 SOCKS。** 所有连接共用端口 `:1080`。启用分流时，SOCKS 流量遵循区域规则。关闭分流时，所有 SOCKS 流量都由接管默认路由的会话或第一个活动会话转发。关闭端口共享后，每个配置都有独立的端口，由应用选择要使用的端口。

### 5.1 文件格式

Keenetic 支持导入 Windows `.bat` 的 `route ADD`。从 KeeneticOS 5.0 起，行尾注释：`:: rem` 或 `& rem`。loft 两种都读，写出 `:: rem`。

**Keenetic（标准）** — loft 原样导入：

```
route ADD 142.250.0.0 MASK 255.255.0.0 0.0.0.0
route ADD 1.1.1.0 MASK 255.255.255.0 0.0.0.0 :: rem Cloudflare
```

与 Keenetic 将路由绑定到接口时一样，客户端会忽略文件中的网关。`route add` 不分大小写。没有注释，服务名为空。整个文件会导入同一个区域，导入时由用户选择。

**loft** — 同一个 `.bat`。Keenetic 认（REM 对它是文本）：

```
@echo off
REM loft-routes 1.0
REM zone: global
route ADD 142.250.0.0 MASK 255.255.0.0 0.0.0.0 :: rem YouTube
REM zone: local
route ADD 10.0.0.0 MASK 255.0.0.0 0.0.0.0 :: rem LAN
```

`REM zone:` 给后面的 `route ADD` 命名区域，直到下一个 `REM zone:`。服务名只在 `:: rem`。方向不写在服务行上。

旧导入仍接受名字后面的 `| via` / `| bypass`（`loft` / `direct` 是同义词）并映射到 Global / Local。导出新文件时不再使用这种格式。

导出：

| 目标平台 | 文件 | 内容 |
|------|------|------|
| Keenetic | `YouTube.bat` | 一个区域，`:: rem YouTube`，没有 `REM zone:` |
| loft | `loft-routes.bat` | 全部区域，`REM zone: local` / `global` |

导入：`.bat`、`.txt`、`.loft-routes`。旧的混合文件把 `| via` 放到 Global，`| bypass` 放到 Local。导入标准 Keenetic 文件时，客户端会提示选择区域。带 `REM zone:` 的文件会导入指定区域。

这些文件是本机路由表。它们和控制器地址列表（`client.yaml` 里的 `use:`）不是一回事，后者由协议下发。以后的修订 **可以** 把控制器列表导进同一张表。

### 5.2 仓库

每个区域都可指定一个仓库地址，即 GitHub 等网站上 `.bat` 文件的直接下载链接。客户端每天自动更新一次列表，来自仓库的条目标记为 `source: repo`。更新时会保留标记为 `source: me` 的条目。URL 为空表示该区域未关联列表。

单击 URL 输入框右侧的 **列表** 按钮即可打开 [a3app/loft-routes](https://github.com/a3app/loft-routes) 的目录：`catalog.json`。选择列表后会自动填入 URL，也可以手动粘贴其他地址。

```
https://raw.githubusercontent.com/a3app/loft-routes/main/catalog.json
https://raw.githubusercontent.com/a3app/loft-routes/main/global.bat
https://raw.githubusercontent.com/a3app/loft-routes/main/ru.bat
https://raw.githubusercontent.com/a3app/loft-routes/main/cn.bat
https://raw.githubusercontent.com/a3app/loft-routes/main/ir.bat
https://raw.githubusercontent.com/a3app/loft-routes/main/kz.bat
https://raw.githubusercontent.com/a3app/loft-routes/main/by.bat
```

### 5.3 目录

列表窗口是一份命名服务的目录，按**区域**分组。内置区域是 Local、Global 和 Block。请在区域编辑器中新建区域。导入地区列表不会自动创建区域。

| 代号 | 含义 | 方向 |
|------|------|------|
| **Local** | LAN 和地区列表（ru, cn, ir, kz, by） | 绕过 Loft |
| **Global** | 国际服务（YouTube, ChatGPT, …） | 经 Loft |

区域内的所有服务都使用同一个路由方向。更改方向会影响整个列表。要为某个服务单独设置规则，可将其移到其他区域或为它新建区域。

每个区域自己的仓库 URL。Local 默认包含一个服务，LAN（`10.0.0.0/8` `172.16.0.0/12` `192.168.0.0/16`）。俄罗斯用户可为 Local 选择 `ru.bat`；中国用户选 `cn.bat`。内置区域不能改名或删除；方向和仓库可以改。删掉自建区域，服务移到 Global。

loft-routes 的目录文件是一份列表。填进哪个区域，看哪个区域的仓库 URL 指向它。

### 5.4 窗口

可通过“设置 → 路由 → 列表”、状态窗口底部的“列表”按钮或“工具 → 路由”打开目录。“工具”菜单中的“分流”和设置中的分流开关控制同一项功能。

在“路由”设置中，开关控制是否应用列表。单击金色的“列表”按钮即可打开目录。单击该行的其他位置不会打开目录。

目录窗口，440 × ~600：

1. 标题栏显示分流开关和已保存的直连网关。
2. 区域页签（Local、Global，然后加上的），上面有服务数。**区域** 打开编辑器。
3. 下方显示当前区域和方向，例如 `Local · 绕过 Loft`。此处不能更改方向。
4. 搜索框，按服务名过滤当前区域。
5. 行：名字、前几个 CIDR、条数、来源（仓库 / 自己的）。排除项单独列出（见第 10 项）。单击选中一行，⌘-单击加选或取消，⇧-单击选一段，⌘A 全选。双击编辑名字、网段、区域。右键菜单 **编辑… / 删除**（多选时为「删除 (N)」）。服务行不提供路由方向设置。
6. 表格下方：**+ −**、链接 **忽略 · N ›** 和 **⋯** 按钮（全选 / 清空区域…）。加号：添加服务或忽略（网段、名字、区域、类型 路由 / 忽略）。忽略 CIDR 不写入系统表，更新该区域的列表时也会排除这些网段。保存一条仓库行并删掉 CIDR 时，这些 CIDR 进入该区域的忽略集。
7. 底栏：导入 / 导出 / 仓库。在“仓库”中可以为当前区域输入或选择列表 URL，设置自动更新或立即更新列表。
8. **删除。** 减号、⌫ 键、菜单里的删除或编辑页的 **删除服务** 立即删除所选，不再询问。底栏上方出现横幅「已删除：YouTube · ⌘Z · **撤销**」，显示 5 秒；横幅在时 ⌘Z 可用。仓库服务删除后，它的 CIDR 留在该区域的忽略集，避免下次更新列表时重新导入；横幅会补一句「列表网络已移入忽略」。自己的服务直接删除。
9. **清空区域…**（在 ⋯ 里）打开表单：「清空 Global？」，按钮 **仅自己添加的 (N)**、**全部，包括列表 (M)**、取消。「全部」取消该区域与列表的关联：URL 和自动更新关闭。忽略项保留。没有仓库服务时只有一个按钮 **全部删除 (N)**。之后同样出现可撤销的横幅。
10. **忽略** 是同一窗口里的单独页面：「Global · 忽略」，说明「这些网络不会加入路由，列表更新时也不会恢复」，每行一个 CIDR（等宽），右侧是服务名。选择和菜单相同；减号和 ⌫ **恢复** 所选网络（去掉忽略项，下次更新时恢复这些网段）。加号添加忽略，⋯ 里有全选 / 清空忽略…（先弹表单确认）。底部返回。

**区域编辑器。** 每行显示区域名称、方向、服务数量和内置区域标记。配置仓库后还会显示列表文件名。单击加号可添加区域，填写名称、方向和可选的 URL。单击一行即可编辑。内置区域只能修改方向和仓库。自建区域还可以重命名或删除。删除后，其中的服务会移到 Global。路由方向只在新建或编辑区域时设置。

导入旧的混合 loft-routes 把 `| via` 放进 Global，`| bypass` 放进 Local。从仓库下载的列表会导入对应区域；那个文件里的 `| via` / `| bypass` 忽略。带 `REM zone:` 的文件会导入指定区域。`REM ignore 104.16.0.0/12`（以及名为 `ignore` 的服务）会添加到该区域的排除列表，不会生成路由。

区域为空时，列表只显示一条提示，不显示占位行。

### 5.5 存储

`~/Library/Application Support/loft/routes.txt`。先区域块，后服务。set 上没有 `via:`。

```
zone: local
name: Local
builtin: true
def: false
repo:
auto: true

zone: global
name: Global
builtin: true
def: true
repo: https://raw.githubusercontent.com/a3app/loft-routes/main/global.bat
auto: true

set: lan
name: LAN
zone: local
src: me
cidr: 10.0.0.0/8

set: ignore-local
name: ignore
zone: local
src: ignore
cidr: 104.16.0.0/12
```

`def: true` 表示流量经 Loft 转发。标有 `src: ignore` 的网段不会加入路由表，更新区域列表时也不会恢复。旧版文件中，`via:` 为 false 的集合归入 Local，为 true 的集合归入 Global。若 `repo_via` 为真，顶层的 `repo_url` 用于 Global，否则用于 Local。只有目标区域尚未配置仓库时才会使用这个值。

---

## 6. 信息架构

```
NSStatusItem（L 形图标和状态灯）
  └ 弹出窗口 300 × 自适应高度（一个主会话）
       ├ 标题：已连接 0:12  |  没有活动连接
       ├ 副标题：状态灯和配置名称
       ├ 连接 / 断开 / 取消  |  出错时重试
       ├ 重置路由（断网保护生效时）
       ├ 连接 ›（NSMenu 配置菜单）
       ├ 外部 IP（默认显示）
       ├ 覆盖网络 IP 和 TUN 标记、路由、SOCKS5
       └ 底栏：打开 Loft  |  设置  |  退出

主窗口 / 状态        — 标志、状态指示器、操作按钮和覆盖网络、传输方式、SOCKS5 卡片
                       底栏：日志 / 重置 / 列表 / 设置
主窗口 / 连接        — 连接列表、左侧操作按钮、“多个”开关和“+”按钮
                       底栏：导入 / 导出 / 设置
启动 Loft 时         — 在“连接”选项卡和上下文菜单中分别设置各连接的启动方式。
                       闪电表示始终连接，带 A 的闪电表示记住状态。手动模式（默认）不显示图标。
日志                 — 520×480，顶部为复制 / 导出，底部为清除 / 返回。
                       16×16 图标位于文字左侧，垂直居中。复制成功后显示对勾 1.5 秒。
                       loft-front 写入英文日志，窗口按界面语言显示。
编辑                 — 名称、二维码、类型、连接 / 高级。此处不显示会话状态。
首次打开             — 密钥 → 地址，或导入文件
设置                 — 通用：登录时启动、Dock、简化界面、速率单位、语言、更新、诊断
                       路由：默认路由、故障转移、断网保护、分流和列表
                       客户端：重连、多个连接、共用 SOCKS、端口、
                       外部 IP、回显服务 URL
                       底栏：默认设置 / 日志 / 关于
分流                 — Local / Global 和自定义分区选项卡，方向提示 `Local · 绕过 Loft`
                       搜索、无方向开关的服务行、排除项、分区编辑器、Keenetic 和 loft 导入
关于                 — 客户端版本、“协议”标题和下方三行协议说明
                       （loft/1.0、SSTP、VLESS）、简介、署名 A³。
                       单击“检查更新”后才会检查，随后显示检查中、已是最新版本、
                       更新到指定版本、下载、安装或重新启动。
                       启动时的自动检查会单独提示，可选更新、稍后
                       或不再询问（关闭启动检查）。
```

应用是 `LSUIElement`。

Loft 窗口处于活动状态时，菜单栏显示“Loft”“连接”“工具”和“编辑”。“Loft”菜单提供“关于 Loft”“打开 Loft”“语言”“隐藏”和“退出”。“打开 Loft”和“语言”分别使用窗口和地球图标。英语界面显示 **Language**，其他语言显示 `{本地名} (Language)`，方便切换语言。子菜单列出各语言的本地名称，当前语言旁有对勾。“工具”菜单提供设置、分流、路由和日志，对应齿轮、对勾、分支和文档图标。对勾与其他图标对齐。“连接”菜单按配置名称列出连接、断开、隧道、默认路由和编辑操作，与弹出窗口中的操作一致。简化界面隐藏隧道和默认路由。应用名为 Loft，协议名为 loft 或 LOFT。

---

## 7. 菜单栏

图标中的字母 L 使用模板图像，由系统着色。表示状态的窗口单独绘制在另一层上。

| 状态 | 身体 | 窗口 |
|------|------|------|
| 未连接 | template | 暗的，不亮 |
| 正在连接 | template | 灯，脉动 |
| 已连接 | template | 灯 `#E8B84A`，一点光晕 |
| 错误 | template | 红 `#E24B4B`，光晕 |

启用多连接模式后，只要有活动会话，图标中的窗口就会亮起黄灯。任何会话出错时，红灯优先显示。所有会话断开后，指示灯熄灭。

`NSStatusItem` 可使用自定义视图或合成图像。合成图像由模板图标和表示窗口的彩色矩形组成。铜色只用于窗口部分。

### 7.1 弹出层

主会话标题显示**已连接**和连接时长，或显示**没有活动连接**。副标题包含状态指示灯和配置名称。根据当前状态，可选择连接、断开、取消或重试。下方列出连接、外部 IP（可选）、Overlay IP、路由和 SOCKS5。隧道启用时，Overlay IP 旁会显示 TUN 标记。底部提供打开 Loft、设置和退出操作。启用断网保护后会显示“重置路由”。

启用“多个”后，其他已连接、正在连接或连接失败的会话会折叠显示在主会话下方。每行显示状态指示灯、名称、连接时长或错误信息，以及“断开”“取消”或“重试”按钮。单击某行或从“连接”菜单选择配置即可切换主会话。共用 SOCKS 和默认路由会随之切换，原主会话所在行折叠。已断开的配置只在连接列表中显示。简化界面会隐藏这些附加行。

单击“连接”可打开配置菜单（`NSMenu`）。当前配置旁有对勾，每行显示已连接、未连接或连接失败。

弹出窗口沿用系统外观，只有状态指示灯使用品牌的黄色和红色。

---

## 8. 第一次打开

可以依次输入密钥和地址，也可以导入文件。填写完两项信息后才能单击“连接”。

1. **访问密钥。** 「输入发给你的访问密钥。」字段 `lt_…`。校验：前缀 `lt_` + 48 hex。提示：以 `lt_` 开头；只显示一次 — 请保存。
2. **地址。** 输入与密钥一起提供的 URL，选择传输方式（GET、WS、H2、QUIC 或 H3），并按需填写路径。单击“连接”后，客户端会进行握手并显示弹出窗口。
3. 也可以在输入密钥的页面直接导入文件。

这个屏幕不提 peer、SHA-256、吊销。

---

## 9. 主窗口

主窗口采用独立的布局，背景为 Ink（`#1A1714`），文字为白色。连接建立后指示灯亮起。

主窗口显示一个会话的详细信息。启用“多个”后，可像在弹出窗口中一样展开其他会话。

- 顶部显示标志、`loft` 和连接状态（`Connected: name 0:12` 或 `Not connected`）。单击状态指示器可打开连接列表。
- 连接或断开按钮在连接建立后显示为金色。
- 三张卡片：OVERLAY · 传输方式 · SOCKS5
- 迷你折线图显示上传和下载速率。此页不提供国家或地区选择。
- 启用“多个”后，其他活动会话以折叠行显示（见 7.1）。
- 底栏：日志 / 重置路由 / 列表 / 设置

可在设置中启用**简化界面**。弹出窗口、状态页、连接列表和编辑器只显示配置名称和连接或断开按钮。仍可从菜单切换连接。此模式会隐藏覆盖网络 IP 地址、传输方式、SOCKS、流量图、TUN 标记、GET/WS、路径和“多个”开关。设置、分流和导入导出功能保持不变。

---

## 10. 文案

界面原文为英语。译文保存在 [`lang/`](../lang/) — 每种语言一个 `{code}.lang`；应用和此原型用同一套（`?lang=zh`、`en`、`fr`、`ka`、`de`、`it`、`ja`、`ko`、`pt`、`ru`、`vi`、`fa`）。`shots/` 里有俄语和英语截图。选择器先是 English，再按英语名排拉丁字母、姆赫德鲁里字母和西里尔字母，然后是波斯语（阿拉伯字母），汉字系语言（中文、日语、韩语）在最下。应用带英语、法语、格鲁吉亚语、德语、意大利语、葡萄牙语、俄语、越南语、中文、日语、韩语。Loft 菜单的语言项：英语包是 **Language**；其他包是 `{本地名} (Language)`。波斯语（`fa`）目前只在原型中，应用里还没有。它从右往左写：窗口和弹出窗口采用镜像布局，macOS 菜单栏和窗口按钮保持从左往右系统的样子（macOS 没有波斯语系统语言）。密钥、地址、端口、CIDR、路径、版本和日志保持从左往右、用 0–9；文中的计数用波斯数字（۱۲۳）。术语按现在伊朗应用的习惯：«اتصال» / «قطع اتصال»、«تنظیمات»、分流用 «مسیریابی تفکیکی»、«از طریق Loft» / «خارج از Loft»、区域用 «ناحیه»、传输方式用 «فرانت»。

| id | English |
|----|---------|
| pop_connect | Connect |
| connect | Connect |
| disconnect | Disconnect |
| connecting | Connecting… |
| key.title | Access key |
| key.body | Enter the access key you were given. |
| key.hint | Starts with lt_. It is shown once — keep it. |
| url.title | Address |
| url.body | Enter the address you were given with the key. |
| url.get / url.ws / url.h2 / url.quic / url.h3 / url.l3 | GET / WS / H2 / QUIC / H3 / L3 |
| front | Front |
| socks | SOCKS5 |
| launch | Open at login |
| startup | When Loft starts |
| startup.off | Don’t connect |
| startup.always | Always connect |
| startup.remember | Remember state |
| quit | Quit |
| menu_quit | Quit Loft |
| open | Open Loft |
| menu_about | About Loft |
| menu_tools | Tools |
| menu_lang | Language |
| conns.sub | Each has its own key and address. One is active. |
| conns.sub.multi | Each opens on its own. |
| several | Several |
| conn.up / conn.down | open / closed |
| conn.err / conn.fail | error / failed |
| conn.retry | Retry |
| edit | Edit |
| edit.tun | All traffic |
| multi | Several outbounds |
| simple | Simple view |
| socks_share | Shared SOCKS |
| socks_port | SOCKS5 port (Settings; a connection may set its own) |
| failover | Hand to a live one |
| hold | No internet without the VPN |
| split | Split routing |
| split.d | A zone goes through Loft or around Loft. A service only belongs to a zone. |
| split.via | Through Loft |
| split.bypass | Around Loft |
| split.zone | Zone |
| split.zones | Zones (editor) |
| split.rdef | Direction of the zone (editor only) |
| split.repo.pick | Lists (button next to the URL) |
| split.lists | List catalog |
| split.lists.body | From the loft-routes repository. You can still paste any URL. |
| route.reset | Reset routes (Settings footer) |
| route.held | route closed |
| pop_connect / disconnect | Connect / Disconnect |
| about.ver | 1.0.75 |
| about.proto | protocols (caption; spec rows sit tight under it) |
| about.loft | loft/1.0 · get · ws · h2 · quic · h3 · l3 · mask |
| about.sstp | SSTP · ppp · mschapv2 · pap |
| about.vless | VLESS · tcp · tls |
| about.blurb | From the street, ordinary HTTPS. Inside, a private network. |
| about.sig | A3 |
| about.upd | The update button sits between the description and the signature. It reads “Check for updates” until clicked. The button then shows the result, the available version or the download and installation progress. Opening About does not contact GitHub. There is no separate status line. |
| pref.upd | Check for updates at launch |
| upd.offer.title | loft update |
| upd.later | Later |
| upd.quiet | Don’t ask again (turns the launch check off) |

界面统一使用 overlay、loft、front 和 key 这些术语。“关于”窗口显示两行简介和 A3 签名，不介绍标志的设计，也不使用“VPN”“protected”或“盾”等词。

---

## 11. 窗口布局

| 窗口 | 尺寸 | 备注 |
|----|------|------|
| 弹出层 | 300 × 自适应 | `NSPopover.behavior = .transient` |
| 主窗口 | 400 × 560 | 隐藏标题栏，保留系统窗口控制按钮。简化界面下高度随内容调整。 |
| 首次打开 | 440 × 520 | 居中，不能缩放 |
| 编辑器 | 440 × 自适应 | 显示名称、类型和选项卡。字段超出屏幕高度时可以滚动，保存按钮固定在底部。VLESS 的 TLS/REALITY 和 TCP/XHTTP 位于同一行。 |
| 设置 | 480 × 自适应 | 附在主窗口上的对话框 |
| 关于 | 360 × 448 | 版本、协议标题和协议列表、简短说明、GitHub 更新和 A³ 签名 |
| 更新提议 | 360 × 自适应 | 启动时发现新 DMG：更新 / 稍后 / 不再询问 |

窗口和弹出窗口的高度随内容调整。如果列表过长，系统会在滚动时显示滚动条（`NSScrollView`）。

UI 字体：Avenir Next Medium 13 / 标题 Demi 15 / 次要 Regular 13。密钥和 IP 用等宽：SF Mono 12。

---

## 12. v1 以外

第一版不提供网络地图、国家或地区选择和账号密码登录。Windows 托盘功能由 `clients/Windows` 中的独立客户端实现。第 5 节介绍的功能在界面中称为“分流”。
