# 代码导读

[English](code-tour.md) · [Русский](code-tour_ru.md) · **中文**

本文以浏览器请求为例，介绍客户端和节点如何处理连接，并列出各阶段对应的源码文件和函数。目录结构见[架构说明](architecture_zh.md)，通信规则见[协议规范](protocol_zh.md)。

---

## 1. 从哪里开始

建议先阅读以下五个文件。

1. `internal/mux/mux.go` 实现多路复用器。它为每个应用连接创建独立的数据流，并将数据拆分为帧发送。
2. `internal/crypto/box.go` —— `0x02` 握手（`MakeAuth`）和帧加密（`Seal` / `Open`）。
3. `internal/transport/dial.go` —— 客户端如何选传输方式、连接和重连（`StartSelected`、`Supervise`）。
4. `internal/transport/get.go` 实现 GET 传输方式，使用 HTTP GET 请求和响应通过 CDN 传输数据。
5. `internal/transport/hub.go` 中的 `proxyStream` 函数将数据流转发给另一个覆盖网络成员，或连接到互联网上的目标服务器。

`internal/transport` 中的其他文件实现 WebSocket、HTTP/2、QUIC、HTTP/3 和 L3 等传输方式，以及 decoy 和 mask 两种模式。

---

## 2. 一个连接的完整路径

例子：笔记本上运行 `loft` 客户端，浏览器打开 `https://example.com`。

### 客户端

1. **启动。** `clients/go/cmd/loft/main.go` 读取 `client.yaml`（`internal/config`），调用 `transport.SuperviseOn`，它在程序运行期间一直保持连接。
2. **选择传输方式。** `StartSelected`（`dial.go`）依次尝试配置里的传输方式（`get`、`ws`、`h2`、`quic`、`h3`、`l3`），并选择第一种可用的传输方式。
3. **TLS。** `tls.go` 用类似浏览器的 ClientHello（uTLS 库）建立 TLS 1.3。在网络看来这就是普通 HTTPS。
4. **握手。** 客户端发送 `0x02`（`crypto.MakeAuth`）：随机 nonce、临时 X25519 公钥，以及证明客户端持有成员密钥的 HMAC。随后是 Hello（`wire`，`dial.go` 里的 `newClientHello`）：版本、能力、`instance_id`。
5. **节点响应。** 节点在 Status 中返回覆盖网络地址、定时器参数、传输方式列表和会话标识（`ticket`）。此时双方已有用于加密帧的共享会话密钥。
6. **本地入口。** `clients/go/inbound/socks5.go`（TUN 模式下是 `tun.go`）接受浏览器的连接，调用 `Dialer.Open("example.com:443")`。
7. **流。** `mux.Session.Open` 创建一条奇数编号的流，把 Open 帧放进队列。浏览器的数据随后以 Data 帧发送。
8. **发送。** 传输方式从 mux 取出帧（`Pull`），加密（`crypto.Seal`）后发出：GET 放在下一个请求的 `Cookie` 头里，WebSocket 作为二进制消息。

### 节点

1. **启动。** `server/cmd/loft-node/main.go` 读取 `server.yaml`、`network.conf` 和 `members.keys`，组装 HTTP 处理器（`server/origin`），监听 443 端口。
2. **处理入站连接。** `decoy.go` 检查第一条 TLS 消息（由 `hellopeek.go` 解析的 ClientHello）。节点自行处理 loft 连接，并将其他连接转发到配置的站点（decoy）。
3. **检查密钥。** `GETServer.ServeHTTP`（`get.go`）或 `WSSServer`（`wss.go`）取出 `0x02`，用成员密钥校验 HMAC（`auth.go`、`internal/identity`）。密钥无效时，节点像普通网站一样回应（GET 返回 404），不披露失败原因。
4. **Status。** 节点分配覆盖网络地址（`internal/netconf`），组装 Status（`node.go`），用会话密钥加密。
5. **流。** `serveMux`（`wss.go`）从 mux 接收流，对每条流调用 `proxyStream`（`hub.go`）。
6. **数据流转发。** 覆盖网络内的地址由 `Overlay.Handle`（`overlay.go`）处理，转发给另一个成员。互联网地址交给 `dialOut`（`egress.go`），按出口规则（`internal/egress`）建立 TCP。节点自身的地址（loopback、link-local、云元数据）会被拒绝。
7. **返回。** 网站的回应沿同一条流反向传回：Data 帧加密后放在 GET 响应或 WebSocket 消息里回到客户端。

### 断线时

- `hold.go` 在断线后将会话状态保留 `gap_hold_ms` 指定的时长。客户端在超时前使用原有的 `instance_id` 重连，即可继续使用原有的数据流和 TCP 连接。
- `holder.go`：在客户端，底层连接被替换期间 SOCKS5 和 TUN 照常工作。
- `path.go`：客户端发现网络变化（Wi-Fi → LTE）后自动重新连接，不必等超时。

---

## 3. 词汇表

| 术语 | 含义 | 代码位置 |
|--|--|--|
| **成员（member）** | 持有 `lt_…` 密钥的设备或人。节点把密钥存在 `members.keys`，哈希存在 `network.conf`。 | `internal/identity`、`transport/auth.go` |
| **节点（node）** | loft 服务器。角色：controller（主节点）和 relay（额外入口，转发给 controller）。 | `server/cmd/loft-node` |
| **传输方式（front）** | 在 HTTPS 上承载 mux 的方式：`get`、`ws`、`h2`、`quic`、`h3`、`l3`、`connect`。这些传输方式使用相同的内部协议。 | `transport/get.go`、`wss.go`、`h2.go`、`quic.go`、`h3.go`、`l3.go`、`connect.go` |
| **mux** | 多路复用器：一个连接里有多条流。客户端的流用奇数编号，节点用偶数。 | `internal/mux` |
| **帧（frame）** | mux 的单位：Open、Data、Close、Reset、Dgram、Ping、Leave…… | `internal/wire/frame.go` |
| **Pull / Puller** | Pull 从多路复用器取出待发送的帧。Puller 是有权执行该操作的组件。GET 仅使用一个 Puller，以确保按顺序发送帧。 | `mux.go`（`Pull`）、`get.go`（`pump`） |
| **`0x02`** | 客户端的第一条消息：证明持有成员密钥，并带上用于会话密钥的临时公钥。 | `crypto/box.go`（`MakeAuth`） |
| **Hello / Status** | Hello 说明客户端的能力。Status 是节点的回应：地址、计时器、传输方式、错误码。 | `internal/wire` |
| **sid / ticket** | GET 会话标识。节点在 Status 里以 `ticket` 发回；其他传输方式凭它加入会话。 | `get.go`、`attach.go` |
| **attach（`0x04`）** | 不重新握手，把另一种传输方式（比如 WebSocket）加入正在进行的 GET 会话。 | `attach.go`、`attach_client.go` |
| **hold / park** | 连接中断后，节点会暂时保留多路复用器的状态，客户端重连时可以继续使用已有连接。 | `hold.go` |
| **instance_id** | 客户端安装实例的持久标识符。节点据此识别重新连接的客户端。 | `instance.go` |
| **decoy** | 节点接收非 loft 连接后将其转发到的实际网站。 | `decoy.go` |
| **mask** | 节点在此模式下出示与伪装站点证书特征相似的证书。 | `mask.go`、`maskcert.go` |
| **覆盖网络（overlay）** | 成员组成的虚拟网络：每个成员都有独立的 IP 地址，节点充当交换机（hub、mesh、VLAN）。 | `overlay.go`、`internal/netconf` |
| **roster** | 由控制器签名的传输端点和中继节点列表。客户端根据列表选择备用连接。 | `roster_fetch.go`、`fleet.go` |
| **地址列表（lists）** | 签名的域名和子网集合。客户端据此决定哪些流量经 loft 转发，哪些流量直连。 | `lists.go` |
| **egress** | 节点访问互联网的规则：直连、另一块网卡、SOCKS5、HTTP 或 SSTP。 | `internal/egress`、`transport/egress.go` |
| **canary** | 检查中间设备是否改写了 TLS 握手。如果握手消息被改写，则无法建立会话。 | `tls.go`、`node.go` |
| **inner** | TLS 内部对帧的额外加密：ChaCha20-Poly1305、AES-256-GCM、AEGIS-128L、HiAE，直连传输上也可以不加。 | `crypto/inner.go`、`crypto/aegis.go`、`crypto/hiae.go`、`transport/inner.go` |
| **ctl:1、hub:1** | 中继节点与控制器之间多路复用会话中的服务地址：控制和流量转发。 | `fleet.go`、`relay_ctl.go`、`hub.go` |

---

## 4. 继续阅读

- **测试文件**（`*_test.go`）与对应的源码位于同一目录。大多数测试在同一个进程中启动客户端和节点，验证双方的数据传输。
- **测试向量**（`internal/crypto/vectors_test.go`、`internal/transport/vectors_test.go`）给出握手的字节，方便核对你自己的实现。
- **`*_darwin.go`、`*_linux.go`、`*_other.go`** 是同一个函数在不同操作系统上的版本。
- **`server/panel`** 包含独立运行的网页管理面板。面板通过特权辅助程序 `loft-panel-adm` 配置节点，不参与协议处理。
- **`clients/mobile`** 包含 iOS 和 Android 共用的 Go 核心。Swift 和 Java 应用负责与各自的平台集成。
