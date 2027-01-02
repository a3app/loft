# loft 协议 1.0

[English](protocol.md) · [Русский](protocol_ru.md) · **中文**

本文定义 **loft/1.0**，一种通过 HTTPS 复用数据流的覆盖网络协议。遵循本规范的第三方实现可以与 loft 节点互通。本仓库提供采用 [Apache-2.0](../LICENSE) 许可证的 Go 参考实现。

协议版本 loft/1.0（`0x0100`）与实现版本字符串（`VERSION`，当前为 1.0.72）相互独立。握手时会同时发送这两个版本号。关键词 **必须**、**不得**、**应该**、**可以** 分别对应 [RFC 2119](https://www.rfc-editor.org/rfc/rfc2119) 的 MUST、MUST NOT、SHOULD、MAY。接收方必须忽略 Hello 与 Status 尾部未知字段。

有关节点的部署和配置，请参阅[使用指南](guide_zh.md)。源码结构见[架构说明](architecture_zh.md)。

---

## 摘要

loft 在 443 端口上通过 TLS 1.3 建立私有覆盖网络。客户端先发送与浏览器类似的 ClientHello，再传输 HTTPS 应用数据。CDN、反向代理或 TLS 终止代理可以终止此 TLS 会话。loft 默认使用 ChaCha20-Poly1305 加密复用后的数据帧，因此 TLS 终止端无法读取帧的明文。收到 Status 后，直连传输（`ws`、`h2`、`quic`、`h3`、`l3`）的双方可以协商使用 AES-256-GCM、AEGIS-128L、HiAE，或关闭内层 AEAD。由于 CDN 可以终止 TLS，`get` 始终使用 ChaCha20-Poly1305。

部署时可选择 GET、WebSocket、HTTP/2 CONNECT、QUIC、HTTP/3 CONNECT 或额外支持的 L3 CONNECT。切换传输方式无需更改内部协议或协议版本。节点可以将未提供成员密钥的连接转发至指定的 HTTPS 源站，扫描器和健康检查收到的是网站的响应。控制器管理成员密钥、地址租约和可用传输端点。中继节点提供可替换的 TLS 接入点。客户端获取经过签名的端点列表和命名地址列表，用于配置本地路由。同一网络的成员可以在中心节点上相互隔离、经节点互通或尝试建立直接 TCP 连接。

常见用途包括远程访问实验室局域网、管理服务器集群和实现站点互联。

---

## 目录

1. [引言](#1-引言)
2. [记法、术语与体系结构](#2-记法术语与体系结构)
3. [传输方式](#3-传输方式)
4. [认证与会话密钥](#4-认证与会话密钥)
5. [Hello 与 Status](#5-hello-与-status)
6. [多路复用](#6-多路复用)
7. [成员、实例与定时器](#7-成员实例与定时器)
8. [Status 码](#8-status-码)
9. [覆盖网络](#9-覆盖网络)
10. [控制器与中继](#10-控制器与中继)
11. [安全考虑](#11-安全考虑)
12. [隐私](#12-隐私)
13. [登记与扩展](#13-登记与扩展)
14. [限制](#14-限制)
15. [版本](#15-版本)
16. [测试向量](#16-测试向量)
17. [参考文献](#17-参考文献)

---

## 1. 引言

CDN、反向代理与 TLS 终止端转发的是普通 HTTPS：TLS 1.3、浏览器 ClientHello，随后是 GET、WebSocket 或 CONNECT。使用私有握手、占用私有端口的协议不会被这些设备转发。绑定到专用 IP 的隧道必须写入路径上每一份 ACL；该地址是单点故障。

loft 节点可以部署在转发 HTTPS 请求的 CDN 或代理之后。节点配置决定了可承载复用数据流的传输方式（GET、WebSocket、HTTP/2 CONNECT、QUIC 或 HTTP/3 CONNECT）和 TLS 服务器名称。未提供成员密钥的客户端与指定的源站完成 TLS 握手。

如果传输端点停止响应，客户端从签名列表中选择其他端点，保留原有的覆盖网络地址。中继节点向控制器注册并定期发送心跳。控制器会从列表中移除无响应的中继节点。列表不包含成员密钥。

**适用范围。** 本规范定义帧格式、身份验证、多路复用、覆盖网络转发、控制平面（端点列表、节点集群和地址列表）以及可观察到的网络行为。SOCKS、TUN 和操作系统路由由客户端在本地管理。

**限制。** loft 不属于混合网络（mixnet）。如果中间设备持有成员密钥，或者 TLS 终止端同时持有内层会话密钥，协议无法保证数据保密性。连接至少需要一个允许访问的目标。直连时若双方协商使用 clear 模式，TLS 终止端可以读取复用帧的明文。`get` 不支持 clear 模式。

---

## 2. 记法、术语与体系结构

### 2.1 编码

整数采用大端字节序。Hello、Status 及大多数节点集群记录的字符串字段为 `u8 length || bytes`，至多 64 字节。URL 与列表值为 `u16be length || bytes`，至多 255 字节，除非某节另有说明。

### 2.2 术语

| 术语 | 含义 |
|------|------|
| **节点** | 覆盖网络服务器（`loft-node`）：验证成员身份并转发 mux 帧。 |
| **成员** | 成员密钥的持有者。密钥为 `lt_` 加 48 个小写十六进制字符（24 字节）。节点保存整个字符串的 SHA-256 哈希值。 |
| **实例** | 由客户端生成并保存在本地的标识符。与成员标识一起确定地址租约。 |
| **传输方式**（front） | 承载 mux 的外部 HTTPS 传输：`get`、`ws`、`h2`、`quic`、`h3`。可选的 `connect` 转发 TCP 流量，无需发送内部 mux Open 命令。可选的 `l3` 与 `h2` 同为 HTTP/2 CONNECT，随后传输 IP 数据报，取代 mux 帧。 |
| **源站** | 已配置的 HTTPS 站点。节点会将没有有效成员标记的连接转发到该站点（decoy splice）。 |
| **Mux** | 用于复用数据流和数据报的内层协议，默认使用 AEAD 保护数据。 |
| **端点列表** | 使用 Ed25519 签名的可用传输端点列表（roster）。 |
| **中继** | 可替换的 TLS 接入点。中继节点不保存成员密钥，也不解密 mux 帧。 |
| **控制器** | 管理成员密钥、地址租约、ACL 和端点列表签名密钥的节点。 |
| **Hold** | 连接短暂中断时保留 mux 流的机制。同一成员使用原有的 `instance_id` 和新的 `0x02` 消息恢复会话。 |
| **Park** | 启用 Hold 后，连接意外中断时的本地状态。系统保留 mux 流，直到连接恢复或等待超时。 |
| **Resin** | 必须使用同一 GET 序号重传的 mux 帧，直到 Report 确认该序号。 |
| **Draft** | 只发送一次的 mux 帧。 |
| **路径检测（Canary）** | Status 中关于 TLS 路径完整性的标志（填充或拆分的 ClientHello）。能够重组 TLS 记录的观察者仍可读取 SNI。 |
| **Sid** | TLS ClientHello 中 32 字节 `session_id`，用作成员标记（v3 或 v2）。有别于 GET 会话标识（URL 路径中的 24 个十六进制字符）。 |
| **Seal** | Status 之后的数据格式。默认格式和握手期间使用的格式均为`nonce[12] \|\| ChaCha20-Poly1305`（[RFC 8439](https://www.rfc-editor.org/rfc/rfc8439)）。协商的 AES-256-GCM 使用同样的 12 字节 nonce 与 16 字节标签（[RFC 5116](https://www.rfc-editor.org/rfc/rfc5116)）。协商的 AEGIS-128L（[RFC 10032](https://www.rfc-editor.org/rfc/rfc10032)）使用同一 loft 记录 `nonce[12] \|\| ciphertext \|\| tag[16]`；Init nonce 为四个零字节后接 loft 的 12 字节 nonce。在 clear 模式下，记录中仅包含明文，不含 nonce 和标签。 |

### 2.3 层次

```
application   TCP / UDP          （SOCKS 与 TUN 为本机）
    mux       Open Data Close Reset Ping Pong Pad Dgram Leave
      AEAD    ChaCha20-Poly1305（默认）
        front get | ws | h2 | quic | h3 | l3
          TLS 1.3
            TCP/443 or UDP/443
```

1. **TLS。** CDN、负载均衡器或源站可以终止外层 TLS 连接。
2. **认证与 AEAD。** 内层协议通过验证成员是否持有密钥来确认其身份。握手阶段的 Status 消息始终使用 ChaCha20-Poly1305 加密。此后直连传输上的数据可以是 clear、AES-256-GCM、AEGIS-128L 或 HiAE（§4.3）。`get` 始终使用 ChaCha20-Poly1305，因此即使 CDN 终止了 TLS 连接，也无法读取 mux 帧的明文。
3. **Mux。** 客户端与节点之间、以及经节点到互联网或其他成员的流与数据报。传输方式 `l3` 在此承载 IP 数据报，而非 mux。

TLS ClientHello 应该与当前主流浏览器的格式一致（密码套件、扩展、JA3/JA4）。CDN 服务商名称属于部署配置，不得列为协议能力。

中继干线上预留的 mux 目标：`hub:1`（HTTP/1.1）、`hub:2`（HTTP/2）、`ctl:1`（服务器集群控制）。覆盖网络中监听端口的通告格式为`loft.peer:<port>`。

```mermaid
stateDiagram-v2
    [*] --> Handshake: ClientHello 与 auth 0x02
    Handshake --> Up: Status ok 或 ok_resumed
    Handshake --> Failed: 其他 Status
    Up --> Hold: 传输连接中断，已启用 hold
    Up --> Closed: Leave
    Hold --> Up: 0x02，同一成员与 instance
    Hold --> Closed: gap_hold_ms 届满
    Failed --> [*]
    Closed --> [*]
```

---

## 3. 传输方式

节点在 Status 的 `caps` 字段中列出已启用的传输方式，客户端在 Hello 的 `caps` 字段中列出可用的传输方式。收到首个 Status 后，客户端必须按本地配置的顺序使用双方共同支持的传输方式。当前传输方式不可用时，客户端必须尝试下一种可用的传输方式。

节点省略 `fronts` 时只开启 `get`。`ws`、`h2`、`quic`、`h3`、`connect` 与 `l3` 仅在明确列出时启用。双方都列出全部传输方式时，尝试顺序为 `get`、`ws`、`h2`、`quic`、`h3`。`l3` 不在该尝试列表中。

### 3.1 转发到源站

loft 的 ClientHello 携带 32 字节 `session_id`。节点接受下列两种构造，优先检查 v3。

**sid v3。** 令 `P` 为节点的静态 X25519 私钥（节点密钥的 HKDF-SHA256，info `"loft-mask-x25519"`），`X` 为 ClientHello 的 X25519 `key_share`，`R` 为 32 字节 `client_random`，`S` 为小写 SNI：

```
shared = X25519(P, X)
session_id = HKDF-SHA256(ikm=shared, salt=R, info="loft-sid-v3" || 0x00 || S, L=32)
```

对应的 32 字节公钥位于 Status 和端点列表的 `mask_pub` 字段中，也可以通过导入链接的查询参数 `pbk` 传递。要识别这类 ClientHello，必须持有 `P`。仅凭泄露的成员密钥无法识别。

**sid v2（回退）。** 令 `token` 为成员密钥：

```
HKDF-SHA256(ikm=token, salt=R, info="loft-sid-v2" || 0x00 || S || X, L=32)
```

尚未获取 `mask_pub` 的客户端发送 v2。持有 `token` 即可检测 v2 ClientHello。绑定到 `R`、`S` 与 `X`，使形如 HMAC(`token`, `random`) 的构造无法匹配。

启用证书伪装后，SNI 为伪装站点域名的 ClientHello 仅在使用 sid v3 时才会被接受。使用同一名称的 sid v2 连接会被转发到源站，仅凭成员密钥无法识别此类 ClientHello。当 SNI 为节点自身的主机名时，节点仍接受 v2 并出示自己的证书。已有 `mask_pub` 的客户端必须发送 sid v3，不得回退到 v2。如果 `client_random` 在过去 10 分钟内出现过，节点会将连接转发到源站。

对于其他通过 TCP 收到的 ClientHello，节点会在 TLS 握手完成后将后续数据转发到配置的源站。第一个源站决定节点的身份。若 SNI 匹配节点源站之一，则用该源站，否则用主源站。源站主机名由配置指定，不得写成协议常量。

没有有效 `session_id` 时，该字段是与 Chrome 兼容 `session_id` 格式相同的 32 字节串。在直连路径上，客户端必须把节点的主源站主机名作为 SNI 发出。该主机名来自 Status、端点列表，或探测会看到的证书。Status 之后若不匹配，必须用宣告的名字重连。CDN 传输方式继续使用 CDN 主机名。

### 3.2 证书伪装

伪装开启时，loft ClientHello 对应的 TLS 1.3 握手使用 ECDSA P-256 终端证书。该证书的 Subject、SAN 和有效期与源站证书一致。终端证书的序列号计算公式如下

```
HKDF-SHA256(ikm=shared, salt=R, info="loft-cert-serial", L=16)
```

其中 `shared` 为 sid v3 的 ECDH。CertificateVerify 为该终端证书使用的 `ecdsa_secp256r1_sha256`。已获取 `mask_pub` 的客户端必须核验序列号绑定与 ECDSA 签名。应用数据记录的长度应该遵循从源站采样得到的规律，前几条采样记录之后也应如此。Status 的 `mask_pub` 字段和端点列表的 `mask_pub` 字段都包含 32 字节 X25519 公钥。字段为空表示已关闭伪装。探测连接仍会被转发到源站。仅支持转发的实现仍与未启用伪装的节点兼容。

若 ClientHello 提供群组 X25519MLKEM768（`0x11EC`，[RFC 10024](https://www.rfc-editor.org/rfc/rfc10024)），服务器选择它。TLS 1.3 密钥调度的输入是 ML-KEM-768 共享秘密拼接 X25519 共享秘密。混合组中的 X25519 分量占 32 字节，其值不必与单独提供的 X25519 密钥份额相同。如果两者都存在，sid v3 仍使用单独的密钥份额（组 `0x001d`）。如果只有混合组包含 X25519，则使用其中的 X25519 分量。如果 ClientHello 仅提供 X25519，服务器就选择 X25519。使用混合组并不意味着终端证书能追溯到公共 CA。

### 3.3 WebSocket (`ws`)

建立 TLS 连接后，客户端发起 HTTP Upgrade 请求。路径由节点配置（默认 `/api/v1/sync`）。客户端第一条消息为明文认证块。节点第一条为 AEAD(Status)。其后为 AEAD(mux 批次)。空批次不得发送。关闭套接字即结束会话。客户端应该在关闭套接字前随一批 mux 帧发送 CmdLeave。

### 3.4 GET (`get`)

该传输方式适用于仅转发 GET 请求的边缘节点，使用 HTTP/2。请求路径采用静态资源的格式`{base}/{session}/{seq}.js`。mux 帧由请求和响应分批承载，无需维持连续的 TCP 字节流。

```mermaid
sequenceDiagram
    participant C as 客户端
    participant N as 节点
    C->>N: GET Cookie session=base64url(0x02 块)
    N->>C: 200 AEAD(Status), AAD = 会话标识
    loop inflight 窗口
        C->>N: GET Cookie AEAD(mux), 体 AEAD(mux)
        N->>C: 体 AEAD(Report 加 mux)
    end
    C->>N: 带 CmdLeave 的 GET
    N->>C: 会话关闭
```

**握手 GET。** Cookie `session=<base64url(认证块)>`。块标签为 `0x02`。路径中已含客户端选定的会话标识（24 个十六进制字符）。响应 200，`Cache-Control: private, no-store`，响应体为 AEAD(Status)，AAD 等于该标识。节点应该在 `X-Session` 中回显同一标识。

**后续 GET。** Cookie `session=` 携带 AEAD(mux 批次) 的 base64url 或 Z85，AAD = 会话标识，响应体为 AEAD(mux 批次)。节点应该在响应体开头添加 CmdReport（`applied` = 连续收到的 GET 请求中的最大序号）。收到确认后，客户端必须停止重发序号 ≤ `applied` 的上行请求。握手 Cookie 按 `0x02` 校验；后续 GET 请求使用 AEAD 校验。认证失败时必须返回带有 HTML 响应体的 HTTP 404。

**大小限制与编码。** 上行数据必须能放入单个请求头中。Status `uplink_enc` 为 1 时是 `~` 加 `u16be length || AEAD` 的 Z85（ZeroMQ Z85）；值为 0 或省略该字段时使用 base64url。握手 Cookie 仍为 base64url。节点必须支持这两种编码。Status `h2_conns`（1–4）指定该传输方式使用的 HTTP/2 连接数。值为 0 时仅保留一条连接。Inflight 为这些连接上未完成 GET 的总数。

**GET 配置。** Status 中的 `edge` 字段决定后续 GET 请求的限制。握手只使用一个 GET 请求，必须等该请求完成后才能并发发送其他请求。标准配置允许同时存在 1–16 个未完成的请求。在不经过 CDN 的 `plain` 直连模式下，双方可显式允许最多 96 个并发 GET 请求，实际采用双方上限中的较小值。窗口缩小时，已发出的请求继续执行，新请求则等待空位。Status 不包含服务商名称。

CmdTune 用于动态调整各项限制（`header_budget`、`inflight`、`h2_conns`、`pad_max`）。调整后的值不得超过当前配置的上限，但可以低于上限。Status 中非零的 `header_budget` 和 `inflight` 也用于限制相应参数，只在握手完成后、开始并发发送请求前应用一次。非零的 `pad_max` 限制空闲时用于填充的并发 GET 请求数，其上限为 inflight。客户端不得超过此限制，但可以减少请求数。字段为 0 时沿用当前配置的默认值。

| | `plain`（`edge` 为 0 或省略） | `tight`（`edge` 为 1） |
|--|--|--|
| Cookie 大小上限 | 编码后 16 KiB | 编码后 16 KiB |
| inflight | 8 | 16 |
| 握手 GET 超时 | 20 s | 20 s |
| 数据 GET 超时 | 15 s | 6 s |
| 节点等待 mux 数据的时间 | 不得超过 1 s | 不得超过 1 s |
| 非 Puller 等待 | 5 s | 1 s |

如果源站前的 CDN 或反向代理会丢弃短时间内并发到达的大量 HEADERS 帧，可使用 `tight` 配置。即使首次 GET 使用了其他限制，只要 Status 的 `edge` 为 `1`，客户端就必须切换到 `tight` 配置，再应用 Status 中非零的上限。*说明。* 节点配置把 `1` 写成 `edge: tight`。见 [guide_zh.md](guide_zh.md)。

**GET 未完成。** 已启用其他 mux 传输方式的客户端，在 GET 握手未能建立会话时必须依次尝试其他已启用的传输方式。尝试顺序为 GET、WebSocket、HTTP/2、QUIC、HTTP/3，跳过未启用的项。如果配置了边缘节点 URL，客户端会优先用它建立 GET 连接，并保留原节点地址作为备用。其他传输方式使用原节点地址。节点不得加密认证失败响应。GET 请求与访问不存在的资源一样返回 HTTP 404，`ws`、`h2`、`quic`、`h3` 不作回复直接关闭传输。自行选择 `eph_c` 的探测方能够解密加密的 Status 消息，从而确认对端是 loft 节点。GET 握手上的 HTTP 404 仅对 GET 表示 `auth_bad_key`；客户端仍可尝试下一种传输方式。客户端以同样方式解读 `ws`、`h2`、`quic`、`h3` 或 `l3` 上紧随 `0x02` 的正常关闭：WebSocket 关闭帧、流结束、RST_STREAM `CANCEL` 或 `NO_ERROR`、错误码为 0 的 QUIC 应用层关闭。超时或连接重置属于网络错误。仅当所有尝试过的传输方式都拒绝连接时，客户端才报告 `auth_bad_key` 并停止重试。有 `mask_pub` 时 TLS 层已认证节点，因此该拒绝是明确的。

**更换连接并保留会话。** 客户端可以在本地设定的 max-age 到期后更换一条 HTTP/2 连接（省略或 0：保留到出错）。Mux 与 GET 会话标识不变。客户端也可以在本机出口变更后更换 HTTP/2 连接池：mux、GET 会话标识、序号与 AEAD 密钥保持不变，无需再次发送 `0x02`。节点按 GET sid 识别会话，不按客户端地址。旧连接池中的套接字关闭时，相关的 CONNECT 转发也会结束。

**HTTP 错误。** HTTP 413：客户端必须把 Cookie 大小上限减半，下限 1024，再拆分上行。HTTP 405：该传输方式不支持 GET。收到 HTTP/2 `GOAWAY ENHANCE_YOUR_CALM` 的客户端必须在同一会话上退避，可以在下一条已经携带 mux 的 GET 上发送 CmdTune event 1。节点可以降低该传输方式的 `header_budget` / `inflight` / `pad_max`，并在该 GET 响应体中回显 CmdTune event 0。

**空闲 GET 请求和响应等待时间。** 空闲上行：客户端必须至少等待 `keepalive_ms / 2`，且不少于 1 秒。已经携带 mux Data、Open、Dgram 或 Leave 的 GET 不算空闲。节点必须对空闲 Pad 立即返回，不等 mux。带有 mux Data、Open 或 Dgram 的 GET，节点的等待时间不得超过 1 秒。尚未成为 Puller、正在排队的 HTTP/2 GET，必须在当前配置规定的非 Puller 等待时间内结束排队。上行已含 CmdData 时，节点可以在下行 Data 入队后立即返回。该上行有 ≥ 2 KiB CmdData 时，节点不得再等待更多 mux 帧。响应体的大小上限由 Status 中的 `get_down` 指定（默认 256 KiB，上限 1 MiB）。

GET 响应体包含一条 AEAD 记录，长度由 Content-Length 指定。通过 HTTP/1.1 回源时，每条连接一次只能传输一个响应体。如果独占读取方（Puller）等待数据累积到 1 MiB，后续请求的 Cookie 中携带的内层 TCP 确认也会延迟。

*实测示例。Yandex cdn-get，2026-11-03，客户端 1.0.43，节点 1.0.45，源站 loft.iqos.help:444。* 等待 15 ms 以填满响应时，负载下的延迟从 139 ms 升至 272 ms，下载速度从 11 Mbit/s 降至 8.7 Mbit/s。读取 mux 队列中的全部数据后再等待 3 ms，测得速率为 12.11 / 65.80 Mbit/s，ping 延迟为 97 ms，负载下的延迟为 157 / 262 ms。节点采用后一种方式，处理空闲填充请求时无需等待第一个 mux 帧。

HTTP/2 断开但没有 Leave，会话不结束。进程退出前，客户端必须再发一个 GET，上行批次含 CmdLeave。随后，节点关闭 mux 会话，删除 GET 会话标识，断开覆盖网络对端的连接，并释放租约。`lease_hold` 仍为 `ok_resumed` 保留覆盖网络 IP。*说明。* 参考实现通过 Detach 断开对端连接，通过 Release 释放租约。

### 3.5 HTTP/2 CONNECT (`h2`)

ALPN `h2`。CONNECT 到节点本地路径（默认 `/api/v1/tunnel`）。响应 200，随后消息为 `u32be length || bytes`：认证、AEAD(Status)、AEAD(mux 批次)。

### 3.6 QUIC mux (`quic`)

使用客户端发起的第一条双向流，消息的长度前缀格式与 `h2` 相同。ALPN 必须为 `h3`。若该 UDP 端口还启用了 HTTP/3 CONNECT，节点按第一条流的第一个字节区分：0 为本 mux（4 字节长度，至多 1 MiB），1 为 HTTP/3 HEADERS 帧。节点在确定协议类型前就会发送 HTTP/3 SETTINGS。mux 客户端忽略该流。

### 3.7 HTTP/3 CONNECT (`h3`)

ALPN `h3`。CONNECT 请求的路径格式与 `h2` 相同。

### 3.8 TLS 路径完整性检测

Canary 用于检测 TLS 路径的完整性。成员发送与浏览器格式相同的 ClientHello，使 CDN、反向代理与 TLS 中间盒观察到普通 HTTPS。如果中间设备改写握手消息，节点会拒绝建立会话。能够重组记录的观察者仍可读取 SNI。

Status 可以置 `canary_flags`：bit 0 为带填充的 ClientHello，bit 1 为 ClientHello 拆成两条 TLS 记录（节点拼接）。`canary_pad` 为额外填充，0–2048 字节。

### 3.9 通过 CONNECT 转发 TCP (`connect`)

GET mux 是请求/响应上的流协议。节点可以在 `fronts` 列出 `connect` 时于 Status 置能力 `connect`（默认关闭）。GET 或 WebSocket 握手（租约、覆盖网络 IP）之后，客户端可以用 HTTP/2 `CONNECT` `:authority` `host:port` 打开 TCP，而不用 mux `CmdOpen`。CONNECT 与 GET 共用当前的 HTTP/2 连接池（可选 `h2_max_age_ms`）。该 CONNECT 必须携带与 GET 握手相同的 0x02 Cookie（`Cookie: session=` base64url）。验证失败时，节点返回 HTTP 404。验证成功后，节点连接目标地址并双向转发数据。它必须拒绝 loopback、link-local（含 `169.254.169.254`）、multicast、unspecified 与 `localhost`。覆盖网络成员 IP、UDP 与 ICMP 仍通过 mux 传输。未启用 `connect` 时，所有 TCP 连接都由 mux 处理。此时节点必须对 HTTP CONNECT 请求返回 404。

### 3.10 L3 (`l3`)

节点可以在 `fronts` 列出 `l3` 时于 Status 置能力 `l3`（默认关闭）。外层传输与 `h2` 一样使用 HTTP/2 CONNECT（§3.5）：ALPN `h2`，CONNECT 到节点本地路径（默认 `/api/v1/tunnel`），`:protocol` `loft`。认证与 AEAD(Status) 仍是带长度前缀的同一套报文。Status 之后，AEAD 记录中的明文改用以下格式。

```
u8    type
bytes payload
```

类型 `0x00` 为一份 IPv4 或 IPv6 数据报（由载荷首字节的高四位确定 IP 版本）。类型 `0x01` 包含一组数据报，每项的格式为 `u16be n || 数据报`（n 为数据报长度）。发送方宜将多个数据报合并到一条 AEAD 记录中，最多 16 KiB 或 2 ms，以免对每个 MSS 大小的分段都调用一次 Seal。ICMP 与 TCP SYN、FIN、RST 宜立即发送。接收方必须同时接受 `0x00` 与 `0x01`。接收方忽略未知类型。

*1.0.72 版本支持此实验性扩展。该扩展不属于 loft/1.0 协议规范。* `l3_shape` 使用实验能力位 48（§13.1）。客户端可以在 Hello 中设置该位。支持此功能的节点必须仅在 Hello 中已设置该位时，才在 Status 中返回该位。双方均设置该位后，任一方都可以发送 `0x02` 类型的消息，格式为 `{u16be n || datagram}... || u16be 0 || padding`。接收方依次读取数据报，遇到长度为零的字段后跳过剩余字节。如果没有数据报，消息就只含填充数据。

启用 `l3_shape` 后，发送方最多暂存每条 TCP 流的 SYN 和前四个数据段 12 毫秒，将它们合并到 `0x02` 消息中，并将消息长度向上补齐到 2 的整数次幂，最小为 512 字节，最大为 16 KiB。收到对端某条流的首个数据段后，接收方立即回复一条仅含 1–4 KiB 填充数据的 `0x02` 消息。此实验旨在降低隧道内 TLS 握手过程中数据包大小和往返时延特征的可辨识度。

节点根据目标地址转发数据报。覆盖网络网关负责响应 ICMP 回显请求。如果目标是具有 `l3` 会话的其他成员，节点就将数据报交给该成员。如果目标地址在覆盖网络的 CIDR 范围以外，则由节点向外转发。使用这种格式时，客户端必须在 Hello 中设置 `l3` 能力位。如果没有设置该位且已启用 `h2`，CONNECT 仍使用 mux。关闭 CONNECT 流即结束该传输方式。与其他传输方式一样，覆盖网络 IP 地址由 `instance_id` 和 `lease_hold` 决定。带同一 `instance_id` 的新 CONNECT 可以保留 NAT 流：节点根据覆盖网络 IP 地址查找当前 L3 会话并转发响应。此模式不支持 mux 的 Hold 机制。SOCKS、TUN 和系统路由仍由客户端在本地管理。

---

## 4. 认证与会话密钥

成员密钥为 `lt_` 加 48 个十六进制字符（24 字节）。节点保存整个字符串的 SHA-256 哈希值。部署时可以配置所有成员共用一个令牌。

### 4.1 不依赖客户端时钟的认证

认证不使用客户端时钟。时钟不准的主机仍可加入。

```
0x02 || nonce[16] || eph_c[32] || HMAC-SHA256(key, "lft-a2" || nonce || eph_c)[0:16] || Hello
```

`eph_c` 为客户端的临时 X25519 公钥。新的 nonce 表示新的握手。节点按本地时钟缓存 `nonce||eph_c` 组合 10 分钟。在此期间，节点将使用同一组合的请求视为幂等重试（GET Cookie）。如果 nonce 相同但 `eph_c` 不同，节点会拒绝请求。

### 4.2 恢复会话

GET 可以在本机出口变更后保留会话，无需重新发送 `0x02`（§3.4）。`ws`、`h2`、`quic` 或 `h3` 的网络路径发生变化、GET 连接池切换失败或进程重启时，客户端会发送新的 `0x02`，使用新的临时密钥并保留 Hello 中原有的 `instance_id`。Hold 根据已认证的成员和实例标识恢复挂起的 mux 会话。切换到副本时，客户端向新节点发送 `0x02`。覆盖网络 IP 地址由 `lease_hold` 和实例标识决定。GET 握手完成后，Status 的 `ticket` 字段即为该 GET 会话的标识符。字段为空表示节点不支持 Attach（§4.4）。

### 4.3 会话密钥

```
ss = X25519(sk_c, eph_n)
HKDF-SHA256(ikm=ss, salt=nonce, info="loft-v1", L=32)
```

节点第一条消息为 `eph_n[32] || Seal(Status)`。后续 mux 消息仅包含 Seal 的输出。`eph_n` 为节点本次握手的临时 X25519 公钥。HMAC 覆盖 `eph_c`，因此仅凭泄露的 Cookie 无法建立会话。派生 AEAD 密钥还需要只保存在客户端的 `sk_c`。

握手的 Seal(Status) 始终是 `nonce[12] || ChaCha20-Poly1305(key, nonce, plaintext, aad)`（[RFC 8439](https://www.rfc-editor.org/rfc/rfc8439)）。对 ChaCha20-Poly1305、AES-256-GCM、AEGIS-128L 与 HiAE，每个会话密钥使用的 nonce 都必须唯一。其后的记录不得复用已经与该密钥、该算法用过的 nonce。clear 记录不带 nonce，也不带标签。GET 使用 AAD = 会话标识；后续加入会话的传输方式（§4.4）以及 `ws`/`h2`/`quic`/`h3`/`l3` 上的 `0x02` 使用空 AAD。Attach 共用会话密钥。clear 忽略 AAD。

*说明。* 参考实现采用 32 位随机前缀和 64 位计数器。挂起的 GET 会话恢复时会沿用原来的计数器。握手的 Seal 取该计数器的一个值。其后该密钥上的 AES-256-GCM、AEGIS-128L 与 HiAE 记录接着计数。接收方接受任何唯一 nonce，不要求这种布局。

Status 之后使用的数据加密算法由 Hello 和 Status 中的单字节字段指定（§5.1、§5.2）。省略该字段时使用 ChaCha20-Poly1305。`0` 表示没有内部 AEAD，数据仅由外层 TLS 保护。`1` 是 ChaCha20-Poly1305，与没有该字节相同。`2` 是 AES-256-GCM：32 字节 HKDF 密钥、12 字节 nonce、16 字节标签，成帧与 ChaCha 相同，为 `nonce[12] || ciphertext`（[RFC 5116](https://www.rfc-editor.org/rfc/rfc5116)）。`3` 是 AEGIS-128L（[RFC 10032](https://www.rfc-editor.org/rfc/rfc10032)）：16 字节数据密钥 `HKDF-SHA256(ikm=session, salt 空, info="loft-v1-aegis128l", L=16)`、16 字节标签，loft 记录仍为 `nonce[12] || ciphertext || tag[16]`。AEGIS-128L Init 使用 16 字节 nonce：四个零字节后接 loft 的 12 字节 nonce。`5` 是 HiAE（[draft-pham-cfrg-hiae-06](https://datatracker.ietf.org/doc/draft-pham-cfrg-hiae/)）：32 字节 HKDF 密钥、16 字节标签，同一 loft 记录。HiAE Init 使用与 AEGIS-128L 相同的 16 字节 nonce 填充。`4`、`7`、`8` 保留。在本规范分配它们之前，这些值视为未知标识符。`6` 与 `9`–`255` 未分配。每个会话密钥只对应一种数据加密算法。

客户端在 Hello 中请求使用某种算法。节点在 Status 中确认一个算法标识符，或省略该字节。双方始终可以使用 ChaCha20-Poly1305，且无法禁用该算法。如果标识符未知、节点策略不允许该算法或双方因其他原因未达成一致，会话仍会建立并使用 ChaCha20-Poly1305。传输方式 `get` 不得确认 `0`、`2`、`3` 或 `5`：CDN 可以终止 TLS，因此需要内层 AEAD 保护 mux 帧的内容。传输方式 `ws`、`h2`、`quic`、`h3`、`l3` 可以在客户端请求了该标识且节点策略列出它时确认 `0`、`2`、`3` 或 `5`。`connect` 直接转发数据，不单独协商加密算法。选定 `0` 的会话不得再接入传输方式 `get`（§4.4）。AES-256-GCM、AEGIS-128L 与 HiAE 可以接入 `get`：CDN 看到的仍是密文。旧版实现会省略该字节，继续使用 ChaCha20-Poly1305。双方都省略该字节时可以互通。这个选择不改变协议版本 `0x0100`。

*说明。* 节点策略和客户端请求的配置方法见 [guide_zh.md](guide_zh.md)。文件名和标志不是交换格式的一部分。

### 4.4 Attach（`0x04`）

会话由 GET `0x02` 建立。后续传输方式用标签 `0x04` 加入该会话。不得再发第二个 `0x02`。

```
0x04 || u8 sid_len || sid || nonce[16] || u8 front_len || front || HMAC-SHA256(session_key, "lft-a4" || sid || nonce || front)[0:16]
```

`sid` 为 Status `ticket`（GET 会话标识符，24 个十六进制字符）。`front` 为 `ws`、`h2`、`quic` 或 `h3`。HMAC 使用 §4.3 的会话 AEAD 密钥，不是成员令牌。`l3` 与 `connect` 不得通过 Attach 加入会话。

节点按 `sid` 查找 GET 会话、校验 HMAC，并拒绝该会话上已用过的 nonce（10 分钟缓存，节点时钟）。成功：一条带长度前缀的 AEAD 明文，内含 mux `CmdFront` 及该传输方式名（空 AAD）。失败：关闭该传输方式（GET 上为 HTTP 404）。

会话保留 GET 以发送保活消息和 Leave 命令，并在其他传输方式不可用时接管数据传输。任一时刻只有一种传输方式承载主要的 mux 流量（`CmdFront`）。附加连接断开后，主要流量切回 GET，沿用原有密钥、mux 会话和序号，无需重新发送 `0x02`。GET 上行 `CmdFront` 的值为 `get` 时，节点会断开附加连接。

旧客户端忽略非空 `ticket`。旧节点 `ticket` 为空；客户端不得发 `0x04`。没有可加入的 GET 会话时，`ws`/`h2`/`quic`/`h3` 上的 `0x02` 握手仍然有效。

Attach 只发生在持有该 GET 会话的节点上。

数据加密算法为 ChaCha20-Poly1305、AES-256-GCM、AEGIS-128L 或 HiAE 时，AEAD 保护 mux 帧，TLS 保护到 TLS 终止端的连接。在 `get` 上终止 TLS 的 CDN 看到的是 mux 密文。数据加密算法为 clear 的会话不得接入 `get`。使用 AES-256-GCM、AEGIS-128L 或 HiAE 时，即使接入 `get`，数据也仍以密文传输。

---

## 5. Hello 与 Status

Hello 接在认证块之后。节点第一条消息为 `eph_n[32] || Seal(Status)`。Status 为 AEAD 明文。Hello 与 Status 都不是 mux 命令。

### 5.1 Hello

```
u8    version          (= 1)
u8    member_id_len || member_id
u8    instance_id_len || instance_id
u16be proto_min
u16be proto_max
u64be caps
u8    program_len || program
u8    software_len || software
u8    inner            可选。仅当客户端请求时有一个字节
u8    pin_len || controller_pin   可选，位于 inner 之后
u8    cc || u32be cc_up || u32be cc_down   可选，位于 controller_pin 之后
```

`instance_id` 在客户端持久保存。空则节点在 Status 中返回新生成的标识符，客户端必须将其保存。字符串 ≤ 64 字节。协议版本为 `major<<8|minor`（`0x0100` = 1.0）。能力 `relay` 标记中继干线。能力 `p2p` 标记将宣告监听端口的客户端。

没有 proto/caps 的旧块仍可解码。尾部未知字节必须忽略。`software` 之后若还剩一个字节，该字节指定客户端请求的数据加密算法（§4.3）：`0` 为 clear，`2` 为 AES-256-GCM，`3` 为 AEGIS-128L，`5` 为 HiAE。`4`、`7`、`8` 保留。省略该字节不等于将其设为 `0`。`controller_pin` 是客户端当前信任的控制器公钥 SHA-256 的前 8 字节（§10.4）；如果客户端发送该字段但没有指定加密算法，则将 `inner` 写为 `1`。节点仅用它统计密钥轮换期间已切换到新密钥的设备，它不授予任何权限。`cc` 是拥塞控制请求（§5.4）；发送它的客户端先写 `inner` 和 `pin_len`（未固定密钥时为 0）。再往后的字节必须忽略。旧解码器忽略该请求，继续使用 ChaCha20-Poly1305。

### 5.2 Status

下表按发送顺序列出各字段。旧版客户端会忽略消息末尾无法识别的字段。

| 字段 | 编码 |
|------|------|
| code | u16be |
| lease_sec | u32be |
| mtu | u16be |
| vlan | u16be |
| keepalive_ms, idle_ms, reconnect_min_ms, reconnect_max_ms | 各 u32be |
| reconnect_fast_n | u16be |
| ip, gateway, instance_id | u8 len \|\| bytes |
| reconnect_fast_for_ms | u32be |
| selected proto, min, max | 各 u16be |
| caps | u64be |
| program, software | u8 len \|\| bytes |
| ticket | u16be len \|\| bytes |
| decoy | u8 n，然后 n × (u8 len \|\| bytes) |
| mask_pub | u8 len \|\| bytes（0 或 32） |
| replicas | u8 n，然后 n × (u8 len \|\| bytes) |
| canary_flags | u8 |
| canary_pad | u16be |
| roster | u16be len \|\| bytes |
| lists_serial | u64be |
| lists_hash | u8 len \|\| bytes（0 或 32） |
| peers | u8（0 hub，1 mesh，2 vlan） |
| p2p | u8（1 = 节点允许） |
| peer hints | u8 n ≤ 16，然后 n × (ip, host, port u16be, vlan u16be) |
| dns | u8 n ≤ 8，然后 n × (u8 len \|\| bytes) — 客户端 TUN 接口使用的 DNS 服务器的 IPv4 或 IPv6 地址。列表为空时，客户端必须保留系统原有的 DNS 设置。 |
| ip6, gateway6 | 可选尾部：各 u8 len \|\| bytes。二者皆空时整段省略（仅 IPv4）。不读它们的解码器必须忽略尾部字节。 |
| header_budget, inflight | ip6/gateway6 之后可选：u16be 编码后的 GET Cookie 大小上限，u8 inflight。任一非零即出现（IPv4 时 ip6/gateway6 为空串）。握手时的值限定当前 GET 配置（§3.4）的上限。后续调整以最近一次 CmdTune 为准。0 表示使用默认值。inflight 1–96（`tight` 1–16）。 |
| h2_conns, uplink_enc | inflight 之后可选：u8 HTTP/2 连接数（1–4；0 = 客户端保持一条），u8 上行编码（0 base64url，1 Cookie Z85）。任一非零即出现。 |
| gap_hold_ms | uplink_enc 之后可选：u32be。连接中断且未收到 Leave 时，节点保留 mux 流的时长。0 = 客户端默认（8 s）。 |
| routes | gap_hold_ms 之后可选：u8 n ≤ 16，然后 n × (dst, via)，各为 u8 len \|\| bytes。受管 CIDR：可通过成员访问的实验室局域网（`via` 为该成员的覆盖网络 IP，由 `ip route` VIA / `member ID` / `tag NAME` 解析）。节点将 Open `host:port` 请求转发给该成员。客户端不得安装 `via` 为自己覆盖网络 IP 的路由。 |
| policy | routes 之后可选：紧凑 ACL，使客户端能在直接 P2P 上执行同一套 Allow。`u8 n_own_tags` 然后标签；`u8 acl_default`（0 peers/accept，1 drop）；`u8 n_rules` 然后规则；`u8 n_peers` 然后覆盖网络 IP 与标签。空则省略。读取到该字段时，解码器必须设置 Present 标志。 |
| session_ttl_ms | policy 之后可选：u32be 活动会话的最长持续时间。0 表示不限制。有别于 `lease_sec`（断开后的 IP 保留）。有本字段而无 policy 时，编码器先写空 policy。 |
| rate_bps | session_ttl_ms 之后可选：u32be 本会话双向批量 `CmdData`/`CmdDgram` 速率上限，单位为字节/秒。0 表示不限速。控制帧和小帧（Open、Ping、ACK ≤ 4 KiB、DNS/ICMP Dgram ≤ 512 B）不受限速影响。限速由节点执行。有本字段而无 `session_ttl_ms` 时，编码器先写 ttl 0。 |
| fronts | rate_bps 之后可选：u8 n ≤ 8，然后 n ×（name、path、url），各为 u8 len \|\| bytes。本节点接受的 mux 传输方式（`get` `ws` `h2` `h3` `quic`）。空 url 为完成 `0x02` 的传输方式的 host:port。`quic` 路径为空。列表为空时，客户端保留 URI 中的设置或使用默认值。有本字段而无 `rate_bps` 时，编码器先写 rate 0。收到表示成功的 Status 后，以节点返回的传输方式列表为准。客户端应将列表保存到连接配置中。 |
| edge | fronts 之后可选：u8，GET 配置（§3.4）。`0` 为 plain，`inner` 也不存在时省略。`1` 为 tight。出现 `inner` 时，即使该字节为 `0` 也必须写出，并写出 `fronts`（n 可以为 0），以免下一字节被读成 `edge`。 |
| inner | edge 之后可选：u8，收到 Status 后对后续记录使用的加密算法。仅当 Hello 请求过、策略允许该标识、且完成 `0x02` 的传输方式不是 `get` 时，节点才写它。`0` 无内部 AEAD。`1` 为 ChaCha20-Poly1305，与省略该字节相同；节点可以不写 `1`。`2` 为 AES-256-GCM。`3` 为 AEGIS-128L。`5` 为 HiAE。`4`、`7`、`8` 保留。如果该字节缺失、标识符未知或请求被拒绝，会话仍会使用 ChaCha20-Poly1305 建立。握手时，Status 消息始终使用 ChaCha20-Poly1305 加密。 |
| key_roll | inner 之后可选：u16be len \|\| bytes，控制器签名密钥更换期间的 KeyRoll（§10.4）。出现该字段而未协商数据加密算法时，`inner` 为 `1`（ChaCha20-Poly1305），即默认算法。 |
| cc, cc_up, cc_down | key_roll 之后可选：u8、u32be、u32be。双方使用的拥塞控制（§5.4），以及 `2` 时的两个速率（kbit/s）。当 `cc` 不为 `0` 或后面跟 `get_down` 时出现；此时若无 `key_roll`，则以长度 0 写出。 |
| get_down | cc 之后可选：u32be，GET 响应体上限，字节。0 或省略：256 KiB。下限 16 KiB，上限 1 MiB。出现时先写 `inner`（未协商则为 1）、空 `key_roll` 与 `cc` 0。 |
| pad_max | get_down 之后可选：u8，空闲填充 GET 请求的并发上限。0 或省略：8。1–16，不超过 inflight。客户端不得超过该值，可以发送更少的请求。出现时先写 `get_down`（0 = 256 KiB）。CmdTune 第 6 字节为当前上限：不得高于此值，可以下调。 |

双方选择共同支持的最高协议版本。如果版本范围没有交集，节点返回状态码 `protocol`（0x0203），无 mux。

### 5.3 能力位

| 位 | 名称 | 含义 |
|----|------|------|
| 0 | multi | 多个实例共用同一密钥 |
| 1 | resume | `ok_resumed` 与租约保留 |
| 2 | sticky_ip | 为指定密钥保留的覆盖网络 IP 地址 |
| 3 | vlan | 与密钥关联的 VLAN |
| 4 | rules | 交换 ACL |
| 5 | get | GET 传输方式 |
| 6 | ws | WebSocket 传输方式 |
| 7 | status | 带码的 Hello/Status |
| 8 | timers | Status 中的 keepalive / idle / reconnect |
| 9 | hello_caps | 本能力块 |
| 10 | reset | CmdReset |
| 11 | quic | QUIC mux 传输方式 |
| 12 | dgram | CmdDgram |
| 13 | clockless | 不依赖客户端时钟的认证 |
| 14 | ticket | Status `ticket` 为 GET sid；`0x04` attach（§4.4） |
| 15 | decoy | Status 列出源站 |
| 16 | h2 | HTTP/2 CONNECT |
| 17 | h3 | HTTP/3 CONNECT |
| 18 | mask | 与源站证书参数一致的证书 |
| 19 | relay | 本会话为中继干线 |
| 20 | roster | Status 可以携带经签名的端点列表 |
| 21 | lists | Status 可以宣告列表序号/散列 |
| 22 | p2p | mesh 时的对等覆盖网络 |
| 23 | dns | Status 可以携带 DNS 服务器；gateway:53 为解析器 |
| 24 | connect | HTTP/2 CONNECT 拼接：TCP Open 不经内部 mux |
| 25 | resin | CmdReport 与 resin/draft GET 上行 |
| 26 | hold | 连接短暂中断时保留 mux 流。同一成员用 `0x02` 和原有的 `instance_id` 恢复会话 |
| 27 | quic_mark | 配置了伪装站点的节点使用 quic 时，Initial 数据包 必须携带 loft 标记（§11.3） |
| 28 | h3_mark | 配置了伪装站点的节点使用 h3 时，Initial 数据包 必须携带 loft 标记（§11.3） |
| 29 | l3 | HTTP/2 CONNECT 承载 IP 数据报（无 mux） |
| 30 | lists_inline | 节点在会话内用 Lists 命令下发地址列表（§6、§10.3） |
| 31 | multi_vlan | 一个端口分配多个网段地址 |

双方均声明 `multi_vlan` 时，Status 可在主 IPv4 前缀长度后附加 `VL`（ASCII）、`u8 flags`、`u16be count`。每个附加地址占 11 字节（`u16be VLAN, u8 prefix, IPv4 地址, IPv4 网关`）。网关全零表示无网关。flags 的位 0 表示主地址也带标签，其余位保留。节点按目的网段选择源地址。mux 内部目标 `loft.udp:0` 携带完整且未分片的 IPv4 UDP 包，仅在本地处理。带标签的端口通过节点转发流量。

节点禁用某种传输方式时必须清除对应的能力位。客户端不使用某种传输方式时也必须清除该位。SOCKS、TUN、CDN 厂商、操作系统、git 与源站主机名不是能力。本版本尚未为第 32–63 位分配标准名称（§13.1）。

版本协商：`max(intersection(client.min..client.max, node.min..node.max))`。Status 中的 caps 为节点声明的能力集合。客户端决定使用其中哪些。

### 5.4 拥塞控制

拥塞控制决定发送方如何在丢包时调整发送速率。双方各自控制发包时间，不改变数据内容。此设置仅适用于 QUIC。TCP 连接仍使用操作系统内核的拥塞控制算法。模式 `0` 表示 QUIC 实现的默认算法，`1` 表示 BBR，`2` 表示固定速率。标识符 `3`–`255` 尚未分配。收到未知标识符时，节点返回 `0`。

客户端在 Hello 中请求拥塞控制模式。模式 `2` 下，`cc_up` 和 `cc_down` 分别表示期望的发送速率和支持的接收速率，单位为 kbit/s。其他模式下两者均为 0。节点在 Status 中返回双方采用的模式。如果客户端请求 `0`、节点策略不允许所请求的模式、传输方式为 `get` 或会话未使用 QUIC，节点必须返回 `0`。`quic`、`h3` 和基于 HTTP/3 的 `l3` 使用 QUIC。基于 TCP 的传输方式和经中继干线转发的会话不使用 QUIC。在模式 `2` 下，节点可以将任一方向的速率降低到自身上限，但不得提高速率。速率为 `0` 的方向仍使用模式 `0`。如果客户端请求固定速率却未指定具体值，节点可以返回 `1`。

收到 Status 后，如果选择了模式 `1`，双方应使用 BBR 调节各自在 QUIC 连接上的发送速率。在模式 `2` 下，节点按 `cc_down` 发送，客户端按 `cc_up` 发送。双方都不会因丢包而降低速率，流量控制仍然有效。为补偿观测到的丢包，发送方可以在设定速率的基础上最多提高 25%。双方默认使用 QUIC 实现的默认算法。如果网络会根据异常发包间隔识别流量，客户端可以保留默认设置（§11.7）。

---

## 6. 多路复用

Status 之后，每条 AEAD 记录的明文由连续排列的帧组成。

```
u16be payload_length   0..16384
u8    cmd
u32be stream_id
bytes payload
```

客户端流标识为奇数，从 1 起。节点发起的流使用偶数标识符，从 2 起。正在使用的流标识符不得复用。Close 或 Reset 之后可以复用。

| cmd | 名称 | 载荷 |
|-----|------|------|
| 1 | Open | 目标 |
| 2 | Data | 字节 |
| 3 | Close | 空 |
| 4 | Ping | 8 字节，原样回显 |
| 5 | Pong | Ping 中的原始 8 字节 |
| 6 | Pad | 忽略 |
| 7 | Reset | u16be 码 |
| 8 | Dgram | Open 目标前缀再加 UDP 载荷 |
| 9 | Leave | 空；stream_id 必须为 0 |
| 10 | Tune | 4 字节：`u8 event \|\| u8 inflight \|\| u16be header_budget`，可选第 5 字节 `h2_conns`，可选第 6 字节 `pad_max`。客户端 event ≠ 0 为一次传输方式中断（1 `ENHANCE_YOUR_CALM`，2 HTTP 413，3 HTTP 404，4 连接复位，5 HTTP 429，6 其他 GOAWAY），在下一条已经携带 mux 的 GET 上发送一次。节点 event 0 更新 GET 当前的参数 `header_budget` / `inflight` / `h2_conns` / `pad_max`（字段为 0 = 保持不变）。写 `pad_max` 时若无 `h2_conns` 则先写 0。仅当这些值变化时节点才回复。stream_id 必须为 0。 |
| 11 | Report | `u64be applied`（节点连续收到的 GET 请求中的最大序号）。stream_id 必须为 0。旧客户端忽略未知 mux 命令。 |
| 12 | Front | 传输方式名（`get`、`ws`、`h2`、`quic`、`h3`）。stream_id 必须为 0。客户端选择已加入会话的传输方式来承载主要的 mux 流量，节点确认该选择。`get` 表示将主要流量切回 GET。 |
| 13 | Lists | stream_id 必须为 0。客户端发：`u64be have \|\| u32be offset`——客户端已有列表的 serial（没有则 0）和要从哪个偏移开始应答。节点发：`u64be serial \|\| u32be total \|\| u32be offset \|\| bytes`——该成员已签名列表体（§10.3）的一段，`total` 为整个列表体的长度。`total` 为 0 表示节点没有比 `have` 更新的列表。仅在 `lists_inline` 位（§5.3）下使用。 |

**Resin 与 draft。** mux 帧为 resin 或 draft。

- **Resin** 包括 Open、Data、Ping、Pong、Leave、Tune、Report、Front、客户端发的 Lists、Close、Reset，以及发往端口 53 的 Dgram。发生临时错误时，客户端必须保留未确认的 resin 帧并使用原 GET 序号重传。Data 中的字节已经由 mux 从应用接收。
- **Draft** 包括 Pad、节点发的 Lists 和其他 Dgram。缺少 Lists 某一段的客户端从第一个缺失字节的偏移重新请求。

一次 mux Pull 最多产生三个 GET 序号。控制帧先发，其次是 Data 和普通数据报，最后是 Close/Reset。Close 不得与同一流的 Data 共享 Cookie。Report 只确认上行数据。若响应丢失，客户端必须用原 GET 序号重试并携带未确认的 resin 帧。若没有这些帧，则发送 Pad。节点对每个序号必须只处理一次，并在重试时返回缓存的响应。若响应已过期，节点必须返回错误，以免流中缺失字节。

如果多个并发 GET 请求首次发送时都返回 HTTP 404，客户端将其视为 CDN 或反向代理的临时故障。客户端必须使用原序号重试，不得终止会话。如果同一 GET 序号的三次**重试**都返回 HTTP 404，说明源站已丢失该 sid。客户端必须清除该 sid，不得继续重试。对于仍在使用的 stream_id，必须忽略重复的 Open。

Open 目标：`u16be host_len || host || u16be port`。Dgram 载荷为该前缀加数据报。

Leave 结束 mux 会话。stream_id 为 0。载荷为空。节点必须关闭 mux 会话、断开覆盖网络对端的连接，并释放租约。该对端不再在线。`lease_hold` 仍为同一 `instance_id` 保留 IP。同一批次中 Leave 之后的帧可以忽略。尚未处理 Leave 的实现必须忽略该命令（未知 mux 命令必须忽略，且不得复位会话，§13.2）。*实现说明。* 参考实现调用 Detach 断开对端连接，调用 Release 释放租约，并清除标志 `Online`。CmdClose 结束一条流；它不结束会话。

实现必须将帧分批发送（每份 AEAD 明文约 1–16 KiB）。缓冲区已满时不得丢弃 Data，需通过背压机制限制发送。每流接收缓冲至少 64 KiB、至多 256 KiB。如果 Open 请求无法完成，则返回 Reset `stream_refused`（0x0501）。Ping 间隔为 `keepalive_ms`。空闲超时为 `idle_ms`。在 `get` 上，Pad 使 AEAD 前明文约 400–600 字节。

长度前缀包装（`h2`、`quic`、`h3`、`ctl`）：`u32be length || payload`，至多 1 MiB。AEAD 内的 mux 载荷仍 ≤ 16384。

---

## 7. 成员、实例与定时器

密钥用于标识成员。客户端为每个实例生成标识符并保存在本地。如果该字段为空，节点会生成标识符并在 Status 中返回，由客户端保存。

同一实例重连得到 `ok_resumed` 与同一覆盖网络 IP。`multi` 关闭时第二个实例得到 `auth_already_online`。`multi` 开启时，后续实例得到池地址，直至 `multi_limit`（默认 8），然后 `auth_limit`。与密钥绑定的固定 IP 地址分配给第一个实例。

断开连接后，节点会为同一实例保留 IP 地址，保留时间由 `lease_hold_ms` 指定（默认 45 秒）。收到 Leave 后，节点立即将对端标记为离线，仅保留 IP 地址。如果 GET 连接中断时未收到 Leave，节点仍将该会话标为在线，直到再次收到该会话的请求。

Hello 与 Status 都宣告 `hold` 时，连接意外中断（例如无线信号暂时中断或网络路径变更导致会话进入 Park 状态）时，在 `gap_hold_ms`（默认 8 s）内不得关闭 mux 流。保留同一 sid 并更换 GET 的 HTTP/2 连接不算中断。处于 Park 状态的客户端以新的 `0x02` 与同一 `instance_id` 重新连接。节点只为通过新一轮身份验证的原成员恢复挂起的 mux 会话。隧道内的 TCP 连接保持有效。`gap_hold_ms` 内无恢复会话，节点关闭 mux。Leave 仍立即关闭。

如果预先知道连接中断的时间，客户端可以暂停发送 draft 帧，同时继续发送 resin 帧。协议中没有专门表示这一暂停操作的字段。

默认：握手 10 s，空闲 120 s，keepalive 15 s，租约保留 45 s，断线后保留数据流 8 s，重连最小 200 ms、最大 8 s，8 s 内 5 次快速尝试，然后指数退避。

---

## 8. Status 码

可以添加新的名称，已分配的编号保持不变。

| 码 | 名称 | 含义 |
|----|------|------|
| 0x0000 | ok | 新租约 |
| 0x0001 | ok_resumed | 同一实例，同一 IP |
| 0x0101 | auth_bad_key | 未知密钥 |
| 0x0102 | auth_revoked | 密钥轮换或删除 |
| 0x0103 | auth_expired | 加入网络的授权已过期 |
| 0x0104 | auth_not_authorized | 成员停用 |
| 0x0105 | auth_limit | multi_limit |
| 0x0106 | auth_already_online | multi 关，另有实例 |
| 0x0107 | auth_instance | 实例标识符无效 |
| 0x0108 | auth_clock | 时间戳偏差（clockless 时不用） |
| 0x0201 | net_disabled | 网络关闭 |
| 0x0202 | net_unknown | 错误网络 |
| 0x0203 | protocol | 无共同版本 |
| 0x0204 | rate_limit | 握手过多 |
| 0x0205 | timeout | 握手或空闲 |
| 0x0206 | internal | 节点故障 |
| 0x0301 | ip_pool | 地址池耗尽 |
| 0x0302 | ip_conflict | 固定 IP 地址冲突 |
| 0x0303 | vlan_denied | VLAN 不允许 |
| 0x0401 | policy_drop | ACL 或中心节点隔离 |
| 0x0501 | stream_refused | Open 失败 |
| 0x0502 | stream_reset | 对端 Reset |

非 OK 的 Status 禁止 mux。GET 认证上的 HTTP 404 视为 `auth_bad_key`。表中没有的码在本修订中没有名称（§13.3）。

---

## 9. 覆盖网络

节点读取网络配置（CIDR、网关、成员、ACL）。Status 包含覆盖网络 IP 地址和 VLAN。对覆盖网络 CIDR 内地址的 Open 按 `peers` 转发：

| peers | 覆盖网络 Open |
|-------|-------------|
| hub | Reset `policy_drop`。发往互联网的 Open 处理方式不变。访问成员所连接的受管子网时，节点仍会转发 Open。 |
| mesh | 转发到目标成员的会话，在该成员上执行 Open `127.0.0.1:port`。 |
| vlan | 同 mesh，仅当两端共享 VLAN。 |

通过中心节点转发时，接收端客户端接受数据流并连接本地端口。

网络上的 `p2p` 对 mesh 与 vlan 默认开启。开启时，Status 携带最多 16 条对端信息（覆盖网络 IP、建立 TLS 连接时观察到的主机地址、监听端口、VLAN、32 字节 X25519 公钥）。带 Hello 能力 `p2p` 的客户端在 TCP 上监听，以 Open `loft.peer:<port>` 加该流上 32 字节 X25519 公钥宣告，并可以先连接 `host:port` 并执行下述加密握手。直连失败时，改由中心节点转发。该 TCP 连接上没有明文，也没有任何固定字节：

```
initiator → e_pub[32] || Seal(k1, head, aad = e_pub) || pad
            head = src_ipv4[4] || dest_port u16be || at u64be || proof[16] || cipher u8 || pad_len u8
responder → r_pub[32] || Seal(k2, cipher u8 || pad_len u8, aad = r_pub) || pad
each way  → Seal(k, len u16be) || Seal(k, data[len])        len ≤ 16384
```

`e` 与 `r` 是每个连接新生成的 X25519 密钥。线上 `e_pub` 与 `r_pub` 的最高位是随机的；X25519 忽略该位。`s` 是通过 `loft.peer` 宣告的成员 P2P 密钥。`ss` = X25519(s_发起方, s_应答方)，`es` = X25519(e, s_应答方)，`ee` = X25519(e, r)。`k1` = HKDF-SHA256(ikm = es, salt = e_pub, info = "loft p2p hello", L = 32)，`k2` = HKDF-SHA256(es, salt = e_pub || r_pub, info = "loft p2p reply", L = 32)。数据密钥为 HKDF-SHA256(ee || es || ss, salt = e_pub || r_pub, info = "loft p2p data", L = 64)：前 32 字节用于发起方 → 应答方，其余用于反方向。AEAD 为 ChaCha20-Poly1305。握手中的封装使用全零 nonce，因为每个这样的密钥只封装一次；数据的 nonce 为每个方向一个 96 位小端计数器，从 0 开始，每封装一次加一。`proof` = HMAC-SHA256(ss, "loft p2p proof" || e_pub || src_ipv4 || dest_port || at)[0:16]，`at` 为以秒为单位的 Unix 时间戳，`pad` 为 `pad_len` 个随机字节。头部中的 `cipher` 是发起方请求的数据加密算法，应答中的 `cipher` 是应答方选定的算法，id 与 Hello 的 `inner` 字节相同（§4.3）。本修订版对 P2P 只定义 `1`（ChaCha20-Poly1305），保留 id 同样不会被选中：应答方对任何请求都必须回答 `1`，且永远不选 `0`，因为直连时不使用 TLS；收到其他回答时发起方必须关闭连接。

应答方解密消息头，在对端信息中查找 `src_ipv4` 并用该成员的密钥校验 `proof`，要求 `at` 与自身时钟相差不超过 60 秒，并拒绝过去 120 秒内已接受过的 `e_pub`（清除最高位后比较）。任一检查失败都会导致套接字关闭，发起方随即改用中心节点转发。设置了 `p2p: false` 的客户端必须始终通过中心节点转发。经中继连接时，观察到的地址属于中继节点，因此直连尝试会失败，客户端转而通过中心节点转发。Status 携带 policy 时，发起方与应答方在连接本地端口前必须执行与中心节点转发时相同的 Allow 检查。没有 policy 的 Status（旧节点）跳过该检查。

每条对端记录的格式为 `u8 ip | ip | u8 host | host | u16be port | u16be vlan`，然后可选 `u8 32 | pub[32]`。解码器必须把随后不是 32 的字节视为下一字段（较旧的块，或尚未宣告公钥的对端）。

ACL 采用首条匹配规则的操作，即`accept` 或 `drop`。规则列表为空时仍应用 `peers`。分组字段：源、目的、源 VLAN、目的 VLAN、源标签、目的标签、到网关、已路由（目的匹配经成员的 `ip route`）。地址记号：`any`、`host <IP>`、CIDR、`tag NAME`（`group` 为同一记号）。`ip access-list overlay` 下的 `default deny` 保留到网关的流量，其余丢弃，除非有 permit 匹配。TCP Open 与覆盖网络 ICMP 走同一条 Allow 路径。`ip route DST` 下一跳为覆盖网络 IP、`member ID` 或 `tag NAME`（优先选择第一个在线成员，否则使用固定 IP 地址）。

覆盖网络 ICMP echo 为发往 `dst:1` 的 CmdDgram（IP 协议 ICMP），载荷为 IPv4 分组。节点响应发往网关地址的请求。对于覆盖网络内的其他地址，节点按 `peers` 处理。hub 模式丢弃成员间的请求，mesh 和 vlan 模式则将请求转发给目标成员。对覆盖网络 CIDR 外地址的 echo 由节点作为真实 ICMP echo 发出；应答以 CmdDgram `session-ip:1` 返回。客户端对本覆盖网络 IP 的 echo 在本地应答，不得为其他覆盖网络或互联网地址伪造应答。节点必须将会话覆盖网络 IP 视为分组源（Darwin utun 占位地址 `169.254.8.1` 被改写）。客户端可以在 echo-reply 上恢复该占位地址，使内核匹配 ping 套接字。

---

## 10. 控制器与中继

控制器管理成员密钥、地址租约、ACL 和用于签署端点列表的密钥。中继节点终止外层 TLS 连接，然后通过干线会话转发 HTTP 流量，使用 Open `hub:1` 或 `hub:2`。控制器负责 mux 帧的内层 AEAD 处理和 FinishAuth。中继节点既不解密覆盖网络帧，也不保存成员密钥。

只有在 Hello 中设置了 `relay` 能力位的客户端才可以通过 Open 访问 `hub:*` 或 `ctl:1`。成员不得置该位（它不是传输方式）。该位由中继节点设置。中继节点使用自己的密钥完成 `0x02` 认证。控制器为每个中继标识符单独签发密钥，与成员密钥分开保存。控制器必须同时确认中继密钥对应的标识符已列入中继列表，且 Hello 中已设置 `relay` 能力位，才允许建立干线连接。控制器不得将中继密钥用作成员密钥，也不得用成员密钥建立干线连接。干线不获得覆盖网络地址。能力 `hold` 与恢复会话 `0x02` 独立于该位。

*实现说明。* 普通客户端在 Hello 中省略该位。中继角色的 Go 节点经 ExtraCaps 置位，并从 `relay.key` 读取自己的密钥；控制器把中继密钥存在 `relays.keys`，其 SHA-256 写在 `node.conf` 的 `relay` 行上。见 [guide_zh.md](guide_zh.md)。控制器仍负责成员认证和覆盖网络 IP 地址分配。

```
client ──TLS──► relay ──trunk (mux hub:1|hub:2, ctl:1)──► controller
                     ▲
                     成员密钥从不存储在中继上
```

### 10.1 端点列表

以下正文使用 Ed25519 签名。

```
u64be serial
u8 n
repeat n:
  id                 (u8+bytes)
  url                (u16be+bytes)
  decoy              (u8+bytes)
  fronts             u8 k, k × (u8+bytes), k ≤ 16
  drain              u8
  weight             u8（0 表示 100）
  path               (u8+bytes)
  mask_pub           u8 len, 0..32 bytes
```

然后 `u8 pub_len || pub || u16be sig_len || sig`。使用 Ed25519 对正文签名。公钥 32 字节。签名 64 字节。

列表包含 `advertise`（标识为 `self`）以及正常发送心跳且未进入 drain 状态的中继节点。连续三次未收到心跳（默认间隔为 10 秒）或 `ctl` 流中断时，控制器会移除该中继节点并递增列表序列号。

认证后，客户端从 Status 的 `roster` 字段获取端点列表。认证前，客户端可发送`GET {roster_path}`（默认 `/static/v3/manifest.json`），JSON `{"v":1,"p":"<base64url>"}`，控制器密钥更换期间再加 `"r":"<base64url KeyRoll>"`（§10.4），`Cache-Control: public, max-age=60`。该请求可由 CDN 或具有有效证书的主机处理。如果目标 IP 配置了源站转发，缺少会话 HMAC 的请求会被转发到源站。文档不得包含成员令牌。客户端必须拒绝签名者与已固定的控制器公钥不符的端点列表。只有管理员明确启用相应选项后，客户端才会接受未知签名者的列表。该选项默认关闭。*说明。* 参考客户端使用 `controller_pub` 固定公钥，通过 `tofu` 启用此选项。见 [guide_zh.md](guide_zh.md)。

### 10.2 节点集群（`ctl:1`）

每条消息 `u32be length || u8 type || body`。

| type | 名称 | 体 |
|------|------|----|
| 1 | enrol_req | id, url, decoy, fronts |
| 2 | enrol_ok | 已签名的配置片段（slice） |
| 3 | enrol_no | u16be 码, reason |
| 4 | beat | load u8, conns u32be, program, uptime_s u32be |
| 5 | slice | 已签名的配置片段（slice） |
| 6 | drain | id, u8 |
| 7 | key_roll | KeyRoll（§10.4）；控制器密钥更换期间在 enrol_ok 之前发送 |
| 8 | state | 仅发给备用控制器：以命名文件表示的控制器状态（u8 n，然后 n × (u8 name_len \|\| name \|\| u32be len \|\| bytes)），在 enrol_ok 之后发送，任何变化时再次发送 |
| 9 | takeover | Takeover：发送方所知的最新控制器代次。中继在 `enrol_req` 之前首先发送；控制器在 `enrol_ok` 之前发送自己的 |

配置片段（slice，使用 Ed25519 对正文签名）：serial, id, url, decoy, fronts, drain, weight, beat_ms u32be, expires unix u64be，然后与端点列表相同的 pub 与 sig。`enrol_req` 的 id 必须等于干线所用密钥对应的中继 id，以免一个中继冒充另一个。中继必须用安装时获得的控制器公钥验证每个配置片段，并必须拒绝由其他任何密钥签名的配置片段。注册失败代码：1 未知 id，2 格式错误，3 重复，4 停用。*说明。* 中继名单、中继密钥，以及按中继覆盖 URL、decoy、fronts、weight 的配置名，见 [guide_zh.md](guide_zh.md)。

本协议不规定服务器部署和证书签发流程。

控制器可指定中继节点作为备用控制器。控制器必须仅通过使用该备用节点密钥认证的干线连接发送 `state`。*说明。* 同步的状态内容和备用控制器的接管流程取决于部署方式。本项目的配置方法见 [guide_zh.md](guide_zh.md)。

备用控制器与主控制器使用相同的密钥，无法仅凭签名区分两者。因此，每次切换时，新主控制器都会使用控制器密钥签署一条 Takeover 记录：`"lft-take" || u64be epoch || u64be at || u8 len || by || sig[64]`。`epoch` 比备用控制器已知的最新代次大一，`at` 为以秒为单位的 Unix 时间戳，`by` 为备用控制器的标识符。持有 Takeover 的控制器必须在 `enrol_ok` 之前以 `takeover` 消息发送它。中继必须保存所见过的最新有效 Takeover（由其固定信任的密钥签名），并必须在每个 ctl:1 流中把它作为第一条 `takeover` 消息发送。如果控制器收到有效的 Takeover 记录，且其中的 epoch 高于本地值，说明其他控制器已经接管。原控制器必须停止提供控制器服务。中继必须拒绝代次低于其所见最新代次的控制器。拥有多个控制器地址的中继应当定期向每个地址发送其 Takeover，这样即使没有中继重新连接，原控制器恢复运行后也能获知接管情况。

中继节点会向列表中的每个备用控制器报告自己能否连接主控制器。备用控制器据此判断是主控制器不可用，还是自身链路中断。报告为 `"lft-wit" || u8 id_len || id || u64be at || u8 sees || mac[16]`，其中 `at` 为以秒为单位的 Unix 时间戳，中继节点能连接主控制器时 `sees` 为 `1`，`mac` 为以中继密钥对其前全部内容计算的 HMAC-SHA256 的前 16 字节。

中继在 TLS 内把它作为 HTTP/1.1 `POST /api/v1/health` 的请求体，发送到备用控制器的公网地址，ClientHello 与成员一样用中继密钥标记（§3.1），因此备用控制器会直接处理该连接，无需转发给源站。中继应当复用同一条连接，约每 10 秒发送一次报告，发送间隔可有少量随机变化。备用控制器使用本地状态副本中对应中继的密钥验证报告。如果验证通过，且报告时间与本地时间相差不超过 30 秒，则返回 `204`，否则返回 `403`。报告不得在 TLS 连接之外传输。

### 10.3 地址列表

控制器可以发布命名地址列表。协议不规定列表名称的含义。客户端把名称映射到 `direct`、`via` 或 `drop`。主机匹配多个已映射列表时，先 drop，再 direct，再 via。未匹配任何列表的目标使用客户端默认规则（应该为 `via`）。

地址列表正文使用 Ed25519 签名，密钥与端点列表相同。如果无法使用已信任的控制器公钥验证签名，客户端必须拒绝该列表。如果 serial 小于本地保存的版本号，客户端也必须拒绝更新。地址列表决定哪些流量绕过隧道，且通常经 CDN 获取，因此需要执行上述检查。

```
u64be serial
u8 nsets
repeat:
  name               (u8+bytes)
  u16be n
  repeat n: u8 kind, u16be+bytes value
```

Kind 1 精确域名，2 后缀，3 CIDR。然后公钥与签名同端点列表。

Kind 4–6 是配置文件元数据，不参与主机名或 IP 地址匹配。4 `dir`：管理员给该集合的方向，`via`、`direct` 或 `drop`。5 `label`：集合的显示名（UTF-8）。6 `dns`：`direct` 集合中名称的本地解析器，IP 或 DoH URL。名称为空的集合是配置文件头：其中没有地址，kind 5 为配置文件名，kind 6 为 DNS 提示。接收方必须忽略未知 kind，且不得因此拒绝列表。把列表显示为管理员配置文件的客户端从 kind 4 取集合方向；没有 kind 4 的集合按上文自行映射。重叠时 drop、direct、via 的顺序不变。

Status 携带 `lists_serial` 与已签名块的 SHA-256。节点可以给不同成员下发不同列表（成员配置文件）；此时 Status 中的 `lists_serial` 与哈希值指该成员的列表，它们都用同一个控制器密钥签名。

节点声明了 `lists_inline` 时，如果节点公布的版本号较新或哈希值与本地不同，客户端就在会话内使用 Lists 命令（§6）请求列表体，且不应再获取 `lists_path`。节点分段返回数据。客户端收到全部 `total` 字节后，必须用 Status 中的哈希值核对 SHA-256 并验证签名，之后才替换自己的列表。偏移不是客户端所请求的、或 serial 不同的分段一律丢弃。没有 `lists_inline` 时，如果版本号更新或哈希值发生变化，客户端会发送 `GET {lists_path}`（默认 `/static/v3/lists.json`）。带 `lists_inline` 的节点可以不再通过 GET 提供列表；此时该路径和其他路径一样交给源站。

名称匹配不区分大小写。*说明。* 配置文件中域名后缀和 CIDR 的写法见 [guide_zh.md](guide_zh.md)。SOCKS 匹配主机名。TUN 匹配 IP（CIDR）。

### 10.4 控制器密钥更换

控制器可以更换签名密钥，无需为已固定旧密钥的客户端重新签发配置。旧密钥签署一份 KeyRoll：

```
"lft-roll" || serial u64be || not_after u64be（unix 秒）|| old_pub[32] || new_pub[32] || Ed25519(old_pub 的密钥, 之前的全部字节)[64]
```

此后控制器用新密钥签署端点列表、地址列表和配置片段，并在 `not_after` 之前发布 KeyRoll：Status 的 `key_roll`、端点列表 manifest 的 `"r"` 字段（base64url，无填充），以及 `enrol_ok` 之前的 ctl 消息 `key_roll`。客户端或中继只有在签名能用 `old_pub` 验证、`old_pub` 是它当前信任的控制器密钥、`not_after` 未过、且 `serial` 大于任何已应用的 KeyRoll 时，才必须接受它；随后必须改为信任 `new_pub`。接收方应当保存已接受的 KeyRoll 记录，以便在重启后即使初始配置仍使用 `old_pub`，也能恢复对 `new_pub` 的信任。在 `not_after` 之前未收到 KeyRoll 的客户端继续使用 `old_pub`，需要管理员提供新密钥。*说明。* 本仓库中：`loft-node -roll-key 天数` 或面板；控制器保存 `controller.roll`，客户端保存 `controller.rolls`，中继保存 `controller.pub`。

---

## 11. 安全考虑

本节说明 CDN、反向代理和 TLS 终止端能够观察到哪些信息，以及握手过程中会执行哪些检查。有关成员密钥、覆盖网络地址和端点列表的访问范围，见 §12。

| 观察者 | 所见 |
|--------|------|
| 没有成员密钥的 TLS 终止端 | 到源站的 HTTPS，或与源站证书参数一致的证书（伪装）；ChaCha20-Poly1305、AES-256-GCM、AEGIS-128L 与 HiAE 上 mux 为 AEAD 密文 |
| 协商了 clear 的直连传输上的 TLS 终止端 | mux 明文。传输方式 `get` 不协商 clear |
| 没有节点私钥 `P` 的中间盒 | 与 Chrome 相同长度的 32 字节 `session_id`；没有 `P` 则 sid v3 不可区分 |
| 窃得成员密钥的持有者 | sid v2 ClientHello；不是 sid v3 |
| 没有有效 sid 的主动探测 | 已配置源站（当前使用的证书和响应数据） |
| 同时持有 AEAD 会话密钥的 TLS 终止端 | mux 明文（在本协议之外） |

### 11.1 握手

格式与当前主流浏览器一致的 ClientHello 通过银行与门户前已经部署的同一套 JA3/JA4 过滤器。私有 ALPN、私有 GREASE 模式或 Go 默认密码套件列表可能使客户端被识别为非浏览器程序。因此 QUIC ALPN 为 `h3`。*实现说明。* 参考客户端使用 uTLS 构造该 ClientHello。见 [guide_zh.md](guide_zh.md)。

`session_id` 为 32 个看似随机的字节。sid v3 为与节点静态 X25519 的 ECDH 下的 HKDF；中间设备需要该私钥才能识别这些 ClientHello。仅凭泄露的成员密钥只能识别 sid v2。启用伪装的节点在使用伪装站点的 SNI 时不接受 sid v2，因此仅凭成员密钥无法识别带有该名称的 ClientHello。如果两种密钥都没有，中间设备只能看到与 Chrome 所发送的字符串长度相同的字节串。

启用伪装时，节点出示参数与源站相符的 ECDSA P-256 终端证书以及 `ecdsa_secp256r1_sha256` CertificateVerify，序列号绑定到同一 ECDH。核验公开 CA 链的中间盒不会接受该终端证书；检查名称、日期与签名方案的中间盒看到目的地典型值。ClientHello 提供 X25519MLKEM768 时，ServerHello 选择该群组。loft 路径上的应用数据记录的长度应该遵循从源站采样得到的规律。仅支持转发的节点不使用伪装。两种情况下，终端证书都不在 WebPKI 信任链中。

### 11.2 目的地

仅为 loft 提供服务的 IP 地址会成为单点故障。通常使用 CDN 主机名或已托管网站的源站作为接入点。使用中继时，可以从端点列表中删除中继地址，控制器仍会保留成员身份信息。

未提供密钥的探测请求会收到源站的响应。是否停用源站的主机名或 IP 地址由运营方决定。

### 11.3 主动探测

扫描器建立 TLS 连接时，如果没有提供有效的 `session_id`，节点会将连接转发到配置的源站。这也适用于 SNI 为节点自身主机名（CT / 反向 DNS 主机名）、空 SNI，以及首包不是 TLS ClientHello 的情况。扫描器会收到源站当前使用的证书和响应数据。该 IP 上的 UDP 转发到同一源站，因此 QUIC 探测看到目的地，而不是 loft。

例外是带标记的 loft QUIC v1 Initial。其源连接 ID 为 20 字节 `HKDF-SHA256(secret, salt = client_random, info = "loft-quic-v3")`，其中 client_random 为临时 X25519 公钥（最高位随机），secret 为 ECDH(该临时密钥, `mask_pub`)。没有 `mask_pub` 的客户端使用 info `loft-quic-v2`，以成员密钥为 secret。节点用公开 Initial 密钥打开 Initial（[RFC 9001](https://www.rfc-editor.org/rfc/rfc9001) §5.2），检查标记，确保每个 client_random 在 10 分钟内仅使用一次，并把该客户端地址交给其 quic/h3 传输方式。TCP `client_random` 在同样的 10 分钟内单次使用；重复的连接会被转发到源站。伪装节点上的 QUIC 标记只有 v3（`quic_mark` / `h3_mark`）：v2 Initial 转发到源站。节点自身的连接 ID 携带 HMAC，因此来自新地址的短包头数据包仍由 loft 处理。此类节点宣告 `quic_mark` / `h3_mark` 而非 `quic` / `h3`；不打标记的客户端不得使用它们。构成 sid v3 需要 `mask_pub`；覆盖网络 Hello 仍需要成员密钥。CDN 回源是例外。来自 `cdn_peers` 所列网段的请求可以在 SNI 为节点自身主机名时使用节点证书完成 TLS 握手，无需提供 sid。

没有有效 Cookie 的 GET 返回带 HTML 的 404。未知成员密钥下格式正确的 `0x02` 得到同样的 404。端点列表和静态资源通过普通 GET 请求获取。地址列表也使用 GET，除非节点启用了会话内传输（`lists_inline`，§10.3）。

### 11.4 重放与时钟

Auth `0x02` 为 nonce、临时 X25519 公钥，以及成员密钥下的 HMAC。缓存 TTL 内同一 `nonce||eph_c` 为幂等重试。新 nonce 即新握手。认证不依赖客户端时钟。副本接受新的 `0x02`；它们不共享此缓存。

### 11.5 端点列表与地址列表

经签名的端点列表是 CDN 路径上的公开文件。任何能通过 GET 访问该路径的人都能查看可用的传输端点。成员密钥不在其中。已固定控制器公钥的客户端拒绝被替换的密钥。默认关闭“首次使用时信任”选项。除非管理员明确启用该选项，否则客户端不得固定未知签名者的公钥（§10.1）。

通过 GET 下发的列表，任何知道路径的人都能读取，固定路径本身也是明显的特征。使用 `lists_inline` 时，列表体只在会话 AEAD 内发给已认证的成员，且每个成员可以收到不同的列表。两种情况下，控制器签名都让节点、中继节点或 CDN 无法替换决定哪些流量绕过隧道的规则。

### 11.6 覆盖网络

在 hub 模式下，节点通过 Reset `policy_drop` 拒绝成员间的 Open 请求。在 mesh 模式下，节点负责转发。启用 P2P 后，客户端可尝试连接建立 TLS 连接时观察到的主机地址。如果 NAT 或中继导致 TCP 直连失败，流量会改由中心节点转发。P2P 直连使用 Status 中的 policy 字段，ACL 与节点相同。

控制器持有成员密钥的哈希值、租约与覆盖网络地址。其他成员向对端发送 Open 请求时得知其覆盖网络 IP（mesh/vlan）。`p2p` 开启时，Status 中的对端信息还包括建立 TLS 连接时观察到的主机地址、监听端口与 X25519 公钥。TCP 直连使用双方的共享密钥加密和认证（§9），其中没有任何固定字节。`session_ttl_ms` 指定活动会话的最长持续时间；`lease_sec` 为断开后的 IP 保留。带同一 `instance_id` 的新 `0x02` 会重新开始计算 TTL。

### 11.7 本协议之外

从发包间隔能观察到拥塞控制（§5.4）的影响。例如，发送方可能在丢包后仍保持原速，或采用与操作系统默认算法不同的发包间隔。客户端自行决定是否请求切换算法，默认不请求。

已持有成员密钥的 TLS 中间盒不在范围内。路径上不存在任何许可目的地的情形不在范围内。同时持有内部覆盖网络密钥的 TLS 终止端看到 mux 明文。协商了 clear 的直连传输会把 mux 明文交给它的 TLS 终止端，而不需要那把密钥。这些情形在本协议之外。

---

## 12. 隐私

loft 不属于混合网络（mixnet）。链路上的观察者能看到 TLS 1.3 会话。控制器掌握成员、租约和覆盖网络地址信息。终止 TLS 的中继节点能看到客户端地址和解密后的 HTTP 数据。它不持有成员密钥，也不解密 mux 帧。

| 数据 | 可访问该数据的各方 |
|------|--------|
| 成员密钥 | 成员与控制器。端点列表、地址列表和中继都不携带它。 |
| 控制器签名密钥 | 控制器。持有公钥的客户端拒绝被替换的签名者。只有管理员明确启用相应选项后，客户端才会固定未知签名者的公钥（§10.1）。 |
| 覆盖网络 IP、VLAN、租约 | 控制器。mesh 或 vlan 把 Open 转到另一成员时，该成员得知对方的覆盖网络 IP。`p2p` 开启时，Status 对端信息还携带该覆盖网络 IP、TLS 观察到的主机、监听端口和 X25519 公钥（§11.6）。 |
| mux 明文 | 会话密钥的持有者。没有该密钥的 TLS 终止端在 ChaCha20-Poly1305、AES-256-GCM、AEGIS-128L 与 HiAE 上看到的是 AEAD 密文（§11）。传输方式 `get` 不协商 clear，因此在 `get` 上终止 TLS 的 CDN 得不到 mux 明文。协商了 clear 的直连传输把 mux 明文交给该传输方式的 TLS 终止端。 |
| 端点列表 | 任何能够通过 GET 访问该公开路径的人。`Cache-Control: public`。这不是成员目录。 |
| 地址列表 | 通过 GET：任何知道路径的人（`Cache-Control: public`）。使用 `lists_inline` 时：仅限在会话中收到该列表的成员（§10.3）。 |
| `get` 上的大小与时序 | 终止 TLS 连接的 CDN 或反向代理也能看到 Cookie 的长度。内部 AEAD 仍然隐藏 mux 明文。 |

成员密钥、控制器签名密钥和覆盖网络地址规划均为部署时需要保密的信息。公开端点列表不会泄露这些信息。

---

## 13. 登记与扩展

本规范列出了能力位、mux 命令和 Status 码。未分配的编号分为保留值和实验值。保留值供后续版本使用。衍生版本若自行使用保留值，可能与日后的分配发生冲突。实验值只在双方于本协议之外另行约定该含义时才安全。

能力字段是无符号 64 位集合。第 63 位不是符号位。

### 13.1 能力位

| 位 | 类别 |
|----|------|
| 0–31 | 已赋值（§5.3） |
| 32–47 | 保留 |
| 48–63 | 实验 |

保留位不得用于本规范尚未赋值的含义。本规范从第 32 位起依次分配。实验位不得向未另行约定该含义的对端置位。接收方必须忽略自己未实现的位。未知位不使握手失败。接收方不得因此重置会话。

### 13.2 mux 命令

命令是一个字节。

| cmd | 类别 |
|-----|------|
| 0 | 保留，不使用 |
| 1–13 | 已赋值（§6） |
| 14–191 | 保留 |
| 192–255 | 实验 |

接收方未实现的命令必须忽略，且不得因此重置会话（§6）。该规则覆盖保留值与实验值。发送方不得使用保留命令。实验命令不得发给未另行约定该含义的对端。

### 13.3 Status 码

码为 `u16be`。高字节是类别。

| 范围 | 类别 |
|------|------|
| 0x0000–0x00FF | 成功。已赋值：`0x0000` ok、`0x0001` ok_resumed。该类其余保留。 |
| 0x0100–0x01FF | 认证。已赋值：`0x0101`–`0x0108`（§8）。其余保留。 |
| 0x0200–0x02FF | 网络与协议。已赋值：`0x0201`–`0x0206`。其余保留。 |
| 0x0300–0x03FF | 地址。已赋值：`0x0301`–`0x0303`。其余保留。 |
| 0x0400–0x04FF | 策略。已赋值：`0x0401`。其余保留。 |
| 0x0500–0x05FF | 流。已赋值：`0x0501`、`0x0502`。其余保留。 |
| 0x0600–0x7FFF | 保留。新类别为 `0x06`–`0x7F`。 |
| 0x8000–0xFFFF | 实验 |

只有 `0x0000` 和 `0x0001` 是成功。任何其他码都禁止 mux（§8）。这包括类别 `0x00` 中的未知码，以及接收方未实现的实验码。发送方不得发出保留码。实验码不得发给未另行约定该含义的对端。

已分配的编号保持不变。后续版本只从保留范围分配新的标准编号，实验值继续留作实验用途。

---

## 14. 限制

| 限制 | 值 |
|------|----|
| mux 载荷 | ≤ 16384 |
| Hello/Status 字符串 | ≤ 64 |
| 端点列表 URL | ≤ 255 |
| inflight GET | `plain` 1–96（默认 8），`tight` 1–16 |
| GET Cookie 大小上限 | 编码后 16 KiB（`plain` 与 `tight`）；HTTP 413 下限 1024 |
| GET 握手超时 | 20 s |
| GET 数据超时 | `plain` 15 s；`tight` 6 s |
| 节点处理 GET 时等待 mux 数据的时间 | 不得超过 1 s |
| GET 非 Puller 等待 | `plain` 5 s；`tight` 1 s |
| GET 响应体 | 默认 256 KiB（Status `get_down`）；下限 16 KiB，上限 1 MiB |
| 每会话流数 | 应该 ≤ 256 |
| AEAD 批次 | ≤ 48 KiB（`ws`），≤ 请求头大小上限（`get`） |
| GET 填充明文 | AEAD 前约 400 字节 |
| 长度前缀包装 | ≤ 1 MiB |
| 对端信息 | ≤ 16 |
| 端点列表条目 | ≤ 255 |
| 每条目传输方式 | ≤ 16 |
| nonce 缓存 | TTL 10 min；超过 50 000 条记录时清理 |
| canary_pad | 0–2048 |
| gap_hold_ms | 0–600000（默认 8000） |
| rate_bps | 0 = 关；否则字节/秒，u32 |
| fronts | n ≤ 8；name/path/url 各 ≤ 64 |
| 列表体（Lists 中的 `total`） | ≤ 4 MiB |
| 节点发的 Lists 分段 | ≤ 16368 字节 |

---

## 15. 版本

协议版本 1.0（`0x0100`）不随实现版本字符串变化。帧格式或认证方式发生不兼容的变化时，主版本号递增。新增功能且与旧版客户端兼容时，次版本号递增。握手时选择双方共同支持的最高版本。消息末尾的加密算法字节（§4.3）是可选字段，协议版本号仍为 `0x0100`。发布新的次版本时，从保留范围中分配能力位（§13.1）。本规范不使用实验值（§13）定义标准扩展。

实现版本以字符串形式出现在 Hello 和 Status 中。传输时只需提供程序名称和语义化版本号（SemVer），无需包含 Git 提交哈希。

客户端必须至少实现 `get` 或 `ws`、mux 与认证。通过 CDN 或 TLS 终止代理连接的客户端，以及在 mesh 网络中运行的客户端，必须支持获取端点列表、使用伪装站点、证书伪装、地址列表和覆盖网络转发。

---

## 16. 测试向量

除引号中的字符串外，所有值均以十六进制表示。*实现说明。* 参考实现在 `internal/crypto/vectors_test.go` 与 `internal/transport/vectors_test.go` 中校验下列向量。X25519 标量为 RFC 7748 clamping 之前的原始 32 字节。

### 16.1 mux 帧

以下为 Seal 之前的 mux 帧载荷。

Data，流 1，载荷 `hi`：

```
00 02 02 00 00 00 01 68 69
```

Open `example.com:443`（CmdOpen 的载荷）：

```
00 0b 65 78 61 6d 70 6c 65 2e 63 6f 6d 01 bb
```

Reset `stream_refused`：载荷 `05 01`。

成员密钥格式：`lt_` + 48 个小写十六进制字符。节点保存整个字符串的 SHA-256 哈希值。

### 16.2 认证 `0x02`

成员密钥 `"lt_4576657279206c6574746572206973207072697661746521"`。HMAC 密钥为整串的 ASCII 字节（51 字节）。`nonce` 为 `554448522d313934382d4172742d3132`。客户端临时标量 `sk_c` 为 `4576657279206c657474657220697320707269766174652e204172742e203132`。

Hello：版本 1，空 `member_id`，`instance_id` `"0123456789abcdef01234567"`，`proto_min` = `proto_max` = `0x0100`，caps `0x060077e0`（get、ws、status、timers、hello_caps、reset、dgram、clockless、ticket、resin、hold），program `"loft"`，software `"1.0.28"`，省略数据加密算法字节。

```
eph_c   32c45e8f52d9c0bb8a6cc2ffbd4e77192774145cad9a8708357a519051124a79
hello   0100183031323334353637383961626364656630313233343536370100010000000000060077e0046c6f667406312e302e3238
mac     8efb91df15eb9b7f04fb08d442693be4
auth    02554448522d313934382d4172742d313232c45e8f52d9c0bb8a6cc2ffbd4e77192774145cad9a8708357a519051124a798efb91df15eb9b7f04fb08d442693be40100183031323334353637383961626364656630313233343536370100010000000000060077e0046c6f667406312e302e3238
```

GET 握手 Cookie 值为无填充的 base64url：

```
AlVESFItMTk0OC1BcnQtMTIyxF6PUtnAu4pswv-9TncZJ3QUXK2ahwg1elGQURJKeY77kd8V65t_BPsI1EJpO-QBABgwMTIzNDU2Nzg5YWJjZGVmMDEyMzQ1NjcBAAEAAAAAAAYAd-AEbG9mdAYxLjAuMjg
```

### 16.3 会话密钥与节点首条消息

节点临时标量 `sk_n` 为 `746865204e657420726f757465732061726f756e642063656e736f7273686970`。`X25519(sk_c, eph_n)` 等于 `X25519(sk_n, eph_c)`；密钥为该秘密的 HKDF，盐为 §16.2 的 `nonce`（§4.3）。

Status：code `ok`，`lease_sec` 3600，`mtu` 1380，`vlan` 0，keepalive 15000，idle 120000，reconnect 200 / 8000，`reconnect_fast_n` 5，ip `"10.77.0.2"`，gateway `"10.77.0.1"`，§16.2 的 `instance_id`，`reconnect_fast_for_ms` 8000，协议 `0x0100` / `0x0100` / `0x0100`，caps `0x000063e0`（get、ws、status、timers、hello_caps、clockless、ticket），program `"loft-node"`，software `"1.0.28"`，ticket `"415254205849582031393438"`，无 decoy、mask、replicas、canary、roster、lists，peers hub，p2p 0，无 peer hints，dns `"10.77.0.1"`，无可选尾部。

握手使用 GET，因此 AAD 为该 24 字符会话标识符的 ASCII 编码。Seal nonce 为 `55444852 0000000000000001`（§4.3 的前缀与计数器）。

```
eph_n   f54cc5cde68414ebb35ced960185d2cd307a2f0942281d3c3b37133a0d55676e
key     560604d0c0dca87fd5a1180216ffce0feb8b4e2ac1e03166c36af7b78939157a
status  000000000e100564000000003a980001d4c0000000c800001f4000050931302e37372e302e320931302e37372e302e311830313233343536373839616263646566303132333435363700001f4001000100010000000000000063e0096c6f66742d6e6f646506312e302e323800183431353235343230353834393538323033313339333433380000000000000000000000000000000000000000010931302e37372e302e31
first   f54cc5cde68414ebb35ced960185d2cd307a2f0942281d3c3b37133a0d55676e55444852000000000000000177e1a52129d70e616413165f1ad9b635a1104d0fd7ec9f840ff529358825405d4f5f6e3f416695385291b4b92e286254688991005a7dd2e1450d2747f64138d4b8d913f75387f007b4e5826ba144a3277ecb1477443b8e78e9d6aac93da1f8382d56aae4f32544786437122fc046062869acc2e4cc1eaa492fdba7234a7b715b05077d1d433d3801eeb76a03e9c9bf6343dee64ceb7af54f238bd5e6a9e9b98c3568a8e5910c313784f6ff0e5421794caf67aaf371
```

`first` 即 `eph_n || Seal(status)`。

### 16.4 Status 可选尾部

§16.3 的 Status，加 `gap_hold_ms` 8000 与一条路由 `"192.168.10.0/24"` 经 `"10.77.0.5"`。以下字节位于 `dns` 之后。`routes` 之前的每个可选字段都写出，取零或空：`ip6`、`gateway6`、`header_budget`、`inflight`、`h2_conns`、`uplink_enc`。

```
tail    0000000000000000001f40010f3139322e3136382e31302e302f32340931302e37372e302e35
```

### 16.5 Attach `0x04`

§16.3 的会话密钥，`sid` 为 §16.3 的 ticket，`nonce` `6f66666c696e65203d206f6e6c696e65`，front `"ws"`。

```
attach  04183431353235343230353834393538323033313339333433386f66666c696e65203d206f6e6c696e650277730942e1cd2a573568a57c2c74dd7a358e
```

### 16.6 端点列表与地址列表

控制器 Ed25519 种子为 `4c696265727479204f662046726565205472616e736d697373696f6e20312e30`。

Roster：serial 19481210，一条记录：id `"self"`，url `"https://loft.example.com"`，decoy `"origin.example"`，fronts `get` `ws`，drain 0，weight 0（编码为 100），path `"/static/v3/build"`，`mask_pub` 见 §16.8。

Lists：serial 19661216，一个集合 `"lan"`：kind 3 `"10.0.0.0/8"`，kind 2 `"example.com"`。

```
pub     0fd3ecac78db360ace8ab85e4d92d897feb4a5e8565421ee9dcc6efbaf63ae05
roster  000000000129427a010473656c66001868747470733a2f2f6c6f66742e6578616d706c652e636f6d0e6f726967696e2e6578616d706c6502036765740277730064102f7374617469632f76332f6275696c6420cccb563311f0de9f0c3dd28b1450d978bdabfc63ca6d73cf561f2ff3ecc09443200fd3ecac78db360ace8ab85e4d92d897feb4a5e8565421ee9dcc6efbaf63ae050040d3aedaddbc78bf5c8c29b7e5802b4ea8ae80acc57490ce8a8bfc1bc596f6ea15c861451304262fb6b4c05ddcf0d35ac2cfc6fdccfb531141b986f3a12c68410c
lists   00000000012c01a001036c616e000203000a31302e302e302e302f3802000b6578616d706c652e636f6d200fd3ecac78db360ace8ab85e4d92d897feb4a5e8565421ee9dcc6efbaf63ae050040506182dab9d93d73af943ce5a5bcd097e024b7b51666acb654145b6a16f5c250cb6af43fb4a3b365a802bb4fe8f7b7be479e3bd84c1a7ca9f036feadd51b0203
hash    647fe575001d7d8dd007eb04efebacb72b23881ad5ea241ec4440692b22fddc4
```

`hash` 即 Status 的 `lists_hash`：`lists` 的 SHA-256。`roster_path` 上的 roster 文档携带无填充的 base64url：

```
{"v":1,"p":"AAAAAAEpQnoBBHNlbGYAGGh0dHBzOi8vbG9mdC5leGFtcGxlLmNvbQ5vcmlnaW4uZXhhbXBsZQIDZ2V0AndzAGQQL3N0YXRpYy92My9idWlsZCDMy1YzEfDenww90osUUNl4vav8Y8ptc89WHy_z7MCUQyAP0-yseNs2Cs6KuF5NktiX_rSl6FZUIe6dzG77r2OuBQBA067a3bx4v1yMKbflgCtOqK6ArMV0kM6Ki_wbxZb26hXIYUUTBCYvtrTAXdzw01rCz8b9zPtTEUG5hvOhLGhBDA"}
```

同一密钥下的管理员配置文件：serial 20261027，集合 `""`（kind 5 `"RU direct"`，kind 6 `"77.88.8.8"`）、`"ru"`（kind 4 `"direct"`，kind 5 `"Russia"`，kind 3 `"5.255.255.0/24"`，kind 2 `"yandex.ru"`）、`"ads"`（kind 4 `"drop"`，kind 2 `"doubleclick.net"`）。列表体 218 字节。

```
lists   00000000013528a30300000205000952552064697265637406000937372e38382e382e38027275000404000664697265637405000652757373696103000e352e3235352e3235352e302f323402000979616e6465782e727503616473000204000464726f7002000f646f75626c65636c69636b2e6e6574200fd3ecac78db360ace8ab85e4d92d897feb4a5e8565421ee9dcc6efbaf63ae05004035dbe6002c80709d7a5f7e7d8430bc17e8ec036925b7df8bfa99b85c4c2f6eb1dce5d661b66a8c779db891c5e922456c753daef8fce727c6b9c50a28256d3902
hash    81f9f2e4ae1ef80c152c3ce7de200061c289268a348a95b45d670912e7802114
```

Lists 帧（cmd `0d`，stream 0）。如果客户端没有本地列表，就从偏移量 0 开始请求。节点会一次返回完整的列表数据。如果客户端已有相同版本的列表，节点会返回 `total` 为 0 的响应，表示没有更新。

```
req     000c0d00000000000000000000000000000000
resp    00ea0d0000000000000000013528a3000000da00000000 || lists
have    000c0d0000000000000000013528a300000000
none    00100d0000000000000000013528a30000000000000000
```

### 16.7 Cookie Z85

§16.1 Data 帧的 uplink 编码 1。`u16be length || blob` 为 11 字节；补一个零字节到 12（4 的倍数）。解码方从前两字节取长度并忽略填充。

```
~00@Sb0SSi20CDfE
```

### 16.8 ClientHello 标记与 P2P 握手

sid v3、证书序列号与 QUIC v3 源连接 ID。节点密钥为 ASCII 字符串 `loft-vector-node`。客户端 X25519 标量为 `01 02 … 20`（32 字节）。`R` 为 32 字节 `0x11`。SNI 为 `origin.example`。QUIC `client_random` 为 X25519(标量, 基点)，最高位清零，HKDF 密钥与证书序列号同一 ECDH。

```
mask_pub   cccb563311f0de9f0c3dd28b1450d978bdabfc63ca6d73cf561f2ff3ecc09443
X          07a37cbc142093c8b755dc1b10e86cb426374ad16aa853ed0bdfc0b2b86d1c7c
session_id 699f169d38b0f02b98ade7ad3234aab2006d7cb3da449842d3a0d791b12dfb87
serial     46112462b0f8327be74b9dac22a7ce55
quic scid  25b8c53ebe475334b474445e3ee3253691b18faa
```

节点静态标量为 `HKDF-SHA256(ikm = 节点秘密, salt = 空, info = "loft-mask-x25519", L = 32)`。

同一 ClientHello 上的 sid v2，以 §16.2 的成员密钥为 `token`：

```
sid v2  d2953bbc3bcad53751c4eebc631d4a48425731080439c99eae5bcd148a79b9ca
```

P2P 握手（§9）。发起方成员标量 `50726976616379206973206e65636573736172792e2048756768657320273933`，应答方成员标量 `5468697320697320666f722065766572796f6e652e2054696d424c2032303132`，发起方临时标量 `4172742e3233204b6f6e73742e2052462073656372656379206f66206d61696c`，应答方临时标量 `41727469636c6520313220554448523a206e6f20696e746572666572656e6365`，公钥以最高位清零发送，`src_ipv4` 10.77.0.2，`dest_port` 8080，`at` 2524608000，`cipher` 双向均为 `1`，发起方 pad `706164`，应答方 pad 为空。`record` 是发起方 → 应答方的第一条数据记录，内容为 `ping`。

```
peer_pub  2a4cd76bd42aaa397c78d84f0e3fa3643dfad73d128237b66e8572688fc8a306
hello     1222bc2690224afdf79af2353f4b1e6a413509a02b55edf17ee77b120c97f02ff329464388923d4616c229688f928cd3171fcbc3a2c9cda759cc35c2a7acedf68456d92f248fe6fa61b6abe0a6bb909c706164
reply     24c5c85b756c65ee52638724ee40049b69916e77d878bc507b72d04211f5543ecb44343ff260d15fdd3a7e12c2cc6e8592c9
record    39b9fc9869bfe0580b40de9f12a7c1a3dd87f6469543822a1385ea6e9364ee21edd26e9e8d7b
```

### 16.9 控制器密钥更换

旧密钥是端点列表向量的密钥（§16.6），新密钥来自下一个 seed。两个 seed 都是 ASCII。

```
seed_old  "Liberty Of Free Transmission 1.0"   (the roster vector key)
seed_new  "Liberty Of Free Transmission 1.1"
old_pub   0fd3ecac78db360ace8ab85e4d92d897feb4a5e8565421ee9dcc6efbaf63ae05
new_pub   4c4bd2cfd6b9b0741b7f7f31967f58e9e063ef28ab6edac047299effa80025f5
serial    1
not_after 2524608000   (2050-01-01)
key_roll  6c66742d726f6c6c000000000000000100000000967a76000fd3ecac78db360ace8ab85e4d92d897feb4a5e8565421ee9dcc6efbaf63ae05
          4c4bd2cfd6b9b0741b7f7f31967f58e9e063ef28ab6edac047299effa80025f5
          7712b8da2955ab0df3f7a6f64fbcc784280075f964bd85e0d95e2e72cd0a27c473c869ee53c08d63cdeb3f90611acda4b99db6e9c1b1d6a286afdda469b47103
```

---

## 17. 参考文献

1. [RFC 2119](https://www.rfc-editor.org/rfc/rfc2119). Key words for use in RFCs to Indicate Requirement Levels.
2. [RFC 5869](https://www.rfc-editor.org/rfc/rfc5869). HMAC-based Extract-and-Expand Key Derivation Function (HKDF).
3. [RFC 7748](https://www.rfc-editor.org/rfc/rfc7748). Elliptic Curves for Security (X25519).
4. [RFC 8439](https://www.rfc-editor.org/rfc/rfc8439). ChaCha20 and Poly1305 for IETF Protocols.
5. [RFC 8032](https://www.rfc-editor.org/rfc/rfc8032). Edwards-Curve Digital Signature Algorithm (Ed25519).
6. [RFC 8446](https://www.rfc-editor.org/rfc/rfc8446). The Transport Layer Security (TLS) Protocol Version 1.3.
7. [RFC 9000](https://www.rfc-editor.org/rfc/rfc9000) / [RFC 9001](https://www.rfc-editor.org/rfc/rfc9001). QUIC.
8. [RFC 9113](https://www.rfc-editor.org/rfc/rfc9113). HTTP/2.
9. [RFC 9114](https://www.rfc-editor.org/rfc/rfc9114). HTTP/3.
10. [RFC 6455](https://www.rfc-editor.org/rfc/rfc6455). The WebSocket Protocol.
11. [RFC 1928](https://www.rfc-editor.org/rfc/rfc1928). SOCKS Protocol Version 5.
12. ZeroMQ RFC 32. Z85 (ZeroMQ Base-85 Encoding).
13. [RFC 10024](https://www.rfc-editor.org/rfc/rfc10024). Post-Quantum Traditional (PQ/T) Hybrid Key Agreement Mechanisms for TLS 1.3。2026 年 8 月。群组 X25519MLKEM768 为 4588（`0x11EC`）。
14. [RFC 5116](https://www.rfc-editor.org/rfc/rfc5116). An Interface and Algorithms for Authenticated Encryption. AES-256-GCM，12 字节 nonce，16 字节标签。
15. [RFC 10032](https://www.rfc-editor.org/rfc/rfc10032). The AEGIS Family of Authenticated Encryption Algorithms. AEGIS-128L：16 字节密钥、16 字节 nonce、128 位标签。
