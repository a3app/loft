<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/brand/svg/loft-mark-on-dark.svg">
  <img src="docs/brand/svg/loft-mark.svg" alt="loft" width="96">
</picture>

# loft

**基于 TLS 的虚拟专用网络，支持 macOS、Windows、Android 和 Linux**

[![CI](https://img.shields.io/github/actions/workflow/status/a3app/loft/test.yml?label=ci)](https://github.com/a3app/loft/actions/workflows/test.yml)
[![Release](https://img.shields.io/github/v/release/a3app/loft)](https://github.com/a3app/loft/releases)
[![Downloads](https://img.shields.io/github/downloads/a3app/loft/total)](https://github.com/a3app/loft/releases)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)
![Platform](https://img.shields.io/badge/platform-macOS%20%7C%20Windows%20%7C%20Android%20%7C%20Linux-blue)

[English](README.md) · [Русский](README_ru.md) · **中文**

<p align="center">
<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/brand/platforms/macos-on-dark.svg">
  <img src="docs/brand/platforms/macos.svg" width="24" height="24" align="absmiddle" alt="macOS">
</picture>
<strong>macOS</strong>
<a href="https://github.com/a3app/loft/releases/download/v1.0.77/loft-macos-1.0.77-arm64.dmg">arm</a>
·
<a href="https://github.com/a3app/loft/releases/download/v1.0.77/loft-macos-1.0.77-amd64.dmg">Intel</a>
&emsp;&emsp;
<img src="docs/brand/platforms/windows.svg" width="24" height="24" align="absmiddle" alt="Windows">
<strong>Windows</strong>
<a href="https://github.com/a3app/loft/releases/download/v1.0.77/loft-windows-1.0.77-amd64-portable.zip">x86-64</a>
·
<a href="https://github.com/a3app/loft/releases/download/v1.0.77/loft-windows-1.0.77-386-portable.zip">x86</a>
·
<a href="https://github.com/a3app/loft/releases/download/v1.0.77/loft-windows-1.0.77-arm64-portable.zip">arm64</a>
</p>
<p align="center">
<img src="docs/brand/platforms/android.svg" width="24" height="24" align="absmiddle" alt="Android">
<strong>Android</strong>
<a href="https://github.com/a3app/loft/releases/download/v1.0.77/loft-android-1.0.77.apk">Android</a>
·
<a href="https://github.com/a3app/loft/releases/download/v1.0.77/loft-androidtv-1.0.77.apk">Google TV</a>
&emsp;&emsp;
<img src="docs/brand/platforms/linux.svg" width="24" height="24" align="absmiddle" alt="Linux">
<strong>Linux</strong>
<a href="https://github.com/a3app/loft/releases/download/v1.0.77/loft-clients-1.0.77-linux-arm64.tar.gz">arm64</a>
·
<a href="https://github.com/a3app/loft/releases/download/v1.0.77/loft-clients-1.0.77-linux-amd64.tar.gz">amd64</a>
</p>

</div>

---

**loft** 通过 TLS 连接设备和局域网。客户端支持 VLESS、Trojan、SSTP 和 loft 协议。

loft 适用于网络不稳定、仅允许出站 HTTPS 连接或启用深度包检测（DPI）的环境。网络短暂中断或切换后，客户端可以恢复会话。

loft 协议通过 GET、WebSocket、HTTP/2、QUIC 或 HTTP/3 在同一连接上复用多个数据流。根据所选的传输方式，可在节点前部署 CDN、反向代理或 TLS 终止代理。

当前协议版本为 **loft/1.0**。可通过 **`loft://`** 链接分享连接配置。在 YAML 配置中使用 `kind: loft`。

本仓库提供[协议规范](docs/protocol_zh.md)、节点参考实现、Web 管理面板、macOS、Windows 和 Android 客户端，以及 Linux 和 macOS 命令行工具。软件版本为 `1.0.77`。

## 目录

- [部署场景](#部署场景)
- [下载](#下载)
- [应用](#应用)
- [面板](#面板)
- [工作原理](#工作原理)
- [仓库](#仓库)
- [编译](#编译)
- [支持](#支持)
- [许可](#许可)

## 部署场景

可使用 loft 远程访问实验室局域网、管理服务器集群或连接不同站点。客户端发送的 TLS ClientHello 与浏览器类似。如果中间设备修改握手消息，连接将失败。未提供有效成员密钥的请求由预先配置的网站处理。

## 下载

请从 [GitHub 最新版本页面](https://github.com/a3app/loft/releases/latest) 下载。文件名包含版本号，例如 `loft-macos-1.0.77-arm64.dmg`。

### 客户端

| | Apple Silicon / arm64 | Intel / amd64 |
|--|--|--|
| <picture><source media="(prefers-color-scheme: dark)" srcset="docs/brand/platforms/macos-on-dark.svg"><img src="docs/brand/platforms/macos.svg" width="20" height="20" align="absmiddle" alt=""></picture> macOS 应用 | [DMG](https://github.com/a3app/loft/releases/download/v1.0.77/loft-macos-1.0.77-arm64.dmg) | [DMG](https://github.com/a3app/loft/releases/download/v1.0.77/loft-macos-1.0.77-amd64.dmg) |
| <picture><source media="(prefers-color-scheme: dark)" srcset="docs/brand/platforms/macos-on-dark.svg"><img src="docs/brand/platforms/macos.svg" width="20" height="20" align="absmiddle" alt=""></picture> macOS CLI | [tar.gz](https://github.com/a3app/loft/releases/download/v1.0.77/loft-clients-1.0.77-darwin-arm64.tar.gz) | [tar.gz](https://github.com/a3app/loft/releases/download/v1.0.77/loft-clients-1.0.77-darwin-amd64.tar.gz) |
| <img src="docs/brand/platforms/linux.svg" width="20" height="20" align="absmiddle" alt=""> Linux CLI | [tar.gz](https://github.com/a3app/loft/releases/download/v1.0.77/loft-clients-1.0.77-linux-arm64.tar.gz) | [tar.gz](https://github.com/a3app/loft/releases/download/v1.0.77/loft-clients-1.0.77-linux-amd64.tar.gz) |
| <img src="docs/brand/platforms/android.svg" width="20" height="20" align="absmiddle" alt=""> Android | [手机 APK](https://github.com/a3app/loft/releases/download/v1.0.77/loft-android-1.0.77.apk) · [电视 APK](https://github.com/a3app/loft/releases/download/v1.0.77/loft-androidtv-1.0.77.apk) | 同一组通用 APK |
| <img src="docs/brand/platforms/windows.svg" width="20" height="20" align="absmiddle" alt=""> Windows | [arm64 zip](https://github.com/a3app/loft/releases/download/v1.0.77/loft-windows-1.0.77-arm64-portable.zip) | [x86-64 zip](https://github.com/a3app/loft/releases/download/v1.0.77/loft-windows-1.0.77-amd64-portable.zip) · [x86 zip](https://github.com/a3app/loft/releases/download/v1.0.77/loft-windows-1.0.77-386-portable.zip) |
| <img src="docs/brand/platforms/windows.svg" width="20" height="20" align="absmiddle" alt=""> Windows 安装程序 | — | [x64](https://github.com/a3app/loft/releases/download/v1.0.77/loft-windows-1.0.77-x64-setup.exe) · [x86](https://github.com/a3app/loft/releases/download/v1.0.77/loft-windows-1.0.77-x86-setup.exe) |
| iOS | [源代码](clients/iOS/)（开发中） | 暂无预编译版本 |

### 路由器

| | ARM | x86 / MIPS |
|--|--|--|
| <picture><source media="(prefers-color-scheme: dark)" srcset="docs/brand/platforms/mikrotik-on-dark.svg"><img src="docs/brand/platforms/mikrotik.svg" width="20" height="20" align="absmiddle" alt=""></picture> MikroTik | [arm64 tar](https://github.com/a3app/loft/releases/download/v1.0.77/loft-mikrotik-1.0.77-arm64.tar) · [armv7 tar](https://github.com/a3app/loft/releases/download/v1.0.77/loft-mikrotik-1.0.77-armv7.tar) | [amd64 tar](https://github.com/a3app/loft/releases/download/v1.0.77/loft-mikrotik-1.0.77-amd64.tar) |
| <img src="docs/brand/platforms/keenetic.svg" width="20" height="20" align="absmiddle" alt=""> Keenetic | [aarch64 ipk](https://github.com/a3app/loft/releases/download/v1.0.77/loft-ndms-1.0.77-aarch64.ipk) · [armv7 ipk](https://github.com/a3app/loft/releases/download/v1.0.77/loft-ndms-1.0.77-armv7.ipk) | [mipsel ipk](https://github.com/a3app/loft/releases/download/v1.0.77/loft-ndms-1.0.77-mipsel.ipk) |

### 节点

| | Apple Silicon / arm64 | Intel / amd64 |
|--|--|--|
| <img src="docs/brand/platforms/linux.svg" width="20" height="20" align="absmiddle" alt=""> Linux | [tar.gz](https://github.com/a3app/loft/releases/download/v1.0.77/loft-node-1.0.77-linux-arm64.tar.gz) · [deb](https://github.com/a3app/loft/releases/download/v1.0.77/loft-node_1.0.77_arm64.deb) | [tar.gz](https://github.com/a3app/loft/releases/download/v1.0.77/loft-node-1.0.77-linux-amd64.tar.gz) · [deb](https://github.com/a3app/loft/releases/download/v1.0.77/loft-node_1.0.77_amd64.deb) |

### 面板

| | Apple Silicon / arm64 | Intel / amd64 |
|--|--|--|
| <img src="docs/brand/platforms/linux.svg" width="20" height="20" align="absmiddle" alt=""> Linux | [tar.gz](https://github.com/a3app/loft/releases/download/v1.0.77/loft-panel-1.0.77-linux-arm64.tar.gz) · [deb](https://github.com/a3app/loft/releases/download/v1.0.77/loft-panel_1.0.77_arm64.deb) | [tar.gz](https://github.com/a3app/loft/releases/download/v1.0.77/loft-panel-1.0.77-linux-amd64.tar.gz) · [deb](https://github.com/a3app/loft/releases/download/v1.0.77/loft-panel_1.0.77_amd64.deb) |

## 应用

在 macOS 菜单栏中打开 loft，即可连接网络、切换已保存的配置或通过 `loft://` 链接和 `.loft` 文件导入配置。SOCKS5 代理和 TUN 接口均在本机运行。

| 状态 | 连接 |
|:--:|:--:|
| <img src="docs/img/macos/zh-status.png" alt="loft 状态窗口" width="400"> | <img src="docs/img/macos/zh-connections.png" alt="命名连接" width="400"> |

Android 客户端使用 `VpnService`，在系统设置中显示为一个 VPN 连接。应用可保存多个配置，支持通过 `loft://` 链接或 `.loft` 文件导入。GitHub 提供的 APK 内置更新功能，Google Play 版本由商店更新。Android TV 版使用相同的核心和适用于电视的 Leanback 界面。

| 主页 | 连接 |
|:--:|:--:|
| <img src="docs/img/android/zh-home.png" alt="loft Android 主页" width="240"> | <img src="docs/img/android/zh-conns.png" alt="loft Android 连接" width="240"> |

<img src="docs/img/android/zh-tv.png" alt="Android TV 上的 loft" width="640">

Windows 客户端在系统托盘中运行，支持 Windows 7 SP1 及以上版本（x86、x64）和 ARM 版 Windows 10/11。使用便携版时，请解压 `-portable.zip` 并运行 `loft-portable/loft.exe`。如果尚未安装隧道服务，客户端会在连接 TUN 时提示安装。请一起更新客户端、核心和服务。

## 面板

通过 [Web 管理面板](server/panel/) 即可配置单台 loft 服务器，无需手动编辑配置文件。面板可管理节点、网络、成员、IP 地址、上游连接、域名、DNS 记录、证书、邮件、软件包和面板账户。

<img src="docs/img/panel/zh-overview.png" alt="loft-panel 概览" width="800">

## 工作原理

```mermaid
flowchart LR
    subgraph Client["loft 客户端"]
        App["SSH · 浏览器 · curl"] --> In["SOCKS5 / TUN"]
        In --> Mux["mux Open / Data / Close / Dgram"]
        Mux --> Seal["AEAD（可选）"]
        Seal --> Front["get · ws · h2 · quic · h3"]
    end
    Front -->|"TLS 1.3 HTTPS"| Edge["CDN / 反向代理"]
    Edge --> Node["loft-node"]
    Node --> Dest["局域网 · 服务器 · 站点"]
```

1. 应用通过本机 SOCKS5 代理或 TUN 接口发送流量。客户端切换传输方式时，`Holder` 会保持本地代理或接口可用。
2. 多路复用器将多个数据流合并到一个会话中。除 TLS 外，还可以使用 ChaCha20-Poly1305、AES-256-GCM 或 AEGIS-128L 加密数据帧。`get` 始终使用 ChaCha20-Poly1305。
3. 使用 HTTPS 传输时，CDN 或反向代理可以将请求转发到节点。
4. 如果双方都启用了 `hold`，连接中断后节点会将会话状态保留 `gap_hold_ms` 指定的时长（默认 8 秒）。在此期间，客户端使用相同的 `instance_id` 重新发送 `0x02` 消息，即可恢复数据流，无需重新建立 TCP 连接。

| 文档 | 内容 |
|--|--|
| [docs/protocol_zh.md](docs/protocol_zh.md) | 客户端和节点的通信协议规范。 |
| [docs/architecture_zh.md](docs/architecture_zh.md) | 源码目录结构及各组件的职责。 |
| [docs/code-tour_zh.md](docs/code-tour_zh.md) | 连接的处理流程、相关源码和术语表。 |
| [docs/guide_zh.md](docs/guide_zh.md) | 编译、配置、运行及 Debian 安装说明。 |
| [docs/panel-api.yaml](docs/panel-api.yaml) | loft-panel 的 HTTP API（`/api/`，OpenAPI 3.1）。用于身份验证的 Bearer 令牌以 `lpt_` 开头。 |
| [docs/panel-names_zh.md](docs/panel-names_zh.md) | 申请免费子域名、续租和部署注册服务。 |
| [docs/yandex-cdn_zh.md](docs/yandex-cdn_zh.md) | Yandex Cloud CDN 配置指南。 |
| [docs/ndms_zh.md](docs/ndms_zh.md) | KeeneticOS Entware 客户端（OpkgTun）。[clients/NDMS/](clients/NDMS/)。 |
| [docs/mikrotik_zh.md](docs/mikrotik_zh.md) | RouterOS 7 容器客户端。目录：[clients/MikroTik/](clients/MikroTik/)。 |
| [docs/ios_zh.md](docs/ios_zh.md) | iOS Packet Tunnel 客户端。目录：[clients/iOS/](clients/iOS/)。 |
| [docs/android_zh.md](docs/android_zh.md) | Android VpnService 客户端。目录：[clients/Android/](clients/Android/)。 |
| [docs/sailfish_zh.md](docs/sailfish_zh.md) | Sailfish OS ConnMan 客户端。目录：[clients/Sailfish/](clients/Sailfish/)。Aurora OS 使用 OMP 软件包。 |
| [docs/aurora_zh.md](docs/aurora_zh.md) | 为 Aurora OS 构建 Sailfish OS 客户端软件包。 |
| [docs/share_zh.md](docs/share_zh.md) | 导入链接 `loft://` 和 `.loft` 文件（一条或多条连接）。 |
| [docs/codeql_zh.md](docs/codeql_zh.md) | 关闭 SSTP、Trojan、mask 和 probe 相关 CodeQL 警报的原因。 |

## 仓库

```
docs/             协议、架构、指南
docs/brand        标志和图标
internal/         wire, mux, crypto, transport, overlay
server/           loft-node（控制器或中继）
server/panel      loft-panel 网页管理面板
clients/go        loft, loft-front, loft-probe, loft-bench
lab/              调试环境（panel-dev）
clients/macOS     菜单栏应用（启动 loft-front）
clients/NDMS      Entware / OpkgTun（loft-ndms）
clients/MikroTik  RouterOS 7 容器（镜像 + .rsc）
clients/iOS       Packet Tunnel（主应用和扩展）
clients/Android   VpnService（Java 主应用）
clients/Windows   托盘客户端（Win7 SP1+，Win32 + loft-service）
clients/Sailfish  ConnMan 覆盖网络（Silica，Aurora 版使用 OMP 的 RPM 包）
clients/mobile    共用 Go 引擎（gomobile bind）
```

## 编译

请安装 Go 1.26.0 或更高版本，并在仓库根目录执行以下命令。

```bash
make test
make node       # ./loft-node
make client     # dist/clients/go/loft
make macos BUMP=0  # dist/clients/macOS/Loft.app
make macos-dmg BUMP=0  # dist/clients/macOS/loft-macos-<ver>-{arm64,amd64}.dmg
make macos-dmgs BUMP=0  # arm 和 intel 两份 DMG（CI）
make android    # dist/clients/Android/loft.app + loft-tv.app + loft-gtv.app + APKs
make ios        # dist/clients/iOS/loft.app（macOS）+ iphonesimulator/loft.app
make windows    # dist/clients/Windows/x64 和 x86
make dist       # 节点 tar/.deb + CLI 归档
```

推送与 `VERSION` 一致的 `vX.Y.Z` 标签时，Dist 工作流会运行测试，并将 Linux 节点和面板安装包、命令行工具压缩包、采用 ad hoc 签名的 macOS DMG、Windows 安装程序和 ZIP、MikroTik 镜像及 Keenetic Entware 包发布到 GitHub Releases。构建 Android 和 Android TV APK 需要同时配置两项签名机密。Dist 还会请求 pkg.go.dev 更新文档。手动运行时若未指定发布标签，则只上传工作流构建产物。

`server/configs/` 和 `clients/go/configs/` 中的文件是模板。请先[配置网络、成员密钥和 TLS](docs/guide_zh.md)，准备好数据目录，并用 `LOFT_TOKEN` 设置节点密钥。

```bash
./loft-node -c server/configs/server.yaml -dir /var/lib/loft
```

在客户端将 `token` 设为成员密钥，填写出站 URL 和路径，并选择节点已启用的传输方式。如只测试 SOCKS5，请移除 `listen.tun`。在另一个终端运行 curl。

```bash
./dist/clients/go/loft -c clients/go/configs/client.yaml
curl --proxy socks5h://127.0.0.1:1080 https://example.com
```

Debian 包和安装脚本：[server/debian/README_zh.md](server/debian/README_zh.md)。

## 支持

您的捐款将用于支持 loft 协议、节点和客户端的独立开发。

| | 网络 | 地址 |
|--|--|--|
| Bitcoin | Bitcoin | `bc1q3q8vzxta0yegvwkgth44a0n2ee8d9kjtjs738t` |
| Ethereum | Ethereum | `0xEfBF2e1C8B76B6033ab00199Bdf36671ed0Dba3A` |
| Tether | Ethereum（USDT ERC-20） | `0xEfBF2e1C8B76B6033ab00199Bdf36671ed0Dba3A` |
| TRON | TRON | `TQq2CGEZ7rTE7RqA6rhh2H8j24qdUqd5Jx` |
| Tether | TRON（USDT TRC20） | `TQq2CGEZ7rTE7RqA6rhh2H8j24qdUqd5Jx` |
| Litecoin | Litecoin | `ltc1qq93zr9pjst9fy732qjuy0pltze4x4llcv30w79` |
| Zcash | Zcash（透明地址） | `t1RCtApkwLxjuG2dmR7SdnHSVR1Xrx2c6Bk` |

ETH 和 USDT ERC-20 共用以太坊地址，TRX 和 USDT TRC20 共用 TRON 地址。发送 USDT 前，请核对表中的网络。详见 [SUPPORT_zh.md](SUPPORT_zh.md)。

## 许可

本项目采用 [Apache License 2.0](LICENSE)。您可以根据[协议规范](docs/protocol_zh.md)自行实现 loft/1.0。

macOS、iOS、App Store、Android、Google TV、Windows、Linux、MikroTik、Keenetic 和 Sailfish 是其所有者的商标。Linux® 是 Linus Torvalds 在美国及其他国家的注册商标。loft 与上述各方无关。
