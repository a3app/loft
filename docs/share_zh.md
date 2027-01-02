# 导入链接和配置文件

[English](share.md) · [Русский](share_ru.md) · **中文**

导入链接由客户端在本地解析。导入操作不会建立会话，也不会将 URL 发送给节点。链接格式不影响 loft/1.0 通信协议的版本。

一条 `loft://` 链接描述一个连接，查询参数 `get`、`ws`、`h2`、`h3` 和 `quic` 指定该连接可用的传输方式。如果没有这些参数，客户端会根据 `type` 和 URI 路径生成一个出站配置。扩展名为 `.loft` 的 YAML 文件可包含多个连接，也可以同时包含不同类型的连接（`loft`、`sstp`、`vless`、`trojan`）。文件格式见 [§8](#8-loft-文件)。

协议：[protocol_zh.md](protocol_zh.md)。iOS UX：[clients/iOS/design/DESIGN_zh.md](../clients/iOS/design/DESIGN_zh.md)。Android UX：[clients/Android/design/DESIGN_zh.md](../clients/Android/design/DESIGN_zh.md)。macOS UX：[clients/macOS/design/DESIGN_zh.md](../clients/macOS/design/DESIGN_zh.md)。Sailfish UX：[clients/Sailfish/design/DESIGN_zh.md](../clients/Sailfish/design/DESIGN_zh.md)。

---

## 1. 识别导入格式

从二维码、剪贴板、图片或文件导入时，客户端按以下顺序检查内容。

1. 移除首尾空白字符和开头的 UTF-8 字节顺序标记（BOM）。
2. `loft://routes/` 链接用于在“列表”中导入路由配置文件（[§9](#9-路由配置文件)）。
3. `loft://` → [§2](#2-loft)。
4. `vless://` → VLESS 分享链接（[§5](#5-vless)）。
5. `trojan://` → Trojan 分享链接（[§6](#6-trojan)）。
6. `sstp://` → SSTP 分享链接（[§7](#7-sstp)）。
7. 带 `token:` / `password:` / `outbounds:` / `connections:` 的 YAML → 当 `.loft` 导入（[§8](#8-loft-文件)）。YAML `kind: routes` 是 [§9](#9-路由配置文件)，不是连接。
8. 如果以上格式均不匹配，则拒绝导入。

客户端使用相同的规则识别相机扫描的二维码、从“照片”或“文件”中选取的图片、`.txt`、`.loft` 或 YAML 文件，以及粘贴的文本。

二维码使用 UTF-8 编码的 URI 或 YAML，纠错等级 **M** 即可。常见的 `loft://` 链接可以用版本 10 的二维码表示。如果多个配置超出二维码容量，请改用文件分享。

---

## 2. loft://

loft 地址的标准格式

```
loft://<token>@<host>[:port][/path][?query][#name]
```

客户端可以生成和解析以 `loft://` 开头的链接。

按 RFC 3986 对 `token` 和 `name` 进行百分号编码。URI 的片段部分不能使用 `application/x-www-form-urlencoded` 编码。默认端口为 443。IPv6 地址需用方括号括起来。

URI 方案指定连接类型（`loft`）。主机名和端口属于 URI 的 authority 部分，例如 `example.com:443`。各传输方式的路径由查询参数指定。只有旧格式使用 `type` 选择传输方式。连接在列表中的显示示例为 `loft · get · cdn.example.com`。

| URI 组成部分 | 对应的配置文件 `client.yaml` |
|------|----------------------|
| scheme `loft` | `kind: loft` |
| `token`（userinfo） | `token`（`lt_…`） |
| `host`[:`port`] | 节点地址。GET 也可使用 `edge` 指定的 CDN。 |
| `/path` | 旧格式中的出站路径 `path`。存在 `get=` / `ws=` / `h2=` 时忽略 |
| `#name` | 连接显示名；空则用 `host` |

### 查询参数

| 键 | 取值 | 默认 | YAML |
|----|------|------|------|
| `get` | HTTP 路径 | 参数存在但值为空时使用 `/static/v3/build` | GET 出站 |
| `ws` | HTTP 路径 | 参数存在但值为空时使用 `/api/v1/sync` | WS 出站 |
| `h2` | HTTP 路径 | 参数存在但值为空时使用 `/api/v1/tunnel` | H2 出站 |
| `h3` | HTTP 路径 | 参数存在但值为空时使用 `/api/v1/tunnel` | H3 出站 |
| `quic` | 无值标志 | — | QUIC 出站（无路径） |
| `type` | `get` `ws` `h2` `quic` `h3` `l3` | `get` | 仅当没有 `get`/`ws`/`h2`/`h3`/`quic` 时用于指定单一传输方式 |
| `cdn` | 配置名（`yandex`，…） | 省略 |出站 `cdn` |
| `edge` | HTTP 或 HTTPS 网址，也可只填主机名（默认 HTTPS） | 省略 | 客户端 `edge`，仅适用于 GET |
| `fp` | TLS 指纹（`chrome`，…） | `chrome` | 出站 `fingerprint` |
| `scheme` | `https` `http` `wss` `ws` | 随传输方式 | `url` 的 scheme |
| `pbk` | 节点 X25519 公钥，base64url 或 hex，32 字节 | 省略 |出站 `mask_pub` |

指定 `get`、`ws`、`h2`、`h3` 或 `quic` 即可启用相应的传输方式。`get=` 的值为空时使用默认 GET 路径。指定多个参数时，客户端会为同一连接生成多个出站配置并自动选择传输方式（`select: auto`）。收到 Status 后，以节点返回的传输方式列表为准。

默认 `scheme`：`ws` → `wss`；其余 → `https`。

WebSocket 的路径写在 `url` 中。对于 GET、H2 和 H3，请在 `url` 中填写源站地址，将路径单独写入 `path`。QUIC 忽略路径。导入 HTTPS 和 WSS 时会省略端口 443。

`edge` 指定优先使用的 GET 地址，原节点地址保留作为备用。若边缘地址没有路径或路径为 `/`，客户端沿用原连接的 GET 路径。其他传输方式的网址保持不变。没有 GET 出站连接时，`edge` 不生效。

`cdn` 指定旧格式中的配置名称。节点配置中的 `edge: plain|tight` 是另一项设置，用于选择通过 Status 公布的 GET 配置。不支持 `edge` 的客户端会忽略该参数并连接到 `host`。

URI 中请省略 `insecure_skip_verify`、`header_budget` 和 `inflight`，让客户端使用默认值。请勿将成员密钥放入查询参数。

为兼容后续版本，客户端必须忽略未知的查询参数。如果 `type` 的值无法识别，则返回错误。

### 示例

一条连接、多种传输方式：

```
loft://lt_REPLACE_WITH_MEMBER_KEY@example.com:443/?get=/static/v3/build&ws=/api/v1/sync&h2=/api/v1/tunnel&quic&fp=chrome#bob
```

GET 优先使用 CDN，失败时回退到节点。

```
loft://lt_REPLACE_WITH_MEMBER_KEY@loft.example.com:444/?get=/static/v3/build&ws=/api/v1/sync&h2=/api/v1/tunnel&quic&edge=https://cdn.example.com#Home
```

客户端先尝试 `https://cdn.example.com`，路径为 `/static/v3/build`。备用 GET 地址为 `https://loft.example.com:444`。`ws`、`h2` 和 `quic` 始终使用 `loft.example.com:444`。

CDN 上的 GET（旧形式，仍接受）：

```
loft://lt_REPLACE_WITH_MEMBER_KEY@cdn.example.com/static/v3/build?type=get&cdn=yandex&fp=chrome#Home
```

对应的 YAML 配置如下

```yaml
name: Home
kind: loft
token: "lt_REPLACE_WITH_MEMBER_KEY"
select: auto
outbounds:
  - name: Home
    type: get
    cdn: yandex
    url: https://cdn.example.com
    path: /static/v3/build
    fingerprint: chrome
```

WebSocket：

```
loft://lt_REPLACE_WITH_MEMBER_KEY@app.example.com/api/v1/sync?type=ws&fp=chrome#Office
```

→ `url: wss://app.example.com/api/v1/sync`。

QUIC，没有路径：

```
loft://lt_REPLACE_WITH_MEMBER_KEY@app.example.com:443?type=quic#Fast
```

→ `url: https://app.example.com:443`。

### 导出

分享选中的连接时，客户端会生成 `loft://` 链接，每种 loft 传输方式对应一个查询参数。如需分享多个连接或不同类型的连接，请导出 `.loft` 文件（[§8](#8-loft-文件)）。链接含有成员密钥，仅限在设备上显示，切勿写入日志。

iOS 注册 URL scheme `loft`。Android 注册同样的 intent filter。Sailfish（以及 Aurora）注册 `x-scheme-handler/loft`。在信息里点 `loft://…` 会打开应用并提示导入。

---

## 3. 相机和文件

| 来源 | API |
|------|-----|
| 实时二维码（iOS） | `AVCaptureMetadataOutput`，类型 QR。`NSCameraUsageDescription`。 |
| 照片 | 客户端从所选图片中识别二维码。iOS 使用 `PHPicker`，Android 使用 Photo Picker，macOS 使用文件选择对话框。 |
| 文件 | 客户端从图片中识别二维码。其他文件（`public.plain-text`、YAML、`.loft`、`.vpn`）按第 1 节的规则解析。 |

识别链接后，客户端会显示**名称**、**连接类型**、**传输方式**和**主机**供您确认。令牌不会显示。保存时，凭据写入钥匙串（Keychain），YAML 配置写入 App Group。点击连接按钮后才会建立会话。

---

## 4. 导入行为

导入链接与 `.loft` 文件均可用于分享配置，无需新增 Hello 或 Status 能力标志或 mux 命令。客户端仅在导入时读取链接，不会定期轮询订阅更新。

---

## 5. VLESS

现有 VLESS 客户端用的标准分享链接。类型 `vless`。传输是 VLESS 的 `type` / `security`。支持：TCP+TLS、REALITY、Vision（`xtls-rprx-vision`）、XHTTP。列表副标题：`vless · reality · host.example.com`。

```
vless://<uuid>@<host>[:port]?security=…&sni=…&type=…&flow=…&pbk=…&sid=…&fp=…#Name
```

解析规则和 `internal/vless`（`ParseURL`）一样：`security` `tls` / `xtls` / `reality`，`type`（`tcp`、`xhttp`），`flow` 包含 `vision`，`pbk` / `sid` 表示 Reality。默认端口 443。

编辑器对同一条分享链接有两种视图，和 v2rayN / NekoBox / Hiddify / 3x-ui 一样：

- **链接** — 一行 `vless://`（从面板或 Telegram 粘贴）。
- **手动** — 地址、端口、UUID、TLS/REALITY、TCP/XHTTP，以及所选模式需要的字段（SNI、指纹、`pbk` / `sid`、Vision、XHTTP 路径/Host）。

手动模式会根据输入的参数生成 `vless://` 链接。如果粘贴的链接使用了当前版本不支持的传输方式（`ws`、`grpc` 或 `kcp`），应用会保留原始链接，直到用户切换到手动模式。

在 iOS 和 Android 上，VLESS 与 loft 共用系统 VPN 配置。共享引擎在 `clients/mobile/engine.go` 中启动 VLESS 客户端。

---

## 6. Trojan

现有 Trojan 客户端（trojan-gfw / Xray）用的标准分享链接。类型 `trojan`。密码是 URI 的 userinfo。支持：TCP+TLS、REALITY、XHTTP stream-one、UDP ASSOCIATE。不支持 WS、gRPC 或 kcp。列表副标题：`trojan · reality · host.example.com`。

```
trojan://<password>@<host>[:port]?security=…&sni=…&type=…&pbk=…&sid=…&fp=…#Name
```

Go 客户端（`internal/trojan.ParseURL`）默认使用 TLS 和端口 443。支持 `security=tls`、`security=xtls`（等同于 TLS）和 `security=reality`。设置 `pbk` 或 `sid` 会启用 REALITY。若链接使用 `http://` 或 `security=none`，或 `security` 参数为空、重复出现或取值未知，客户端会拒绝该链接。支持的传输方式为 `type=tcp` 和 `type=xhttp`。`allowInsecure=1` 会跳过证书验证，但连接仍须加密。仅 VLESS 支持 Vision。

在 iOS / Android 上，这与 loft 共用同一系统 VPN 配置。代码：`internal/trojan`。

---

## 7. SSTP

与 loft 共用同一系统 VPN 配置。类型 `sstp`。传输是 TLS + PPP。列表副标题：`sstp · tls · vpn.example.com`。代码：`internal/sstp`。SSTP 支持独立于 loft/1.0 的能力协商。

```
sstp://<user>:<password>@<host>[:port][/path]?sni=…&pap=1#Name
```

默认端口 **443**。默认路径为空（客户端用普通 SSTP Connect URI）。`user` 和 `password` 百分号编码。Query `sni` 是 TLS ServerName；`pap=1` 允许 PAP/CHAP-MD5（默认只用 MSCHAPv2）。

YAML 映射（和 macOS 导出一样）：

```yaml
name: Office
kind: sstp
username: alice
password: "secret"
outbounds:
  - name: Office
    type: sstp
    url: https://vpn.example.com
```

客户端也支持导入包含 host、user 和 password 字段的 `.vpn` 格式 JSON 文件。切换网络后，客户端会重新连接，IPCP 可能会分配新的 IP 地址。

---

## 8. `.loft` 文件

iOS、Android、macOS 和 Sailfish 客户端使用相同的 YAML 格式。**文件中包含连接凭据，请妥善保管。**

客户端支持以下两种文件结构。

### 一条连接

文件沿用 `client.yaml` 的结构，并增加可选字段 `kind`。如果省略 `kind`，客户端会根据 `outbounds[].type` 推断（`get`/`ws`/`h2`/`quic`/`h3`/`l3` → `loft`，`sstp` → `sstp`，`vless` → `vless`，`trojan` → `trojan`）。

```yaml
name: Home
kind: loft
token: "lt_REPLACE_WITH_MEMBER_KEY"
select: auto
outbounds:
  - name: cdn
    type: get
    url: https://cdn.example.com
    path: /static/v3/build
```

### 多条连接

顶层 `connections:` 是列表。每项是任意类型的一条连接。一个文件**可以**混 loft、SSTP、VLESS 和 Trojan。

```yaml
connections:
  - name: Home
    kind: loft
    token: "lt_REPLACE_WITH_MEMBER_KEY"
    select: auto
    outbounds:
      - name: cdn
        type: get
        url: https://cdn.example.com
        path: /static/v3/build
  - name: Office
    kind: sstp
    username: alice
    password: "secret"
    outbounds:
      - name: Office
        type: sstp
        url: https://vpn.example.com
  - name: Travel
    kind: vless
    outbounds:
      - name: Travel
        type: vless
        url: vless://11111111-2222-4333-8444-555555555555@de1.example.com:443?security=tls&sni=de1.example.com
  - name: Edge
    kind: trojan
    password: secret
    outbounds:
      - name: Edge
        type: trojan
        url: trojan://secret@de1.example.com:443?security=tls&sni=de1.example.com
```

文档**不得**把顶层 `token:` / `outbounds:` 和非空 `connections:` 写在一起。

导入时，客户端会将列表中的每个连接单独保存为一个配置文件。手机上一次只能启用一个隧道，macOS 则支持多个会话同时运行。

### 导出

| 选择范围 | 文件 |
|----------|------|
| 一条连接，一种传输方式 | 二维码 / 粘贴 `loft://`（或 `sstp://` / `vless://` / `trojan://`） |
| 一条连接，多种传输方式 | `Name.loft`（一份文档） |
| 当前选中的连接 | `Name.loft`（一份文档） |
| 多条 / 全部连接 | `Family.loft`（`connections:`） |

在 iOS 或 Android 上，点击状态指示灯旁的按钮或长按列表中的连接即可导出。在 macOS 上，使用该连接的上下文菜单。在“设置”中还可以导出全部连接。

连接列表按**类型 · 传输方式 · 主机**显示每个连接。

---

## 9. 路由配置文件

客户端将已签名的地址列表（§10.3）保存为 SplitStore JSON 文档（`src=op`）。该文档表示**路由配置文件**。导入连接时，客户端必须拒绝该文档，否则可能将令牌为空的 `loft://routes` 误识别为名为 `routes` 的连接。

```
loft://routes/<base64url(SplitJSON)>
```

`ParseRoutes` 也接受 SplitJSON 对象本身和 YAML：

```yaml
kind: routes
name: RU 直连
dns: 77.88.8.8
src: op
zones:
  - id: local
    name: Local
    builtin: true
services:
  - id: ru
    name: Russia
    zone: local
    src: op
    cidrs: ["5.255.255.0/24"]
    domains: ["yandex.ru"]
```

另一种 YAML 写法是指定 `kind: routes`，并在 `profile:` 字段中写入同样的 base64url 编码数据。在“列表”中选择 **+ 导入配置文件** 即可将配置文件添加到目录，当前生效的配置不会改变。会话中收到的管理员配置（`lists_inline`）会替换只读的 `op` 条目。
