# loft 协议 1.0

[English](protocol.md) · [Русский](protocol_ru.md) · **中文**

本文规定 **loft/1.0**：在普通 HTTPS 内承载的多路复用覆盖网。第三方实现若遵循本文，可以与 loft 节点互通。本仓库中的 Go 程序是其中一种实现。许可：[Apache-2.0](../LICENSE)。

协议版本 loft/1.0（`0x0100`）与实现版本字符串（`VERSION`，当前为 1.0.62）相互独立。握手同时携带二者。关键词 **必须**、**不得**、**应该**、**可以** 分别对应 [RFC 2119](https://www.rfc-editor.org/rfc/rfc2119) 的 MUST、MUST NOT、SHOULD、MAY。接收方必须忽略 Hello 与 Status 尾部未知字段。

参考节点的运营见 [guide_zh.md](guide_zh.md)。源码布局见 [architecture_zh.md](architecture_zh.md)。

---

## 摘要

loft 是私有覆盖网，其外部路径为端口 443 上的 TLS 1.3，ClientHello 呈浏览器形态，应用数据为 HTTPS。CDN、反向代理或 TLS 终结器可以终结该 TLS 会话。内部流经多路复用。默认数据封装是 ChaCha20-Poly1305，因此 TLS 终结器得不到 mux 明文。直连前置（`ws`、`h2`、`quic`、`h3`、`l3`）可以在 Status 之后协商不用内部 AEAD，或用 AES-256-GCM、AEGIS-128L、HiAE。前置 `get` 保持 ChaCha20-Poly1305：CDN 可以在这条路径上终结 TLS。

内部协议只有一套。外部传输——GET、WebSocket、HTTP/2 CONNECT、QUIC、HTTP/3 CONNECT 或可选的 L3 CONNECT——按部署选择，可以变更而不提高协议版本。节点可以向没有成员密钥的对端出示已配置的 HTTPS 源站，使扫描器与健康检查观察到网站。成员密钥、地址租约与存活前置名单由控制器持有。中继是可替换的 TLS 边缘。客户端获取经签名的前置名册与具名地址列表，并将这些列表映射到本机路由。同一网络的成员可以在枢纽上隔离、经节点做 mesh，或允许直接尝试 TCP。

典型部署：从外部进入实验室局域网、管理机群、站点互联。

---

## 目录

1. [引言](#1-引言)
2. [记法、术语与体系结构](#2-记法术语与体系结构)
3. [前置](#3-前置)
4. [认证与会话密钥](#4-认证与会话密钥)
5. [Hello 与 Status](#5-hello-与-status)
6. [多路复用](#6-多路复用)
7. [成员、实例与定时器](#7-成员实例与定时器)
8. [Status 码](#8-status-码)
9. [覆盖网](#9-覆盖网)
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

CDN、反向代理与 TLS 终结器转发的是普通 HTTPS：TLS 1.3、浏览器 ClientHello，随后是 GET、WebSocket 或 CONNECT。使用私有握手、占用私有端口的协议不会被这些设备转发。绑定到专用 IP 的隧道必须写入路径上每一份 ACL；该地址是单点故障。

loft 占据与 HTTPS 相同的外部位置，因此可以像站点一样部署在 CDN 或代理之后。内部运行一套 mux。外部由 GET、WebSocket、HTTP/2 CONNECT、QUIC 或 HTTP/3 CONNECT 按节点已配置的前置承载该 mux。TLS 服务器名由节点选定。没有成员密钥的客户端与已配置的源站完成 TLS。

停止应答的前置从经签名的名册替换，覆盖网地址不必重新编号。中继登记、发送心跳，沉默后离开名册。成员密钥不出现在名册中。

**范围。** 本文规定成帧、认证、多路复用、覆盖网转发、控制平面（名册、机群、地址列表）以及可观察路径。SOCKS、TUN 与操作系统路由属于客户端本机，不是协议能力。

**非目标。** loft 不是 mixnet。本规范不主张对抗已持有成员密钥的中间盒的机密性，不主张对抗路径上不存在任何许可目的地的机密性，也不主张对抗同时持有内部会话密钥的 TLS 终结器的机密性。协商了 clear 的直连前置会把 mux 明文交给终结该前置 TLS 的一方。前置 `get` 不协商 clear。

---

## 2. 记法、术语与体系结构

### 2.1 编码

整数为大端。Hello、Status 及多数机群记录的字符串字段为 `u8 length || bytes`，至多 64 字节。URL 与列表值为 `u16be length || bytes`，至多 255 字节，除非某节另有说明。

### 2.2 术语

| 术语 | 含义 |
|------|------|
| **节点** | 覆盖网服务器（`loft-node`）：认证成员并转发 mux。 |
| **成员** | 成员密钥的持有者。密钥为 `lt_` 加 48 个小写十六进制字符（24 字节）。节点存储整串的 SHA-256。 |
| **实例** | 客户端生成并本地保存的标识。与成员一起命名一份租约。 |
| **前置** | 承载 mux 的外部 HTTPS 传输：`get`、`ws`、`h2`、`quic`、`h3`。可选的 `connect` 拼接 TCP，不经内部 mux Open。可选的 `l3` 与 `h2` 同为 HTTP/2 CONNECT，其后为 IP 数据报而非 mux。 |
| **源站** | 已配置的 HTTPS 站点。没有有效成员标记的对端拼接到该站点（诱饵拼接）。 |
| **Mux** | AEAD 之下的内部流与数据报协议。 |
| **名册** | 经 Ed25519 签名的存活前置列表。 |
| **中继** | 可替换的 TLS 边缘。不存储成员密钥，不解密 mux。 |
| **控制器** | 密钥、租约、ACL 以及名册签名密钥的持有者。 |
| **Hold** | 在短暂丢失前置后保留 mux 流，再以新的 `0x02` 与同一成员加 `instance_id` 续上。 |
| **Park** | Hold 生效时意外丢失前置后的本地状态：mux 流仍在，前置已无。 |
| **Resin** | mux 帧，必须在同一 GET 序号上重传，直至 Report 覆盖该序号。 |
| **Draft** | 只发送一次的 mux 帧。 |
| **金丝雀** | Status 中关于 TLS 路径完整性的标志（填充或拆分的 ClientHello）。不向会重组记录的检查器隐瞒 SNI。 |
| **Sid** | TLS ClientHello 中 32 字节 `session_id`，用作成员标记（v3 或 v2）。有别于 GET 会话标识（URL 路径中的 24 hex）。 |
| **Seal** | Status 之后的数据格式。默认与握手：`nonce[12] \|\| ChaCha20-Poly1305`（[RFC 8439](https://www.rfc-editor.org/rfc/rfc8439)）。协商的 AES-256-GCM 使用同样的 12 字节 nonce 与 16 字节标签（[RFC 5116](https://www.rfc-editor.org/rfc/rfc5116)）。协商的 AEGIS-128L（[RFC 10032](https://www.rfc-editor.org/rfc/rfc10032)）使用同一 loft 记录 `nonce[12] \|\| ciphertext \|\| tag[16]`；Init nonce 为四个零字节后接 loft 的 12 字节 nonce。协商的 clear 是明文，没有 nonce，也没有标签。 |

### 2.3 层次

```
application   TCP / UDP          （SOCKS 与 TUN 为本机）
    mux       Open Data Close Reset Ping Pong Pad Dgram Leave
      AEAD    ChaCha20-Poly1305（默认）
        front get | ws | h2 | quic | h3 | l3
          TLS 1.3
            TCP/443 or UDP/443
```

1. **TLS。** 外部。CDN、负载均衡或源站可以终结它。
2. **认证与 AEAD。** 内部。持有成员密钥即证明成员身份。握手 Status 始终是 ChaCha20-Poly1305。此后直连前置上的数据可以是 clear、AES-256-GCM、AEGIS-128L 或 HiAE（§4.3）。前置 `get` 保持 ChaCha20-Poly1305，因此终结 TLS 的 CDN 仍然得不到 mux 明文。
3. **Mux。** 客户端与节点之间、以及经节点到互联网或其他成员的流与数据报。前置 `l3` 在此承载 IP 数据报，而非 mux。

TLS ClientHello 应该做成当下浏览器那样（密码套件、扩展、JA3/JA4）。CDN 厂商名是部署配置。它们不得作为协议能力出现。

中继干线上预留的 mux 目标：`hub:1`（HTTP/1.1）、`hub:2`（HTTP/2）、`ctl:1`（机群控制）。覆盖网监听宣告：`loft.peer:<port>`。

```mermaid
stateDiagram-v2
    [*] --> Handshake: ClientHello 与 auth 0x02
    Handshake --> Up: Status ok 或 ok_resumed
    Handshake --> Failed: 其他 Status
    Up --> Hold: 前置丢失，cap hold
    Up --> Closed: Leave
    Hold --> Up: 0x02，同一成员与 instance
    Hold --> Closed: gap_hold_ms 届满
    Failed --> [*]
    Closed --> [*]
```

---

## 3. 前置

节点在 Status `caps` 中宣告已开启的前置。客户端在 Hello `caps` 中宣告将使用的前置。第一次 Status 之后，客户端必须只用交集，按其配置顺序，当前前置失败时必须切到剩下的下一条前置。

节点省略 `fronts` 时只开启 `get`。`ws`、`h2`、`quic`、`h3`、`connect` 与 `l3` 未列入则关闭。双方都列出全部传输前置时，尝试顺序为 `get`、`ws`、`h2`、`quic`、`h3`。`l3` 不在该尝试列表中。

### 3.1 诱饵拼接

loft 的 ClientHello 携带 32 字节 `session_id`。节点接受下列两种构造，先试 v3。

**sid v3。** 令 `P` 为节点的静态 X25519 私钥（节点密钥的 HKDF-SHA256，info `"loft-mask-x25519"`），`X` 为 ClientHello 的 X25519 `key_share`，`R` 为 32 字节 `client_random`，`S` 为小写 SNI：

```
shared = X25519(P, X)
session_id = HKDF-SHA256(ikm=shared, salt=R, info="loft-sid-v3" || 0x00 || S, L=32)
```

对应公钥为 Status / 名册 `mask_pub`（32 字节），可以出现在导入链接 query `pbk`。要标出这类 ClientHello，必须有 `P`。窃得的成员密钥标不出它们。

**sid v2（回退）。** 令 `token` 为成员密钥：

```
HKDF-SHA256(ikm=token, salt=R, info="loft-sid-v2" || 0x00 || S || X, L=32)
```

尚未学到 `mask_pub` 的客户端发送 v2。持有 `token` 即可检测 v2 ClientHello。绑定到 `R`、`S` 与 `X`，使形如 HMAC(`token`, `random`) 的构造无法匹配。

伪装开启时，SNI 为诱饵名的 ClientHello 只作为 sid v3 准入。该名字上的 sid v2 拼接到源站，因此窃得的成员密钥标不出它。自身 SNI 仍接受 v2：这条路出示节点证书。已有 `mask_pub` 的客户端必须发送 sid v3，不得回退到 v2。最近 10 分钟内已经见过的 `client_random` 被拼接。

任何其他 TCP ClientHello 拼接到已配置的源站：TLS 已经完成，后续字节发往该站点。第一个源站是节点的身份。若 SNI 匹配节点源站之一，则用该源站，否则用主源站。源站主机名是配置。它们不得作为协议常量出现。

没有有效 `session_id` 时，该字段是与 Chrome 兼容 `session_id` 同形的 32 字节串。在直连路径上，客户端必须把节点的主源站主机名作为 SNI 发出。该名字来自 Status、名册，或探测会看到的证书。Status 之后若不匹配，必须用宣告的名字重连。CDN 前置继续使用 CDN 主机名。

### 3.2 诱饵伪装

伪装开启时，loft ClientHello 以目的地形态的证书完成 TLS 1.3：ECDSA P-256 叶子，抄写源站的 Subject、SAN 与有效期。叶子序列号为

```
HKDF-SHA256(ikm=shared, salt=R, info="loft-cert-serial", L=16)
```

其中 `shared` 为 sid v3 的 ECDH。CertificateVerify 为该叶子上的 `ecdsa_secp256r1_sha256`。知道 `mask_pub` 的客户端必须核验序列号绑定与 ECDSA 签名。应用记录长度应该跟随从源站采样的样式，包括采样过的前几条之后。Status `mask_pub` 与名册 `mask_pub` 携带 32 字节 X25519 公钥。空表示伪装关闭。探测仍拼接。只做拼接的实现，与不做伪装的节点仍然兼容。

若 ClientHello 提供群组 X25519MLKEM768（`0x11EC`，[RFC 10024](https://www.rfc-editor.org/rfc/rfc10024)），服务器选择它。TLS 1.3 密钥调度的输入是 ML-KEM-768 共享秘密拼接 X25519 共享秘密。X25519 那一半是该群组内的 32 字节。它不必等于单独的 X25519 share。两者都在时，sid v3 仍用单独的 share（群组 `0x001d`）；它是唯一的 X25519 时用混合那一半。只提供 X25519 的 ClientHello 得到 X25519 应答。混合群组并不使叶子成为公开 CA 链。

### 3.3 WebSocket (`ws`)

先 TLS，再 HTTP upgrade。路径为节点本地（默认 `/api/v1/sync`）。客户端第一条消息为明文认证块。节点第一条为 AEAD(Status)。其后为 AEAD(mux 批次)。空批次不得发送。关闭套接字即结束会话。客户端应该在关闭前于 mux 批次中发送 CmdLeave。

### 3.4 GET (`get`)

用于只转发 GET 的边缘。传输为 HTTP/2。路径呈静态资源形态：`{base}/{session}/{seq}.js`。Mux 以请求/响应批次承载，不是一条长寿命的 TCP 字节流。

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

**握手 GET。** Cookie `session=<base64url(认证块)>`。块标签为 `0x02`。路径中已含客户端选定的会话标识（24 hex）。响应 200，`Cache-Control: private, no-store`，体为 AEAD(Status)，AAD 等于该标识。节点应该在 `X-Session` 中回显同一标识。

**后续 GET。** Cookie `session=` 携带 AEAD(mux 批次) 的 base64url 或 Z85，AAD = 会话标识，体为 AEAD(mux 批次)。节点应该在该体前附加 CmdReport（`applied` = 最后一段连续收下的 GET 序号）。收到它的客户端必须停止重试上行序号 ≤ `applied`。握手 Cookie 按 `0x02` 校验；其后 GET 为 AEAD。认证失败必须为带 HTML 体的 HTTP 404。

**预算与编码。** 上行必须装进一个头。Status `uplink_enc` 为 1 时是 `~` 加 `u16be length || AEAD` 的 Z85（ZeroMQ Z85）；0 与省略为 base64url。握手 Cookie 仍为 base64url。节点必须两种都收。Status `h2_conns`（1–4）为到该前置的 HTTP/2 连接数；0 保持一条。Inflight 为这些连接上未完成 GET 的总数。

**GET 配置档。** Status `edge` 为后续 GET 选定数值合同。握手 GET 是一次请求，必须在 inflight 泵之前完成。标准配置的 inflight 范围为 1–16。对于不经过 CDN 的 `plain` 直连，双方可显式允许最多 96 个并发 GET。以两端上限中较小者为准。窗口缩小时，已发出的请求继续完成，新请求等待空位。厂商名不是 Status 字段。CmdTune（`header_budget`、`inflight`、`h2_conns`、`pad_max`）是现行配置档内的存活上限：不得把字段抬到该配置档之上，可以下调。Status `header_budget` 与 `inflight` 非零时是同一种上限，在握手之后、泵之前应用一次。Status `pad_max` 非零时，是空闲 Pad GET 在途数上限，不超过 inflight。客户端不得超过该值，可以更少。任一字段为 0 表示沿用配置档默认。

| | `plain`（`edge` 为 0 或省略） | `tight`（`edge` 为 1） |
|--|--|--|
| Cookie 预算 | 编码后 16 KiB | 编码后 16 KiB |
| inflight | 8 | 16 |
| 握手 GET 超时 | 20 s | 20 s |
| 数据 GET 超时 | 15 s | 6 s |
| 节点 mux 保持 | 不得超过 1 s | 不得超过 1 s |
| 非 Puller 等待 | 5 s | 1 s |

`tight` 用于 origin 位于会丢掉过胖并发 HEADERS 突发的 CDN 或反向代理之后。以其他限额打开首次 GET 的客户端，在 Status `edge` 为 `1` 时必须改用 `tight` 行，再应用非零的 Status 上限。*说明，非规范。* 节点配置把 `1` 写成 `edge: tight`。见 [guide_zh.md](guide_zh.md)。

**GET 未完成。** 已启用其他 mux 前置的客户端，在 GET 握手未能产生会话时必须尝试那些前置。尝试顺序为已启用的 GET、WebSocket、HTTP/2、QUIC、HTTP/3 子集。若客户端另有边缘 URL，第一次 GET 使用它。下一次 GET 与其余前置使用节点主机。节点不得密封认证失败：GET 与任何其他未命中一样返回 HTTP 404，`ws`、`h2`、`quic`、`h3` 不作回复直接关闭传输。密封的 Status 可被自选 `eph_c` 的探测者打开，从而确认 loft 节点。GET 握手上的 HTTP 404 仅对 GET 表示 `auth_bad_key`；其本身不禁止下一个前置。客户端以同样方式解读 `ws`、`h2`、`quic`、`h3` 或 `l3` 上紧随 `0x02` 的干净关闭：WebSocket 关闭帧、流结束、RST_STREAM `CANCEL` 或 `NO_ERROR`、错误码为 0 的 QUIC 应用层关闭。超时或连接重置属于网络错误。仅当所有已试前置都拒绝时，客户端才报告 `auth_bad_key` 并停止重试。有 `mask_pub` 时 TLS 层已认证节点，因此该拒绝是明确的。

**更换套接字而不更换会话。** 客户端可以在本地 max-age 之后更换一条 HTTP/2 连接（省略或 0：保留到出错）。Mux 与 GET 会话标识不变。客户端也可以在本机出口变更后更换 HTTP/2 池：mux、GET 会话标识、序号与 AEAD 密钥留下，不再发新的 `0x02`。节点按 GET sid 识别会话，不按客户端地址。旧池上的 CONNECT 拼接随这些套接字结束。

**HTTP 错误。** HTTP 413：客户端必须把 Cookie 预算减半，下限 1024，再拆分上行。HTTP 405：该前置不是 GET。收到 HTTP/2 `GOAWAY ENHANCE_YOUR_CALM` 的客户端必须在同一会话上退避，可以在下一条已经携带 mux 的 GET 上发送 CmdTune event 1。节点可以降低该前置的 `header_budget` / `inflight` / `pad_max`，并在该 GET 体中回显 CmdTune event 0。

**GET 的空闲与保持。** 空闲上行：客户端必须至少等待 `keepalive_ms / 2`，且不少于 1 秒。已经携带 mux Data、Open、Dgram 或 Leave 的 GET 不算空闲。节点必须对空闲 Pad 立即返回，不等 mux。带有 mux Data、Open 或 Dgram 的 GET，节点不得保持超过 1 秒。尚未成为 Puller、正在排队的 HTTP/2 GET，必须在配置档的非 Puller 等待之内放弃该等待。上行已含 CmdData 时，节点可以在下行 Data 入队后立即返回。该上行有 ≥ 2 KiB CmdData 时，节点不得再等 mux；体上限为 Status `get_down`（默认 256 KiB，上限 1 MiB）。

GET 体是带 Content-Length 的一次 AEAD。HTTP/1.1 origin-fetch（每条 origin 连接同时只有一个体）上，为凑满 1 MiB 而等待的 exclusive Puller 占住该槽，后续 Cookie 里的 inner TCP ACK 跟着等。*说明，非规范。实测 Yandex cdn-get 2026-11-03，客户端 1.0.43，节点 1.0.45，origin loft.iqos.help:444。* keep-fill 15 ms：loaded latency 139→272 ms，下载 11→8.7 Mbit。排空已排队 mux 再加 3 ms：12.11 / 65.80 Mbit，ping 97 ms，loaded 157 / 262 ms。节点排空已排队 mux 再加 3 ms，空闲 Pad 不等第一个 mux。

HTTP/2 断开但没有 Leave，会话不结束。进程退出前，客户端必须再发一个 GET，上行批次含 CmdLeave。节点于是关闭 mux 会话，忘记 GET 会话标识，卸下覆盖网对端，并释放租约。`lease_hold` 仍为 `ok_resumed` 保留覆盖网 IP。*说明，非规范。* 一种实现把卸下叫做 Detach，把释放租约叫做 Release。

### 3.5 HTTP/2 CONNECT (`h2`)

ALPN `h2`。CONNECT 到节点本地路径（默认 `/api/v1/tunnel`）。响应 200，随后消息为 `u32be length || bytes`：认证、AEAD(Status)、AEAD(mux 批次)。

### 3.6 QUIC mux (`quic`)

客户端发起的第一条双向流；长度前缀消息与 `h2` 相同。ALPN 必须为 `h3`。若该 UDP 口上也开启了 HTTP/3 CONNECT，节点按第一条流的第一个字节区分：0 为本 mux（4 字节长度，至多 1 MiB），1 为 HTTP/3 HEADERS 帧。节点在判明之前先发 HTTP/3 SETTINGS；mux 客户端忽略该流。

### 3.7 HTTP/3 CONNECT (`h3`)

ALPN `h3`。CONNECT 路径形态与 `h2` 相同。

### 3.8 路径金丝雀

金丝雀度量 TLS 路径完整性。成员出示浏览器形态的 ClientHello，使 CDN、反向代理与 TLS 中间盒观察到普通 HTTPS。若中间盒改写握手，会话起不来：节点拒绝被改坏的 TLS 路径。金丝雀不向会重组记录的检查器隐瞒 SNI。

Status 可以置 `canary_flags`：bit 0 为填充（“胖”）ClientHello，bit 1 为 ClientHello 拆成两条 TLS 记录（节点拼接）。`canary_pad` 为额外填充，0–2048 字节。

### 3.9 CONNECT 拼接 (`connect`)

GET mux 是请求/响应上的流协议。节点可以在 `fronts` 列出 `connect` 时于 Status 置能力 `connect`（默认关）。GET 或 WebSocket 握手（租约、覆盖网 IP）之后，客户端可以用 HTTP/2 `CONNECT` `:authority` `host:port` 打开 TCP，而不用 mux `CmdOpen`。CONNECT 走与 GET 同一份存活的 HTTP/2 池（可选 `h2_max_age_ms`）。该 CONNECT 必须携带与 GET 握手相同的 0x02 Cookie（`Cookie: session=` base64url）。证明失败为 HTTP 404。节点拨打目标并拼接字节。它必须拒绝 loopback、link-local（含 `169.254.169.254`）、multicast、unspecified 与 `localhost`。覆盖网成员 IP、UDP 与 ICMP 仍走 mux。没有 `connect` 的节点，每条 TCP 都走 mux。未开此前置的 HTTP CONNECT 必须为 404。

### 3.10 L3 (`l3`)

节点可以在 `fronts` 列出 `l3` 时于 Status 置能力 `l3`（默认关）。外部传输与 `h2` 相同（§3.5）：ALPN `h2`，CONNECT 到节点本地路径（默认 `/api/v1/tunnel`），`:protocol` `loft`。认证与 AEAD(Status) 仍是带长度前缀的同一套报文。Status 之后内部明文不是 mux。每段 AEAD 明文为：

```
u8    type
bytes payload
```

类型 `0x00` 为一份 IPv4 或 IPv6 数据报（载荷首字节的版本半字节选择族）。类型 `0x01` 为批：重复 `u16be n || 数据报`（n 为数据报长度）。发送方宜把数据报攒进一段 AEAD 明文，最多 16 KiB 或 2 ms，使 Seal 不按每个 MSS 执行。ICMP 与 TCP SYN、FIN、RST 宜立即刷出。接收方必须同时接受 `0x00` 与 `0x01`。未知类型忽略。

节点按覆盖网目的转发：覆盖网网关应答 ICMP echo；另一名带 `l3` 会话的成员收到该数据报；覆盖网 CIDR 之外的目的由节点发出。Hello 必须为此内部置能力 `l3`；未置该位的 CONNECT Hello 在开启 `h2` 时仍走 mux。关闭 CONNECT 流即结束该前置。覆盖网 IP 跟随 `instance_id` 与 `lease_hold`，与其他前置相同。带同一 `instance_id` 的新 CONNECT 可以保留 NAT 流：回程按覆盖网 IP 查找当前 L3 槽。没有 mux hold。SOCKS、TUN 与操作系统路由仍属客户端本地。

---

## 4. 认证与会话密钥

成员密钥为 `lt_` 加 48 个十六进制字符（24 字节）。节点存储整串的 SHA-256。部署可以让所有成员共用一个令牌；那是配置。

### 4.1 无客户端时钟的证明

认证不使用客户端时钟。时钟不准的主机仍可加入。

```
0x02 || nonce[16] || eph_c[32] || HMAC-SHA256(key, "lft-a2" || nonce || eph_c)[0:16] || Hello
```

`eph_c` 为客户端的临时 X25519 公钥。新 nonce 即新握手。同一 `nonce||eph_c` 落在以节点时钟为键、时长 10 分钟的缓存内，为幂等重试（GET Cookie）。同一 nonce 换了 `eph_c` 则拒绝。

### 4.2 续上

GET 可以在本机出口变更后保持会话、不再发新的 `0x02`（§3.4）。`ws`、`h2`、`quic` 或 `h3` 换路径、GET 换池失败、或进程重启，发送新的 `0x02`，新的临时密钥，同一个 Hello `instance_id`。Hold 按已认证成员加实例把停着的 mux 再挂上。副本故障切换是在新节点上发 `0x02`；覆盖网 IP 跟随 `lease_hold` 与实例。GET 握手后 Status `ticket` 即该 GET 会话标识。空 ticket 表示节点不会 attach（§4.4）。

### 4.3 会话密钥

```
ss = X25519(sk_c, eph_n)
HKDF-SHA256(ikm=ss, salt=nonce, info="loft-v1", L=32)
```

节点第一条消息为 `eph_n[32] || Seal(Status)`。其后 mux 消息只 Seal。`eph_n` 为节点本次握手的临时 X25519 公钥。HMAC 覆盖 `eph_c`，因此窃得的 Cookie 组不成会话：AEAD 密钥需要 `sk_c`，它从未离开客户端。

握手的 Seal(Status) 始终是 `nonce[12] || ChaCha20-Poly1305(key, nonce, plaintext, aad)`（[RFC 8439](https://www.rfc-editor.org/rfc/rfc8439)）。对 ChaCha20-Poly1305、AES-256-GCM、AEGIS-128L 与 HiAE，nonce 都必须对每个会话密钥唯一。其后的记录不得复用已经与该密钥、该算法用过的 nonce。clear 记录不带 nonce，也不带标签。GET 使用 AAD = 会话标识；attach 的前置（§4.4）以及 `ws`/`h2`/`quic`/`h3`/`l3` 上的 `0x02` 使用空 AAD。Attach 共用会话密钥。clear 忽略 AAD。

*说明，非规范。* 一种实现取 32 位随机前缀加 64 位计数器，使停着的 GET 会话继续同一个计数器。握手的 Seal 取该计数器的一个值。其后该密钥上的 AES-256-GCM、AEGIS-128L 与 HiAE 记录接着计数。接收方接受任何唯一 nonce，不要求这种布局。

Status 之后的数据密码是 Hello 与 Status 上的一个字节（§5.1、§5.2）。没有该字节就是 ChaCha20-Poly1305。`0` 表示没有内部 AEAD，只剩该前置的 TLS。`1` 是 ChaCha20-Poly1305，与没有该字节相同。`2` 是 AES-256-GCM：32 字节 HKDF 密钥、12 字节 nonce、16 字节标签，成帧与 ChaCha 相同，为 `nonce[12] || ciphertext`（[RFC 5116](https://www.rfc-editor.org/rfc/rfc5116)）。`3` 是 AEGIS-128L（[RFC 10032](https://www.rfc-editor.org/rfc/rfc10032)）：16 字节数据密钥 `HKDF-SHA256(ikm=session, salt 空, info="loft-v1-aegis128l", L=16)`、16 字节标签，loft 记录仍为 `nonce[12] || ciphertext || tag[16]`。AEGIS-128L Init 使用 16 字节 nonce：四个零字节后接 loft 的 12 字节 nonce。`5` 是 HiAE（[draft-pham-cfrg-hiae-06](https://datatracker.ietf.org/doc/draft-pham-cfrg-hiae/)）：32 字节 HKDF 密钥、16 字节标签，同一 loft 记录。HiAE Init 使用与 AEGIS-128L 相同的 16 字节 nonce 填充。`4`、`7`、`8` 保留。在本规范分配它们之前，它们是未知 id。`6` 与 `9`–`255` 未分配。一把会话密钥只有一种数据密码。

客户端在 Hello 里请求。节点在 Status 里确认恰好一个标识，或者不写该字节。ChaCha20-Poly1305 始终可以，不能关掉。未知标识、策略里没有的标识，或其他不一致，会话留在 ChaCha20-Poly1305。会话仍然建立。前置 `get` 不得确认 `0`、`2`、`3` 或 `5`：CDN 可以终结 TLS，内部 AEAD 就是对这个 CDN 隐藏 mux 的东西。前置 `ws`、`h2`、`quic`、`h3`、`l3` 可以在客户端请求了该标识且节点策略列出它时确认 `0`、`2`、`3` 或 `5`。`connect` 是拼接，没有数据密码。选定 `0` 的会话不得 attach 前置 `get`（§4.4）。AES-256-GCM、AEGIS-128L 与 HiAE 可以 attach `get`：CDN 看到的仍是密文。旧对端不写该字节，留在 ChaCha20-Poly1305。双方都省略该字节时可以互通。这个选择不改变协议版本 `0x0100`。

*说明，非规范。* 运营方如何写下节点策略和客户端请求见 [guide_zh.md](guide_zh.md)。文件名和标志不是交换格式的一部分。

### 4.4 Attach（`0x04`）

会话由 GET `0x02` 建立。后续前置用标签 `0x04` 加入该会话。不得再发第二个 `0x02`。

```
0x04 || u8 sid_len || sid || nonce[16] || u8 front_len || front || HMAC-SHA256(session_key, "lft-a4" || sid || nonce || front)[0:16]
```

`sid` 为 Status `ticket`（GET 会话标识，24 hex）。`front` 为 `ws`、`h2`、`quic` 或 `h3`。HMAC 使用 §4.3 的会话 AEAD 密钥，不是成员令牌。`l3` 与 `connect` 不得 attach。

节点按 `sid` 查找 GET 会话、校验 HMAC，并拒绝该会话上已用过的 nonce（10 分钟缓存，节点时钟）。成功：一条带长度前缀的 AEAD 明文，内含 mux `CmdFront` 及该前置名（空 AAD）。失败：关闭该前置（GET 上为 HTTP 404）。

GET 留在会话中做 keepalive、Leave 和 bulk 回退。Mux bulk 同一时刻只走一个前置（`CmdFront`）。附加前置断开后 bulk 回到 GET：同一密钥、mux、序号，不再发 `0x02`。GET 上行 `CmdFront` 为 `get` 时拆除 attach。

旧客户端忽略非空 `ticket`。旧节点 `ticket` 为空；客户端不得发 `0x04`。没有可 attach 的 GET 会话时，`ws`/`h2`/`quic`/`h3` 上的 `0x02` 握手仍然有效。

Attach 只发生在持有该 GET 会话的节点上。

数据密码为 ChaCha20-Poly1305、AES-256-GCM、AEGIS-128L 或 HiAE 时，AEAD 覆盖 mux。TLS 覆盖到终结器的路径。在 `get` 上终结 TLS 的 CDN 看到的是 mux 密文。数据密码为 clear 的会话不得 attach `get`。attach 上的 AES-256-GCM、AEGIS-128L 或 HiAE `get` 仍是密文。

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

`instance_id` 在客户端持久保存。空则节点在 Status 中签发一个；客户端必须存储它。字符串 ≤ 64 字节。协议版本为 `major<<8|minor`（`0x0100` = 1.0）。能力 `relay` 标记中继干线。能力 `p2p` 标记将宣告监听端口的客户端。

没有 proto/caps 的旧块仍可解码。尾部未知字节必须忽略。`software` 之后若还剩一个字节，那是数据密码请求（§4.3）：`0` 为 clear，`2` 为 AES-256-GCM，`3` 为 AEGIS-128L，`5` 为 HiAE。`4`、`7`、`8` 保留。没有该字节不是 `0`。`controller_pin` 是客户端当前信任的 controller 公钥 SHA-256 的前 8 字节（§10.4）；发送它但不请求密码的客户端将 `inner` 写为 `1`。节点仅用它统计密钥轮换期间已切换到新密钥的设备，它不授予任何权限。`cc` 是拥塞控制请求（§5.4）；发送它的客户端先写 `inner` 和 `pin_len`（未固定密钥时为 0）。再往后的字节必须忽略。旧解码器忽略该请求，留在 ChaCha20-Poly1305。

### 5.2 Status

字段顺序：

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
| dns | u8 n ≤ 8，然后 n × (u8 len \|\| bytes) — 客户端 TUN 的解析器 IPv4/IPv6。空：客户端必须保持操作系统 DNS 不变。 |
| ip6, gateway6 | 可选尾部：各 u8 len \|\| bytes。二者皆空时整段省略（仅 IPv4）。不读它们的解码器必须忽略尾部字节。 |
| header_budget, inflight | ip6/gateway6 之后可选：u16be 编码后 GET Cookie 预算，u8 inflight。任一非零即出现（IPv4 时 ip6/gateway6 为空串）。握手值是现行 GET 配置档（§3.4）内的上限；存活 CmdTune 为准。0 = 配置档默认。inflight 1–96（`tight` 1–16）。 |
| h2_conns, uplink_enc | inflight 之后可选：u8 HTTP/2 连接数（1–4；0 = 客户端保持一条），u8 上行编码（0 base64url，1 Cookie Z85）。任一非零即出现。旧客户端忽略多余字节。 |
| gap_hold_ms | uplink_enc 之后可选：u32be。前置丢失且无 Leave 后，节点保留 mux 流的时长。0 = 客户端默认（8 s）。旧客户端忽略多余字节。 |
| routes | gap_hold_ms 之后可选：u8 n ≤ 16，然后 n × (dst, via)，各为 u8 len \|\| bytes。受管 CIDR：成员背后的实验室局域网（`via` 为该成员的覆盖网 IP，由 `ip route` VIA / `member ID` / `tag NAME` 解析）。节点把 Open `host:port` 拼到该成员。客户端不得安装 `via` 为自己覆盖网 IP 的路由。旧客户端忽略多余字节。 |
| policy | routes 之后可选：紧凑 ACL，使客户端能在直接 P2P 上执行同一套 Allow。`u8 n_own_tags` 然后标签；`u8 acl_default`（0 peers/accept，1 drop）；`u8 n_rules` 然后规则；`u8 n_peers` 然后覆盖网 IP 与标签。空则省略。见到该尾部的解码器必须置 Present。旧客户端忽略多余字节。 |
| session_ttl_ms | policy 之后可选：u32be 存活会话上限。0 = 关。有别于 `lease_sec`（断开后的 IP 保留）。有本字段而无 policy 时，编码器先写空 policy。旧客户端忽略多余字节。 |
| rate_bps | session_ttl_ms 之后可选：u32be 本会话双向批量 `CmdData`/`CmdDgram` 上限，字节每秒。0 = 关。控制与小帧（Open、Ping、ACK ≤ 4 KiB、DNS/ICMP Dgram ≤ 512 B）不整形。由节点执行。有本字段而无 `session_ttl_ms` 时，编码器先写 ttl 0。旧客户端忽略多余字节。 |
| fronts | rate_bps 之后可选：u8 n ≤ 8，然后 n ×（name、path、url），各为 u8 len \|\| bytes。本节点接受的 mux 前置（`get` `ws` `h2` `h3` `quic`）。空 url 为完成 `0x02` 的前置的 host:port。`quic` 路径为空。空列表 = 客户端保留 URI/默认。有本字段而无 `rate_bps` 时，编码器先写 rate 0。旧客户端忽略多余字节。成功 Status 后节点地图为权威；客户端应写入已保存的配置。 |
| edge | fronts 之后可选：u8，GET 配置档（§3.4）。`0` 为 plain，`inner` 也不存在时省略。`1` 为 tight。出现 `inner` 时，即使该字节为 `0` 也必须写出，并写出 `fronts`（n 可以为 0），以免下一字节被读成 `edge`。旧客户端忽略多余字节。 |
| inner | edge 之后可选：u8，此 Status 之后记录的数据密码。仅当 Hello 请求过、策略允许该标识、且完成 `0x02` 的前置不是 `get` 时，节点才写它。`0` 无内部 AEAD。`1` 为 ChaCha20-Poly1305，与省略该字节相同；节点可以不写 `1`。`2` 为 AES-256-GCM。`3` 为 AEGIS-128L。`5` 为 HiAE。`4`、`7`、`8` 保留。没有该字节、未知标识或拒绝，都是 ChaCha20-Poly1305，会话仍然建立。此 Status 的握手 Seal 无论哪种都是 ChaCha20-Poly1305。旧客户端忽略多余字节。 |
| key_roll | inner 之后可选：u16be len \|\| bytes，控制器签名密钥更换期间的 KeyRoll（§10.4）。出现该字段而未协商数据密码时，`inner` 为 `1`（ChaCha20-Poly1305），不改变任何东西。 |
| cc, cc_up, cc_down | key_roll 之后可选：u8、u32be、u32be。双方使用的拥塞控制（§5.4），以及 `2` 时的两个速率（kbit/s）。当 `cc` 不为 `0` 或后面跟 `get_down` 时出现；此时若无 `key_roll`，则以长度 0 写出。旧客户端忽略多余字节。 |
| get_down | cc 之后可选：u32be，GET 响应体上限，字节。0 或省略：256 KiB。下限 16 KiB，上限 1 MiB。出现时先写 `inner`（未协商则为 1）、空 `key_roll` 与 `cc` 0。旧客户端忽略尾部字节。 |
| pad_max | get_down 之后可选：u8，空闲 Pad GET 在途上限。0 或省略：8。1–16，不超过 inflight。客户端不得超过该值，可以更少。出现时先写 `get_down`（0 = 256 KiB）。CmdTune 第 6 字节为存活上限：不得高于此值，可以下调。旧客户端忽略尾部字节。 |

选定协议为两范围交集的最大值。交集为空则码为 `protocol`（0x0203），无 mux。

### 5.3 能力位

| 位 | 名称 | 含义 |
|----|------|------|
| 0 | multi | 同一密钥上多个实例 |
| 1 | resume | `ok_resumed` 与租约保留 |
| 2 | sticky_ip | 密钥上预留的覆盖网 IP |
| 3 | vlan | 密钥上的 VLAN |
| 4 | rules | 交换 ACL |
| 5 | get | GET 前置 |
| 6 | ws | WebSocket 前置 |
| 7 | status | 带码的 Hello/Status |
| 8 | timers | Status 中的 keepalive / idle / reconnect |
| 9 | hello_caps | 本能力块 |
| 10 | reset | CmdReset |
| 11 | quic | QUIC mux 前置 |
| 12 | dgram | CmdDgram |
| 13 | clockless | 无客户端时钟的认证 |
| 14 | ticket | Status `ticket` 为 GET sid；`0x04` attach（§4.4） |
| 15 | decoy | Status 列出源站 |
| 16 | h2 | HTTP/2 CONNECT |
| 17 | h3 | HTTP/3 CONNECT |
| 18 | mask | 目的地形态证书 |
| 19 | relay | 本会话为中继干线 |
| 20 | roster | Status 可以携带经签名的名册 |
| 21 | lists | Status 可以宣告列表序号/散列 |
| 22 | p2p | mesh 时的对等覆盖网 |
| 23 | dns | Status 可以携带 DNS 服务器；gateway:53 为解析器 |
| 24 | connect | HTTP/2 CONNECT 拼接：TCP Open 不经内部 mux |
| 25 | resin | CmdReport 与 resin/draft GET 上行 |
| 26 | hold | mux 流在短暂丢失前置后仍在；以 `0x02` 与同一成员加 `instance_id` 续上 |
| 27 | quic_mark | 诱饵节点上的 quic：Initial 必须携带 loft 标记（§11.3） |
| 28 | h3_mark | 诱饵节点上的 h3：Initial 必须携带 loft 标记（§11.3） |
| 29 | l3 | HTTP/2 CONNECT 承载 IP 数据报（无 mux） |
| 30 | lists_inline | 节点在会话内用 Lists 命令下发地址列表（§6、§10.3） |
| 31 | multi_vlan | 一个端口分配多个网段地址 |

双方均声明 `multi_vlan` 时，Status 可在主 IPv4 前缀长度后附加 `VL`（ASCII）、`u8 flags`、`u16be count`。每个附加地址占 11 字节（`u16be VLAN, u8 prefix, IPv4 地址, IPv4 网关`）。网关全零表示无网关。flags 的位 0 表示主地址也带标签，其余位保留。节点按目的网段选择源地址。mux 内部目标 `loft.udp:0` 携带完整且未分片的 IPv4 UDP 包，仅在本地处理。带标签的端口通过节点转发流量。

节点关闭某前置必须清该位。客户端不使用某前置必须清该位。SOCKS、TUN、CDN 厂商、操作系统、git 与源站主机名不是能力。第 31–63 位在本修订中没有名称（§13.1）。

版本协商：`max(intersection(client.min..client.max, node.min..node.max))`。Status 中的 caps 为节点宣告集。客户端决定使用其中哪些。

### 5.4 拥塞控制

拥塞控制是路径丢包时发送方如何调节发送节奏。它不改变线上任何字节，只改变发送方的时序，因此每一方只把它用于自己发送的数据。只切换 QUIC：TCP 前置上保留内核自身的拥塞控制。标识：`0` 默认（QUIC 实现的），`1` BBR，`2` 固定速率。`3`–`255` 未分配；对未知请求的答复为 `0`。

客户端在 Hello 中请求；对于 `2`，`cc_up` 与 `cc_down` 是它希望发送和能够接收的速率（kbit/s），否则为 0。节点在 Status 中答复双方使用的标识。客户端请求 `0`、节点自身策略不允许该标识、前置为 `get`、或会话下层没有 QUIC（`quic`、`h3` 与经 HTTP/3 承载的 `l3` 有；TCP 前置及经中继干线到达节点的会话没有）时，节点必须答复 `0`。对于 `2`，节点可以把任一速率降到自己的上限，不得提高；速率为 `0` 的方向保持 `0`。不带速率的固定速率请求可以答复为 `1`。

Status 之后，若为 `1`，每一方应以 BBR 调节自己在 QUIC 连接上的发送。若为 `2`，节点以 `cc_down` 发送，客户端以 `cc_up` 发送，任何一方都不因丢包降速；流量控制照常有效。发送方可以比其速率最多快四分之一，以弥补它观察到的丢包比例。双方默认均为关闭。在把异常发送节奏视为特征的网络上，客户端可以保持关闭（§11.7）。

---

## 6. 多路复用

Status 之后，每份 AEAD 明文为帧的拼接：

```
u16be payload_length   0..16384
u8    cmd
u32be stream_id
bytes payload
```

客户端流标识为奇数，从 1 起。节点标识为偶数，从 2 起。存活标识不得复用。Close 或 Reset 之后可以复用。

| cmd | 名称 | 载荷 |
|-----|------|------|
| 1 | Open | 目标 |
| 2 | Data | 字节 |
| 3 | Close | 空 |
| 4 | Ping | 8 字节，原样回显 |
| 5 | Pong | 那 8 字节 |
| 6 | Pad | 忽略 |
| 7 | Reset | u16be 码 |
| 8 | Dgram | Open 目标前缀再加 UDP 载荷 |
| 9 | Leave | 空；stream_id 必须为 0 |
| 10 | Tune | 4 字节：`u8 event \|\| u8 inflight \|\| u16be header_budget`，可选第 5 字节 `h2_conns`，可选第 6 字节 `pad_max`。客户端 event ≠ 0 为一次前置中断（1 `ENHANCE_YOUR_CALM`，2 HTTP 413，3 HTTP 404，4 连接复位，5 HTTP 429，6 其他 GOAWAY），在下一条已经携带 mux 的 GET 上发送一次。节点 event 0 设定存活 GET 的 `header_budget` / `inflight` / `h2_conns` / `pad_max`（字段为 0 = 保持不变）。写 `pad_max` 时若无 `h2_conns` 则先写 0。仅当这些值变化时节点才回复。stream_id 必须为 0。 |
| 11 | Report | `u64be applied`（节点已连续收下的最高 GET 序号）。stream_id 必须为 0。旧客户端忽略未知 mux 命令。 |
| 12 | Front | 前置名（`get`、`ws`、`h2`、`quic`、`h3`）。stream_id 必须为 0。客户端：bulk mux 走该 attach 前置。节点：ack。`get` 把 bulk 交回 GET。 |
| 13 | Lists | stream_id 必须为 0。客户端发：`u64be have \|\| u32be offset`——客户端已有列表的 serial（没有则 0）和要从哪个偏移开始应答。节点发：`u64be serial \|\| u32be total \|\| u32be offset \|\| bytes`——该成员已签名列表体（§10.3）的一段，`total` 为整个列表体的长度。`total` 为 0 表示节点没有比 `have` 更新的列表。仅在 `lists_inline` 位（§5.3）下使用。 |

**Resin 与 draft。** mux 帧为 resin 或 draft。

- **Resin** 包括 Open、Data、Ping、Pong、Leave、Tune、Report、Front、客户端发的 Lists、Close、Reset，以及发往端口 53 的 Dgram。发生临时错误时，客户端必须保留未确认的 resin 帧并使用原 GET 序号重传。Data 中的字节已经由 mux 从应用接收。
- **Draft** 包括 Pad、节点发的 Lists 和其他 Dgram。缺少 Lists 某一段的客户端从第一个缺失字节的偏移重新请求。

一次 mux Pull 最多产生三个 GET 序号。控制帧先发，其次是 Data 和普通数据报，最后是 Close/Reset。Close 不得与同一流的 Data 共享 Cookie。Report 只确认上行数据。若响应丢失，客户端必须用原 GET 序号重试并携带未确认的 resin 帧。若没有这些帧，则发送 Pad。节点必须只应用每个序号一次，并在重试时返回缓存的响应。若响应已过期，节点必须返回错误，以免流中缺失字节。若干 inflight GET 上的首次 HTTP 404 是 CDN 或反向代理噪声：客户端必须重试这些序号，不得丢弃会话。同一 GET 序号上三次 **重试** 404 表示源站已丢失该 sid：客户端必须忘记该 sid，不得继续重试。对存活 stream_id 的重复 Open 必须忽略。

Open 目标：`u16be host_len || host || u16be port`。Dgram 载荷为该前缀加数据报。

Leave 结束 mux 会话。stream_id 为 0。载荷为空。节点必须关闭 mux 会话、卸下覆盖网对端，并释放租约。该对端不再在线。`lease_hold` 仍为同一 `instance_id` 保留 IP。同一批次中 Leave 之后的帧可以忽略。尚未处理 Leave 的实现必须忽略该命令（未知 mux 命令必须忽略，且不得复位会话，§13.2）。*说明，非规范。* 一种实现把卸下叫做 Detach，把释放租约叫做 Release，并清掉标志 `Online`。CmdClose 结束一条流；它不结束会话。

实现必须把帧打成批次（每份 AEAD 明文约 1–16 KiB）。缓冲压力下不得丢弃 Data：施加反压。每流接收缓冲至少 64 KiB、至多 256 KiB。无法完成的 Open 以 Reset `stream_refused`（0x0501）。Ping 间隔为 `keepalive_ms`。空闲超时为 `idle_ms`。在 `get` 上，Pad 使 AEAD 前明文约 400–600 字节。

长度前缀包装（`h2`、`quic`、`h3`、`ctl`）：`u32be length || payload`，至多 1 MiB。AEAD 内的 mux 载荷仍 ≤ 16384。

---

## 7. 成员、实例与定时器

成员是一把密钥。实例是客户端生成并本地保存的标识。空实例：节点在 Status 中签发一个；客户端持久保存。

同一实例重连得到 `ok_resumed` 与同一覆盖网 IP。`multi` 关闭时第二个实例得到 `auth_already_online`。`multi` 开启时，后续实例得到池地址，直至 `multi_limit`（默认 8），然后 `auth_limit`。密钥上的粘滞 IP 给第一个实例。

断开后，`lease_hold_ms`（默认 45 s）为该实例保留 IP。Leave 立即把该对端标为不在线；保留的只是供续上的 IP 预订。没有 Leave 就消失的 GET 会话保持在线，直至节点再次见到该会话。

Hello 与 Status 都宣告 `hold` 时，意外丢失前置（无线电间隙，或导致 Park 的路径变更）在 `gap_hold_ms`（默认 8 s）内不得关闭 mux 流。在 GET 上以同一 sid 更换 HTTP/2 不算丢失。Park 的客户端以新的 `0x02` 与同一 `instance_id` 重拨；节点仅为匹配新证明的成员重新挂上停着的 mux。内部 TCP 保持。`gap_hold_ms` 内无续上，节点关闭 mux。Leave 仍立即关闭。

客户端可以在已知间隙附近本地暂停 draft；resin 仍发送。该暂停不是协议字段。

默认：握手 10 s，空闲 120 s，keepalive 15 s，租约保留 45 s，间隙保留 8 s，重连最小 200 ms、最大 8 s，8 s 内 5 次快速尝试，然后指数退避。

---

## 8. Status 码

数值稳定。名称可以增长。编号不移动。

| 码 | 名称 | 含义 |
|----|------|------|
| 0x0000 | ok | 新租约 |
| 0x0001 | ok_resumed | 同一实例，同一 IP |
| 0x0101 | auth_bad_key | 未知密钥 |
| 0x0102 | auth_revoked | 密钥轮换或删除 |
| 0x0103 | auth_expired | 加入 TTL |
| 0x0104 | auth_not_authorized | 成员停用 |
| 0x0105 | auth_limit | multi_limit |
| 0x0106 | auth_already_online | multi 关，另有实例 |
| 0x0107 | auth_instance | 坏的实例 id |
| 0x0108 | auth_clock | 时间戳偏差（clockless 时不用） |
| 0x0201 | net_disabled | 网络关闭 |
| 0x0202 | net_unknown | 错误网络 |
| 0x0203 | protocol | 无共同版本 |
| 0x0204 | rate_limit | 握手过多 |
| 0x0205 | timeout | 握手或空闲 |
| 0x0206 | internal | 节点故障 |
| 0x0301 | ip_pool | 地址池耗尽 |
| 0x0302 | ip_conflict | 粘滞冲突 |
| 0x0303 | vlan_denied | VLAN 不允许 |
| 0x0401 | policy_drop | ACL 或枢纽隔离 |
| 0x0501 | stream_refused | Open 失败 |
| 0x0502 | stream_reset | 对端 Reset |

非 OK 的 Status 禁止 mux。GET 认证上的 HTTP 404 视为 `auth_bad_key`。表中没有的码在本修订中没有名称（§13.3）。

---

## 9. 覆盖网

节点加载网络文档（CIDR、网关、成员、ACL）。覆盖网 IP 与 VLAN 出现在 Status。对覆盖网 CIDR 内地址的 Open 按 `peers` 转发：

| peers | 覆盖网 Open |
|-------|-------------|
| hub | Reset `policy_drop`。互联网 Open 不变。对成员背后受管 CIDR 的 Open 仍拼接。 |
| mesh | 拼接到对端会话：在该成员上 Open `127.0.0.1:port`。 |
| vlan | 同 mesh，仅当两端共享 VLAN。 |

枢纽拼接：接收客户端接受该流并拨打本机端口。

网络上的 `p2p` 对 mesh 与 vlan 默认开启。开启时，Status 携带至多 16 条对等提示（覆盖网 IP、TLS 观察到的主机、监听端口、VLAN、32 字节 X25519 公钥）。带 Hello 能力 `p2p` 的客户端在 TCP 上监听，以 Open `loft.peer:<port>` 加该流上 32 字节 X25519 公钥宣告，并可以在回退到枢纽拼接前拨打 `host:port` 并执行下面的加密握手。该 TCP 连接上没有明文，也没有任何固定字节：

```
initiator → e_pub[32] || Seal(k1, head, aad = e_pub) || pad
            head = src_ipv4[4] || dest_port u16be || at u64be || proof[16] || cipher u8 || pad_len u8
responder → r_pub[32] || Seal(k2, cipher u8 || pad_len u8, aad = r_pub) || pad
each way  → Seal(k, len u16be) || Seal(k, data[len])        len ≤ 16384
```

`e` 与 `r` 是每个连接新生成的 X25519 密钥。线上 `e_pub` 与 `r_pub` 的最高位是随机的；X25519 忽略该位。`s` 是通过 `loft.peer` 宣告的成员 P2P 密钥。`ss` = X25519(s_发起方, s_应答方)，`es` = X25519(e, s_应答方)，`ee` = X25519(e, r)。`k1` = HKDF-SHA256(ikm = es, salt = e_pub, info = "loft p2p hello", L = 32)，`k2` = HKDF-SHA256(es, salt = e_pub || r_pub, info = "loft p2p reply", L = 32)。数据密钥为 HKDF-SHA256(ee || es || ss, salt = e_pub || r_pub, info = "loft p2p data", L = 64)：前 32 字节用于发起方 → 应答方，其余用于反方向。AEAD 为 ChaCha20-Poly1305。握手中的封装使用全零 nonce，因为每个这样的密钥只封装一次；数据的 nonce 为每个方向一个 96 位小端计数器，从 0 开始，每封装一次加一。`proof` = HMAC-SHA256(ss, "loft p2p proof" || e_pub || src_ipv4 || dest_port || at)[0:16]，`at` 为 unix 秒，`pad` 为 `pad_len` 个随机字节。头部中的 `cipher` 是发起方请求的数据密码，应答中的 `cipher` 是应答方选定的密码，id 与 Hello 的 `inner` 字节相同（§4.3）。本修订版对 P2P 只定义 `1`（ChaCha20-Poly1305），保留 id 同样不会被选中：应答方对任何请求都必须回答 `1`，且永远不选 `0`，因为直连之下没有 TLS；收到其他回答时发起方必须关闭连接。

应答方打开头部，在其提示中查找 `src_ipv4` 并用该成员的密钥校验 `proof`，要求 `at` 与自身时钟相差不超过 60 秒，并拒绝过去 120 秒内已接受过的 `e_pub`（清除最高位后比较）。任何失败都关闭套接字；发起方随后使用枢纽拼接。`p2p: false` 的客户端必须只用枢纽拼接。经中继观察到的主机是中继；直接尝试于是失败，改用枢纽拼接。Status 携带 policy 时，发起方与应答方在拼接本机端口前必须应用与枢纽拼接相同的 Allow。没有 policy 的 Status（旧节点）跳过该检查。

每条提示记录为 `u8 ip | ip | u8 host | host | u16be port | u16be vlan`，然后可选 `u8 32 | pub[32]`。解码器必须把随后不是 32 的字节视为下一字段（较旧的块，或尚未宣告公钥的对端）。

ACL 规则为首次匹配，`accept` 或 `drop`。空规则仍应用 `peers`。分组字段：源、目的、源 VLAN、目的 VLAN、源标签、目的标签、到网关、已路由（目的匹配经成员的 `ip route`）。地址记号：`any`、`host <IP>`、CIDR、`tag NAME`（`group` 为同一记号）。`ip access-list overlay` 下的 `default deny` 保留到网关的流量，其余丢弃，除非有 permit 匹配。TCP Open 与覆盖网 ICMP 走同一条 Allow 路径。`ip route DST` 下一跳为覆盖网 IP、`member ID` 或 `tag NAME`（第一个存活成员，否则粘滞 IP）。

覆盖网 ICMP echo 为发往 `dst:1` 的 CmdDgram（IP 协议 ICMP），载荷为 IPv4 分组。节点应答网关地址。其他覆盖网目的跟随 `peers`（hub 丢弃成员到成员；mesh/vlan 拼到该成员）。对覆盖网 CIDR 外地址的 echo 由节点作为真实 ICMP echo 发出；应答以 CmdDgram `session-ip:1` 返回。客户端对本覆盖网 IP 的 echo 在本地应答，不得为其他覆盖网或互联网地址伪造应答。节点必须将会话覆盖网 IP 视为分组源（Darwin utun 哑地址 `169.254.8.1` 被改写）。客户端可以在 echo-reply 上恢复该哑地址，使内核匹配 ping 套接字。

---

## 10. 控制器与中继

控制器持有密钥、租约、ACL 与签名。中继终结外部 TLS，并把 TLS 之后的 HTTP 复制到干线会话：Open `hub:1` 或 `hub:2`。内部 mux AEAD 与 FinishAuth 留在控制器上；中继不解密覆盖网帧，不存储成员密钥。只有带能力 `relay` 的 Hello 可以 Open `hub:*` 或 `ctl:1`。成员不得置该位（它不是前置）。中继置该位。中继用中继密钥通过 `0x02`：控制器为某一个中继 id 签发、并与成员密钥分开保存的密钥。控制器必须只为其中继名单上 id 的中继密钥、且 Hello 带能力 `relay` 时开干线；不得把中继密钥当成员密钥接受，也不得把成员密钥当干线接受。干线不获得覆盖网地址。能力 `hold` 与续上 `0x02` 独立于该位。*说明，非规范。* 一种客户端在 Hello 中省略该位。中继角色的 Go 节点经 ExtraCaps 置位，并从 `relay.key` 读取自己的密钥；控制器把中继密钥存在 `relays.keys`，其 SHA-256 写在 `node.conf` 的 `relay` 行上。见 [guide_zh.md](guide_zh.md)。成员认证与覆盖网 IP 仍在控制器上。

```
client ──TLS──► relay ──trunk (mux hub:1|hub:2, ctl:1)──► controller
                     ▲
                     成员密钥从不存储在中继上
```

### 10.1 名册

Ed25519 覆盖体：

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

然后 `u8 pub_len || pub || u16be sig_len || sig`。签名为体上的 Ed25519。公钥 32 字节。签名 64 字节。

存活名册为 `advertise`（id `self`）加上未 drain、正在发心跳的中继。三次错过心跳（默认间隔 10 s）或死亡的 `ctl` 流移除该中继并递增序号。

认证后获取：Status `roster`。认证前获取：`GET {roster_path}`（默认 `/static/v3/manifest.json`），JSON `{"v":1,"p":"<base64url>"}，控制器密钥更换期间再加 `"r":"<base64url KeyRoll>"`（§10.4）`，`Cache-Control: public, max-age=60`。该 GET 在 CDN 或持有真实证书的主机上成功。没有会话 HMAC 的诱饵拼接 IP 被转发到源站。文档不得包含成员令牌。客户端必须拒绝签名者与已钉控制器公钥不符的名册。接受未知签名者是运营方的选项，默认关闭。*说明，非规范。* 一种客户端把钉住写成 `controller_pub`，把该选项写成 `tofu`。见 [guide_zh.md](guide_zh.md)。

### 10.2 机群（`ctl:1`）

每条消息 `u32be length || u8 type || body`。

| type | 名称 | 体 |
|------|------|----|
| 1 | enrol_req | id, url, decoy, fronts |
| 2 | enrol_ok | 经签名的切片 |
| 3 | enrol_no | u16be 码, reason |
| 4 | beat | load u8, conns u32be, program, uptime_s u32be |
| 5 | slice | 经签名的切片 |
| 6 | drain | id, u8 |
| 7 | key_roll | KeyRoll（§10.4）；控制器密钥更换期间在 enrol_ok 之前发送 |
| 8 | state | 仅发给备用控制器：以命名文件表示的控制器状态（u8 n，然后 n × (u8 name_len \|\| name \|\| u32be len \|\| bytes)），在 enrol_ok 之后发送，任何变化时再次发送 |
| 9 | takeover | Takeover：发送方所知的最新控制器代次。中继在 `enrol_req` 之前首先发送；控制器在 `enrol_ok` 之前发送自己的 |

切片（体上的 Ed25519）：serial, id, url, decoy, fronts, drain, weight, beat_ms u32be, expires unix u64be，然后与名册相同的 pub 与 sig。`enrol_req` 的 id 必须等于干线所用密钥对应的中继 id，以免一个中继冒充另一个。中继必须用安装时拿到的控制器公钥校验每个切片，并必须拒绝由其他任何密钥签名的切片。登记拒绝：1 未知 id，2 格式错误，3 重复，4 停用。*说明，非规范。* 中继名单、中继密钥，以及按中继覆盖 URL、decoy、fronts、weight 的配置名，见 [guide_zh.md](guide_zh.md)。

机器与证书的置备在本协议之外。

备用控制器是被控制器标记为备用的中继。控制器必须只把 `state` 发给密钥属于被标记为备用的中继的干线。*说明，非规范。* 状态包含什么、备用如何接手属于部署问题；本仓库的做法见 [guide_zh.md](guide_zh.md)。

接手的备用持有控制器自己的密钥，因此仅凭签名无法将其与旧控制器区分。为此每次提升都用控制器密钥签发一条 Takeover：`"lft-take" || u64be epoch || u64be at || u8 len || by || sig[64]`。`epoch` 比备用所知的最新代次大一，`at` 为 unix 秒，`by` 为备用 id。持有 Takeover 的控制器必须在 `enrol_ok` 之前以 `takeover` 消息发送它。中继必须保存所见过的最新有效 Takeover（由其固定信任的密钥签名），并必须在每个 ctl:1 流中把它作为第一条 `takeover` 消息发送。收到 epoch 高于自身的有效 Takeover 的控制器已被替换：它必须停止作为控制器工作。中继必须拒绝代次低于其所见最新代次的控制器。拥有多个控制器地址的中继应当定期向每个地址发送其 Takeover，使回来的旧控制器即使没有干线落到它上面也能得知被替换。

中继是其控制器列表中每个备用的见证者：它告诉每个备用自己是否连得上控制器，使备用能区分控制器失联与自身链路中断。报告为 `"lft-wit" || u8 id_len || id || u64be at || u8 sees || mac[16]`，其中 `at` 为 unix 秒，中继连得上控制器时 `sees` 为 `1`，`mac` 为以中继密钥对其前全部内容计算的 HMAC-SHA256 的前 16 字节。中继在 TLS 内把它作为 HTTP/1.1 `POST /api/v1/health` 的正文发到备用的公网地址，ClientHello 与成员一样用中继密钥标记（§3.1），因此备用会自己处理该连接而不是交给 decoy。中继应当保持一个连接，大约每 10 秒发送一次报告并带随机抖动，而不是每次新开连接。报告能用其副本中该中继 id 的密钥验证且与备用时钟相差不超过 30 秒时，备用回答 `204`，否则回答 `403`。报告不得出现在 TLS 之外。

### 10.3 地址列表

控制器可以发布具名地址列表。名称没有协议含义。客户端把名称映射到 `direct`、`via` 或 `drop`。主机匹配多个已映射列表时，先 drop，再 direct，再 via。未匹配的目的使用客户端默认（应该为 `via`）。

体（Ed25519，与名册同一密钥）。客户端必须拒绝签名者不是其为名册接受的控制器密钥的列表，也必须拒绝 serial 低于已持有列表的列表：列表决定哪些流量绕过隧道，而且常常经由 CDN 获取。

```
u64be serial
u8 nsets
repeat:
  name               (u8+bytes)
  u16be n
  repeat n: u8 kind, u16be+bytes value
```

Kind 1 精确域名，2 后缀，3 CIDR。然后公钥与签名同名册。

Kind 4–6 是配置文件元数据，永不匹配主机或 IP。4 `dir`：运营方给该集合的方向，`via`、`direct` 或 `drop`。5 `label`：集合的显示名（UTF-8）。6 `dns`：`direct` 集合中名称的本地解析器，IP 或 DoH URL。名称为空的集合是配置文件头：其中没有地址，kind 5 为配置文件名，kind 6 为 DNS 提示。接收方必须忽略未知 kind，且不得因此拒绝列表。把列表显示为运营方配置文件的客户端从 kind 4 取集合方向；没有 kind 4 的集合按上文自行映射。重叠时 drop、direct、via 的顺序不变。

Status 携带 `lists_serial` 与已签名块的 SHA-256。节点可以给不同成员下发不同列表（成员配置文件）；此时 Status 中的 `lists_serial` 与散列指该成员的列表，它们都用同一个控制器密钥签名。

节点声明了 `lists_inline` 时，序号或散列更新的客户端在会话内用 Lists 命令（§6）请求列表体，且不应再获取 `lists_path`。节点分段应答。客户端拼出 `total` 字节的列表体，必须用 Status 中的散列核对 SHA-256 并验证签名，之后才替换自己的列表。偏移不是客户端所请求的、或 serial 不同的分段一律丢弃。没有 `lists_inline` 时，序号或散列更新的客户端获取 `GET {lists_path}`（默认 `/static/v3/lists.json`）。带 `lists_inline` 的节点可以不再通过 GET 提供列表；此时该路径和其他路径一样交给源站。

名称匹配不区分大小写。*说明，非规范。* 运营文件如何书写后缀或 CIDR，见 [guide_zh.md](guide_zh.md)。SOCKS 匹配主机名。TUN 匹配 IP（CIDR）。

### 10.4 控制器密钥更换

控制器可以更换签名密钥，而不必为钉住旧密钥的客户端重新签发。旧密钥签署一份 KeyRoll：

```
"lft-roll" || serial u64be || not_after u64be（unix 秒）|| old_pub[32] || new_pub[32] || Ed25519(old_pub 的密钥, 之前的全部字节)[64]
```

此后控制器用新密钥签署名册、列表和切片，并在 `not_after` 之前发布 KeyRoll：Status 的 `key_roll`、名册 manifest 的 `"r"` 字段（base64url，无填充），以及 `enrol_ok` 之前的 ctl 消息 `key_roll`。客户端或中继只有在签名能用 `old_pub` 验证、`old_pub` 是它当前信任的控制器密钥、`not_after` 未过、且 `serial` 大于任何已应用的 KeyRoll 时，才必须接受它；随后必须改为信任 `new_pub`。它应当保存已应用的结果，使从 `old_pub` 开始的重启再次落到 `new_pub` 上。在 `not_after` 之前没见到 KeyRoll 的客户端仍停留在 `old_pub`，需要运营方给它新密钥。*说明，非规范。* 本仓库中：`loft-node -roll-key 天数` 或面板；控制器保存 `controller.roll`，客户端保存 `controller.rolls`，中继保存 `controller.pub`。

---

## 11. 安全考虑

CDN、反向代理或 TLS 终结器能观察到什么，以及握手依赖哪些检查。还有谁能读到成员密钥、覆盖网地址和名册，见 §12。

| 观察者 | 所见 |
|--------|------|
| 没有成员密钥的 TLS 终结器 | 到源站的 HTTPS，或目的地形态证书（伪装）；ChaCha20-Poly1305、AES-256-GCM、AEGIS-128L 与 HiAE 上 mux 为 AEAD 密文 |
| 协商了 clear 的直连前置上的 TLS 终结器 | mux 明文。前置 `get` 不协商 clear |
| 没有节点私钥 `P` 的中间盒 | Chrome 长度的 32 字节 `session_id`；没有 `P` 则 sid v3 不可区分 |
| 窃得成员密钥的持有者 | sid v2 ClientHello；不是 sid v3 |
| 没有有效 sid 的主动探测 | 已配置源站（存活证书与字节） |
| 同时持有 AEAD 会话密钥的 TLS 终结器 | mux 明文（在本协议之外） |

### 11.1 握手

与当下浏览器匹配的 ClientHello 通过银行与门户前已经部署的同一套 JA3/JA4 过滤器。私有 ALPN、私有 GREASE 模式或 Go 默认密码套件列表会标出非浏览器。因此 QUIC ALPN 为 `h3`。*说明，非规范。* 一种客户端用 uTLS 构造该 ClientHello。见 [guide_zh.md](guide_zh.md)。

`session_id` 为 32 个看似随机的字节。sid v3 为与节点静态 X25519 的 ECDH 下的 HKDF；中间盒需要该私钥才能标出这些 ClientHello。窃得的成员密钥只标出 sid v2。伪装节点不在诱饵 SNI 上准入 sid v2，因此该密钥标不出携带诱饵名的 ClientHello。两种秘密都没有的中间盒看到的是 Chrome 已经发送的同长度串。

伪装出示目的地形态的 ECDSA P-256 叶子与 `ecdsa_secp256r1_sha256` CertificateVerify，序列号绑定到同一 ECDH。核验公开 CA 链的中间盒不会接受该叶子；检查名称、日期与签名方案的中间盒看到目的地典型值。ClientHello 提供 X25519MLKEM768 时，ServerHello 选择该群组。loft 路径上的应用记录长度应该跟随从源站采样的样式。只拼接的节点跳过伪装。叶子在两种情况下都不在 WebPKI 之内。

### 11.2 目的地

只服务 loft 的 IP 是单点故障。CDN 主机名，或已经服务站点的源站，才是预期前置。中继的存在使地址可以离开名册，而成员身份留在控制器上。

没有密钥的探测看到源站。把源站主机名或 IP 撤出服务是运营决定，不是协议常量。

### 11.3 主动探测

没有有效 `session_id` 就打开 TLS 的扫描器拼接到已配置源站，包括自身 SNI（CT / 反向 DNS 主机名）、空 SNI，以及首包不是 TLS ClientHello 的情况。它收到源站的存活证书与字节。该 IP 上的 UDP 转发到同一源站，因此 QUIC 探测看到目的地，而不是 loft。例外是带标记的 loft QUIC v1 Initial。其源连接 ID 为 20 字节 `HKDF-SHA256(secret, salt = client_random, info = "loft-quic-v3")`，其中 client_random 为临时 X25519 公钥（最高位随机），secret 为 ECDH(该临时密钥, `mask_pub`)。没有 `mask_pub` 的客户端使用 info `loft-quic-v2`，以成员密钥为 secret。节点用公开 Initial 密钥打开 Initial（[RFC 9001](https://www.rfc-editor.org/rfc/rfc9001) §5.2），检查标记，将每个 client_random 单次持有 10 分钟，并把该客户端地址交给其 quic/h3 前置。TCP `client_random` 在同样的 10 分钟内单次使用；重复则拼接。伪装节点上的 QUIC 标记只有 v3（`quic_mark` / `h3_mark`）：v2 Initial 转发到源站。节点自身的连接 ID 携带 HMAC，因此来自新地址的短头分组仍留在 loft。此类节点宣告 `quic_mark` / `h3_mark` 而非 `quic` / `h3`；不打标记的客户端不得使用它们。构成 sid v3 需要 `mask_pub`；覆盖网 Hello 仍需要成员密钥。例外是 CDN 源站拉取：已配置的 `cdn_peers` CIDR 可以在自身 SNI 上以节点证书完成 TLS，无需 sid。

没有有效 Cookie 的 GET 返回带 HTML 的 404。未知成员密钥下格式正确的 `0x02` 得到同样的 404。名册与静态资源是普通 GET。列表也是，除非节点已把它们移入会话（`lists_inline`，§10.3）。

### 11.4 重放与时钟

Auth `0x02` 为 nonce、临时 X25519 公钥，以及成员密钥下的 HMAC。缓存 TTL 内同一 `nonce||eph_c` 为幂等重试。新 nonce 即新握手。客户端时钟不用。副本接受新的 `0x02`；它们不共享此缓存。

### 11.5 名册与列表

经签名的名册是 CDN 路径上的公开文件。能 GET 该路径者即可读存活前置。成员密钥不在其中。钉住控制器公钥的客户端拒绝被替换的密钥。首次使用信任关闭：除非运营方打开该选项，客户端不得钉住未知签名者（§10.1）。

通过 GET 下发的列表，任何知道路径的人都能读取，固定路径本身也是明显的特征。使用 `lists_inline` 时，列表体只在会话 AEAD 内发给已认证的成员，且每个成员可以拿到不同的列表。两种情况下，控制器签名都让节点、relay 或 CDN 无法替换决定哪些流量绕过隧道的规则。

### 11.6 覆盖网

枢纽隔离是成员到成员 Open 上的 Reset `policy_drop`。Mesh 经节点拼接。P2P 是使用 TLS 观察到的主机的可选 TCP 尝试；NAT 与中继使该尝试失败，随后使用枢纽拼接。直接 P2P 使用 Status policy，ACL 与节点相同。控制器持有成员密钥散列、租约与覆盖网地址。其他成员在 Open 某对端时得知其覆盖网 IP（mesh/vlan）。`p2p` 开启时，Status 对等提示还携带 TLS 观察到的主机、监听端口与 X25519 公钥。直接 TCP 由对密钥加密并认证（§9），其中没有任何固定字节。`session_ttl_ms` 为存活会话上限；`lease_sec` 为断开后的 IP 保留。带同一 `instance_id` 的新 `0x02` 开始新的 TTL。

### 11.7 本协议之外

拥塞控制（§5.4）在时序上可见：丢包时仍保持速率、或节奏与周围操作系统不同的发送方可能显得突出。默认关闭，是否请求由客户端自行决定。

已持有成员密钥的 TLS 中间盒不在范围内。路径上不存在任何许可目的地的情形不在范围内。同时持有内部覆盖网密钥的 TLS 终结器看到 mux 明文。协商了 clear 的直连前置会把 mux 明文交给它的 TLS 终结器，而不需要那把密钥。这些情形在本协议之外。

---

## 12. 隐私

loft 不是 mixnet。路径看得到一条 TLS 1.3 会话。控制器看得到成员、租约和覆盖网地址。终结 TLS 的中继看得到客户端地址和 TLS 之后的 HTTP 字节。它不持有成员密钥，也不解密 mux 帧。

| 数据 | 谁能读 |
|------|--------|
| 成员密钥 | 成员与控制器。名册、地址列表和中继都不携带它。 |
| 控制器签名密钥 | 控制器。持有公钥的客户端拒绝被替换的签名者。钉住未知签名者默认关闭，除非运营方打开该选项（§10.1）。 |
| 覆盖网 IP、VLAN、租约 | 控制器。mesh 或 vlan 把 Open 转到另一成员时，该成员得知对方的覆盖网 IP。`p2p` 开启时，Status 对等提示还携带该覆盖网 IP、TLS 观察到的主机、监听端口和 X25519 公钥（§11.6）。 |
| mux 明文 | 会话密钥的持有者。没有该密钥的 TLS 终结器在 ChaCha20-Poly1305、AES-256-GCM、AEGIS-128L 与 HiAE 上看到的是 AEAD 密文（§11）。前置 `get` 不协商 clear，因此在 `get` 上终结 TLS 的 CDN 得不到 mux 明文。协商了 clear 的直连前置把 mux 明文交给该前置的 TLS 终结器。 |
| 名册 | 任何能 GET 该公开路径的人。`Cache-Control: public`。这不是成员目录。 |
| 地址列表 | 通过 GET：任何知道路径的人（`Cache-Control: public`）。使用 `lists_inline` 时：只有节点在会话内下发给的那个成员（§10.3）。 |
| `get` 上的大小与时序 | 终结该 TLS 的 CDN 或反向代理，包括 Cookie 长度。内部 AEAD 仍然隐藏 mux 明文。 |

成员密钥、控制器签名密钥和覆盖网地址规划是部署秘密。公布名册并不公布它们。

---

## 13. 登记与扩展

本文是能力位、mux 命令和 Status 码的登记处。本文尚未赋值的号码，要么保留给本规范的后续修订，要么是实验用。分叉若把保留值用作自己的含义，会与日后的赋值冲突。实验值只在双方于本协议之外另行约定该含义时才安全。

能力字段是无符号 64 位集合。第 63 位不是符号位。

### 13.1 能力位

| 位 | 类别 |
|----|------|
| 0–30 | 已赋值（§5.3） |
| 31–47 | 保留 |
| 48–63 | 实验 |

保留位不得用于本规范尚未赋值的含义。本规范从第 31 位向上赋值。实验位不得向未另行约定该含义的对端置位。接收方必须忽略自己未实现的位。未知位不使握手失败。接收方不得因此复位会话。

### 13.2 mux 命令

命令是一个字节。

| cmd | 类别 |
|-----|------|
| 0 | 保留，不使用 |
| 1–13 | 已赋值（§6） |
| 14–191 | 保留 |
| 192–255 | 实验 |

接收方未实现的命令必须忽略，且不得因此复位会话（§6）。该规则覆盖保留值与实验值。发送方不得使用保留命令。实验命令不得发给未另行约定该含义的对端。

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

已经赋值的号码不挪动。后续修订在保留槽里增加名称。它不把实验值收作标准含义。

---

## 14. 限制

| 限制 | 值 |
|------|----|
| mux 载荷 | ≤ 16384 |
| Hello/Status 字符串 | ≤ 64 |
| 名册 URL | ≤ 255 |
| inflight GET | `plain` 1–96（默认 8），`tight` 1–16 |
| GET Cookie 预算 | 编码后 16 KiB（`plain` 与 `tight`）；HTTP 413 下限 1024 |
| GET 握手超时 | 20 s |
| GET 数据超时 | `plain` 15 s；`tight` 6 s |
| GET 节点 mux 保持 | 不得超过 1 s |
| GET 非 Puller 等待 | `plain` 5 s；`tight` 1 s |
| GET 体 | 默认 256 KiB（Status `get_down`）；下限 16 KiB，上限 1 MiB |
| 每会话流数 | 应该 ≤ 256 |
| AEAD 批次 | ≤ 48 KiB（`ws`），≤ 头预算（`get`） |
| GET 填充明文 | AEAD 前约 400 字节 |
| 长度前缀包装 | ≤ 1 MiB |
| 对等提示 | ≤ 16 |
| 名册条目 | ≤ 255 |
| 每条目前置 | ≤ 16 |
| nonce 缓存 | TTL 10 min；超过 50 000 条则清扫 |
| canary_pad | 0–2048 |
| gap_hold_ms | 0–600000（默认 8000） |
| rate_bps | 0 = 关；否则字节/秒，u32 |
| fronts | n ≤ 8；name/path/url 各 ≤ 64 |
| 列表体（Lists 中的 `total`） | ≤ 4 MiB |
| 节点发的 Lists 分段 | ≤ 16368 字节 |

---

## 15. 版本

协议版本 1.0（`0x0100`）不随实现版本字符串变化。主版本提高表示不兼容的成帧或认证。次版本提高增加能力；旧客户端仍能交谈。握手选择两范围中的最高版本。数据密码字节（§4.3）是可选尾部。它不提高 `0x0100`。次版本提高从保留范围分配能力位（§13.1）。实验值（§13）不是本规范扩展自身的方式。

实现版本是 Hello 与 Status 上的字符串。省略 git 散列。程序名与 semver 在路径上已足够。

客户端必须至少实现 `get` 或 `ws`、mux 与认证。将经 CDN 或 TLS 终结器运行、或在 mesh 网络中运行的客户端，必须实现名册获取、诱饵、伪装、列表与覆盖网转发。

---

## 16. 测试向量

除加引号者外，所有值为 hex。*说明，非规范。* 一种实现在 `internal/crypto/vectors_test.go` 与 `internal/transport/vectors_test.go` 中校验下列向量。X25519 标量为 RFC 7748 clamping 之前的原始 32 字节。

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

成员密钥形态：`lt_` + 48 个小写十六进制。节点存储的是整串的 SHA-256。

### 16.2 认证 `0x02`

成员密钥 `"lt_4576657279206c6574746572206973207072697661746521"`。HMAC 密钥为整串的 ASCII 字节（51 字节）。`nonce` 为 `554448522d313934382d4172742d3132`。客户端临时标量 `sk_c` 为 `4576657279206c657474657220697320707269766174652e204172742e203132`。

Hello：版本 1，空 `member_id`，`instance_id` `"0123456789abcdef01234567"`，`proto_min` = `proto_max` = `0x0100`，caps `0x060077e0`（get、ws、status、timers、hello_caps、reset、dgram、clockless、ticket、resin、hold），program `"loft"`，software `"1.0.28"`，无数据密码字节。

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

握手走 GET，因此 AAD 为该 24 字符会话标识的 ASCII。Seal nonce 为 `55444852 0000000000000001`（§4.3 的前缀与计数器）。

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

### 16.6 Roster 与地址列表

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

同一密钥下的运营方配置文件：serial 20261027，集合 `""`（kind 5 `"RU direct"`，kind 6 `"77.88.8.8"`）、`"ru"`（kind 4 `"direct"`，kind 5 `"Russia"`，kind 3 `"5.255.255.0/24"`，kind 2 `"yandex.ru"`）、`"ads"`（kind 4 `"drop"`，kind 2 `"doubleclick.net"`）。列表体 218 字节。

```
lists   00000000013528a30300000205000952552064697265637406000937372e38382e382e38027275000404000664697265637405000652757373696103000e352e3235352e3235352e302f323402000979616e6465782e727503616473000204000464726f7002000f646f75626c65636c69636b2e6e6574200fd3ecac78db360ace8ab85e4d92d897feb4a5e8565421ee9dcc6efbaf63ae05004035dbe6002c80709d7a5f7e7d8430bc17e8ec036925b7df8bfa99b85c4c2f6eb1dce5d661b66a8c779db891c5e922456c753daef8fce727c6b9c50a28256d3902
hash    81f9f2e4ae1ef80c152c3ce7de200061c289268a348a95b45d670912e7802114
```

Lists 帧（cmd `0d`，stream 0）。没有列表的客户端从偏移 0 请求；节点用一段发回整个列表体；已有该 serial 的客户端请求，节点回答「没有更新的」（`total` 为 0）：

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

sid v3、证书序列号与 QUIC v3 源连接 ID。节点秘密为 ASCII 串 `loft-vector-node`。客户端 X25519 标量为 `01 02 … 20`（32 字节）。`R` 为 32 字节 `0x11`。SNI 为 `origin.example`。QUIC `client_random` 为 X25519(标量, 基点)，最高位清零，HKDF 密钥与证书序列号同一 ECDH。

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

旧密钥是名册向量的密钥（§16.6），新密钥来自下一个 seed。两个 seed 都是 ASCII。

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
