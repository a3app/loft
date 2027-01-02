# loft-panel

[English](README.md) · [Русский](README_ru.md) · **中文**

loft-panel 是用于配置单台 loft 服务器的 Web 管理面板。管理员可以管理节点、网络、成员、IP 地址、上游连接、域名、DNS 记录、证书、邮件、软件包和面板账户，无需手动编辑配置文件。

[界面设计规范](design/DESIGN_zh.md) · [交互原型](design/index.html) · [HTTP API](../../docs/panel-api.yaml)（`/api/`，OpenAPI 3.1，使用以 `lpt_` 开头的 Bearer 令牌）

## 功能

创建首个所有者账户时需要安装码。

- 登录面板后即可管理会话。命令行工具还提供 `loft-panel passwd` 和 `loft-panel users` 命令。
- 在**网段**中，可通过交换机视图或配置编辑器修改 `network.conf`。节点无需重启即可重新加载配置，仅受影响的成员需要重连。面板支持自动回滚。
- 应用成员变更时，节点会在 `members.keys` 中添加或移除相应的 `lt_` 密钥。再次显示链接、二维码或 `.loft` 文件时，面板从节点读取密钥，不保存副本。
- 概览页面显示节点的当前状态。
- 安装向导会引导您创建所有者账户、配置域名和 DNS、申请 Let’s Encrypt 证书、添加首位成员并安装软件包。面板可以通过 Cloudflare、DigitalOcean 或 Namecheap 创建 A、AAAA 和 CAA 记录，也可以由您手动添加。
- 在**域名**中管理 DNS 区域和记录，通过 HTTP-01 或 DNS-01 申请 Let’s Encrypt 证书，或上传 PEM 文件。面板可以通过提供商的 API 更新记录，也可以验证手动添加的记录。服务器地址变化时，面板会自动更新 A 和 AAAA 记录。
- 在**软件包**中安装、升级、停用或卸载软件包，并查看任务日志。软件包目录中包括 Telegram MTProto 代理、WireGuard、OpenVPN、ZeroTier 和 fail2ban。基础组件包括节点、nginx 和 SSTP。
- 在 **loft 节点**中可编辑 node.conf（监听地址、传输方式、后端 Web 服务器、伪装、路径、中继节点、CDN 地址段、共享令牌和会话日志）、管理地址列表、更换节点令牌并查看服务日志。在线成员列表来自节点状态文件。
- 在**用户**中可按功能分配权限（无权访问、查看或修改）、创建邀请、管理 API 令牌（`Authorization: Bearer lpt_…`）和会话，以及查看变更日志。面板会对每个请求进行权限检查。
- 在**互联网**中配置 WireGuard、SSTP、OpenVPN、ZeroTier、Xray 以及 HTTP、HTTPS 和 SOCKS5 代理，设置出口规则和连接优先级。可以分配默认策略（主机网卡和所有出口）、禁止访问或指定自定义策略。修改服务器地址或路由后，请在两分钟内确认，否则面板会撤销更改。
- 安装邮件软件包后，可以在**邮件**中管理邮件域名、邮箱、DNS 记录和 `mail.<domain>` 的证书。
- 在**系统**中配置 fail2ban、创建加密备份并管理 Linux 账户。
- **从发行版更新**会从 GitHub Releases 下载节点和面板，并根据 SHA256SUMS 校验文件。如果服务启动失败，面板会回滚更新。

## 目录结构

```
server/cmd/loft-panel       网页服务，独立用户，无特权
server/cmd/loft-panel-adm   Linux 特权服务，通过 Unix 套接字提供一组固定操作
server/panel/web            HTTP：/api、登录、内嵌 UI（ui/index.html + ui/live.js）
server/panel/adm            管理 network.conf、members.keys 和 systemd 服务
server/panel/admproto       面板与特权服务之间的通信协议
server/panel/catalog        软件包标识符、apt 包名、GitHub 二进制文件、软件源和 systemd 单元
server/panel/auth           Argon2id、会话、登录限制
server/panel/store          users.json, settings.json
server/panel/debian         install.sh、.deb、systemd 单元、nginx 站点
lab/devstand                面板与特权服务的本地测试环境，模拟 systemctl
server/panel/design         交互规范与原型
```

`make panel-ui` 根据 `design/index.html` 生成 `web/ui/index.html` 并引入 `live.js`。对于后端已实现的功能，脚本会通过 API 加载实际数据。构建过程还会复制 `en.js`、`zh.js` 和 `i18n.js`，用于将俄语界面翻译为英语和简体中文。直接从磁盘打开原型时，页面仍显示示例数据。

## 安装

请先安装面板。如果服务器上尚未安装 loft-node，安装程序会使用压缩包中 `node/` 目录下的文件安装节点。若服务器已运行 loft-node，则只需添加面板。

```bash
make dist-panel
```

将 `dist/panel/linux-amd64/` 中的压缩包复制到服务器。对于 ARM64，请将所有命令中的 `amd64` 换成 `arm64`。在服务器上运行以下命令。

```bash
tar -xzf loft-panel-*-linux-amd64.tar.gz
cd loft-panel-*-linux-amd64
sudo sh install.sh
```

如果使用域名，请改用 `sudo sh install.sh --host panel.example.net`。如果使用 Debian 包，请在构建机上运行 `make dist-node dist-panel`，将版本和架构一致的两个 `.deb` 文件复制到服务器的同一目录，在该目录中执行以下命令。

```bash
sudo apt install ./loft-node_*_amd64.deb ./loft-panel_*_amd64.deb
```

在安装 nginx 的全新 VPS 上，默认使用直接分配给网络接口的公网 IPv4。有多个地址时，通过 `--host` 指定一个地址。若服务器位于 NAT 后方，请提供域名并转发流量。升级会保留原有地址和证书。

请在服务器及托管商防火墙中开放 TCP 80 和 443 端口。等到 `https://<IP>/` 显示受信任的证书后再输入安装码。面板自动通过 HTTP-01 申请[有效期为 160 小时的 IP 证书](https://letsencrypt.org/docs/profiles/)。首次申请失败后，面板会在 15 分钟后重试。面板每小时检查一次，在证书到期前 72 小时开始自动续期。请保持 80 端口开放。使用 `journalctl -u loft-panel -u loft-panel-adm -f` 查看日志。

在向导中为客户端选择 IP 地址或自有域名。如果已配置[子域名服务](../../docs/panel-names_zh.md)，还可以申请随机生成的子域名。面板默认通过 IP 地址访问，也可以单独指定面板域名。如需更改地址或释放子域名，请在设置中重新打开向导。释放后，请更新所有使用该子域名的配置。

若免费子域名遇到 Let’s Encrypt 速率限制，可继续用 IP 完成设置。面板会保存下次重试时间并在证书签发后自动切换地址。更新后的节点仍支持已有的 IP 配置。

两种方式都会创建 `loft-panel` 用户，将网页请求转发至 127.0.0.1:8443 上的 nginx 并启动面板服务。通过 `sudo cat /var/lib/loft-panel/setup.code` 读取安装码。再次执行安装程序即可升级。使用 `--uninstall` 保留数据，或使用 `--remove` 删除数据。

## 构建和本地运行

```bash
make panel          # loft-panel（本机）与 loft-panel-adm（Linux）
make panel-dev      # http://127.0.0.1:8091，安装码 000000-000000
go test ./server/panel/...
```

## 端口

```
:443  loft-node ── loft 客户端 ──▶ 覆盖网络
          └─ 其余流量 ──▶ nginx 127.0.0.1:8443 ──▶ 面板 127.0.0.1:8091、网页邮箱
:80   nginx（ACME HTTP-01）
:4433 VLESS + REALITY / Vision (TCP)
:4434 Trojan + TLS (TCP)
:4435 SSTP + TLS (TCP, Accel-PPP)
:8388 Shadowsocks 2022 (TCP, UDP)
:8448 Telegram MTProto 代理（安装该软件包后）
```

### SSTP 服务器

在软件包中安装 **SSTP 服务器**。需要支持 PPP 和 nftables 的 Linux 系统、与节点域名匹配的 TLS 证书，以及访问软件源和 GitHub 的权限。安装程序会校验 Accel-PPP 1.15.0 源码的 SHA-256 摘要，然后编译服务器和 Loft 模块。请允许 TCP 4435 端口入站。出站 SSTP 客户端是独立的组件。

在成员设置中启用 SSTP。打开“显示密钥”中的 SSTP 标签页，即可获取二维码、链接、`.loft` 文件及手动配置所需的凭据。客户端需要支持端口 4435、TLS 和 MS-CHAPv2。每个账号仅支持一个并发 SSTP 连接。交换机按账号标识设备，请为不同的设备分配不同的账号。

Loft 从主网段分配 IPv4 地址和 DNS。仅有带标签 VLAN 的端口无法使用 SSTP。网段间双向流量都受 ACL 控制。经节点转发的 TCP 连接在客户端显示的来源是网段网关。设备防火墙需要放行目标端口。重新签发密钥后，凭据和设备标识都会更改，请更新针对该设备的端口转发规则。修改 ACL 将断开 SSTP 会话以应用新规则。

### 通过 VLESS、Trojan 和 Shadowsocks 接入

安装协议服务端并在成员设置中启用对应协议。点击“显示密钥”获取链接和二维码。防火墙仅需开放使用的公网端口。Trojan 使用节点的 TLS 证书。Shadowsocks 客户端需要支持双密钥 SS-2022 配置。

Xray 通过本机回环地址 `127.0.0.1:18094` 将认证后的流量交给节点。节点在首次请求时检查权限、分配 IP，并应用成员的 VLAN、ACL 和出口策略。更换网段后，新建连接将使用新网段。重新签发成员密钥也会更新协议链接。

每个成员每种协议占用一个会话，最后一个连接关闭 30 秒后释放。代理支持 TCP 和 UDP，无法区分共用同一链接的不同设备。入站端口转发和 ICMP 需要使用 Loft 客户端。

## 安全与恢复

- 特权服务通过 `SO_PEERCRED` 检查调用进程的 UID，仅接受来自面板账户的请求。Unix 套接字权限为 0660。服务限制请求大小，并拒绝包含未知操作或未知 JSON 字段的请求。
- 面板在写入 `network.conf` 前使用节点的解析器检查配置，随后通过原子操作替换文件并调用 `fsync`。旧文件保留为 `network.conf.prev`。
- 提交更改时，必须附上开始编辑时原文件的 SHA-256 校验和，避免多名管理员同时编辑时覆盖彼此的更改。
- 应用更改时，面板向节点发送 SIGHUP 信号。如果服务单元未配置 ExecReload，面板会重启节点。若数秒后 `loft-node` 仍未运行，面板会恢复原有的 `network.conf` 和 `members.keys` 并重新加载配置。
- 管理软件包时，浏览器只发送软件包标识符。apt 包名、软件源、内置签名密钥、GitHub 压缩包的 SHA-256 校验和、systemd 单元和数据目录均由软件包目录指定。特权服务通过 `systemd-run` 在临时单元 `loft-panel-job` 中逐个运行任务。任务在特权服务的沙箱外执行，面板或特权服务重启时仍会继续运行。`job.json` 和 `job.log` 保存在 `/var/lib/loft-panel-adm` 中。
- 面板只安装最近一次检查发现的版本，安装前会根据 `SHA256SUMS` 校验下载的文件。若更新后节点或面板无法启动，通过压缩包安装的系统会恢复原有的可执行文件，通过 `.deb` 安装的系统会重新安装上一版本的软件包。默认情况下，面板仅检查更新并通知管理员。
- 创建首个所有者账户时，必须输入 `/var/lib/loft-panel/setup.code` 中的安装码。
- 浏览器会话使用设置了 HttpOnly 和 SameSite=Strict 属性的 Cookie。通过 HTTPS 访问时，还会设置 Secure 属性。请求头中另含 CSRF 令牌。对于未知的 `Host` 值，面板返回 HTTP 421。
- 如果客户端在 10 分钟内登录失败 5 次，面板会封禁其地址 24 小时。配置 `decoy_proxy enable` 后，节点会将客户端地址传给 nginx。否则所有请求的来源地址均为 127.0.0.1。在这种情况下，面板保留该地址的访问权限，仅将相关账户的登录请求延迟最多 30 秒。

## 面板功能对节点的要求

| 节点能力 | 相关面板功能 |
|------|------|
| 提供地址租约、会话、中继和流量信息的状态 API | 在线状态、上次活动时间和流量统计 |
| 单个节点支持多个网络 | 在“网段”中添加第二个网络 |
