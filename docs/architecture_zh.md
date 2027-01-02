# 参考节点的架构

[English](architecture.md) · [Русский](architecture_ru.md) · **中文**

[协议规范](protocol_zh.md) · [部署指南](guide_zh.md) · [代码导读](code-tour_zh.md)

本文介绍 1.0.76 版 Go 参考实现的代码结构。其他 loft/1.0 实现可以采用不同的目录结构。

---

## 1. 概述

`loft-node` 可作为控制器、中继节点或备用控制器运行。命令行客户端 `loft` 支持 SOCKS5 和可选的 TUN 模式。macOS 菜单栏应用会启动辅助进程 `loft-front`，它使用相同的会话逻辑，但不提供系统路由参数。可使用 `loft-probe` 测试会话中的 ICMP、TCP、UDP、DNS 和 HTTP。要让 `loft-node` 在 `/metrics` 提供 Prometheus 指标，请设置 `metrics HOST:PORT`（通常为 `127.0.0.1:9101`）。默认不发布指标。共享代码位于 `internal/`。

---

## 2. 源码目录结构

```
docs/                 协议、架构、指南
  brand/              标志和图标
internal/
  wire/               帧、Hello、Status、端点列表、地址列表、节点管理、协议能力和状态码
  crypto/             HKDF, ChaCha20-Poly1305, Status 之后可选 AES-256-GCM / AEGIS-128L / HiAE / clear, auth 0x02 + X25519, Ed25519 seed
  identity/           访问密钥 lt_ + 48 hex; SHA-256 在 network.conf; 明文在 members.keys
  mux/                流, 反压, CmdDgram, CmdLeave
  netconf/            network.conf, 租约, ACL, VLAN, DNS, 会话定时器
  transport/          传输方式、伪装站点、mask、中继干线、覆盖网络、P2P、本地 DNS 和端点列表下载
  config/             client.yaml, server.yaml
  ifcfg/              Linux 上 TUN 的地址、链路和路由走 netlink（不需要 `ip` 程序）；LOFT_NETCFG=ip 改用 `ip`
  cdn/                边缘配置（Yandex, Cloudflare）；不是 caps。运营方：docs/yandex-cdn_zh.md
  version/            程序名, semver, 协议范围
  metrics/            Prometheus /metrics（loopback）
server/
  cmd/loft-node
  origin/             掩护页, GET, WebSocket, HTTP/2 CONNECT, 公开的端点列表和地址列表
  configs/            server.yaml, relay.yaml
  debian/             安装脚本, systemd unit, .deb
  panel/              loft-panel 网页面板（规划与原型：panel/design）；HTTP /api：docs/panel-api.yaml
clients/
  go/cmd/loft         CLI：SOCKS5, TUN, kill-switch
  go/cmd/loft-core    会话助手（Windows 为 loft-core.exe，其他平台为 loft-front）
  go/cmd/loft-probe   覆盖网 ICMP/TCP/UDP/DNS/HTTP，不改系统路由
  go/cmd/loft-bench   GET/WS 吞吐，对照 macOS connect 路径
  go/tools/wsprobe    一次性 GET 握手（手动；不包含在 dist 中）
  macOS/Sources       Swift 5 + AppKit 菜单栏；启动 loft-front
  macOS/pack          DMG（Applications 符号链接）、签名、entitlements
  macOS/design        界面设计规范和原型
  macOS/tests         RFC 8439 AEAD 向量（make -C clients/macOS test-crypto）
  NDMS/               Entware OpkgTun 客户端（loft-ndms，LAN :8090；Dist ipk）
  MikroTik/           RouterOS 7 容器（镜像 + .rsc；先 SOCKS；不进 Dist）
  iOS/                Packet Tunnel（主应用和应用扩展；gomobile xcframework；Apple TV 在 PLAN 第 6 阶段）
  Android/            VpnService（Java 主应用；gomobile AAR；手机和电视 flavor）
  Sailfish/           ConnMan 覆盖网（QML 宿主 + loft-connman 插件 + loft-front；Aurora 是 OMP RPM）
  mobile/             iOS/Android 共用 Go 引擎（loft、SSTP、VLESS、Trojan）
lab/
  devstand/           笔记本上的真实面板与 adm（假 systemctl）；make panel-dev
```

`wire` 包定义协议消息格式，`transport` 包实现各种传输方式。`cdn` 配置指定特定 CDN 边缘节点的请求头顺序和 SNI。协议协商时不得将此配置声明为协议能力。

---

## 3. 会话

客户端连接节点后发送身份验证消息。收到 Status 响应后，双方开始交换多路复用帧。

```
client.Holder
    Supervise(cfg)                 依次尝试各个出站连接和传输方式
        Open(target)               get | ws | h2 | quic | h3 | l3
            TLS 1.3 (uTLS)
            auth 0x02 (nonce || eph_c || HMAC)
            Hello MemberCaps（没有 CapRelay；loft-node 中继上有 ExtraCaps）
            eph_n || AEAD(Status)
            mux Open / Data / Close / Dgram / Leave
```

`Supervise` 优先使用 GET。GET 握手完成后，若 Status 中的 `ticket` 非空，客户端就将它用作会话标识。Status 的 `fronts` 字段列出节点接受的 mux 端点，包括名称、路径和可选的 URL。客户端按指定路径连接，并应更新已保存的配置。客户端可发送 `0x04` 消息，将 `ws`、`h2`、`quic` 或 `h3` 连接加入当前会话。该消息使用会话密钥计算 HMAC，无需再次发送 `0x02`。GET 连接保持打开，主要数据流转至新连接（`CmdFront`）。如果新连接断开，数据传输将切回 GET，密钥、mux 和序列号保持不变。`l3` 和 `connect` 不支持加入现有会话。

如果没有可用的 GET 会话，且配置为 `select: auto`，`Supervise` 会按配置顺序尝试各个出站连接。收到首个 Status 后，客户端只保留双方都支持的传输方式。连接失败时，客户端先尝试下一种可用的传输方式，再依次尝试未签名的 `replicas` 和已签名的端点列表。节点省略 `fronts` 表示仅支持 GET，其他传输方式（`ws`、`h2`、`quic`、`h3` 和 `l3`）需要逐一列出。采用 `l3` 时，双方通过 HTTP/2 CONNECT 建立连接后直接传输 IP 数据报，无需 mux。TUN 直接转发数据包，无需经过用户态 TCP 协议栈。

`WatchPath` 每秒检查约四次默认出口的 IPv4 地址。使用 GET 时，如果 Wi-Fi、LTE 或 VPN 的出口地址发生变化，客户端会重新建立 HTTP/2 连接，保留 sid、mux 和 seq，无需再次发送 `0x02`。附加连接断开时，主要数据流切回 GET，无需进入 Park 状态。单独使用 `ws`、`h2`、`quic` 或 `h3` 时，没有 GET 票据。路径变化后，客户端会进入 Park 状态，用原有的 `instance_id` 重新发送 `0x02`。`Holder` 保留 SOCKS5 和 TUN 的绑定，覆盖网络 IP 地址不变。如果双方启用了 `hold`，Park 会在 `gap_hold_ms` 指定的时间内（默认 8 秒）保留 mux 流，避免重置内层 TCP 连接。下次 GET 握手时，节点根据 `instance_id` 恢复原有的 mux，并分配新的 HTTP 会话标识。`loft` 和 `loft-front` 都采用这一机制。

客户端使用 `controller_pub` 验证端点列表的签名。启用 `tofu: true` 后，客户端会将首次通过签名验证的公钥保存到 `{instanceDir}/controller.pub`，供后续验证使用。如果未配置公钥且未启用此选项，客户端会忽略端点列表，仍可使用配置文件中指定的出站连接。

对同一会话密钥，内层 AEAD 的每个 nonce 都必须唯一（32 位前缀 + 64 位计数器）。如果在 Park 状态下沿用同一密钥，计数器会继续递增。新的 `0x02` 从 X25519 派生新密钥；HKDF 的输入密钥材料（IKM）为 DH 共享密钥。Status 之后，直连传输可以不用内部 AEAD、用 AES-256-GCM、AEGIS-128L 或 HiAE（节点 `inner` 列出该标识时）；`get` 仍是 ChaCha20-Poly1305。握手的 Seal(Status) 始终是 ChaCha20-Poly1305。所有构建版本都包含 AEGIS-128L。iOS、Android 与 macOS 客户端仅在 `-tags hiae` 时编译 HiAE。内部 id 4、7、8 保留。

客户端从 Status、端点列表或探测时收到的证书中获取伪装站点的 SNI。通过 CDN 连接时，客户端保留 CDN 的主机名。

本地 SOCKS5 或 TUN 入口调用 `Holder.Open(host:port)` 或发送数据报。节点上的 `NetSwitch` 负责解析覆盖网络的目标地址。Status 的 `dns` 字段列出 DNS 服务器的 IP 地址。节点在 `gateway:53` 接收查询，并通过 DoH、DoT 或 UDP 向 `dns.upstream` 指定的服务器查询。如果 Status 末尾没有 `ip6` 和 `gateway6` 这两个可选字段，则仅支持 IPv4。

---

## 4. 节点角色

### 4.1 控制器

**控制器保存的数据**

- 成员密钥的 SHA-256 哈希值保存在 `network.conf` 中，明文密钥保存在 `{dir}/members.keys` 中。仅当成员密钥列表为空时，`auth shared enable` 才允许客户端使用 `LOFT_TOKEN` 作为密钥。
- 租约和覆盖网络 IP
- ACL 和 VLAN
- Ed25519 签名密钥的种子文件 `{dir}/controller.seed`
- 活动的端点列表和地址列表

控制器可以在 443 端口接受成员连接，同时必须监听来自中继节点的干线连接。

控制器在首次启动时生成签名密钥的种子。客户端通过 `controller_pub` 获取公钥。仅当启用 `tofu: true` 时，参考客户端才会在首次连接时信任未知的签名公钥。

### 4.2 中继

中继节点负责终止来自公网的 TLS 连接，并与控制器建立一条干线连接，在 Hello 中声明 `relay` 能力。该连接承载以下两类数据流。

- `ctl:1` — enrol、beat、slice、drain
- 每个成员 — `hub:1`（HTTP/1.1）或 `hub:2`（HTTP/2）

中继节点解密外层 TLS 后，将 HTTP 流量转发至 `hub:1` 或 `hub:2`。控制器负责内层 mux 的 AEAD 处理、FinishAuth 验证和覆盖网络 IP 地址分配。中继节点不解密覆盖网络帧，也不签发租约或保存成员密钥。

中继节点的 IP 地址可以更换。控制器从端点列表移除地址时，会递增列表的序列号。已收到 Status 的客户端会继续使用现有会话，连接中断后再获取最新的端点列表。

### 4.3 源站

`server/origin` 是处理公网请求的 HTTPS 应用：

- 掩护页（`cover_dir`，或内置页）
- GET 传输方式、WebSocket、HTTP/2 CONNECT
- JSON 格式的公开端点列表和地址列表

发往伪装站点的探测请求在解析 HTTP 之前就已转发到配置的源站，因此不会进入 `server/origin` 处理程序。

### 4.4 Debian 主机

systemd unit、安装脚本和 `.deb`：[server/debian/README_zh.md](../server/debian/README_zh.md)。令牌在 `/etc/loft/loft.env`。覆盖网络配置保存在 `/var/lib/loft`。进程用户 `loft`，绑定 443 端口时使用 `CAP_NET_BIND_SERVICE`。

---

## 5. 伪装站点和证书伪装

`transport.WrapDecoy` 检查 TCP ClientHello。

```
Accept
  read ClientHello（或剩下的字节）
  if valid session_id and own SNI
      节点证书（advertise 上的成员，sid 之后的 CDN）
  else if own SNI from cdn_peers
      节点证书（CDN 拉源站）
  else if session_id = sid v3，或伪装关闭时的 sid v2
      if mask ready → 包含目标站点信息的 ECDSA 终端证书 + 记录填充
      else            → loft HTTP 处理
  else
      将 TCP 连接转发到与 SNI 匹配的伪装站点，未匹配时转发到主源站
UDP
  decoy on → 数据报拼接到 dest
  decoy off → loft QUIC/H3
```

节点配置决定转发目标，客户端会自动获取相应信息。YAML 中的主机名仅供示例，协议没有固定这些名称。

启用证书伪装后，节点根据源站身份信息签发 ECDSA P-256 终端证书，用 `ecdsa_secp256r1_sha256` 签 CertificateVerify。证书序列号与使用节点 X25519 密钥的 ECDH 交换绑定。ClientHello 提供 X25519MLKEM768（`0x11EC`）时，ServerHello 选择该群组；终端证书不在 WebPKI 信任链中。自身 SNI 仍接受 sid v2，并出示节点证书。探测、使用伪装站点 SNI 的 sid v2 连接，以及 10 分钟内重复的 TCP `client_random`，都会转发到伪装站点。启用证书伪装的节点仅接受带有 v3 标记的 QUIC Initial 数据包。应用数据记录的长度可以与源站密文记录的长度一致。

---

## 6. 覆盖网络路由

`transport.Overlay` 为每个获准接入的会话关联一个覆盖网络 IP 地址。对于目标地址在该网段内的 Open 请求，节点根据 `peers` 设置决定处理方式。

| 模式 | 动作 |
|------|--------|
| hub | Reset `policy_drop` |
| mesh | 拼接到对端的 mux 会话，Open `127.0.0.1:port` |
| vlan | VLAN 相同时按 mesh 模式处理 |

`Network.Allow` 根据标签、CIDR 网段和 VLAN 检查 TCP Open 请求及覆盖网络中的 ICMP 数据包，默认拒绝访问（`default deny`）。`ip route DST VIA|member ID|tag NAME` 指定可通过某个成员访问的网段。节点将 Open `host:port` 转发给该成员，并保留原始目标地址。Status 的 `routes` 字段列出这些网段及解析后的覆盖网络 IP 地址，省略 VIA 指定的成员。发往覆盖网络和这些路由以外的 Open 请求仍按原方式处理。P2P 直连根据 Status 中的 `policy` 执行相同的检查。`session ttl_ms` 限制会话时长，`lease_hold_ms` 指定断开后保留覆盖网络 IP 地址的时间。

接收方客户端收到 Open 后连接目标地址。如果目标为覆盖网络 IP，客户端连接 `127.0.0.1:port`。如果目标通过路由可达，则使用成员主机的网络协议栈连接 `host:port`。

可选 P2P：客户端监听端口，宣告 `loft.peer:<port>` 加 32 字节 X25519 公钥，Status 中包含建立 TLS 连接时获取的主机地址、端口和公钥。直连 TCP 先做加密握手（新生成的 X25519 密钥、基于与对方公钥的成对 ECDH 的证明、随机填充，没有固定字节），数据用 ChaCha20-Poly1305 封装（`p2pseal.go`），如果 Status 包含 policy，则应用与中心节点转发相同的 ACL。直连失败时改由中心节点转发。设置 `p2p: false` 后客户端不监听端口。种子保存在 `{instanceDir}/p2p.seed`。

---

## 7. 地址列表

控制器发布命名地址列表，客户端通过 `use:` 指定各列表对应的操作。如果多个列表同时匹配，按 drop、direct、via 的优先级选择操作。没有匹配项时，默认使用 `via`。

SOCKS 按请求中的主机名匹配。TUN 将目标 IP 与 CIDR 网段进行匹配。直接使用 IP 地址建立的连接不适用域名规则。

当 Status 中的 `lists_serial` 或 `lists_hash` 表明本地缓存已过期时，客户端会下载新列表。地址列表和端点列表使用同一把 Ed25519 密钥签名。

---

## 8. 本机入站

| 监听 | 默认 | 说明 |
|----------|---------|-------|
| SOCKS5 | `127.0.0.1:1080`（GUI / `client.yaml`）；`127.0.0.1:18080`（`loft` / `loft-front` 未指定端口时） | RFC 1928。`dgram` 开着就有 CONNECT 和 UDP ASSOCIATE。 |
| TUN | 关；`tun: auto` 建 utun | gVisor 用户态栈。UDP 走 CmdDgram。ICMP echo：发往本机的请求由本机应答；覆盖网络和互联网目的地走 Dgram `:1`（节点发互联网 echo）。Darwin 在 ICMP 上 NAT 假地址 `169.254.8.1` ↔ 覆盖网络 IP。Linux 用 netlink 设置地址和路由，不需要 `ip` 程序（`FROM scratch` 镜像）；`LOFT_NETCFG=ip` 改用 `ip` 程序（iproute2 或 busybox）。 |
| kill-switch | `listen.kill_switch` | 最后一个 TUN 接口关闭后，系统默认路由保持禁用状态，直到用户手动恢复。 |

为避免路由环路，客户端将节点和 CDN 的地址排除在 TUN 路由之外。

macOS 菜单栏应用使用 Swift 5 和 AppKit 开发，源码见 [`clients/macOS/Sources/`](../clients/macOS/Sources/)，界面设计见 [`clients/macOS/design/DESIGN_zh.md`](../clients/macOS/design/DESIGN_zh.md)。会话由应用包中的 `loft-front` 辅助进程（`Contents/MacOS/loft-front`）管理。辅助进程通过 Go 客户端发送 Hello 消息（GET、WS、H2、QUIC 或 H3）。应用在系统层面管理路由保护、故障切换和分流列表，并调用 Go 命令行工具应用相应设置。

---

## 9. 故障切换

连接中断后，客户端按以下顺序尝试恢复连接。

1. 如果附加传输连接中断而 GET 仍可用，客户端会使用原有票据通过 GET 继续传输数据，无需重新发送 `0x02`。
2. 在同一出站连接上尝试双方支持的其他传输方式。
3. 按 `select: auto` 的顺序尝试下一个出站连接。
4. 尝试 Status 中未签名的 `replicas` 条目。
5. 按权重尝试签名端点列表中的条目，跳过处于 drain 状态的节点。

重连定时器来自 Status：`reconnect_min_ms`、`reconnect_max_ms`、`reconnect_fast_n`、`reconnect_fast_for_ms`。先快速重试，随后采用指数退避策略。

备用节点接受新的 `0x02` 消息。客户端在 Hello 中保留原有的 `instance_id`，以便继续使用原有的覆盖网络地址租约。

多路复用器的 `Pull` 方法优先读取 Open、Ping、Pong、Dgram、Leave 和小型 Data 帧（≤ 4 KiB），再读取大块 Data 和 Pad 帧。这样，下载大文件时不会延迟 ICMP、TCP 确认和 Cloudflare 的负载延迟测试。Close 和 Reset 仍在 Data 队列中，确保关闭数据流前发完剩余数据。队列可容纳 48 帧。WS 预读两个 48 KiB 的数据块，控制帧单独使用一条 8 KiB 的消息。

节点使用令牌桶算法限制每个成员会话中大块 `CmdData` 和 `CmdDgram` 数据的双向传输速率。`session rate_bps` 设置网络默认值，`config member ID rate_bps` 为单个成员设置独立的上限。设为 0 可取消限速。节点通过 Status 的 `rate_bps` 字段告知客户端当前上限。控制帧、小型帧和中继干线连接不受此限制。

---

## 10. 并发

每个成员实例使用一个 mux 会话。每个流由一个 goroutine 处理，接收缓冲区大小有限。单帧的有效载荷不超过 16 384 字节。`Stream.Write` 和 `EncodeBatch` 将 CmdData 拆分成多个帧，以免 `io.Copy` 按 32 KiB 分块复制时丢帧。

**请求顺序。** 直连时，若两端均已配置，`plain` 最多支持 96 个并发 GET 请求。`tight` 的上限为 16。`plain` 默认允许 8 个，`tight` 默认允许 16 个。客户端只有发送循环可以从 mux 中读取上行帧，并按读取顺序为 GET 请求分配序列号 `seq`。节点按序处理上行数据，只有轮到处理的 GET 请求才能从 mux 中读取下行帧。这样即使 HTTP 响应丢失，也能避免已从 mux 取出的帧随之丢失。此前在 YouTube 和 Speedtest 的 TLS 流量中曾观察到这一问题。

**请求间隔。** 空闲时，客户端每隔 `keepalive_ms / 2` 发送一次 GET 请求，最短间隔为 1 秒，随机抖动范围为 ±⅓。为合并发送数据，Open 帧和较小的 Data 帧等待 15 毫秒，数据报等待 80 毫秒，以便同一响应也能携带 ICMP 数据包。

**请求头和连接。** 默认情况下，`header_budget` 将编码后的 Cookie 值限制为 16 KiB。使用 base64url 和 AEAD 时，实际可传输约 12 KiB 的 mux 数据，使用 Cookie Z85 时约为 13 KiB。Yandex 配置将编码后的大小上限固定为 16 KiB。Status 中的 `h2_conns`（节点设置 `get_h2`，范围 1–4）允许建立额外的 HTTP/2 连接。各连接的请求头大小限制相互独立，并发请求数则按所有连接的总数计算。客户端可通过 `h2_max_age_ms` 指定 TCP 连接的更换周期。设为 0 时，连接会一直保留到发生错误。本地出口地址变化时，客户端也会重建 HTTP/2 连接池。两种情况下都保留 mux 和 GET 会话标识，无需重新发送 `0x02`。

**响应大小。** 如果 GET 请求已经携带至少 2 KiB 的上行 CmdData，就无需继续等待 mux 数据。Status 中的 `get_down` 限制响应体大小，默认值为 256 KiB，最大值为 1 MiB。空闲时，并发填充请求数受 `pad_max` 限制，默认上限为 8。CmdTune 的第 6 个字节可以调低该上限。mux 队列出现积压时，客户端从 4 个并发请求开始逐步增加并发数。通过 Cookie 上传大量数据时，并发数降至 4。响应体只包含一条 AEAD 记录，长度由 Content-Length 指定。

**测试结果。** CDN 使用 HTTP/1.1 回源时，等待响应体累积到 1 MiB 会占用唯一可用的回源连接，延迟隧道内的 TCP 确认。在 Yandex 测试中，额外等待 15 毫秒使下载速度从 11 Mbit/s 降至 8.7 Mbit/s，负载下的延迟从 139 毫秒增至 272 毫秒。目前，节点读取 mux 队列中已有的数据后，再用 3 毫秒接收后续数据。如果队列为空，节点不会等待首帧。实测速率为 12.11 / 65.80 Mbit/s，ping 延迟为 97 毫秒，负载下的延迟为 157 / 262 毫秒。

每个中继进程通过一个 mux 会话承载多个 `hub:*` 流。

每个客户端进程运行一个 `Supervise` 循环。要同时使用多个 YAML 配置（如 macOS 的多连接模式），需启动多个进程或创建多个 Holder 实例。`multi` 表示同一成员密钥可关联多个 `instance_id`。

---

## 11. 部署环境

协议不涉及虚拟机管理、公网 DNS、公开证书和程序更新。systemd unit、POSIX 安装脚本和 `.deb` 在 [`server/debian/`](../server/debian/)。协议负责传输 enrol、beat、slice、drain 消息、端点列表和地址列表。管理员为每个成员签发密钥并写入 `network.conf` 和 `members.keys`。
