# iOS 版 loft

[English](ios.md) · [Русский](ios_ru.md) · **中文**

本文介绍 iPhone 客户端的实现和 Apple TV（tvOS 17 及以上版本）的支持计划。目录：[clients/iOS/](../clients/iOS/)。计划：[clients/iOS/PLAN.md](../clients/iOS/PLAN.md)（Apple TV 支持安排在第 6 阶段）。原型：[clients/iOS/design/index.html](../clients/iOS/design/index.html)。协议：[protocol_zh.md](protocol_zh.md)。导入链接：[share_zh.md](share_zh.md)。

应用源代码位于 [`clients/iOS/`](../clients/iOS/)。运行 `make ios` 可生成 macOS 启动器（`dist/clients/iOS/loft.app`）和未签名的模拟器应用（`iphonesimulator/loft.app`）。双击启动器即可启动 `loft-ios` 模拟器。要在真机上安装 IPA，应用必须具有 Packet Tunnel 权限。

---

## 1. 两个进程

iOS 控制个人 VPN 隧道的启动时机，支持按需连接（On Demand）。同一时间只能启用一个隧道。Go 核心负责实现传输协议。

```
应用（Safari、邮件、…）
  → Network Extension 拥有的 UTUN
      → NEPacketTunnelProvider  (appex app.loft.ios.packet-tunnel)
          → clients/mobile
              → loft  (get|ws|h2|quic|h3|l3)
              → SSTP  TLS + PPP，IP 来自 IPCP
              → VLESS / Trojan  (TCP / XHTTP)
                  → 将服务器 IP 地址排除在隧道之外
```

应用（`app.loft.ios`）在共享的 App Group 容器中保存配置，并调用 `startVPNTunnel`。扩展支持 loft、SSTP、VLESS 和 Trojan。使用 IKEv2 时，请在系统设置中配置 VPN。

## 2. Packet Tunnel

扩展根据引擎的 `Snapshot` 设置 `NEPacketTunnelNetworkSettings`。

| `Snapshot` | 网络设置 |
|--------|------|
| `ip` / 前缀 | `NEIPv4Settings` 使用分配的地址和子网掩码。前缀无效时使用 /24。 |
| 覆盖网络网关 `gateway` | `tunnelRemoteAddress`，未指定网关时使用分配的 IP 地址 |
| `mtu` | 仅当 MTU 大于零时设置 `settings.mtu`。 |
| `dns` | `NEDNSSettings` |
| `routes`、`frontIPs` | 额外的 IPv4 路由和需要排除的服务器地址 |

扩展将 IPv4 默认路由和 `routes` 中的有效前缀加入 `includedRoutes`。`frontIPs` 中的每个 IPv4 地址都会作为 /32 加入 `excludedRoutes`，确保连接服务器的流量不经过隧道。

保持路由模式会启用 `includeAllNetworks`。连接中断时，扩展可将 IPv4 和 IPv6 默认路由指向隧道并丢弃数据包，同时保留最近使用的服务器 IPv4 地址以便重新连接。

## 3. 网络切换

在 Wi-Fi 和蜂窝网络之间切换时，扩展会调用 `NotifyPathChange`。GET 重建 HTTP/2 连接池并保留会话 ID。其他独立的 mux 传输使用原有的 `instance_id` 和新的 `0x02` 握手恢复会话。SSTP、VLESS 和 Trojan 会重新连接。如果 IPCP 分配了新地址，扩展会重新应用隧道设置。

macOS 客户端和命令行客户端也采用这种方式处理网络切换，无需新增协议能力。在 Packet Tunnel 内部，`WatchPath` 会将覆盖网络识别为出口网络，因此扩展不会调用它。

## 4. 标识符

| | |
|--|--|
| 应用 | `app.loft.ios` |
| Packet Tunnel | `app.loft.ios.packet-tunnel` |
| App Group | `group.app.loft` |
| VPN 类型 | Personal VPN（Packet Tunnel） |

在 Apple Developer 门户中启用 Network Extensions → Packet Tunnel 和 App Groups。TestFlight 版本使用相同的标识符。

扩展和 `clients/mobile` 需要 **iOS 15 或更高版本**，SwiftUI 主应用需要 **iOS 16 或更高版本**。提交到 App Store 的版本使用 Xcode 26 和 iOS 26 SDK 构建。这套工具链支持的最低部署目标是 iOS 15。

应用注册了 `loft` URL 方案，可打开 `loft://…` 链接。导入时，可以用相机扫描二维码，从“照片”或“文件”中选择图片，也可以打开包含一个或多个连接的 `.loft` 文件。详见[导入格式](share_zh.md)。

## 5. iOS 版的限制

其他应用的流量通过系统 VPN 传输。iOS 客户端不提供本地 SOCKS5 监听端口。

IPA 里没有 macOS 的 `loft-front` 和 `loft-priv`。
