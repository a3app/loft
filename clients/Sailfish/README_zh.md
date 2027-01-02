# loft · Sailfish OS

[English](README.md) · [Русский](README_ru.md) · **中文**

Sailfish OS 客户端通过 **ConnMan** 管理一个 VPN 连接。QML 应用管理配置并显示连接状态。`loft-front` 负责会话，`connman-vpnd` 管理 TUN 接口。

Aurora OS 版本由 OMP 使用同一份源码打包：[`aurora/`](aurora/)（`app.loft.aurora`）。Sailfish RPM：[`sailfish/`](sailfish/)（`harbour-loft`）。

协议：[docs/protocol_zh.md](../../docs/protocol_zh.md)。集成说明：[docs/sailfish_zh.md](../../docs/sailfish_zh.md)。Aurora 变体：[docs/aurora_zh.md](../../docs/aurora_zh.md)。导入链接：[docs/share_zh.md](../../docs/share_zh.md)。计划：[PLAN.md](PLAN.md)。UX：[design/DESIGN_zh.md](design/DESIGN_zh.md)。原型：[design/index.html](design/index.html)。 [ConnMan 插件](connman/README_zh.md)。

本目录包含 QML 应用。运行 `make front` 可交叉编译辅助程序。

## 范围

| 手机上 | 角色 |
|--------------|------|
| loft（get / ws / h2 / quic / h3 / l3） | 使用一个 ConnMan 连接接入 loft 覆盖网络。 |
| SSTP | SSTP 通过 TLS 传输 PPP，并通过 IPCP 获取 IP 地址。参见 `internal/sstp`。 |
| VLESS | 粘贴 `vless://` 链接。 |
| Trojan | 粘贴 `trojan://` 链接。参见 `internal/trojan`。 |
| 本地 SOCKS5 代理 | 使用 ConnMan 时会禁用 SOCKS5。应用无法启动 ConnMan 会话时，会尝试通过 `loft-front` 在 `127.0.0.1:1080` 上提供 SOCKS5。 |
| OpenVPN、IPsec、WireGuard | 请在系统的“设置 → VPN”中配置这些协议。 |

ConnMan 一次只能启用一个 VPN 连接。您可以保存多个 loft 配置并在它们之间切换。

为避免路由环路，客户端必须让发往传输端点的流量绕过隧道。

## 布局

```
clients/Sailfish/
  README.md          本文件
  PLAN.md            构建阶段
  design/            UX 说明和 HTML 模型
  qml/               Silica GUI（支持粘贴配置）
  src/               C++ QProcess → loft-front
  connman/           VPN 插件、loft-connman、notify 脚本
  settings/          设置 → 网络 里的类型 Loft
  sailfish/          harbour-loft 的 desktop 和 spec
  aurora/            app.loft.aurora 的 desktop 和 spec（OMP）
  CMakeLists.txt     -DLOFT_OS=sailfish|aurora
  ../go/cmd/loft-core
```

会话是 [`loft-front`](../go/cmd/loft-core/)，与 macOS 版使用相同的辅助进程。没有 gomobile bind。iOS/Android 继续用 `clients/mobile`。

## 系统要求

| | Sailfish | Aurora |
|--|----------|--------|
| 系统 | Sailfish OS 4.x / 5.x | Aurora OS 5.x |
| GUI | Qt 5 / QML Silica，Sailfish SDK | Qt 5 / QML Silica，Aurora SDK |
| Id | `harbour-loft` | `app.loft.aurora` |
| 助手 | `loft-front` `linux/arm64`（`make front`） | 使用同一可执行文件。glibc 版本不同时需重新编译 |
| CMake | `-DLOFT_OS=sailfish` | `-DLOFT_OS=aurora`（找到 `auroraapp` 会自动选） |

`make front` 仅构建适用于 Linux arm64 的辅助程序。其他架构需要单独构建。i486/x86_64 模拟器仅用于测试 QML。

## 编译

```bash
make front          # Go 交叉：bin/loft-front (linux/arm64, 关 CGO)
# Sailfish SDK → open clients/Sailfish, -DLOFT_OS=sailfish
# Aurora IDE  → open clients/Sailfish, -DLOFT_OS=aurora
# 或 SDK 在 PATH 里：
#   sfdk build          # Sailfish
#   mb2 build           # Aurora（有 auroraapp）
```

系统类型名：**Loft**。协议：**loft** / **LOFT**。
