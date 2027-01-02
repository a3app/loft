# 在 Sailfish OS 上运行 loft

[English](sailfish.md) · [Русский](sailfish_ru.md) · **中文**

本文介绍 loft 在 Sailfish OS 上与 ConnMan 的集成方式。目录：[clients/Sailfish/](../clients/Sailfish/)。计划：[clients/Sailfish/PLAN.md](../clients/Sailfish/PLAN.md)。原型：[clients/Sailfish/design/index.html](../clients/Sailfish/design/index.html)。协议：[protocol_zh.md](protocol_zh.md)。导入链接：[share_zh.md](share_zh.md)。

Aurora OS 版本由 OMP 打包：[aurora_zh.md](aurora_zh.md)，[`clients/Sailfish/aurora/`](../clients/Sailfish/aurora/)。

仓库包含 QML 应用和 ConnMan 插件。Dist 工作流不构建图形客户端。

---

## 1. 客户端组件

Sailfish OS 通过 ConnMan 管理 TUN 接口，同一时间只能启用一个 VPN 连接。QML 应用保存 YAML 配置并请求 ConnMan 建立连接。`loft-front` 负责网络通信。

```
应用
  → connman-vpnd 拥有的 tun
      → ConnMan loft 插件  (harbour-loft 或 app.loft.aurora)
          → loft-front
              → loft  (get|ws|h2|quic|h3|l3)
              → SSTP  TLS + PPP，IP 来自 IPCP
              → VLESS / Trojan
                  → 将服务器 IP 地址排除在 TUN 之外
```

QML 应用将输入内容保存为 `client.yaml`，通过 D-Bus（`net.connman.vpn`）请求 ConnMan 建立连接。支持 loft、SSTP、VLESS 和 Trojan。OpenVPN 请在系统 VPN 设置中配置。

辅助进程 `loft-connman` 通过 exec 执行 `loft-front -tun NAME -tun-noexec`。ConnMan 将 notify 脚本提供的 IP 地址、DNS 设置和路由应用到接口。

Sailfish OS 基于 GNU/Linux，与 macOS 客户端一样直接运行 `loft-front`，无需使用 `clients/mobile` 生成的语言绑定。

## 2. TUN

建立会话后，插件将 loft 的 Status 消息或 SSTP 的 IPCP 协商结果中的网络参数传给 ConnMan。

| Status | ConnMan |
|--------|---------|
| `ip` | IPv4 地址，固定掩码为 `255.255.255.0` |
| `gateway` | 对端地址（`ifconfig_remote`） |
| `mtu` | `tun_mtu`（默认 1280） |
| `dns` | DNS 服务器 |
| `trusted_ip` | 来自 `--host` 或连接网址的服务器地址 |

插件将服务器地址传给 ConnMan，让传输连接绕过 TUN。通知脚本提供 IPv4 和 DNS 设置，不配置 IPv6，也不将应用的区域转换为 ConnMan 路由。

系统路由由 ConnMan 管理。回退到 SOCKS5 后，只有配置了该代理的应用才会通过它发送流量。

## 3. 网络切换

网络变化时，`loft-front` 会使用原会话 ID 重新打开 GET 套接字。其他独立的 mux 传输可通过 `0x02` 和原有的 `instance_id` 恢复会话。SSTP 会重新连接并协商 PPP。

macOS 客户端和命令行客户端也采用这种方式处理网络切换，无需新增协议能力。

## 4. 标识符

| | Sailfish | Aurora |
|--|----------|--------|
| 应用 | `harbour-loft` | `app.loft.aurora` |
| 辅助进程 | RPM 包中的 `loft-front` | 同一个 |
| VPN 客户端 | `loft-connman`（ConnMan Task） | 同一个 |
| ConnMan 类型 | `loft` | `loft` |
| VPN 连接名称 | **Loft** | **Loft** |
| URL scheme | `loft` | `loft` |
| SDK | Sailfish SDK（`sfdk`） | Aurora SDK（`mb2`） |
| CMake | `-DLOFT_OS=sailfish` | `-DLOFT_OS=aurora` |

`loft-front` 的构建目标为 **linux/arm64**。图形界面使用 Qt 5、QML 和 Silica 组件。如果静态链接的可执行文件与 glibc 不兼容，请在目标系统的 Build Engine 中重新构建。

## 5. 软件包内容和备用模式

如果无法启动 ConnMan 连接，应用会尝试启动 `loft-front`，在 `127.0.0.1:1080` 上提供 SOCKS5 代理。

RPM 里没有 macOS 的 `loft-priv`。TUN 由 ConnMan 创建。
