# 部署与运行 loft

[English](guide.md) · [Русский](guide_ru.md) · **中文**

本指南介绍 loft/1.0 参考实现（软件版本 1.0.77）的部署和配置。

消息格式见[协议规范](protocol_zh.md)，客户端与节点的交互方式见[架构说明](architecture_zh.md)。

---

## 1. 编译

请使用 Go 1.26.0 或更高版本，在仓库根目录执行以下命令。

```bash
make test
make node
make client    # dist/clients/go/loft
make probe     # dist/clients/go/loft-probe
make macos BUMP=0  # dist/clients/macOS/Loft.app
make macos-dmg BUMP=0  # dist/clients/macOS/loft-macos-<ver>-{arm64,amd64}.dmg  （Applications 符号链接）
make macos-dmgs BUMP=0  # arm64 和 x86_64 两份 DMG（CI）
make android   # dist/clients/Android/loft.app + loft-tv.app + loft-gtv.app + APKs
make ios       # dist/clients/iOS/loft.app（macOS）+ iphonesimulator/loft.app
make windows   # dist/clients/Windows/x64 和 x86
make dist      # 节点 tarball/.deb + CLI 归档
```

```bash
go test ./...
go build -ldflags "-s -w -X github.com/a3app/loft/internal/version.Version=$(cat VERSION)" -o loft-node ./server/cmd/loft-node
go build -ldflags "-s -w -X github.com/a3app/loft/internal/version.Version=$(cat VERSION)" -o dist/clients/go/loft ./clients/go/cmd/loft
go build -ldflags "-s -w -X github.com/a3app/loft/internal/version.Version=$(cat VERSION)" -o dist/clients/go/loft-probe ./clients/go/cmd/loft-probe
```

`loft`、`loft-bench` 和 `loft-node` 支持 `--version`。使用 `loft-front -h` 或 `loft-probe -h` 查看辅助程序或诊断工具的选项。

`make client` 生成 `dist/clients/go/loft`。`make probe` 生成 `loft-probe`。macOS 应用还要 `loft-front`：

```bash
go build -ldflags "-s -w -X github.com/a3app/loft/internal/version.Version=$(cat VERSION)" -o dist/clients/go/loft-front ./clients/go/cmd/loft-core
```

---

## 2. 节点角色

**控制器**管理成员密钥、地址租约、访问控制列表（ACL），以及用于签署端点列表和地址列表的密钥。控制器可以在 443 端口接受成员连接。

**中继节点**终止外部 TLS 连接，通过中继链路将解密后的流量转发给控制器。中继节点的 IP 地址可以更换。成员身份和覆盖网络地址由控制器管理。

用 `role` 指定 `loft-node` 的角色。可选值为 `controller`（默认）、`relay` 和 `replica`（备用控制器）。

---

## 3. 覆盖网络

将网络配置保存到 `{dir}/network.conf`。节点仍支持旧版配置文件 `{dir}/network.yaml`。两个文件均不存在时，节点无法启动。

```
network home
name home
enable
ipif overlay 10.8.0.0/24
  gateway 10.8.0.1
  pool 10.8.0.10 10.8.0.220
  mtu 1280
  peers hub
  p2p enable
  dns enable
  dns 10.8.0.1
  dns upstream https://1.1.1.1/dns-query
  dns upstream https://8.8.8.8/dns-query
  listen 0.0.0.0 443 front ws
create member alice
config member alice multi enable 4
config member alice key_sha256 <hex>
enable member alice
ip access-list overlay
  permit tcp host 10.8.0.2 host 10.8.0.5 eq 22
```

客户端从 Status 读取 `dns.servers`。列表为空时使用覆盖网络网关。如需保留系统 DNS 设置，请在 `network.conf` 中使用 `dns disable`，或在旧版 `network.yaml` 中将 `dns.enabled` 设为 `false`。

Go 客户端的内置 TUN 解析器通过 Loft 会话转发发往网关的查询。它优先使用 Cloudflare（`1.1.1.1`），超时、连接失败或收到 SERVFAIL、REFUSED 时改用 Google（`8.8.8.8`）。接下来的 30 秒内优先使用备用服务器。两家提供商都可能看到查询的域名。节点通过 UDP 或 TCP 的 53 端口访问它们。没有会话时，客户端不会通过物理网卡发送这些查询。配置中的其他 DNS 地址保持不变。

直接到达节点网关 53 端口的查询使用 `dns.upstream`。节点支持 DNS-over-HTTPS（`https://`）、DNS-over-TLS（`tls://`，853 端口）和 UDP/53，收到截断的 UDP 响应时用 TCP 重试。`quic://` 为保留协议。列表为空时默认通过 HTTPS 使用 Cloudflare 和 Google。显式列表不会追加公共 DNS。收到 NXDOMAIN 或成功的空响应后不再重试。

成员密钥是 `lt_` 加 48 个十六进制字符（24 字节）。`network.conf` 存 SHA-256。明文在 `{dir}/members.keys`（权限 0600），因为 计算 HMAC 和 HKDF 需要原始密钥。管理员可使用此文件重新生成客户端 YAML 配置。旧配置里可能还留着 `keep_keys`，节点会忽略它。

手动配置时，请为每个成员单独生成密钥。将上文的 `<hex>` 替换为第二条命令输出的 64 位十六进制数。将密钥本身按 `alice: lt_…` 的格式写入 `{dir}/members.keys`，同时将 Alice 客户端配置中的 `token` 设为同一密钥。

```bash
MEMBER_KEY="lt_$(openssl rand -hex 24)"
printf '%s' "$MEMBER_KEY" | openssl dgst -sha256
```

**重新加载配置。** 执行 `systemctl reload loft-node`（SIGHUP）可在节点运行期间重新读取 `network.conf` 和 `members.keys`。节点会断开配置已删除、停用或变更的成员，其他成员的连接不受影响。如果客户端在 Hello 阶段获取的设置发生变化，所有成员都会重新连接。这些设置包括 CIDR 网段、网关、MTU、peers、p2p、DNS、路由、VLAN、会话定时器以及启用 p2p 时的访问规则。如果文件加载失败，节点会记录错误并继续使用原有配置。修改 `node.conf`、证书或令牌后需要重启节点。

**出口通道。** 默认情况下成员经服务器自身路由出网。与 `network.conf` 同目录的 `egress.conf`（由 loft-panel 写入）可改走其他通道：

```
channel wg-nl dev wg-nl check ping probe 1.1.1.1 every 10 fails 3
channel wg-fi dev wg-fi
channel px socks5 192.0.2.40:1080 user u pass "p w" udp proxy check tcp probe example.com:443
channel web http 192.0.2.41:3128 tls
channel office sstp vpn.example.org:443 user office pass x auth mschapv2
prio main wg-nl wg-fi px then direct limit wg-fi 50/10
prio both wg-nl wg-fi then direct multi
prio work office then block
rule member bob via work
rule tag staff via main
rule list blocked via main
default via main
```

节点按顺序匹配规则。没有匹配项时，使用 `default`。每条规则指定一个优先级列表或操作（`direct` 或 `block`）。节点按列表顺序尝试各个通道。如果所有通道都不可用，则执行 `then` 指定的操作。节点会跳过已停用（`off`）、缺少网络接口、最近 20 秒内连接失败或未通过连通性检查的通道。

**连通性检查。** `check ping` 适用于内核网络接口。`check tcp` 检查能否建立 TCP 连接，`check tls` 还会检查 TLS 握手。使用 `check auto` 时，只要能通过 HTTPS 访问 ya.ru、nic.ru 或 google.com 中的任一站点，检查就算成功。`every` 指定检查间隔，默认为 10 秒。`fails` 指定连续失败多少次后将通道标为不可用，默认为 3 次。之后只需一次成功检查即可恢复。`direct check KIND …` 用同样的方法检查主机默认路由。检查失败期间，优先级列表会跳过 `direct`。

**通道选择。** 规则仍可像旧版配置一样直接指定通道。此时，通道的 `fail` 链决定下一步使用其他通道、`direct` 还是 `block`。启用 `multi` 后，节点会将新建的 TCP 连接轮流分配到可用通道。同一成员发往同一主机的 UDP 流量始终使用同一个通道。`limit 通道 入/出` 为使用该列表的所有成员设置共享速率上限，单位为 Mbit/s。“入”表示发往成员的方向。设为 0 表示不限速。

代理可通过 `via` 指定其他通道。`dev` 使用 SO_BINDTODEVICE 将套接字绑定到网络接口。loft-panel 会配置 `ip rule add oif DEV lookup TABLE` 规则及 TABLE 中的默认路由。规则适用于 TCP 数据流和成员数据报。ICMP 和发往节点的 DNS 查询使用直连。节点收到 SIGHUP 时重新读取配置文件，每 5 秒将状态、字节数和连接数写入 `egress-status.json`。

`LOFT_TOKEN` 是节点用于伪装的密钥。客户端使用 `members.keys` 中各自的成员密钥进行身份验证。为兼容旧版单令牌网络，`auth shared enable`（YAML 中为 `auth_shared: true`）允许客户端在成员密钥列表为空时使用 `LOFT_TOKEN`。只要列表中已有成员密钥，节点就不再接受客户端提供的节点令牌。新安装默认使用 `auth shared disable` 并为 `operator` 签发密钥。

在客户端 YAML 配置中填写成员的 `member_id` 和对应的 `token`。处理 Hello 时，节点根据通过验证的密钥确定 `member_id`。

| `peers` | 对另一个成员的覆盖网络 Open |
|---------|--------------------------------|
| `hub` | Reset `policy_drop`。互联网 Open 不变。发往成员后方受管网段的流量仍由该成员转发。 |
| `mesh` | `p2p` 允许就直连 TCP，否则由节点转发。 |
| `vlan` | 跟 mesh 一样，只限同一 VLAN。 |

**一个端口加入多个 VLAN**

现有端口 `alice` 加入一个无标签网段 (✓) 和两个带标签的 VLAN (T)。在网段页面显示其他网段，然后点击单元格，或打开端口一次编辑所有网段。“—”表示不加入该网段。

```
create vlan 10 name home
config vlan 10 cidr 10.8.10.0/24
create vlan 20 name office
config vlan 20 cidr 10.8.20.0/24
create vlan 30 name devices
config vlan 30 cidr 10.8.30.0/24
config member alice vlan 10
config member alice tagged 20 30
```

在 `peers vlan` 模式下，节点根据目的网段选择源地址并应用 ACL。每台设备仅占一个会话。只能为主网段设置固定 IP，其他地址连接时从各 VLAN 的地址池分配。任一地址池不足时，整个连接都会被拒绝。ACL 分组 `tags` 与 `tagged` 相互独立。

如仅需带标签的 VLAN，将 `config member alice vlan 10` 替换为 `config member alice native none`。编号最小的带标签 VLAN 提供主地址、DNS 和出口策略。未加入任何网段的端口无法连接。

Loft 通过一个 TUN 路由 IPv4。节点下发地址和路由，集中转发流量，禁用直接 P2P，不传输 802.1Q 以太网帧。请先升级节点和客户端。旧客户端只能使用无标签网段。更改网段后端口将重新连接。

可选命令：`create vlan`、`ip route DST VIA|member ID|tag NAME`（下一跳是覆盖网络 IP、成员 id，或带该 tag 的第一个在线/固定成员）、`ip access-list`（Cisco 扩展 ACL，先匹配先用，`permit`/`deny`，`tag NAME` / `group NAME`，`default deny`）、`config member ID tags …`、`session` 定时器（`handshake_ms`、`idle_ms`、`keepalive_ms`、`lease_hold_ms`、`gap_hold_ms`、`ttl_ms`）以及 `session rate_bps`。`ttl_ms` 指定活动会话的最长持续时间（0 表示不限）。`lease_hold_ms` 指定断开连接后保留 IP 地址的时长。`rate_bps` 限制成员会话中大块 Data 和 Dgram 帧的双向传输速率（0 表示不限）。如需为单个成员设置上限，请使用`config member ID rate_bps N`。

以下是 `session` 的默认设置。后缀为 `_ms` 的参数以毫秒为单位。`gap_hold_ms` 的实际最大值为 600000，`ttl_ms` 最长为七天。将 `ttl_ms` 或 `rate_bps` 设为 0 可取消相应限制。

```
session handshake_ms 10000
session idle_ms 120000
session keepalive_ms 15000
session lease_hold_ms 45000
session gap_hold_ms 8000
session reconnect_min_ms 200
session reconnect_max_ms 8000
session reconnect_fast_n 5
session reconnect_fast_for_ms 8000
session ttl_ms 0
session rate_bps 0
```

本例基于上面的网络配置。将 `peers hub` 改为 `peers mesh`，为 `lab` 单独签发成员密钥，并用该密钥的摘要替换下方的 `<hex>`。

```
create member lab
config member lab ipaddress 10.8.0.5
enable member lab
config member lab key_sha256 <hex>
config member lab tags lab db
config member alice tags ops
ip route 192.168.10.0/24 member lab
ip route 10.20.0.0/16 tag lab
ip access-list overlay
  default deny
  permit tcp tag ops tag db eq 5432
  permit ip tag ops 192.168.10.0/24
session ttl_ms 86400000
```

`default deny` 仍允许访问覆盖网络网关的 DNS 服务。省略该规则时，mesh 模式下的成员可以相互连接。节点在 Status 中向所有成员下发网段，但覆盖网络 IP 与 VIA 匹配的成员除外，因为该成员已能访问相应局域网。对于目标为 `192.168.10.5:22` 的 TCP Open 请求，成员 lab 会连接 `192.168.10.5:22`。如果 Open 请求发往其覆盖网络 IP，则连接 `127.0.0.1:port`。P2P 直连使用 Status 中 policy 字段指定的同一套 ACL。旧版 Status 不含该字段，因此会跳过这项检查。

客户端可以设 `p2p: false`，此时所有连接都经中心节点转发。直连 TCP：客户端监听端口，宣告 `loft.peer:<port>` 加 32 字节 X25519 公钥，Status 带着节点在 TLS 上看到的主机。连接从第一个字节起即加密（成对 ECDH 加新生成的密钥），没有固定字节。如果客户端位于 NAT 后面且直连失败，同一条流走节点。经中继时看到的主机就是中继。客户端大约在 `session_ttl_ms` 的 80% 重新握手。

---

## 4. 控制器

编辑 `server/configs/server.yaml`，填写 `advertise` 和 TLS 文件路径。按上文准备数据目录，然后在 `LOFT_TOKEN` 中设置节点密钥。

```bash
export LOFT_TOKEN
./loft-node -c server/configs/server.yaml -dir /var/lib/loft
```

| 标志 | 意思 |
|------|---------|
| `-c` | 节点配置支持 YAML 和命令格式。不指定 `-c` 时，节点以控制器身份启动。 |
| `-dir` | 数据目录（默认 `/var/lib/loft`）。目录中必须有已启用网络的 `network.conf` 或旧版 `network.yaml`。 |
| `-listen` `-cert` `-key` | 覆盖配置中的监听地址、证书路径和私钥路径 |
| `-trace` | 会话日志路径。非空参数会覆盖配置中的 `trace`。两者都为空时关闭日志。 |
| `-print-pub` | 输出控制器公钥后退出。种子文件不存在时会自动创建。 |
| `-roll-key DAYS` | 轮换 `{dir}/controller.seed` 中的密钥。用正整数指定过渡天数。完成后重启节点。 |
| `-promote`、`-env` | 在已收到状态副本的 `replica` 节点上以 root 身份使用 `-promote -c /etc/loft/node.conf`。`-env` 默认为 `/etc/loft/loft.env`。完成后重启服务。 |
| `--version` | 显示程序和协议版本后退出。 |

| 字段 | 意思 |
|-------|---------|
| `listen` | 指定 `-c` 时默认为 `:443`。省略 `-c` 时使用网络配置中的第一个监听地址，未设置时使用 `127.0.0.1:7643`。两种情况下都优先使用 `-listen`。 |
| `metrics` | Prometheus 指标的监听地址，例如 `127.0.0.1:9101`。`/metrics` 仅在该地址上提供。省略此字段或设为 `off` 可关闭指标服务，默认关闭。 |
| `cert` `key` | 节点的 TLS 证书和私钥。同时启用 decoy 和 mask 时，客户端收到的终端证书包含目标站点的身份信息。 |
| `token` | 节点密钥。仅当 `token` 为空时，节点才会读取 `LOFT_TOKEN`。成员密钥保存在 `members.keys` 中。 |
| `get_path` `ws_path` `h2_path` `h3_path` | GET 默认使用 `/static/v3/build`，WebSocket 使用 `/api/v1/sync`，HTTP/2 和 HTTP/3 均使用 `/api/v1/tunnel`。 |
| `get_h2` | 1 至 4 条 HTTP/2 连接共享 GET 并发上限。`plain` 默认使用 1 条连接，`tight` 使用 4 条。YAML 中设为 0 也会使用默认值。在 `node.conf` 中请省略此指令来使用默认值。 |
| `get_inflight` | 不经过 CDN 的直连 GET 并发上限，1–96，默认 8。高 RTT 链路可在 node.conf 中设置 `get_inflight 96`，客户端出站设置 `inflight: 96`。用 loft-bench 对比 `-get-inflight 48` 和 `-get-inflight 96`。较大窗口会增加服务器负载。若延迟升高或出现 HTTP 429，请减小窗口。`tight` 和指定的 CDN 配置不使用此设置。 |
| `get_down` | GET 响应体的最大字节数（Status 中的 `get_down`）。节点每次最多从多路复用器读取这么多数据。取值范围为 16 KiB 至 1 MiB，默认值为 262144 字节（256 KiB）。 |
| `pad_max` | 空闲时可同时发出的填充 GET 请求数上限（Status 中的 `pad_max`，CmdTune 第 6 个字节）。取值范围为 1–16，默认为 8，不能超过 `inflight`。客户端实际发出的请求可以更少。 |
| `fronts` | 留空时仅启用 `get`。如需使用 `ws`、`h2`、`quic` 或 `h3`，请将相应名称加入列表。`connect` 在关闭多路复用时通过 HTTP CONNECT 转发连接。`l3` 先建立 HTTP/2 CONNECT 连接，再传输 IP 数据报。后两项均需显式启用。 |
| `inner` | 节点允许使用的其他数据加密算法：`clear`、`aes`、`aegis`、`hiae`。空 = 仅 ChaCha20-Poly1305。ChaCha20-Poly1305 始终允许，不能关掉。`get` 不确认 `clear`、`aes`、`aegis` 或 `hiae`。重启后生效。SIGHUP 不重读 `node.conf`。面板的“节点”页面提供相同的选项。 |
| `cc` | 允许客户端请求的拥塞控制：`bbr`、`fixed`（`off` 或空 = 所有会话保持系统默认）。是否请求由各客户端决定；节点只负责允许。只有基于 QUIC 的会话会切换（`quic`、`h3`，或经 HTTP/3 的 `l3`）；TCP 传输方式保持内核默认。不经中继，不用于 `get`。重启后生效。 |
| `cc_max_up_mbps`, `cc_max_down_mbps` (`node.conf` → `cc_max UP DOWN`) | `fixed` 模式下客户端的上传和下载速率上限，单位为 Mbit/s。设为 `0` 表示该方向不限速。 |
| `edge` | GET 配置可选 `plain` 或 `tight`，在 Status 中分别对应 0 和 1。`tight` 将 Cookie 大小限制为 16 KiB，允许 16 个并发请求，超时时间为 6 秒。适用于可能丢弃同时到达的大型 HEADERS 帧的 CDN 或反向代理。默认为 `plain`。 |
| `decoy` | 伪装站点的 `host:port` 列表。第一项用于标识节点。留空时不启用此功能。 |
| `decoy_proxy` | 设为 `true` 后，每个转发的 TCP 连接都以包含客户端地址的 PROXY v1 行开头。仅当目标为自己管理且已启用 PROXY 协议的服务器时才使用此项，例如配置了 `listen … proxy_protocol` 的 nginx。默认关闭，不影响 UDP。 |
| `mask` | 握手时向客户端提供包含目标站点信息的 ECDSA 证书。探测请求仍会转发到源站。 |
| `role` | `controller`（默认）、`relay` 或 `replica` |
| `advertise` | 端点列表中此传输端点的公网 URL |
| `roster_path` | 公开 GET，默认 `/static/v3/manifest.json` |
| `auth_shared` | 默认为 `false`。设为 `true`（`node.conf` 中为 `auth shared enable`）后，仅当 `members.keys` 为空时才允许使用节点密钥登录。 |
| `relays` | 为每个中继节点设置 `id` 和 `key_sha256`，并将相应的密钥保存到 `{dir}/relays.keys`（0600）。可选字段有 `url`、`decoy`、`fronts`、`weight`、`path`、`mask_pub`、`drain`、`replica` 和 `auto_promote`。 |
| `lists` | 名字 → 地址。前导 `.` 或 `*.` 是后缀；CIDR 字符串是 kind 3；其他字符串是精确域名 |
| `lists_path` | 公开 GET，默认 `/static/v3/lists.json` |
| `canary` | 默认为 `fat_hello: true`、`split_hello: false` 和 `pad: 0`（0–2048 字节）。 |
| `cover_dir` | 静态站点的根目录。留空时使用内置页面。 |
| `replicas` | 未签名的额外 `host:port`，给故障切换 |
| `quic_alpn` | 默认 `h3` |
| `controller_key` | 签名密钥种子文件的路径（默认 `{dir}/controller.seed`） |
| `trace` | 会话日志路径。留空时不记录。 |
| `cdn` | 设置 `cdn: yandex` 且未指定 `edge` 时，节点会选择 `tight`。 |
| `cdn_peers` | CDN 来源网段，使用 CIDR 表示法（`node.conf` 中为 `cdn_peer`） |

签名 seed：`{dir}/controller.seed`，随机生成，首次启动（或 `-print-pub`）时写入，不由令牌推导。公钥给客户端当 `controller_pub`。不重新签发客户端就更换密钥：`loft-node -dir {dir} -roll-key 30`（或面板「访问」→「更换密钥…」），然后重启；已固定旧密钥的客户端和中继节点会在 30 天内按签名交接自行切换（协议 §10.4）。

端点列表包含 `advertise` 和正常发送心跳且未进入 drain 状态的中继节点。连续三次未收到心跳（约 30 秒）或 `ctl` 流中断时，控制器会移除该中继节点，并递增列表序列号。

路径应当看起来像普通站点的资源或 API。参考实现中的默认路径为`/static/v3/build`、`/api/v1/sync`、`/api/v1/tunnel`、`/static/v3/manifest.json`、`/static/v3/lists.json`。

---

## 5. 中继

在 `server/configs/relay.yaml` 中替换示例地址和 `controller_pub`，配置中继节点自己的 `LOFT_TOKEN` 和 TLS 文件。将已启用的网络配置和 `relay.key` 放入 `/var/lib/loft-relay`。

```bash
./loft-node -c server/configs/relay.yaml -dir /var/lib/loft-relay
```

| 字段 | 意思 |
|-------|---------|
| `role` | `relay` |
| `id` | 必须与控制器上的 `relays[].id` 和签发中继密钥时的 id 一致 |
| `controller` | 枢纽 URL：`wss://host/api/v1/sync` 或 `https://host` |
| `advertise` | 客户端连接此中继节点时使用的 URL |
| `decoy` `mask` | 该 IP 地址的伪装配置 |
| `controller_pub` | 控制器公钥（64 hex）；其他密钥签名的切片会被拒绝 |
| `{dir}/relay.key` | 控制器为这个中继签发的密钥（权限 0600）。这里的 `LOFT_TOKEN` 是中继自己的密钥（伪装），不是控制器的 |
| `fronts` | 该中继节点支持的传输方式 |
| `controller_alt` | 备用控制器的 URL，按顺序尝试 |
| `promote_after` | 自动接管前的等待时间，单位为秒（默认 300）。在 `node.conf` 中最小值为 60。只能为一个备用控制器启用 `auto_promote`。 |
| `cert` `key` | 该 IP 地址的公网 TLS 证书和私钥 |

中继节点建立中继链路时会在 Hello 中设置 `relay` 能力标志，随后打开控制流 `ctl:1`（enrol、beat），并为每个成员打开 `hub:1` 或 `hub:2` 流。

请单独配置服务器、证书和 DNS。中继节点通过 enrol 消息向控制器注册。

### 备用控制器

备用控制器是一种中继节点，负责保存主控制器的状态副本，并在主控制器不可用时接管服务。在面板中勾选“备用控制器”（`node.conf` 中的 `relay … replica`），再使用 `--role replica` 安装中继节点。安装命令已包含主控制器地址。

注册成功（`enrol_ok`）后，主控制器会发送 `network.conf`、`members.keys`、`relays.keys`、`controller.seed`、`controller.roll`、`controller.epoch`、`lists.conf`、`node.conf` 和节点令牌。任一项发生变化时，主控制器会重新发送副本。备用控制器将副本保存在 `{dir}/standby`，面板显示最近一次接收时间。每个中继节点都会按安装命令中的地址顺序尝试连接主控制器和备用控制器（`controller URL 备用地址 …`）。

如果控制器不可用，请在备用服务器上以 root 身份执行以下命令。

```bash
loft-node -dir /var/lib/loft -c /etc/loft/node.conf -promote
systemctl restart loft-node
```

备用服务器接管控制器后，成员列表、中继密钥、控制器密钥和伪装密钥均保持不变，客户端和中继节点可以继续使用原有链接。新控制器沿用备用服务器自己的地址、证书和伪装站点。客户端通过端点列表找到新控制器，中继节点则通过各自的控制器列表找到它。

请将旧控制器重新部署为新控制器的备用服务器，避免两个控制器同时运行。中继节点每两分钟检查一次所有控制器地址。如果旧控制器再次启动，首个与它建立连接的中继节点会向它发送接管记录。旧控制器收到记录后，会在节点目录中写入 `fenced` 文件并停止运行。删除该文件后，它才能再次以控制器身份启动。

**自动接替。** 为备用控制器勾选“自动接替”（中继配置行中的 `auto_promote`）。各中继节点会向每台备用控制器报告主控制器是否可达。每份报告都带有时间戳和中继节点的签名，通过 HTTPS POST 发送到备用控制器的公网地址。这些地址在中继节点的 `controller` 行中列于主地址之后。报告每 10 秒发送一次，间隔允许有 ±2 秒的偏差。发送时复用现有连接，无需额外端口。

只有在主控制器持续不可达的时间达到 `promote_after`（默认 300 秒），且过去 30 秒内超过半数的中继节点（至少两个）报告相同故障时，备用控制器才会接管服务。仅主备控制器之间的链路中断不会触发切换。备用控制器在 `{dir}` 中写入 `promoted` 文件并退出。systemd 随后使用已保存的副本将其作为主控制器重新启动。运行 `loft-node -c /etc/loft/node.conf -dir /var/lib/loft -promote` 可将新角色写入 `node.conf` 和 `loft.env`。

---

## 6. 客户端

在 `clients/go/configs/client.yaml` 中，将 `token` 设为成员密钥并替换示例网址和路径。直连时删除 `cdn: yandex`。如果只测试 SOCKS5，请删除 `listen.tun`。在另一个终端运行 curl。

```bash
./dist/clients/go/loft -c clients/go/configs/client.yaml
curl --proxy socks5h://127.0.0.1:1080 https://example.com
```

图形客户端和 `client.yaml` 中的 SOCKS5 监听地址为 `127.0.0.1:1080`。未指定端口时，命令行工具 `loft` 和 `loft-front` 使用 `127.0.0.1:18080`，以便与图形客户端同时运行。设置 `tun: auto` 可启用 TUN。使用 `-if en0`（或本机、网关的 IPv4 地址）将传输套接字绑定到指定的网络接口。`loft-front`、`loft-probe` 和 `loft-bench` 支持同一参数。`loft-front` 和 `loft-bench` 的 `-h2-max-age` 对应 YAML 中的 `h2_max_age_ms`，值为 0 时保留连接直到出错。

切换网络（Wi-Fi、LTE 或 VPN）时，SOCKS 和 TUN 继续工作，覆盖网络地址保持不变，辅助进程也会继续运行。GET 通过新路由重新建立 HTTP/2 连接，保留原有的 sid 和 mux 会话。其他传输方式进入 Park 状态。客户端使用新的 `0x02` 消息和原有的 `instance_id` 恢复会话。启用 `hold` 后，节点会在 `gap_hold_ms` 指定的时间内（默认 8 秒）保留 mux 流及其 TCP 连接。收到 Leave 消息时，会话立即结束。

在客户端 YAML 配置中设置 `pause: starlink` 后，客户端会在预计的低轨卫星切换时段暂停发送多路复用器的 Data 帧。切换周期为 15 秒。控制帧仍正常发送。此选项仅在客户端生效。

### 覆盖网出站探测

`loft-probe` 经 Loft 查 ICMP、TCP、UDP、DNS、HTTP 和 HTTPS，不改系统路由，不开 utun。如果 ping 正常但无法打开网站，或默认路由已关闭，可用此工具排查问题。

```bash
make probe
./dist/clients/go/loft-probe                                          # icmp + tcp + dns + http/https
./dist/clients/go/loft-probe 8.8.8.8                                  # 经覆盖网 ICMP echo
./dist/clients/go/loft-probe -proto tcp 1.1.1.1:443
./dist/clients/go/loft-probe -proto https https://example.com/        # HTTPS 状态码和往返时间
./dist/clients/go/loft-probe -via socks -proto tcp example.com:443    # 使用现有的 loft SOCKS 连接，无需新建会话
./dist/clients/go/loft-probe -c "$PROFILE" 8.8.8.8
./dist/clients/go/loft-probe -if en0 -c "$PROFILE" 8.8.8.8
```

检测 HTTP 和 HTTPS 时，工具会显示主机名、端口、状态码和往返时间。请求中包含路径和查询参数，输出中则不会显示这些信息、凭据、URL 片段或响应内容。要测量传输速率，可用 `-bytes N` 最多读取 N 字节，或用 `-upload N` 发送 N 字节。

`-via auto`（默认）先检查 SSTP 配置，再尝试 mux，最后使用 SOCKS5。`-via mux` 会单独建立 GET、WS、H2、QUIC、H3 或 L3 会话，支持 ICMP。`-via socks` 跳过 ICMP，默认连接 `127.0.0.1:1080`。如需使用命令行客户端的默认端口，请添加 `-socks 127.0.0.1:18080`。将 `PROFILE` 设为已有 YAML 配置文件的路径。即使关闭证书验证，SSTP 客户端也要求使用 TLS 1.2 或更高版本。

| 字段 | 意思 |
|-------|---------|
| `token` | 成员密钥，必填 |
| `member_id` | 密钥对应的成员 ID |
| `edge` | 通过 GET 连接时优先尝试的 URL，可省略 |
| `pause` | 默认为空。`starlink` 启用定时暂停。 |
| `instance_id` | 可选的实例 ID。省略时，`loft` 会将其保存在配置文件旁，替换原扩展名（`client.yaml` → `client.instance`）。 |
| `select` | `auto`（默认）会尝试所有已配置的出站连接。指定名称或类型时，使用第一个匹配项。 |
| `fronts` | 额外过滤。空 = 出站类型（默认 GET） |
| `inner` | 请求使用的数据加密算法：`clear`、`aes`、`aegis` 或 `hiae`。空或 `chacha` 不写 Hello 字节（ChaCha20-Poly1305）。节点确认该标识，否则会话留在 ChaCha20-Poly1305。`get` 保持 ChaCha20-Poly1305。`loft-front -inner` 是同一字段。iOS、Android 与 macOS 客户端仅在以 `-tags hiae`（`HIAE=1`）编译时包含 HiAE。AEGIS-128L 在每次编译中都有。 |
| `cc` | 对于直连的 QUIC 会话（`quic`、`h3` 或基于 HTTP/3 的 `l3`），客户端可以请求 `off`（默认）、`bbr` 或 `fixed`。节点会返回双方采用的模式。所请求的模式不可用时，保留默认设置。TCP 使用内核默认设置。在检测异常流量模式的网络中，建议保留 `off`。 |
| `cc_up_mbps`、`cc_down_mbps` | 用于 `fixed`：本客户端发送多快、能接收多快，Mbit/s。请设为线路实际速度：固定速率在丢包时不会降速。`0` 使该方向保持默认。 |
| `disorder` | 1.0.77 版本中的实验选项，默认关闭，仅适用于 TCP。发送外层 ClientHello 的起始部分时，IP TTL 为 1，随后内核使用正常的 TTL 重传。如果 DPI 设备不保留乱序到达的报文段，就可能无法识别服务器名称。每次新建连接会增加约 200 毫秒的延迟，在只允许访问指定域名的网络中可能影响连接。此选项会在该连接上取代 `split_hello`。对应的 loft-front 参数为 `-disorder`。 |
| `l3_shape` | 1.0.77 版本中的实验选项，默认关闭。客户端请求节点调整 `l3` 流量的包长和时序，以降低嵌套 TLS 握手特征的可辨识度。每条 TCP 流的起始报文段最多暂存 12 毫秒，并填充到预设长度。收到对端的首个数据段后立即回复填充消息。节点须在 Status 中确认支持此功能（能力位 48）。对应的 loft-front 参数为 `-l3-shape`。 |
| `bootstrap` | 客户端在身份验证前下载节点清单的 URL。请使用证书受信任的 HTTPS 服务。下载节点清单和地址列表时，客户端会拒绝重定向。只有已固定控制器公钥时才能使用 HTTP。 |
| `controller_pub` | 控制器的 32 字节 Ed25519 公钥。Go 客户端支持 64 位十六进制数、标准 Base64 或无填充的 Base64url，用于验证节点清单和地址列表。 |
| `tofu` | 默认关闭。若未设置 `controller_pub`，设为 `true` 后客户端会固定首次通过签名验证的公钥。只有通过 HTTPS 下载清单并成功验证证书后，客户端才会根据清单首次固定公钥。若 `controller_pub` 格式有误，客户端不会启用首次使用时信任机制。 |
| `outbounds` | 至少一项，每项都必须包含 `type` 和 `url`。 |
| `use` | 列表名 → `direct` \| `via` \| `drop` |
| `default` | 没有列表命中时的动作（默认 `via`） |
| `p2p` | `false` 关掉直连覆盖网络尝试。直连 TCP 是加密的（成对 ECDH） |
| `lists_url` | 改写地址列表的 GET |
| `listen.socks5` | 在 `loft` 中省略或留空时使用 `127.0.0.1:18080`。设为 `"off"` 可关闭 SOCKS5。 |
| `listen.tun` | 空 = 关；`auto` 建 utun |
| `listen.tun_addr` | TUN 前缀；地址是 Status 给的覆盖网络 IP |
| `listen.kill_switch` | TUN 断开后继续禁用系统默认路由 |
| `listen.http` | LAN 运营页（MikroTik `:8090`） |
| `listen.http_pass` | 该页的可选密码 |
| `listen.bind` | 和 `-if` 一样；命令行 `-if` 优先 |
| `listen.uplink` | 容器出口用的 RouterOS WAN 名（`ether1`、`lte1`） |
| `listen.gateway` | `nat`（默认）或 `route`（保留局域网源地址） |

要使用 `loft-bench` 对比启用和关闭实验选项时的性能，请先在节点上运行 `loft-bench -serve 0.0.0.0:9474`。测试 `l3` 时请指定 `-origin <node address>:9474`，因为节点不会将 `l3` 流量转发到自身的回环接口。

在节点上启用 `h2` 和 `l3`。将 `MEMBER_KEY` 设为有效的成员密钥，并替换示例中的节点和测试服务器地址。

```
make bench
./dist/clients/go/loft-bench -url https://node.example:443 -token "$MEMBER_KEY" -type h2,l3 -origin 203.0.113.5:9474 \
  -disorder -l3-shape -ab 10 -csv run.csv     # 10 轮测试，交替关闭和启用选项
./dist/clients/go/loft-bench -url https://node.example:443 -token "$MEMBER_KEY" -type h2,l3 -origin 203.0.113.5:9474 \
  -disorder -l3-shape -soak 10m
```

`-ab` 按传输方式和选项组合列出失败次数、新连接的握手时间和首字节时间（中位数及第 95 百分位数），以及下载和上传速度。启用 `l3_shape` 时还会显示发送的填充字节数占客户端数据包字节数的百分比。`-soak` 显示平均速度、传输错误、会话意外终止次数、重连时间和停顿次数。连续一秒或更长时间未传输任何字节即计为一次停顿。CSV 中每个样本占一行。

`outbounds` 中的每一项可设置 `name`、`type`（`get`、`ws`、`h2`、`quic`、`h3` 或 `l3`）、`url`、`path`、`sni`、`cdn`（`yandex`、`cloudflare` 或留空）、`fingerprint`、`decoy`、`header_budget`、`inflight`、`h2_max_age_ms`、`insecure_skip_verify`、`mux` 和 `mask_pub`。

`fingerprint` 字段指定 TLS ClientHello 的格式。客户端默认使用 uTLS 的 `chrome` 配置，其他浏览器配置包括 `firefox`、`edge`、`360` 和 `qq`。`go` 使用 Go 的标准密码套件列表，JA3/JA4 过滤器可以将其与浏览器的列表区分开来。在有此类过滤的网络中，协议要求 ClientHello 格式与浏览器兼容，但不限定具体的实现库。

`header_budget` 限制编码后的 Cookie 值大小。Go 客户端默认为 16384 字节（16 KiB）。示例 `client.yaml` 显式设置为 12288 字节和 `inflight: 4`。切换到 `tight` 时会保留较小的请求头上限。

直连时，`plain` 的 `inflight` 默认为 8。两端都允许时可提高到 96。`loft-bench` 的 `-get-inflight` 默认为 48。Status 指定 `tight` 时，客户端先将并发上限设为 16，再应用 Status 中更低的限制。

`h2_max_age_ms` 默认为 0，表示客户端会一直复用发送 GET 请求的 HTTP/2 连接，直到连接出错。正值指定连接的最长使用时间，单位为毫秒，最短为 15 秒，最长为 1 小时。重建 TCP 连接时，客户端会保留 mux 会话和 GET 会话 ID。

客户端通过 Cookie 的 `session=` 字段发送数据。首个 GET 请求带有 `0x02` 标记，请求路径中包含会话 ID。

客户端将覆盖网络中的 ICMP 数据包封装在 CmdDgram 消息中，发往 `dst:1`。节点直接响应发往网关的回显请求，并代替客户端向外部地址发送回显请求。

节点提供伪装站点的服务器名称（SNI）。通过 CDN 连接时，客户端使用 CDN 的主机名。

[Yandex Cloud CDN 配置指南](yandex-cdn_zh.md)介绍了如何创建源站组和 CDN 资源、关闭缓存，以及如何为 GET 请求设置 16 KiB 的上限。

`bootstrap` 必须是持有有效证书的主机或 CDN。发往伪装站点 IP 且不含会话 HMAC 的 GET 请求将转发到源站。

客户端发送 `GET /static/v3/manifest.json` 获取端点列表。响应格式为 `{"v":1,"p":"<base64url>"}`，其中不含成员密钥。握手后，客户端根据 Status 消息更新端点列表。连接失败时，客户端先尝试已配置的传输方式，再尝试未经签名的 `replicas` 中的地址，最后尝试端点列表中的地址。

### 地址列表

控制器发布命名地址列表。客户端根据列表名称选择操作。

```yaml
# server.yaml
lists:
  banks: [example-bank.test, .bank.example]
  video: [youtube.com]
  ads: [ads.example]
```

```yaml
# client.yaml
default: via
use:
  banks: direct
  video: via
  ads: drop
```

如果目标同时匹配多个列表，客户端按 drop、direct、via 的优先级选择一项操作。SOCKS 匹配主机名，TUN 按 CIDR 网段匹配目标 IP。客户端通过 `GET /static/v3/lists.json` 获取列表。Status 包含序列号和哈希值。

列表名称由管理员指定，协议将名称视为不透明字符串。

---

## 7. 伪装站点

节点自行处理带有有效 `session_id` 的 loft ClientHello。无论 SNI 是什么，节点都会将未通过身份验证的 TCP 连接转发到 `decoy:` 指定的源站，包括明文连接和 ClientHello 格式错误的连接。同一端口的 UDP 流量也会转发到该源站，但 Initial 数据包带有 loft 标记的 QUIC 连接除外。因此，从此版本起，即使配置了伪装站点，客户端仍可使用 quic 和 h3 传输方式。

设置 `mask: true` 后，节点会向 loft 客户端出示包含目标站点身份信息的 ECDSA 终端证书，探测请求仍会转发到源站。`cdn_peers` 以 CIDR 格式列出允许使用节点自身的 SNI 且无需会话 ID 即可访问源站的网段。如果源站是与节点部署在同一台主机上的 nginx，启用 `decoy_proxy enable` 后，nginx 就能获取客户端的真实 IP 地址，用于记录日志、限制请求频率和保护面板登录。

`session_id` 是 32 字节。sid v3 是和节点 X25519 做 ECDH 再 HKDF（`mask_pub` / 分享链接 `pbk`）。sid v2（回退）是成员密钥上的 HKDF。偷到的成员密钥只标 v2 hello。

启用证书伪装后，如果 SNI 为伪装站点的域名，节点只接受使用 sid v3 的 ClientHello（`mask_pub` / `pbk`），并将使用 sid v2 的连接转发到源站。ClientHello 提供 X25519MLKEM768（群组 `0x11EC`）时，伪装选择该群组（[RFC 10024](https://www.rfc-editor.org/rfc/rfc10024)，Post-Quantum Traditional (PQ/T) Hybrid Key Agreement Mechanisms for TLS 1.3）。终端证书不在公共 CA 的信任链中。10 分钟内重复同一 `client_random` 会被视为探测请求并转发至源站。启用证书伪装的节点仅接受带有 v3 标记的 QUIC Initial 数据包。

请将 YAML 示例中的主机名替换为实际使用的源站主机名。请确保目标网络可以访问这些站点，并且节点能够将 TLS 连接转发到相应源站。协议未指定固定的主机名。

---

## 8. 带外

创建虚拟机、配置 DNS、申请受信任的公有证书和更新二进制文件都不属于协议的范围。协议规定了如何传输 enrol、beat、slice 和 drain 消息，以及端点列表和地址列表。

典型部署：

1. 为公网域名签发证书（或在 CDN 上终止 TLS）。
2. 在数据目录中准备 `network.conf` 和 `members.keys`，设置节点密钥，使用 `-c` 和 `-dir` 启动控制器。
3. 在不会将这些请求转发到伪装站点的主机上发布 `controller_pub` 和 `bootstrap` URL。
4. 为每个中继节点设置已登记的 `id` 和 `controller_pub`，将签发给该 ID 的密钥写入 `{dir}/relay.key`。
5. 为每个成员分配密钥并提供 `client.yaml`（或 `.loft` 文件）。

---

## 9. 故障

| 现象 | 检查项 |
|---------|--------|
| `token is required` | 将客户端 YAML 中的 `token` 设为成员密钥。客户端不读取 `LOFT_TOKEN`。 |
| `LOFT_TOKEN or member keys required` | 节点找不到节点密钥或有效的成员密钥。请检查 `token`、`LOFT_TOKEN` 及 `-dir` 目录中的成员记录。 |
| `network disabled` | `network.conf` 里的 `enable` |
| TLS 握手无响应 | 检查伪装站点的 SNI、mask 设置、证书和 `session_id`。 |
| 获取清单时收到 HTML 页面 | 检查未携带会话 HMAC 的 bootstrap 请求是否发往伪装站点的 IP 地址。 |
| 中继 `enrol_no id` | id 不在 `relays:` 里、已下线（drain），或中继密钥是为别的 id 签发的 |
| `auth_already_online` | 密钥已被其他实例使用。请启用 `multi` 或停止其他实例 |
| `auth_limit` | `multi_limit` |
| `policy_drop` | `peers: hub` 下的覆盖网络 Open，或 ACL drop |
| SOCKS 正常，但 TUN 无流量 | 检查 `tun: auto`、客户端权限和排除的出站主机列表。 |
| TUN 断开后默认路由消失 | 检查 `kill_switch`，然后恢复路由或重新连接。 |
| 使用 GET 时 ping 延迟约为一秒 | 空闲时 GET 请求间隔为 `keepalive/2`，最短为一秒。请重新连接以恢复 Dgram 后的轮询。 |
| 上传停滞或出现 TLS bad record 错误 | 检查 GET 的 `inflight` 设置。`plain` 模式的默认值已从 1 改为 8。 |

---

## 10. Debian

完整的安装选项和升级后的检查步骤请参阅 [Debian 安装说明](../server/debian/README_zh.md)。

运行 `make dist-node` 构建压缩包。从 `dist/node/linux-amd64/` 或 `dist/node/linux-arm64/` 中选择适用于目标架构的压缩包，将其复制到 Debian 主机。确保当前目录下该架构的压缩包只有一个，然后在主机上运行以下命令。

```bash
arch=$(dpkg --print-architecture)
workdir=$(mktemp -d)
tar -C "$workdir" -xzf loft-node-*-linux-"$arch".tar.gz
cd "$workdir"/loft-node-*-linux-"$arch"
sudo ./install.sh --unattended
```

在中继节点上，将 `RELAY_KEY` 设为签发给 `ru1` 的密钥，将 `CONTROLLER_PUB` 设为控制器的 Ed25519 公钥（64 位十六进制数）。请替换示例中的两个地址。

控制器默认使用 GET。为 `relay` 和 `replica` 指定 `https://controller.example`。只有当 `fronts` 包含 `ws` 且路径与 `ws_path` 一致时，才使用 `wss://controller.example/api/v1/sync`。中继节点必须信任控制器的 TLS 证书。如果使用私有 CA，请在每个中继节点和备用控制器上安装该 CA 的证书。

```bash
sudo ./install.sh --role=relay --id=ru1 \
  --controller=https://controller.example \
  --relay-key="$RELAY_KEY" \
  --controller-pub="$CONTROLLER_PUB" \
  --advertise=https://203.0.113.10
```

运行 `make dist-node` 构建 Debian 软件包。有关 `amd64` 和 `arm64` 上的角色配置和升级步骤，请参阅 [Debian 安装说明](../server/debian/README_zh.md)第 3 节。

首次单独安装控制器时，`install.sh` 会启用 GET、禁用共享密钥认证并为 `operator` 签发密钥。仅当 `/root/loft-client.yaml` 不存在时，脚本才会创建该文件并设置权限为 0600。通过面板或 `.deb` 包安装时不会创建此文件。`LOFT_TOKEN` 保存节点密钥。控制器会单独生成签名密钥的种子。

首次安装时，节点的 `get_path` 和客户端的 `outbounds[0].path` 均默认为 `/static/v3/build`。指定 `--decoy` 后，安装脚本会将 `decoy` 和 `mask` 分别写在 `node.conf` 的两行中。如需启用伪装，请同时指定 `--mask`。

如需使用自己的证书，请同时指定 `--cert` 和 `--key`，并将 `--advertise` 设为与证书匹配的 HTTPS 地址。新生成的客户端配置会验证用户提供的证书或已安装的证书（`insecure_skip_verify: false`）。只有在本次安装中生成了自签名证书时，脚本才会设置 `insecure_skip_verify: true`。

升级控制器、中继节点或备用控制器时，在新版归档的解压目录中运行 `sudo ./install.sh --unattended`。脚本会读取已保存的角色，并修正未经修改的旧版客户端配置中的 GET 路径。请检查客户端已导入的副本。

---

## 11. 面板 HTTP API

loft-panel 的 HTTP API 使用 JSON 格式，路径以 `/api/` 开头。路由定义见 [OpenAPI 3.1 规范](panel-api.yaml)和 `server/panel/web/web.go` 中的 `Handler()` 函数。

脚本请求需携带 `Authorization: Bearer lpt_…` 请求头。可在 “个人中心 → API 令牌” 中或通过 `POST /api/me/token` 获取令牌。使用 Bearer 令牌的 POST 请求无需 CSRF 令牌。浏览器会话使用 `loft_panel` Cookie，发送 POST 请求时需将 `X-CSRF-Token` 设为 `GET /api/state` 返回的 `me.csrf` 值。JSON 中含有未知字段时，服务器返回 HTTP 400。重启节点的请求返回 HTTP 202 和 `{"job":"<id>"}`。可轮询 `GET /api/jobs/{id}` 查看任务进度。将 `PANEL_TOKEN` 设为包含 `lpt_` 前缀的完整令牌。在面板所在主机上运行以下命令。

```bash
curl -sS -H "Authorization: Bearer $PANEL_TOKEN" http://127.0.0.1:8091/api/network
```

---

### 将流量转发给网络成员

以面板所有者身份打开**互联网 → 转发 → 添加规则**，选择节点的入站 IPv4 地址、服务和目标。在表单底部核对两个地址。关闭规则后，已保存的设置仍会保留。

| 任务 | 服务和外部地址 | 目标 | 访问权限 |
| --- | --- | --- | --- |
| 在浏览器中打开 NAS | HTTPS，`nas.example.org`，端口 443 | NAS，HTTP 端口 5000 | 登录 loft 后可访问 |
| 仅与同事共享网站 | HTTPS，`team.example.org`，同样使用端口 443 | 服务器，端口 8080 | 指定用户和角色 |
| 将证书保留在设备上 | TLS 透传，`box.example.org`，端口 443 | 设备，端口 443 | 按 IP 限制或公开访问 |
| 连接远程桌面 | RDP，端口 13389 | 办公电脑，端口 3389 | 仅限指定 IP |
| 转发一段连续的端口 | TCP + UDP，端口 9000–9003 | 内部 IP，起始端口 8000 | 仅限指定 IP |

最后一条规则将端口 9000–9003 依次映射到端口 8000–8003。每条规则最多可包含 64 个端口。列表最多支持 128 条规则，地址、传输协议和端口的组合总数不能超过 512。

**目标。** 如果端口允许多台设备连接，即使当前只有一台在线，也需要选择指定设备。两台或更多设备在线时，“网段”中的端口会显示在线设备数。点击端口可查看平台、地址和设备标识符的最后十个字符。为每个 RDP 目标设置不同的外部端口。

先更新节点和面板，再用新版客户端连接每台设备。已有的共享端口规则需要指定设备。目标离线时，规则显示“等待设备上线”。设备重新连接后，转发将自动使用新 IP。客户端在实例文件旁的 `*.device` 文件中保存私钥。请勿将该密钥复制到其他设备。密钥丢失后，请在规则中重新选择设备。

单设备端口只需选择成员。手动输入地址时，请使用为该成员保留的 IP 地址，或使用明确经该成员路由的子网中的地址。默认路由不适用于此场景。在 mux 模式下，本地服务必须监听 `127.0.0.1` 或所有地址。要通过 mux 转发 UDP，请更新客户端。在 L3 模式下，服务通过 TUN 地址接收流量。如果目标是客户端后方的子网，请启用数据包转发，并配置返回 loft 网关的路由。使用**其他 IP 协议**时，必须启用 L3、填写协议号并指定一个允许访问的源地址。

**域名。** 将每个域名的 A 记录指向节点的入站 IP 地址。对于托管区域，可以在**更多**中启用为公网 IPv4 地址创建记录的选项。如果记录冲突，loft 会保留原记录。对于 HTTPS，可以选择已上传且用途为“转发”的证书，也可以让面板自动选择。面板会先查找匹配的证书，找不到时再通过 ACME 申请。如果已为该区域配置 DNS 服务商，面板会使用 DNS-01 验证。其他域名需要允许从公网访问 TCP 端口 80，以完成 HTTP-01 验证。即使删除规则或后续步骤失败，已创建的记录和证书仍会保留在“域名”中。

使用 HTTP-01 时，至少有一条 A 或 AAAA 记录必须指向本机网络接口上的公网 IP 地址。面板只通过 TCP 端口 80 检查匹配的地址。如果服务器位于 NAT 后面且本机网络接口没有公网地址，请使用 DNS-01 或上传证书。

HTTP 根据 Host 请求头选择站点。对于 HTTPS，节点会检查 TLS 服务器名称（SNI）是否与 Host 一致，也可以将 HTTP 请求重定向到 HTTPS。如果目标设备使用 HTTPS，其证书必须对外部域名有效，且受节点信任。使用 TLS 透传时，客户端必须发送节点可见的 SNI。常规 RDP 连接要求为每台电脑分配独立的外部端口。要通过 **RD Gateway** 按名称连接，成员需事先配置好网关。点击 `.rdp` 按钮可生成不含密码的连接文件。

**登录 loft。** 请为受保护的站点分配独立域名，选择 HTTPS 并在节点上终止 TLS。新的 HTTPS 服务默认要求用户登录面板。可以允许所有面板用户访问，也可以指定用户名和角色。用户名或角色任一匹配即可。还可在**更多**中按 IP 地址限制访问。登录需要面板账号和可通过 HTTPS 访问的面板域名。一次性代码交换完成后，浏览器会返回原网址。站点会话最长有效期为一小时，登录代码的有效期为一分钟。面板在收到每个新请求时都会检查会话和权限。用户退出登录或账号被停用后，已建立的 WebSocket 连接可能仍会保持。关闭规则会断开这些连接。

如果面板对外提供 HTTPS 服务的端口不是默认的 443，请在 `/etc/loft-panel/panel.env` 中指定端口，例如 `PANEL_HTTPS_PORT=24443`，然后重新保存规则。此设置只更改登录链接中的端口，HTTPS 监听端口需单独配置。

**验证。** 节点从 `-c` 指定的配置文件所在目录读取 `forward.json`。在 Debian 上，文件路径为 `/etc/loft/forward.json`，权限和属主为 `0640 root:loft`。该文件包含私钥。端口 80 上的 HTTP 请求由 nginx 转发到本地监听地址 `127.0.0.1:18092`。转发服务通过 SNI 与节点共用 TCP 端口 443，UDP 端口 443 由节点占用。流量经成员会话转发，Web 服务可从 `X-Forwarded-For` 获取源 IP 地址。请检查防火墙和上游路由器是否允许访问外部端口，面板不会更改这两处设置。

保存规则后，请在列表中查看状态。“等待节点”表示面板尚未收到最新统计信息。“已开启”表示监听端口和会话均可用。还需从外部网络实际连接应用，确认可以访问。时间段以服务器时钟为准，截止日期按浏览器的本地时间输入。还可启用日志、限制连接数和规则的总带宽。配置更新时，节点会保留未更改规则的现有连接。

---

## 12. 测试

```bash
make test
go test ./internal/wire ./internal/crypto ./internal/mux ./internal/netconf ./internal/transport
```

协议测试涵盖帧格式、Hello 和 Status 消息、端点列表篡改检测、地址列表和节点集群。传输测试检查伪装站点的 `session_id` 处理、端点列表获取和覆盖网络策略。在某些主机上，测试套件可能会跳过通过 TCP 回环连接验证伪装功能的测试。`make test` 还会运行 `server/debian/install_os_test.sh` 和 `server/panel/debian/install_test.sh`。

在 Unix 系统上运行 `go test ./server/debian` 即可测试安装脚本。测试在临时目录中运行，无需 root 权限。测试使用 loft 自身的解析器读取生成的节点和客户端配置，检查 GET 路径、TLS 证书验证、`decoy` 和 `mask` 指令，以及升级时是否保留原有设置。

`make test` 会执行 `go test ./...`，其中也会包含 Git 忽略的本地目录下的 Go 包。如果 `reports/` 中存放了独立程序，请使用以下命令单独测试项目包和两个安装脚本。

```bash
go test ./clients/... ./internal/... ./lab/... ./server/...
sh server/debian/install_os_test.sh
sh server/panel/debian/install_test.sh
```

---

## 13. GitHub Actions

推送到 `main` 或提交针对任意分支的拉取请求时，Test 工作流都会运行 `make test`。

标签 `vX.Y.Z` 必须和根目录 `VERSION` 一致。发布标签后，工作流会构建以下文件。

- Linux 节点和面板的 tar.gz 归档及 `.deb` 软件包（amd64、arm64）
- Android 和 Android TV 的 APK，需同时设置 `LOFT_ANDROID_KEYSTORE` 和 `LOFT_ANDROID_KEYSTORE_PASSWORD`
- MikroTik 容器镜像（amd64、arm64、armv7）和 Keenetic Entware 软件包（aarch64、armv7、mipsel）
- CLI 归档（`loft`、`loft-front`、`loft-probe`、`loft-bench`，linux/darwin，amd64/arm64）
- Windows 便携 ZIP 和自动更新 ZIP（amd64、386 和 arm64）、x64 和 x86 安装程序以及带签名的 SHA-256 清单
- macOS DMG，ad-hoc 签名：`loft-macos-<ver>-arm64.dmg` 和 `loft-macos-<ver>-amd64.dmg`（`BUMP=0`，CI 不改写 `clients/macOS/VERSION`）。构建机使用 Apple 芯片；Intel 是 Swift/Go 交叉编译（`ARCH=x86_64`）。

工作流将这些文件发布到 GitHub Releases。Dist 还会把标签拉进 [proxy.golang.org](https://proxy.golang.org)，并请求 [pkg.go.dev](https://pkg.go.dev/github.com/a3app/loft)，让模块页跟上这次发布。文件名是 `loft-<product>-<ver>[-<os>]-<arch>.<ext>`（`loft-macos-<ver>-arm64.dmg`、`loft-node_1.0.77_amd64.deb`）。同一标签再跑一遍工作流会替换文件。没有标签时，Actions → Dist → Run workflow 只上传产物。

在本地运行 `make dist` 可构建节点和命令行客户端软件包，运行 `make dist-panel` 可构建面板软件包。如需创建 DMG 映像并保留 macOS 应用的版本号，请运行 `make macos-dmg BUMP=0`。Developer ID 签名和公证需在可访问钥匙串的 Mac 上完成。GitHub Actions 工作流不执行这两步。
