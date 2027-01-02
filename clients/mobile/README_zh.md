# loft · 移动引擎

[English](README.md) · [Русский](README_ru.md) · **中文**

本软件包为 **iOS Packet Tunnel** 和 **Android VpnService** 提供共用的 Go 会话管理模块。Android 手机和电视版使用同一个 AAR。iOS 开发计划第 6 阶段考虑增加适用于 Apple TV 的 tvOS 构建。该模块使用协议 1.0，无需图形界面或独立的 `loft-front` 进程。

iOS 源码目录：[../iOS/](../iOS/)。Android 源码目录：[../Android/](../Android/)。导入链接：[docs/share_zh.md](../../docs/share_zh.md)。

## 出站

每个进程管理一个系统 VPN 连接。YAML 中的 `outbounds[].type` 字段指定传输方式。

| type | 传输协议 | 内层 IP 地址 | 数据包处理 |
|------|------|----------|---------|
| `get` `ws` `h2` `quic` `h3` | loft mux | Status 中的覆盖网络地址 | gVisor → `Holder.Open` |
| `l3` | loft IP | Status 中的覆盖网络地址 | 通过 H2 CONNECT 传输 IP 数据包 |
| `sstp` | TLS + PPP（`internal/sstp`） | IPCP | 将 IP 数据包交给 `sstp.Session` |
| `vless` | VLESS TCP+TLS / REALITY / XHTTP（`internal/vless`） | 由协议栈分配 | gVisor → VLESS 拨号 |
| `trojan` | Trojan TCP+TLS / REALITY / XHTTP（`internal/trojan`） | 由协议栈分配 | gVisor → Trojan 拨号 |

IKEv2 使用系统内置客户端。本软件包不包含 WireGuard。

## API

```
NewEngine() *Engine
Start(yaml string) error
Stop()
InjectPacket([]byte) error  // IP 从系统来
PullPacket() []byte         // IP 回系统；空则 nil
SetSink(PacketSink)         // 和 PullPacket 互斥
NotifyPathChange()          // 系统通知 Wi-Fi ↔ LTE
Snapshot() *Snapshot        // 也有 Status()；IP/IP6、Prefix/Prefix6、Routes、FrontIPs
ParseShare(s) (yaml, error) // loft://, sstp://, vless://, trojan://, YAML, .loft, .vpn
ParseShareAll(s) (yaml, error) // 同样，每条连接用 --- 拼接
```

全局隧道模式下，`WatchPath` 会将覆盖网络识别为出口，因此系统适配器改用 `NotifyPathChange` 通知网络变化。GET 重建 HTTP/2 连接池并保留会话标识。其他独立运行的 loft 传输方式进入 Park 状态，随后用新的 `0x02` 消息和原来的 `instance_id` 恢复会话。附加连接通过 `0x04` 和 Status 中的路径加入现有 GET 会话。SSTP、VLESS 和 Trojan 会重新连接。若 IPCP 分配了新的 IP 地址，适配器会重新应用隧道设置。GET 默认允许 8 个并发请求（`inflight`），与 loft-front 一致。

`Snapshot.FrontIPs` 列出边缘主机和所有出站服务器（包括 SSTP、VLESS 和 Trojan）的地址，各地址用逗号分隔。直接指定的 IP 地址会原样加入列表，域名解析结果只保留 IPv4 地址。适配器从隧道路由中排除这些地址，以避免路由环路。

## 语言绑定

```bash
make ios        # build/Mobile.xcframework   (Xcode, iOS 15)
make android    # build/engine.aar           (NDK, API 24, 16 KiB 页)
make ios HIAE=1     # 同上，带 HiAE 内部密码（`-tags hiae`）
```

从仓库根目录：`make mobile-ios` / `make mobile-android`。

Swift `PacketTunnelProvider` 和 Java `VpnService` 负责收发数据包，并根据 `Snapshot()` 配置路由和 DNS。Android 调 `SetProtector`（`VpnService.protect`）。iOS 在 `NEPacketTunnelNetworkSettings` 里排除传输端点的 IP 地址。

## 系统最低版本

| | 引擎（本包） | GUI | 上架 |
|--|--|--|--|
| iOS | **15+** | **16+** | Xcode 26，iOS 26 SDK |
| Android | **API 24**（7.0） | **API 26**（8.0） | `targetSdk` **36**（Android 16） |

应用分别设置 `minSdk` 和 `targetSdk`。始终开启的 VPN 需要 API 24，前台服务 `VpnService` 的通知渠道需要 API 26。自 2026 年 8 月 31 日起，[Google Play](https://support.google.com/googleplay/android-developer/answer/11926878?hl=zh-Hans) 要求新发布的手机和平板应用将目标 API 级别设为 36 或更高。目标 API 级别为 35 或更高时，arm64 原生 `.so` 库必须支持 [16 KiB 内存页](https://developer.android.com/guide/practices/page-sizes)。

源码：`engine.go`（会话），`packets.go`（IP 管道），`share.go`（二维码 / 粘贴），`yaml.go`，`split.go`（排除传输端点以避免路由环路）。本软件包用于生成语言绑定，图形界面单独构建。
