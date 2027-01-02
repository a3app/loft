# loft · iOS

[English](README.md) · [Русский](README_ru.md) · **中文**

iOS 应用管理配置并显示连接状态。loft、SSTP、VLESS 和 Trojan 共用一个 Packet Tunnel 扩展，Go 引擎在该扩展中运行。

协议：[docs/protocol_zh.md](../../docs/protocol_zh.md)。集成说明：[docs/ios_zh.md](../../docs/ios_zh.md)。导入链接：[docs/share_zh.md](../../docs/share_zh.md)。计划：[PLAN.md](PLAN.md)。UX：[design/DESIGN_zh.md](design/DESIGN_zh.md)。原型：[design/index.html](design/index.html)。

本目录包含 SwiftUI 界面（`HomeView`、`SettingsView`，支持 Xcode Canvas 的 `#Preview`）和 Packet Tunnel 扩展。请先运行 `make -C ../mobile ios` 生成 Go 语言绑定。应用通过 `ContentView` 加载 YAML 配置。

## 范围

| 手机上 | 角色 |
|--------------|------|
| loft（get / ws / h2 / quic / h3 / l3） | loft 覆盖网络。一个 `NEPacketTunnelProvider`。 |
| SSTP | 同一条隧道。TLS + PPP，IP 来自 IPCP。Go `internal/sstp`。导入 YAML `type: sstp` 或 `sstp://`。 |
| VLESS | loft 不可用时，可在同一隧道中使用 VLESS。请用相机扫描含 `vless://` 链接的二维码，或从文件中导入二维码图片。 |
| Trojan | 导入 `trojan://` 链接，通过同一个 Packet Tunnel 扩展连接。 |
| 本地 SOCKS5 代理 | 其他应用通过系统 VPN 传输流量。客户端不提供本地 SOCKS5 代理。 |
| IKEv2 和 WireGuard | 本应用不支持这两种协议。可在系统的“设置 → VPN”中配置 IKEv2。 |

iOS 同时只能启用一个个人 VPN 连接。您可以保存多个 loft 配置并在它们之间切换。

为避免路由环路，客户端必须让发往传输端点的流量绕过隧道。

## 布局

```
clients/iOS/
  README.md          本文件
  PLAN.md            构建阶段（Apple TV = 第 6 阶段）
  design/            UX 说明和 HTML 模型
  App/               SwiftUI 宿主：HomeView + SettingsView（Canvas Preview）+ YAML ContentView
  PacketTunnel/      Network Extension → clients/mobile
  Loft.xcodeproj
  ../mobile/         共用 Go 引擎（iOS + Android）
```

会话是 [`clients/mobile`](../mobile/)（`internal/` + 入站栈）集成到应用扩展中。没有 `loft-front` 进程。macOS 使用单独的辅助进程；iOS 会话就在扩展进程里。

## 系统要求

| | 版本 |
|--|--|
| Go 引擎（`clients/mobile`） | **iOS 15+**（提交到 App Store 至少需要 Xcode 26） |
| SwiftUI 容器 | **iOS 16+**（`NavigationStack`，模型） |
| 上架 | Xcode 26+，iOS 26 SDK。Deployment 15 是工具链还能编的最低版本。 |

需要加入 Apple Developer Program 才能获得 Packet Tunnel 权限。主应用和扩展通过 App Group `group.app.loft` 共享配置。真机和模拟器均使用 arm64 构建。

## 编译

在仓库根目录（Xcode，模拟器 SDK）：

```bash
make ios                 # dist/clients/iOS/loft.app + iphonesimulator/loft.app
make -C clients/iOS sim  # 创建一次 Simulator loft-ios
make -C clients/iOS run  # 打开 macOS 启动器
```

构建会生成 macOS 启动器 `loft.app` 和未签名的模拟器应用 `iphonesimulator/loft.app`。双击启动器即可启动 `loft-ios` 模拟器，安装并打开客户端。中间文件保存在 `dist/clients/iOS/`，不会写入源码目录 `clients/iOS/`。真机 IPA 和 TestFlight 构建计划在后续版本提供。日志保存在 `~/Library/Logs/loft-ios-simulator.log`。
