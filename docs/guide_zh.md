# 跑 loft

[English](guide.md) · [Русский](guide_ru.md) · **中文**

软件 1.0.72。协议 1.0（loft/1.0）。规范：[protocol_zh.md](protocol_zh.md)。结构：[architecture_zh.md](architecture_zh.md)。

这是参考实现。

---

## 1. 编译

Go 1.24 或更新，在仓库根目录：

```bash
make test
make node
make client    # dist/clients/go/loft
make probe     # dist/clients/go/loft-probe
make macos     # dist/clients/macOS/Loft.app
make macos-dmg # dist/clients/macOS/loft-macos-<ver>-{arm64,amd64}.dmg  （Applications 符号链接）
make macos-dmgs # arm64 和 x86_64 两份 DMG（CI）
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

`--version` 打印程序名、semver 和协议范围。

`make client` 是 `dist/clients/go/loft`。`make probe` 是 `loft-probe`。macOS 应用还要 `loft-front`：

```bash
go build -ldflags "-s -w -X github.com/a3app/loft/internal/version.Version=$(cat VERSION)" -o dist/clients/go/loft-front ./clients/go/cmd/loft-core
```

---

## 2. 节点角色

**控制器** 存密钥、租约、ACL，以及名册和列表的签名密钥。可以给成员听 443。

**中继** 终结公网 TLS，把明文经干线拷到控制器。IP 用完就扔。成员身份和覆盖网 IP 还在控制器上。

两个角色同一个二进制。角色是 YAML `role: controller` 或 `role: relay`。

---

## 3. 覆盖网

路径：`{dir}/network.conf`（旧的 `{dir}/network.yaml` 还能加载）。没有它节点起不来。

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

客户端通过 Status 接收 `dns.servers`。列表为空时使用网关。`enabled: false` 保留系统 DNS 设置。

Go 客户端的内置 TUN 解析器通过 Loft 会话转发发往网关的查询。它优先使用 Cloudflare（`1.1.1.1`），超时、连接失败或收到 SERVFAIL、REFUSED 时改用 Google（`8.8.8.8`）。接下来的 30 秒内优先使用备用服务器。两家提供商都可能看到查询的域名。节点通过 UDP 或 TCP 的 53 端口访问它们。没有会话时，客户端不会通过物理网卡发送这些查询。配置中的其他 DNS 地址保持不变。

直接到达节点网关 53 端口的查询使用 `dns.upstream`。节点支持 DNS-over-HTTPS（`https://`）、DNS-over-TLS（`tls://`，853 端口）和 UDP/53，收到截断的 UDP 响应时用 TCP 重试。`quic://` 为保留协议。列表为空时默认通过 HTTPS 使用 Cloudflare 和 Google。显式列表不会追加公共 DNS。收到 NXDOMAIN 或成功的空响应后不再重试。

成员密钥是 `lt_` 加 48 个十六进制字符（24 字节）。`network.conf` 存 SHA-256。明文在 `{dir}/members.keys`（权限 0600），因为 HMAC 和 HKDF 不能从哈希跑。运营方能再读这个文件，再生成客户端 YAML。旧配置里可能还留着 `keep_keys`，节点会忽略它。

**重载。** `systemctl reload loft-node`（SIGHUP）在不停止节点的情况下重新读取 `network.conf` 与 `members.keys`。条目未变的成员保持连接；被删除、停用或修改的成员会断开，并以新设置重连。客户端在 Hello 时获得的内容（CIDR、网关、MTU、peers、p2p、DNS、路由、VLAN、会话计时；启用 p2p 时的规则）发生变化时，所有成员都会重连，但仍无需重启。无法加载的文件只记入日志，运行中的配置保持不变。`node.conf`、证书与令牌仍需重启。

**出口通道。** 默认情况下成员经服务器自身路由出网。与 `network.conf` 同目录的 `egress.conf`（由 loft-panel 写入）可改走其他通道：

```
channel wg-nl dev wg-nl check ping probe 1.1.1.1 every 10 fails 3   # 内核接口（WireGuard、OpenVPN、ZeroTier）
channel wg-fi dev wg-fi
channel px socks5 192.0.2.40:1080 user u pass "p w" udp proxy check tcp probe example.com:443
channel web http 192.0.2.41:3128 tls      # HTTP 或 HTTPS 代理（CONNECT）
channel office sstp vpn.example.org:443 user office pass x auth mschapv2
prio main wg-nl wg-fi px then direct limit wg-fi 50/10   # 优先级列表：第一个可用通道，然后 direct 或 block；wg-fi 限速 50/10 Mbit/s
prio both wg-nl wg-fi then direct multi  # 多路径：新连接依次分配到可用通道
prio work office then block
rule member bob via work
rule tag staff via main
rule list blocked via main                # node.conf 中 lists 的列表
default via main
```

规则按顺序匹配，然后是 `default`；每条规则指向一个优先级列表（或 `direct`、`block`）。列表先用第一个能承载流量的通道，再用下一个，最后是 `then` 那一步。通道处于 `off`、没有接口、最近 20 秒连接失败或连通性检查不通过时会被跳过：`check ping`（内核接口）、`check tcp`、`check tls`（连接后再做 TLS 握手）或 `check auto`（HTTPS 探测 ya.ru、nic.ru、google.com；任一成功即可）每 `every` 秒（10）发一次探测，连续 `fails` 次（3）失败即判定断连；一次成功就恢复。`direct check KIND …` 是对主机默认路由的同样探测；失败时优先级列表跳过 `direct`。规则仍可以直接指向通道——此时顺序由该通道的 `fail` 链（通道、`direct`、`block`）决定，与旧文件相同。`multi` 让列表变成多路径：每个新 TCP 连接从下一个通道开始（成员到同一主机的 UDP 保持一条路）。`limit 通道 入/出` 为按该列表出去的所有人限制该通道速度，单位 Mbit/s（入是到成员的方向，0 表示不限）。代理可经由（`via`）另一通道。`dev` 把套接字绑定到接口（SO_BINDTODEVICE）；系统需要相应路由规则（`ip rule add oif DEV lookup TABLE` 并在 TABLE 中设默认路由），由 loft-panel 配置。TCP 流与成员数据报遵循规则；ICMP 与发往节点的 DNS 查询直连。节点在 SIGHUP 时重新读取该文件，并每 5 秒写入 `egress-status.json`（状态、字节数、连接数）。

`LOFT_TOKEN` 是节点密钥（伪装）。客户端用 `members.keys` 里的每成员密钥。`auth shared enable`（YAML 里 `auth_shared: true`）在密钥环空着时把 `LOFT_TOKEN` 当客户端密钥——旧的单令牌覆盖网。环不空就绝不掺节点令牌，标志开着也不行。新安装写 `auth shared disable`，签发一把 `operator` 密钥。

客户端 YAML 带着 `member_id` 和这个成员的 `token`。Hello `member_id` 从对上的密钥绑，不从客户端自称。

| `peers` | 对另一个成员的覆盖网 Open |
|---------|--------------------------------|
| `hub` | Reset `policy_drop`。互联网 Open 不变。成员后面的受管 CIDR 仍拼接。 |
| `mesh` | `p2p` 允许就直连 TCP，否则经节点拼接。 |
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

可选命令：`create vlan`、`ip route DST VIA|member ID|tag NAME`（下一跳是覆盖网 IP、成员 id，或带该 tag 的第一个在线/固定成员）、`ip access-list`（Cisco 扩展 ACL，先匹配先用，`permit`/`deny`，`tag NAME` / `group NAME`，`default deny`）、`config member ID tags …`、`session` 定时器（`handshake_ms`、`idle_ms`、`keepalive_ms`、`lease_hold_ms`、`gap_hold_ms`、`ttl_ms`）以及 `session rate_bps`。`ttl_ms` 是活会话上限（0 = 关）。`lease_hold_ms` 是断开后占 IP。`rate_bps` 是成员会话 bulk Data/Dgram 上限，双向（0 = 关）。覆盖：`config member ID rate_bps N`。

```
config member lab ipaddress 10.8.0.5
config member lab tags lab
config member alice tags ops
ip route 192.168.10.0/24 member lab
ip route 10.20.0.0/16 tag lab
ip access-list overlay
  default deny
  permit tcp tag ops tag db eq 5432
  permit ip tag ops 192.168.10.0/24
session ttl_ms 86400000
```

`default deny` 仍放行覆盖网网关（DNS）。没有这一行时 mesh 成员之间仍通。Status 把 CIDR 推给每个成员，VIA 等于自己覆盖网 IP 的那位除外。打向 `192.168.10.5:22` 的 TCP Open 在 lab 成员上拼成 `192.168.10.5:22`；打向覆盖网 IP 的 Open 仍是 `127.0.0.1:port`。直连 P2P 走同一套 ACL（Status policy）。没有 policy 的老 Status 跳过这项检查。

客户端可以设 `p2p: false`，那就只用 hub 拼接。直连 TCP：客户端听着，宣告 `loft.peer:<port>` 加 32 字节 X25519 公钥，Status 带着节点在 TLS 上看到的主机。连接从第一个字节起即加密（成对 ECDH 加新生成的密钥），没有固定字节。NAT 后面试失败，同一条流走节点。经中继时看到的主机就是中继。客户端大约在 `session_ttl_ms` 的 80% 重新握手。

---

## 4. 控制器

例子：`server/configs/server.yaml`。

```bash
export LOFT_TOKEN='long-secret'
./loft-node -c server/configs/server.yaml -dir /var/lib/loft
```

| 标志 | 意思 |
|------|---------|
| `-c` | YAML：角色、诱饵、前置、名册、TLS |
| `-dir` | `network.conf`、`members.keys`、`controller.seed` |
| `-listen` | 改写监听地址 |
| `-cert` `-key` | YAML 里没写就用 PEM |
| `--version` | 版本 |

| 字段 | 意思 |
|-------|---------|
| `listen` | `:443` |
| `metrics` | Prometheus 抓取监听。默认关。例 `127.0.0.1:9101`，路径 `/metrics`。`off` 或省略即关。不挂在公网 origin 上。 |
| `cert` `key` | 节点证书。诱饵+伪装时，loft 客户端看到 dest 形状的叶子。 |
| `token` | 节点密钥（`LOFT_TOKEN`）：伪装。成员密钥在 `members.keys`。 |
| `get_path` `ws_path` `h2_path` `h3_path` | 前置路径 |
| `get_h2` | GET 的 HTTP/2 连接数，1–4（默认 1）。inflight 总数共用。 |
| `get_inflight` | 不经过 CDN 的直连 GET 并发上限，1–96，默认 8。高 RTT 链路可在 node.conf 中设置 `get_inflight 96`，客户端出站设置 `inflight: 96`。用 loft-bench 对比 `-get-inflight 48` 和 `-get-inflight 96`。较大窗口会增加服务器负载。若延迟升高或出现 HTTP 429，请减小窗口。`tight` 和指定的 CDN 配置不使用此设置。 |
| `get_down` | GET 响应体上限，字节（Status `get_down`）。默认 262144（256 KiB）。下限 16 KiB，上限 1 MiB。节点一次 GET 最多从 mux Pull 这么多。省略 = 256 KiB。 |
| `pad_max` | 空闲 Pad GET 在途上限（Status `pad_max`，CmdTune 第 6 字节）。默认 8。1–16，不超过 `inflight`。客户端可以更少。省略 = 8。 |
| `fronts` | 空 = `get`。要 `ws`、`h2`、`quic`、`h3` 就列入。`connect` 是 mux-off 的 HTTP CONNECT 拼接；未列入则关。`l3` 为 HTTP/2 CONNECT 而后 IP 数据报；未列入则关 |
| `inner` | 节点可以确认的额外数据密码：`clear`、`aes`、`aegis`、`hiae`。空 = 仅 ChaCha20-Poly1305。ChaCha20-Poly1305 始终允许，不能关掉。`get` 不确认 `clear`、`aes`、`aegis` 或 `hiae`。重启后生效。SIGHUP 不重读 `node.conf`。面板「节点」页是同一组勾选。 |
| `cc` | 允许客户端请求的拥塞控制：`bbr`、`fixed`（`off` 或空 = 所有会话保持系统默认）。是否请求由各客户端决定；节点只负责允许。只有基于 QUIC 的会话会切换（`quic`、`h3`，或经 HTTP/3 的 `l3`）；TCP 前置保持内核默认。不经中继，不用于 `get`。重启后生效。 |
| `cc_max UP DOWN` | `fixed` 的上限，Mbit/s：客户端可发送多快、节点向它发送多快。`0` = 不设上限。 |
| `edge` | GET 配置档 `plain` 或 `tight`（Status 字节 0 或 1）。`tight`：Cookie 预算 16 KiB，inflight 16，单次 6 秒。用于 origin 位于会丢掉过胖并发 HEADERS 突发的 CDN 或反向代理之后。默认 `plain`。 |
| `decoy` | `host:port` 列表。第一条是节点身份。空 = 关 |
| `decoy_proxy` | `enable`：每个 TCP 拼接先发一行带客户端地址的 PROXY v1。只用于自己的网页服务器（nginx `listen … proxy_protocol`）；公共网站会出错。默认关。不影响 UDP |
| `mask` | 给 loft 客户端 dest 形状的 ECDSA 握手；探测照样拼接 |
| `role` | `controller` |
| `advertise` | 这条前置在名册里的公网 URL |
| `roster_path` | 公开 GET，默认 `/static/v3/manifest.json` |
| `auth shared` | `enable`：`members.keys` 空时把 `LOFT_TOKEN` 当客户端密钥。默认 `disable`。 |
| `relays` | 允许登记的中继：id、url、decoy、fronts、weight、path、`key_sha256`。这里写的字段覆盖该中继的 url、decoy、fronts、weight。中继密钥本身在 `{dir}/relays.keys`（id → 密钥，权限 0600） |
| `lists` | 名字 → 地址。前导 `.` 或 `*.` 是后缀；CIDR 字符串是 kind 3；其他字符串是精确域名 |
| `lists_path` | 公开 GET，默认 `/static/v3/lists.json` |
| `canary` | 路径金丝雀：`fat_hello`、`split_hello`、`pad` |
| `cover_dir` | 静态站点根。空 = 内置页 |
| `replicas` | 未签名的额外 `host:port`，给故障切换 |
| `quic_alpn` | 默认 `h3` |

签名 seed：`{dir}/controller.seed`，随机生成，首次启动（或 `-print-pub`）时写入，不由令牌推导。公钥给客户端当 `controller_pub`。不重新签发客户端就更换密钥：`loft-node -dir {dir} -roll-key 30`（或面板「访问」→「更换密钥…」），然后重启；钉住旧密钥的客户端和中继会在 30 天内按签名交接自行切换（协议 §10.4）。

活着的名册 = `advertise` 加上在心跳、不是 drain 的中继。三次没打到（大约 30 秒）或 `ctl` 流死了，就把中继拿掉，serial 加一。

路径应当看起来像普通站点的资源或 API。这棵树的默认：`/static/v3/build`、`/api/v1/sync`、`/api/v1/tunnel`、`/static/v3/manifest.json`、`/static/v3/lists.json`。

---

## 5. 中继

例子：`server/configs/relay.yaml`。

```bash
./loft-node -c server/configs/relay.yaml -dir /var/lib/loft-relay
```

| 字段 | 意思 |
|-------|---------|
| `role` | `relay` |
| `id` | 必须对上控制器上的 `relays[].id`，也就是该中继密钥签发时的 id |
| `controller` | 枢纽 URL：`wss://host/api/v1/sync` 或 `https://host` |
| `advertise` | 客户端走这个边缘的 URL |
| `decoy` `mask` | 这个 IP 的身份 |
| `controller_pub` | 控制器公钥（64 hex）；其他密钥签名的切片会被拒绝 |
| `{dir}/relay.key` | 控制器为这个中继签发的密钥（权限 0600）。这里的 `LOFT_TOKEN` 是中继自己的密钥（伪装），不是控制器的 |
| `fronts` | 这个边缘提供的前置 |
| `cert` `key` | 这个 IP 的公网 TLS |

中继用 Hello cap `relay` 开干线，然后 `ctl:1`（enrol、beat），每个成员 `hub:1` 或 `hub:2`。

证书、DNS、机器本身带外准备。Enrol 是控制器知道边缘还活着的办法。

### 备用控制器

备用是一个保存控制器状态副本、可以取而代之的中继。在面板里把中继标为「备用控制器」（`node.conf` 中的 `relay … replica`），并用 `--role replica` 安装；安装命令里已经有控制器地址。`enrol_ok` 之后，控制器把 `network.conf`、`members.keys`、`relays.keys`、`controller.seed`、`controller.roll`、`lists.conf`、`node.conf` 和节点令牌发给备用，其中任一变化时再发一次；备用把它们存在 `{dir}/standby`，面板显示它最后一次收到的时间。每个中继的安装命令在控制器之后列出备用（`controller URL 备用地址 …`），中继按此顺序尝试。

控制器不在时，在备用上以 root 运行：

```bash
loft-node -dir /var/lib/loft -c /etc/loft/node.conf -promote
systemctl restart loft-node
```

备用成为控制器，成员、中继密钥、控制器密钥和伪装密钥都不变，所以客户端和中继不需要新链接；它自己的地址、证书和 decoy 保持不变。客户端通过名册找到它，中继通过自己的控制器列表找到它。旧控制器不得作为控制器与它并存：把旧控制器重装为新控制器的备用。如果它仍被启动，第一个连到它的中继（中继每两分钟轮询所有控制器地址）会向它出示替换记录；它随即停止，在节点目录写入 `fenced`，在删除该文件之前不会再作为控制器启动。

**自动接替。** 给备用勾选「自动接替」（其 relay 行上的 `auto_promote`）。中继于是成为见证者：每 10 秒，每个中继向每个备用发送一份用自己的中继密钥签名、带时间戳的报告，说明它是否连得上控制器（在 TLS 内以 HTTPS POST 发到备用自己的公网地址；备用即中继 `controller` 行中第一个之后的地址；只保持一个连接，报告每 10 秒 ± 2 秒发送一次，因此不需要额外端口）。当备用自己 `promote_after`（默认 300 秒）连不上控制器，且过去 30 秒内超过一半的中继（至少两个）报告同样情况时，它才接替；因此只是备用与控制器之间断线不会触发接替。它在 `{dir}` 写入 `promoted` 并退出；systemd 以控制器身份从副本重启它。之后运行 `loft-node -promote` 把这固定到 `node.conf` 和 `loft.env` 中。

---

## 6. 客户端

二进制 `loft`。例子 `clients/go/configs/client.yaml`。

```bash
./dist/clients/go/loft -c clients/go/configs/client.yaml
ALL_PROXY=socks5://127.0.0.1:1080 curl https://example.com
```

本机监听：SOCKS5（`client.yaml` 和 GUI 里 `127.0.0.1:1080`）。CLI `loft` / `loft-front` 没写端口就绑 `127.0.0.1:18080`，好跟开着的客户端并排。`tun: auto` 才有 TUN。`-if en0`（或本机/网关 IPv4）把前置套接字钉在那条路上；`loft-front`、`loft-probe`、`loft-bench` 同一个标志。`loft-front` / `loft-bench` 的 `-h2-max-age` 就是 YAML `h2_max_age_ms`（0 = 留到出错）。

Wi-Fi / LTE / VPN 路径一变：SOCKS 和 TUN 还在，覆盖网 IP 还在，助手进程还在。GET 从新出口换 HTTP/2；sid 和 mux 留下。别的前置走 Park；续上是新的 `0x02` 和同一个 `instance_id`。有 cap `hold` 时，停着的 mux 流在 `gap_hold_ms`（默认 8 秒）里还在，里面的 TCP 不断。Leave 还是会拆会话。

客户端 YAML `pause: starlink` 在已知的 15 秒 LEO 切换窗口附近不发 mux Data。控制帧照发。这是本地的，不是协议字段。

### 覆盖网出站探测

`loft-probe` 经 Loft 查 ICMP、TCP、UDP、DNS、HTTP 和 HTTPS，不改系统路由，不开 utun。ping 通但站点不行，或者默认路由关着的时候用。

```bash
make probe
./dist/clients/go/loft-probe                                          # icmp + tcp + dns + http/https
./dist/clients/go/loft-probe 8.8.8.8                                  # 经覆盖网 ICMP echo
./dist/clients/go/loft-probe -proto tcp 1.1.1.1:443
./dist/clients/go/loft-probe -proto http https://ifconfig.me/ip       # 节点看到的公网 IP
./dist/clients/go/loft-probe -via socks -proto tcp example.com:443    # 活着的 loft SOCKS，不再开会话
./dist/clients/go/loft-probe -c "$HOME/Library/Application Support/loft/profiles/example.yaml" 8.8.8.8
./dist/clients/go/loft-probe -if en0 -c "$HOME/Library/Application Support/loft/profiles/example.yaml" 8.8.8.8
```

`-via mux` 自己开 GET/WS 会话（连 ICMP 也查）。`-via socks` 用活着的 SOCKS5（GUI `127.0.0.1:1080`，调试 CLI `127.0.0.1:18080`；TCP/UDP/HTTP；跳过 ICMP）。`-via auto` 先 YAML，再活着的 SOCKS。

| 字段 | 意思 |
|-------|---------|
| `token` | 成员密钥 |
| `instance_id` | 覆盖网实例。空：YAML 旁边的 `{config}.instance`，第一次跑时创建 |
| `select` | `auto` 或一条出站的名字 |
| `fronts` | 额外过滤。空 = 出站类型（默认 GET） |
| `inner` | 数据密码请求：`clear`、`aes`、`aegis` 或 `hiae`。空或 `chacha` 不写 Hello 字节（ChaCha20-Poly1305）。节点确认该标识，否则会话留在 ChaCha20-Poly1305。`get` 保持 ChaCha20-Poly1305。`loft-front -inner` 是同一字段。iOS、Android 与 macOS 客户端仅在以 `-tags hiae`（`HIAE=1`）编译时包含 HiAE。AEGIS-128L 在每次编译中都有。 |
| `cc` | 拥塞控制请求：`off`（默认）、`bbr`、`fixed`。只在 `quic` 与 `h3` 上生效；TCP 前置保持默认。在会挑出异常流量的网络上请保持关闭。节点答复双方使用的方式；不允许的节点保持默认。 |
| `cc_up_mbps`、`cc_down_mbps` | 用于 `fixed`：本客户端发送多快、能接收多快，Mbit/s。请设为线路实际速度：固定速率在丢包时不会降速。`0` 使该方向保持默认。 |
| `bootstrap` | 名册清单的 HTTPS URL，认证之前 |
| `controller_pub` | 32 字节 Ed25519（64 hex）。接名册和地址列表必须有 |
| `tofu` | `true` 在 `controller_pub` 空时钉住第一个有效签名者（默认关） |
| `outbounds` | `type`、`url`、`path`、`cdn`、`fingerprint` |
| `use` | 列表名 → `direct` \| `via` \| `drop` |
| `default` | 没有列表命中时的动作（默认 `via`） |
| `p2p` | `false` 关掉直连覆盖网尝试。直连 TCP 是加密的（成对 ECDH） |
| `lists_url` | 改写地址列表的 GET |
| `listen.socks5` | 绑定地址 |
| `listen.tun` | 空 = 关；`auto` 建 utun |
| `listen.tun_addr` | TUN 前缀；地址是 Status 给的覆盖网 IP |
| `listen.kill_switch` | TUN 死了还按住系统默认路由 |
| `listen.http` | LAN 运营页（MikroTik `:8090`） |
| `listen.http_pass` | 该页的可选密码 |
| `listen.bind` | 和 `-if` 一样；命令行 `-if` 优先 |
| `listen.uplink` | 容器出口用的 RouterOS WAN 名（`ether1`、`lte1`） |

出站字段：`name`、`type`（`get` \| `ws` \| `h2` \| `quic` \| `h3`）、`url`、`path`、`cdn`（`yandex` \| `cloudflare` \| 空）、`fingerprint`（`chrome` \| `firefox` \| `go`）、`header_budget`、`inflight`、`h2_max_age_ms`、`insecure_skip_verify`。

`fingerprint` `chrome` 是这个客户端用 uTLS 构造的 Chrome ClientHello。`firefox` 是另一种浏览器形态。`go` 是 Go 自带密码套件列表；JA3/JA4 过滤器已经把它标成非浏览器。协议在有这类过滤器的路径上要求浏览器形态。它不要求 uTLS。

没写 `header_budget` 就是 16 KiB HTTP 头（Yandex CDN 配置也钉在 16 KiB）。没写 `inflight` 就是 8（`plain`；协议范围 1–16；`tight` 为 16）。没写 `h2_max_age_ms` 就是 0：GET 的 HTTP/2 一直留到出错。大于 0（下限 15 秒，上限 1 小时）会换这条 TCP；mux 和 GET 会话 id 不变。GET 上行是 Cookie `session=`；第一次 GET 是标签 `0x02`，会话 id 已经在路径里。覆盖网 ICMP 是打到 `dst:1` 的 CmdDgram；节点答网关，并发互联网 echo。

客户端不选诱饵 SNI。节点宣告。CDN 前置保持 CDN 主机名。

Yandex Cloud CDN（源站组、资源、缓存关、GET 16 KiB）：[yandex-cdn_zh.md](yandex-cdn_zh.md)。

`bootstrap` 必须是有真证书的主机或 CDN。打到诱饵 IP 且没有会话 HMAC 的 GET 拼接到源站。

名册：`GET /static/v3/manifest.json` → `{"v":1,"p":"<base64url>"}`。文件里没有成员密钥。握手之后 Status 更新名册。失败时客户端试前置、未签名的 `replicas`，再试名册。

### 地址列表

控制器发布有名字的集合。客户端把名字映射到动作：

```yaml
# server.yaml
lists:
  banks: [example-bank.test, .bank.example]
  video: [youtube.com]
  ads: [ads.example]

# client.yaml
default: via
use:
  banks: direct
  video: via
  ads: drop
```

如果主机命中几张映射过的列表：drop，然后 direct，然后 via。SOCKS 匹配主机名。TUN 匹配 IP（CIDR）。拉取：`GET /static/v3/lists.json`。Status 带着 serial 和哈希。

列表名是运营方的词。协议把它们当不透明字符串。

---

## 7. 诱饵

未授权 TCP（任意 SNI、坏掉的 hello、明文）拼接到 `decoy:`。同一端口的 UDP 拼接到同一源站，但 Initial 带 loft 标记的 loft QUIC 除外：quic 和 h3 前置在 decoy 后面照常工作（从这一版起的客户端）。loft ClientHello（有效 `session_id`）由节点处理。`mask: true` 时这条路出示 dest 形状的 ECDSA 叶子；探测还是看到源站。`cdn_peers` 列出允许在 own SNI 上不带 sid 拉源站的 CIDR。源站是本机 nginx 时，`decoy_proxy enable` 让它看到真实客户端地址（日志、限制、面板登录防护）。

`session_id` 是 32 字节。sid v3 是和节点 X25519 做 ECDH 再 HKDF（`mask_pub` / 分享链接 `pbk`）。sid v2（回退）是成员密钥上的 HKDF。偷到的成员密钥只标 v2 hello。

伪装开启时，SNI 为诱饵名的 hello 只作为 sid v3 准入（`mask_pub` / `pbk`）；sid v2 拼接到源站。ClientHello 提供 X25519MLKEM768（群组 `0x11EC`）时，伪装选择该群组（[RFC 10024](https://www.rfc-editor.org/rfc/rfc10024)，Post-Quantum Traditional (PQ/T) Hybrid Key Agreement Mechanisms for TLS 1.3）。叶子仍不是公开 CA 链。10 分钟内重复同一 `client_random` 作为探测拼接。伪装节点上的 QUIC Initial 只在 v3 标记下准入。

例子 YAML 里的源站主机名是例子。选公网站点这条路径不愿意丢掉、节点又能拼接其 TLS 的源站。它们不编进协议。

---

## 8. 带外

虚拟机、DNS、公网证书、二进制更新，都不在协议里。线上走 enrol、beat、slice、drain、名册和列表。

典型部署：

1. 给公网名字签发证书（或在 CDN 上终结 TLS）。
2. 写 `network.conf`，用 `-dir` 启动控制器。
3. 在不是诱饵拼接 IP 的主机上公布 `controller_pub` 和 `bootstrap` URL。
4. 启动中继，`id` 对上 `relays:`。
5. 给成员一把密钥和一份 `client.yaml`（或 `.loft` 文件）。

---

## 9. 故障

| 现象 | 查 |
|---------|--------|
| `token is required` | `LOFT_TOKEN` 或 `token:` |
| `network disabled` | `network.conf` 里的 `enable` |
| TLS 挂住 | 诱饵 SNI、伪装、证书、`session_id` |
| 清单是别人的 HTML | bootstrap 打到没有 HMAC 的诱饵 IP |
| 中继 `enrol_no id` | id 不在 `relays:` 里、已下线（drain），或中继密钥是为别的 id 签发的 |
| `auth_already_online` | 另一个实例占着密钥；开 `multi` 或停掉另一个 |
| `auth_limit` | `multi_limit` |
| `policy_drop` | `peers: hub` 下的覆盖网 Open，或 ACL drop |
| SOCKS 通，TUN 没声 | `tun: auto`、权限、排除的出站主机 |
| TUN 死后系统默认路由没了 | `kill_switch`；恢复路由或重连 |
| GET 上 ping 大约 1 秒 | 空闲 GET 节奏是 `keepalive/2`（下限 1 秒）；重连让客户端在 Dgram 之后能追上 |
| 上传卡住 / TLS bad record | 没写 GET `inflight` 以前默认 1；现在省略为 8（`plain`） |

---

## 10. Debian

节点在 Debian 主机上：[server/debian/README_zh.md](../server/debian/README_zh.md)。

```bash
make dist-node
# 把 dist/node/linux-amd64/loft-node-<version>-linux-amd64.tar.gz 拷到主机
tar -xzf loft-node-*-linux-amd64.tar.gz
cd loft-node-*-linux-amd64
sudo ./install.sh --unattended
```

中继：

```bash
sudo ./install.sh --role=relay --id=ru1 \
  --controller=wss://controller.example/api/v1/sync \
  --advertise=https://203.0.113.10
```

Debian 包：`make dist-node`，然后 `dpkg -i dist/node/linux-amd64/loft-node_*_amd64.deb`。

安装脚本创建用户 `loft`、`/etc/loft/loft.env`（令牌）、自签证书、systemd unit，以及 `/root/loft-client.yaml`。令牌留在环境文件里。`loft-node -print-pub` 打印 `controller_pub`。

---

## 11. 面板 HTTP API

loft-panel 的 JSON 在 `/api/`。机器可读描述：[panel-api.yaml](panel-api.yaml)（OpenAPI 3.1）。路由表是 `server/panel/web/web.go` 的 `Handler()`。

脚本用 `Authorization: Bearer lpt_…`（Users → token，或 `POST /api/me/token`）。Bearer 的 POST 不发 CSRF。浏览器会话是 cookie `loft_panel`；POST 还要 `X-CSRF-Token`，值等于 `GET /api/state` 里的 `me.csrf`。未知 JSON 字段返回 400。节点重启返回 202 `{"job": id}`，轮询 `GET /api/jobs/{id}`。

```bash
curl -sS -H "Authorization: Bearer lpt_…" http://127.0.0.1:8091/api/network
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

线协议测试覆盖帧、Hello/Status、名册篡改、列表、机群。传输测试覆盖诱饵 session_id、拉名册、覆盖网策略。TCP loopback 上的伪装在部分主机上可以跳过。`make test` 还跑 `server/debian/install_os_test.sh`。

---

## 13. GitHub Actions

在 `main` 上 push 和 pull request 跑 `make test`。

标签 `vX.Y.Z` 必须和根目录 `VERSION` 一致。这个标签会编：

- 节点 tarball 和 `.deb`（linux amd64、arm64）
- CLI 归档（`loft`、`loft-front`、`loft-probe`、`loft-bench`，linux/darwin，amd64/arm64）
- Windows 便携 ZIP 和自动更新 ZIP（amd64、386 和 arm64）、x64 和 x86 安装程序以及带签名的 SHA-256 清单
- macOS DMG，ad-hoc 签名：`loft-macos-<ver>-arm64.dmg` 和 `loft-macos-<ver>-amd64.dmg`（`BUMP=0`，CI 不改写 `clients/macOS/VERSION`）。跑的是 Apple Silicon；Intel 是 Swift/Go 交叉编译（`ARCH=x86_64`）。

然后发 GitHub Release。Dist 还会把标签拉进 [proxy.golang.org](https://proxy.golang.org)，并请求 [pkg.go.dev](https://pkg.go.dev/github.com/a3app/loft)，让模块页跟上这次发布。文件名是 `loft-<product>-<ver>[-<os>]-<arch>.<ext>`（`loft-macos-<ver>-arm64.dmg`、`loft-node_1.0.72_amd64.deb`）。同一标签再跑一遍工作流会替换文件。没有标签时，Actions → Dist → Run workflow 只上传产物。

本地打包：`make dist`。本地打 DMG 且不抬 macOS 市场版本：`make macos-dmg BUMP=0`。Developer ID 和公证留在有钥匙串的 Mac 上；不在 Actions 里。
