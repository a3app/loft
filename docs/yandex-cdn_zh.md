# 为 loft 配置 Yandex Cloud CDN

[English](yandex-cdn.md) · [Русский](yandex-cdn_ru.md) · **中文**

本文介绍如何在 Yandex Cloud 控制台中为 loft 的 GET 传输方式配置 Cloud CDN。

客户端 YAML 配置中的 `cdn: yandex` 用于设置 HTTP 请求头大小上限和 SNI。客户端仍使用 `get` 传输方式，无需额外的协议能力标志。

在此配置下，CDN **仅支持 GET**。POST 和 WebSocket 请求返回 HTTP 405，带请求体的 GET 返回 HTTP 413。单个请求的 Cookie 可达约 40 KiB，但 16 个同等大小的请求并发时，CDN 会断开 HTTP/2 连接（GOAWAY `ENHANCE_YOUR_CALM`）。因此，客户端将请求头大小限制为 16 KiB。CDN 仅通过 IPv4 访问源站，源站必须在 5 秒内响应。

截图取自 Yandex Cloud 控制台中 `default` 目录下的 Cloud CDN 页面。示例中的源站域名为 `loft.example.com`，CDN 加速域名为 `cdn.example.com`。下表给出了截图中各字段对应的中文名称。

---

## 示例配置

配置时请将下表中的示例值替换为实际值。

| 角色 | 值 |
|------|-----|
| 源站（节点） | `loft.example.com:444`，`advertise https://loft.example.com`，适用于 `loft.example.com` 的节点证书 |
| CDN 资源 | `cdn.example.com` |
| 加速域名的 CNAME 记录 | `cdn.example.com` → `<id>.topology.gslb.yccdn.ru` |
| ACME | `_acme-challenge.cdn.example.com` → `<卡片上的目标>.cm.yandexcloud.net` |
| GET 请求路径 | 如果 `node.conf` 中的 `get_path` 为空，节点默认使用 `/static/v3/build` |
| 源站组 | `loft-origin` |
| 面板 | `#loft/node` — 字段 **节点证书** |

无需在 CDN 控制台中填写令牌或成员密钥。这些凭据保存在 `{dir}/members.keys` 和客户端 YAML 配置中。

---

## 1. 配置 loft 源站

CDN 与节点单独建立 TLS 连接，因此节点无法收到客户端 ClientHello 中的 HMAC。客户端通过 HTTP 传递会话信息。首次 GET 请求的 Cookie `session=` 包含 `0x02` 标记，URL 路径包含会话 ID。后续请求通过 Cookie `session=` 传输经 AEAD 加密的数据。节点仍返回 `X-Session`，以兼容旧版客户端。

CDN 源站需要直接处理 `get_path` 上的 `GET` 请求。如果节点将连接转发至伪装站点，客户端将无法建立会话。
启用 `decoy` 时，请在节点 YAML 的 `cdn_peers` 中列出 CDN 的回源网段。使用 `node.conf` 时，每个 CIDR 网段单独写一行 `cdn_peer`。SNI 应使用节点自身的域名。没有会话 ID 时，仅域名匹配并不足以允许回源。


将以下字段合并到节点的 YAML 配置中，并填写源站的 TLS 证书和私钥路径。

```yaml
listen: ":444"
advertise: https://loft.example.com
get_path: /static/v3/build   # 与客户端配置的路径一致
get_h2: 2                   # 两个 HTTP/2 连接共用并发请求配额。设为 1 时仅建立一个连接
fronts: [get]               # CDN 在此端口上仅支持 get
# 可保留 decoy/mask 设置。CDN 使用 advertise 中的域名（loft.example.com）作为 SNI。
# 没有 session_id 时，只有来自 cdn_peers 网段的请求可以使用节点自身的 SNI 直接回源。
# 如果 SNI 不匹配，节点仍将连接转发至伪装站点。CDN 的 Host 和 SNI 应保持一致。
```

节点证书必须包含 CDN 回源时使用的 Host/SNI。本例为 `loft.example.com`。在面板中打开 `#loft/node` → **节点证书**，选择与该域名对应的证书和密钥，然后保存。`node.conf` 中的路径仍为 `/etc/loft/tls/fullchain.pem` 和 `privkey.pem`。

如果节点证书仅适用于 `other.example.net`，而 CDN 的 Host 为 `loft.example.com`，TLS 客户端和 CDN 均无法通过源站证书验证。

使用 SNI `loft.example.com` 直接测试源站。启用 `decoy` 时，请从允许的地址发起测试，否则节点可能将连接转发至伪装站点。

```bash
curl -sI --max-time 5 --resolve loft.example.com:444:ORIGIN_IPV4 \
  https://loft.example.com:444/static/v3/build
```

正常情况下，节点会返回默认页面，或在请求路径缺少会话标识时返回 HTTP 404。如果显示伪装站点页面或连接超时，请检查源站配置。

在源站防火墙上允许来自 Yandex CDN 的 IPv4 连接。仅支持 IPv6 的源站无法接收回源请求。

客户端通过 IPv4（`tcp4`）连接到 CDN 边缘节点，loft 节点也通过 IPv4 访问互联网。在客户端获得覆盖网络的 IPv6 地址之前，本地 DNS 解析器对 AAAA 查询返回不含记录的 `NOERROR` 响应，以免 Happy Eyeballs 算法选用节点的原生 IPv6 地址。

节点会在 GET 响应中添加 `Cache-Control: private, no-store`、`CDN-Cache-Control: no-store` 和 `Vary: Cookie`。还需在向导的第 2 步中禁用 CDN 资源的缓存。

loft 节点在 `:444` 上直接处理 CDN 的 GET 请求。如果同一服务器上的 nginx 已使用 80 和 443 端口，请让 loft-node 监听 `:444`，并将回源端口设为 `:444`。在节点前增加 nginx 可能导致响应缓冲、触发 `proxy_read_timeout` 或截断 `Cookie` 和 `X-Session` 请求头。

---

## 2. 付款账户

Cloud CDN 的费用从**付款账户**中扣除。付款账户记录付款人信息，并关联结算账户。请在 Yandex Cloud 管理控制台中管理目录和 CDN 资源。

控制台：[Yandex Cloud Billing](https://console.yandex.cloud/billing) → **账户** 标签 → **创建账户**。

官方文档：[创建新付款账户](https://yandex.cloud/ru/docs/billing/operations/create-new-account)。

1. 用 Yandex ID 或 Yandex 360 账户登录。
2. 如果尚未创建组织，请先在 [Identity Hub](https://console.yandex.cloud) 中创建组织。系统会自动添加 `default` 目录。
3. 打开 **Yandex Cloud Billing**。
4. 在**账户**选项卡中单击**创建账户**。如需添加更多账户，请单击当前账户名称旁的加号。
5. 填写账户信息。
   - **账户名称**会显示在账户列表中。
   - **组织**应选用将要创建 CDN 资源的组织。
   - **账户类型**可选**个人**或企业账户（个体工商户或法人）。账户创建后无法更改类型。
   - **国家**指付款人的税务居民国。同一 Yandex ID 下的所有付款人使用同一种结算货币。
   - **付款方式** — 银行卡或手动充值。
6. 在付款账户的**已绑定的云和服务**中确认目标云已关联该账户。未关联的云处于未激活状态，无法创建 Cloud CDN 资源。

只有组织所有者才能创建付款账户。请在 Billing 页面确认账户状态为“已激活”或“试用期”，然后打开[管理控制台](https://console.yandex.cloud)，在关联云的目录中创建 Cloud CDN 资源。

---

## 3. 源站组

依次选择 `Cloud CDN / 源站组 / 创建`，在**创建源站组**页面填写源站信息。证书将在配置 CDN 资源时指定。

![「创建源站组」表单：类型 服务器，一个「源站域名」字段](img/yandex-cdn/01-origin-group.jpg)

| 字段 | 设置 |
|----------|--------|
| **组名称** | `loft-origin` |
| **源站类型** | **服务器**（不是存储桶，不是 L7 负载均衡器） |
| **源站域名** | `loft.example.com:444` |
| **优先级** | **主要** |

本例只需一个源站。填写完毕后，单击**创建**。

CLI：

```bash
yc cdn origin-group create --name loft-origin \
  --origin source=loft.example.com:444,enabled=true
```

记录源站组的标识符（`id`）。

文档：[创建源站组](https://yandex.cloud/ru/docs/cdn/operations/origin-groups/create-group)。

---

## 4. CDN 资源

依次选择 `Cloud CDN / CDN 资源 / 创建`，进入创建向导。向导共分四步，第一步是**基本设置**。

### 第 1 步　基本设置

**内容请求**默认为**来自单个源站**。请改为**来自源站组**，再选择已创建的源站组。

![第 1 步：内容块。把「内容请求」切到「来自源站组」](img/yandex-cdn/02-resource-step1.jpg)

| 字段 | 设置 |
|----------|-----------------|
| **内容访问** | 勾选 |
| **内容请求** | **来自源站组**（组 `loft-origin`） |
| **源站类型** / **源站域名** | 选择源站组后无需填写 |
| **源站协议** | **HTTPS** |
| **手动指定 SNI** | **启用**并填写 `loft.example.com`，无需指定端口 |
| **Host 头** | **自定义值** |
| **请求头的值** | `loft.example.com` |
| **域名** | `cdn.example.com`（加速域名）。资源创建后无法修改此域名 |
| **标签** | 留空 |

在表单下半部分设置 Host 请求头和加速域名。

![Host = loft.example.com，协议 HTTPS，组 loft-origin。域名是 cdn.example.com](img/yandex-cdn/03-resource-host.png)

截图中的**手动指定 SNI**开关处于关闭状态。请将其打开，并填写与 Host 相同的域名 `loft.example.com`。否则 CDN 将使用 `cdn.example.com` 回源，节点证书不包含该域名。

### 第 2 步　缓存

CDN 默认启用缓存和大文件分段。GET 响应包含特定会话的 AEAD 加密数据，缓存或分段可能导致会话中断。

![缓存默认：「CDN 中缓存」已开启，忽略 cookie，大文件分段已开启 — 请关闭这三项设置](img/yandex-cdn/04-cache-defaults.jpg)

| 字段 | 设置 |
|----------|----------|
| **CDN 中缓存** | **关闭** |
| **浏览器缓存** | 保持关闭 |
| **query 参数缓存** | **不缓存** |
| **忽略 cookie 文件** | **取消勾选** |
| **gzip 压缩** | 关闭 |
| **大文件分段** | **取消勾选** |

禁用 CDN 缓存后，“跟源站一样 / 一天”选项会消失。

### 第 3 步　HTTP 标头和请求方法

客户端会自动发送 `Cookie`，无需再添加同名的静态请求头。选择**不隐藏**，以便旧版客户端接收节点返回的 `X-Session` 响应头。新版客户端已不再使用该响应头。

![头：什么都不要加，隐藏源站头 —「不隐藏」，CORS —「不添加」](img/yandex-cdn/05-headers.png)

![方法：GET、HEAD、OPTIONS。「自定义 HTTP 响应」已关闭](img/yandex-cdn/06-methods.png)

| 字段 | 设置 |
|----------|----------|
| **发往源站的请求头** → **添加** | 无需添加 |
| **给客户端的响应头** → **添加** | 无需添加 |
| **隐藏源站头** | **不隐藏** |
| **CORS** / Access-Control-Allow-Origin | **不添加** |
| **客户端请求方法** | GET、HEAD、OPTIONS |
| **自定义 HTTP 响应** | 关闭 |

### 第 4 步　其他设置

![第 4 步：日志导出和源站屏蔽已关闭。按钮「继续」](img/yandex-cdn/07-extra.png)

| 字段 | 设置 |
|----------|----------|
| **日志导出** | 关闭 |
| **源站屏蔽** | 关闭 |

单击**继续**。设置将在 15 分钟内生效。修改缓存设置后，请清除该资源的缓存。

如果已有第 5 节中的证书 ID，可通过 [CLI](https://yandex.cloud/ru/docs/cli/cli-ref/cdn/cli-ref/resource/create) 创建资源。随后请在控制台核对 SNI 和其他设置。

```bash
yc cdn resource create cdn.example.com \
  --origin-group-id ORIGIN_GROUP_ID \
  --origin-protocol HTTPS \
  --host-header loft.example.com \
  --disable-cache \
  --cert-manager-ssl-cert-id CERT_ID
```

文档：[创建资源](https://yandex.cloud/ru/docs/cdn/operations/resources/create-resource)，[HTTP 标头](https://yandex.cloud/ru/docs/cdn/operations/resources/configure-headers)，[缓存](https://yandex.cloud/ru/docs/cdn/concepts/caching)。

---

## 5. DNS 和 CDN 证书

申请 Let's Encrypt 证书时，请填写加速域名（`cdn.example.com`）。源站（`loft.example.com`）已使用 loft 面板中指定的节点证书。

在 CDN 资源设置中找到**证书类型**字段。

如需直接在此页面申请证书，请选择 **Certificate Manager**，为 `cdn.example.com` 申请 Let's Encrypt 证书。

也可以在同一目录（`default`）中单独打开 Certificate Manager。

1. 单击导航栏中 `Cloud CDN` 左侧的主页图标，返回目录首页。
2. 在控制台顶部的搜索框中输入 `Certificate Manager`。
3. 打开 **Certificate Manager**，依次选择**添加证书** → **Let's Encrypt 证书**。
4. 在**域名**字段中填写 `cdn.example.com`，选择通过 DNS 验证域名所有权，然后在该域名所在的 DNS 区域中添加以下记录。

```
_acme-challenge.cdn.example.com.  CNAME  <证书卡片上的目标>.cm.yandexcloud.net.
```

从证书详情页复制 CNAME 记录的目标值。DNS 记录生效后，Certificate Manager 才能完成验证。

当状态变为“已签发”时，在 CDN 资源中选择该证书。默认证书 `*.yccdn.cloud.yandex.net` 的 SAN 列表不包含 `cdn.example.com`，因此通过 HTTPS 访问时可能出现域名验证失败或连接重置（RST）。

在启用 Let's Encrypt 证书前，可以暂时将资源设为“仅 HTTP”，并在客户端中设置 `url: http://cdn.example.com`。此时客户端与 CDN 之间的连接没有 TLS 保护，CDN 仍通过 HTTPS 回源。

创建资源后，控制台会显示形如 `….topology.gslb.yccdn.ru` 的目标域名。请将其填入加速域名的 CNAME 记录。

```
cdn.example.com.  CNAME  <id>.topology.gslb.yccdn.ru.
```

客户端校验这张证书（`insecure_skip_verify: false`）。

官方文档：[添加 Let's Encrypt 证书](https://yandex.cloud/ru/docs/certificate-manager/operations/managed/cert-create)。

---

## 6. 客户端

出站配置中的 `path` 必须与节点的 `get_path`（`/static/v3/build`）一致。`url` 由协议名 `https` 和加速域名组成，无需填写源站端口。 请将示例保存为 `cdn-client.yaml`，并将 `token` 的值替换为自己的成员密钥。

```yaml
token: "lt_REPLACE_WITH_MEMBER_KEY"
listen:
  socks5: 127.0.0.1:18080
select: cdn-get
outbounds:
  - name: cdn-get
    type: get
    cdn: yandex
    url: https://cdn.example.com
    path: /static/v3/build
    fingerprint: chrome
    header_budget: 16384
    inflight: 16
    insecure_skip_verify: false
```

`internal/cdn/yandex.go` 中的 `cdn: yandex` 将请求头限制为 16 KiB，并将并发请求数限制为 16。测试时，CDN 与源站之间维持约 10–12 个 HTTP/1.1 连接。并发 GET 请求增至 32 个时，首字节时间（TTFB）增至约 900 毫秒，传输速率仍约为 3 Mbit/s。显式指定 `header_budget: 16384` 可以在配置未生效时保留该限制。

设置 `cdn` 后，客户端会自动使用加速域名 `cdn.example.com` 作为 SNI。

指定 `-cdn yandex` 后，macOS 辅助进程 `loft-front` 将请求头限制为 16 KiB 并验证 CDN 证书（`Insecure` 为 false）。可使用上述 YAML 配置运行 `loft`，或执行 `loft-bench -cdn yandex` 测试边缘节点。

---

## 7. 检查

首先，在不提供令牌的情况下通过 CDN 请求默认页面。

```bash
curl -sI --max-time 8 https://cdn.example.com/
curl -sI --max-time 8 https://cdn.example.com/static/v3/build
```

访问 `/static/v3/build` 时，如果请求中没有会话 ID，节点会返回默认页面或 HTTP 404。HTTP 502 或 504 表示回源时出现问题。

将 `MEMBER_KEY` 设为有效的成员密钥。使用 `-live` 可以直接通过 CDN 测试 HTTPS，无需另行启动测试服务器。GET 的默认路径为 `/static/v3/build`。如果修改了节点的 `get_path`，请同步更新 `-path`。

```bash
make bench
./dist/clients/go/loft-bench \
  -cdn yandex \
  -type get \
  -url https://cdn.example.com \
  -path /static/v3/build \
  -live -token "$MEMBER_KEY"
```

`-cdn yandex` 将请求头大小上限设为 16 KiB，并启用 TLS 证书验证。在此模式下，`loft-bench` 不测试 WebSocket。

也可以使用命令行客户端。启动客户端后，在另一个终端运行 curl。

```bash
make client
./dist/clients/go/loft -c cdn-client.yaml
curl --proxy socks5h://127.0.0.1:18080 -sI https://example.com
```

如果没有指定监听地址，`loft` 和 `loft-front` 默认监听 `127.0.0.1:18080`，为图形客户端保留端口 `1080`。第 6 节中选择了 `cdn-get` 并指定 `listen.socks5: 127.0.0.1:18080`。仓库中的示例配置显式指定了另一个端口。

---

## CDN 故障排查

| 现象 | 排查方法 |
|------|--------|
| GOAWAY `ENHANCE_YOUR_CALM`、丢包 | 检查 `header_budget` 是否超过 16 KiB，并确认客户端已设置 `cdn: yandex`。 |
| 413 | 确认 GET 请求不含请求体，并检查客户端是否已设置 `cdn: yandex`。 |
| 405 | 确认客户端使用 GET。此配置不支持 WebSocket 或 POST。 |
| 502 | 检查回源时的 Host 和 SNI 是否与节点证书匹配。仅适用于 `other.example.net` 的证书无法用于 `loft.example.com`。检查节点是否将连接转发至伪装站点。 |
| 504 或回源超时（5 秒） | 检查回源时的 SNI 和 Host 是否与 `advertise` 中的域名一致，否则节点可能转发连接。检查防火墙规则，并确认源站可通过 IPv4 访问。 |
| 握手成功，但多路复用器中没有数据流 | 检查 CDN 是否转发了 `Cookie` 请求头。 |
| 客户端收到其他会话的数据 | 禁用 CDN 资源缓存，并取消勾选“忽略 Cookie”。 |
| 客户端 TLS 验证失败 | 检查 CNAME 记录是否已生效，并确认已为 `cdn.example.com` 启用 Let's Encrypt 证书。CDN 默认使用 `*.yccdn.cloud.yandex.net` 证书。 |
| `loft-bench` 返回 404 或未建立数据流 | 核对请求路径。本例中应指定 `-path /static/v3/build`。 |

有关 CDN 的限制，请参阅[源站](https://yandex.cloud/ru/docs/cdn/concepts/origins)（IPv4，5 秒），[CDN 与源站之间的通信](https://yandex.cloud/ru/docs/cdn/concepts/servers-to-origins)。

---

## 相关文件

| 文件 | 角色 |
|------|------|
| `internal/cdn/yandex.go` | GET 配置。请求头大小上限为 16 KiB，最多允许 16 个并发请求 |
| `internal/transport/get.go` | `setCDNHeaders`，Cookie / `X-Session` |
| `clients/go/configs/client.yaml` | `cdn-get` 出站配置示例，使用路径 `/static/v3/build` |
| `clients/go/cmd/loft-bench` | 使用 `-cdn yandex` 测试。若路径与默认值不同，请显式指定路径 |
| `docs/img/yandex-cdn/` | 本指南中的控制台截图 |
