# 在 KeeneticOS 上运行 loft

[English](ndms.md) · [Русский](ndms_ru.md) · **中文**

本文介绍如何在 Keenetic 路由器上配置 loft。客户端：[clients/NDMS/](../clients/NDMS/)。计划：[clients/NDMS/PLAN.md](../clients/NDMS/PLAN.md)。原型：[clients/NDMS/design/index.html](../clients/NDMS/design/index.html)。协议：[protocol_zh.md](protocol_zh.md)。

需要 KeeneticOS 5.0 或更高版本、OPKG 和 TUN/TAP 组件，以及安装在 NAND 闪存或 EXT4 格式 USB 存储设备上的 Entware。运行 `make -C clients/NDMS ipk` 可构建 aarch64 版本，运行 `make -C clients/NDMS ipk-all` 可构建所有支持的架构版本。每个 `loft-ndms-<version>-{aarch64,armv7,mipsel}.ipk` 包都附有 `.sha256` 校验和文件。使用 `opkg` 安装软件包后，打开 `http://<lan>:8090/`。

如果需要在通过 SSH 连接前配置 Entware 或 TUN/TAP，macOS 安装向导会通过 HTTPS 登录 KeeneticOS API。Mac 必须信任路由器的证书，且证书必须对输入的局域网 IP 地址有效。如果无法满足这些要求，请手动安装所需组件和 Entware，然后重新运行向导。

---

## 1. 数据包转发流程

KeeneticOS 根据连接优先级、策略和 DNS 路由转发数据包。loft 客户端负责隧道传输。

```
LAN 主机
  → Keenetic 策略
      → OpkgTun0  (NDM 接口，描述 Loft)
          → loft TUN  (没有默认路由)
              → loft  get|ws|h2|quic|h3
                  → TLS 1.3 → CDN 或节点
```

每个 loft、VLESS 或 Trojan 连接都有独立的接口，如 OpkgTun0、OpkgTun1。所有启用的连接都保持在线，Keenetic 根据设定的优先级选择其中一个。SSTP 连接由 Keenetic 内置客户端管理。

## 2. OpkgTun

从 KeeneticOS 5.0 起，Entware 的 TUN/TAP 接口会映射为 NDM 中的 `OpkgTun` 和 `OpkgTap`，可用于连接策略和静态路由。

以下是 `OpkgTun0` 使用默认 MTU 时的 `ndmc` 命令。请将 `<overlay-ip>` 替换为分配的地址。执行 `up` 前，客户端还会为端点及已配置的网段添加路由。

```
interface OpkgTun0
interface OpkgTun0 description "Loft"
interface OpkgTun0 security-level public
interface OpkgTun0 ip address <overlay-ip> 255.255.255.255
interface OpkgTun0 ip global auto
interface OpkgTun0 ip mtu 1280
interface OpkgTun0 ip tcp adjust-mss pmtu
interface OpkgTun0 up
system configuration save
```

请仅使用 `ndmc` 配置路由。不要在命令行中直接运行 `ip route`，因为 NDM 重建路由表时会覆盖这些更改。

客户端先通过 `ndmc` 创建持久接口，再打开 `opkgtunN`。路由由 NDM 管理。Loft 不会添加默认路由，也不会启用断线保护。

## 3. 分流

在 Keenetic 管理界面中配置分流规则。

- 在**连接优先级**中，将 Loft 添加到主策略或指定的自定义策略。
- 为**设备或网段**分配策略。例如，让手机通过 Loft 联网，让物联网设备通过运营商网络直连。
- 在 **DNS 路由**中，将域名列表的网关设为 Loft。

默认情况下，路由器上的客户端会忽略控制器发布的 `use:` 列表。管理员可以手动启用这些列表。

## 4. 避免路由环路

如果将 `0/0` 指向 Loft，发往 CDN 或节点的 GET/WS 流量也会进入隧道。请在接口进入 `up` 状态前，为这些端点的 IP 地址指定经由运营商接口的路由，方法与配置 WireGuard 端点相同。桌面客户端会将这些地址排除在 TUN 之外。在 Keenetic 上，loft 通过 `ndmc` 为这些地址添加主机路由。

## 5. 面板登录

直接访问 `http://<lan>:8090/` 时，服务通过 `/auth` 验证浏览器的会话 Cookie。KeeneticOS 5 及以上版本使用路由器自身的私有 IPv4 地址。对于旧版或无法识别的固件，使用配置中的回环地址（默认 `http://127.0.0.1/auth`）。

即使响应中未提供角色，服务也接受 HTTP 200，但会拒绝访客和只读账户。会话过期时请重新登录 Keenetic。RCI 默认地址为 `http://127.0.0.1:79/rci/show/ip/route`。

如果 KeeneticOS 5.2 返回 `x-ndw4-authenticate` 响应头，面板会使用重定向时提供的一次性令牌。

## 6. 与 KeeneticOS 的集成

启动时，`S99loft` 会尝试在自动生成的 nginx 配置中添加 `/apps/loft/`。成功后，nginx 会验证 Keenetic 会话并将请求转发到 `127.0.0.1:8090`。如果路由器重新生成了配置，请重启服务以恢复该路径。仍可通过 8090 端口直接访问。
