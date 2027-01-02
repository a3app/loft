---
title: loft
lang: zh
description: loft/1.0 协议、参考实现和基于 TLS 的私有网络部署指南。
image: https://a3app.github.io/loft/brand/png/github-social-preview.png
---

# loft

[English](index.md) · [Русский](README_ru.md) · **中文**

loft 是基于 TLS 1.3 的私有覆盖网络，可用于远程访问实验室局域网、管理服务器或连接不同站点。loft 通过 GET、WebSocket、HTTP/2、QUIC 或 HTTP/3 复用数据流，支持在网络短暂中断或丢包后恢复会话。

当前协议版本为 **loft/1.0**，可通过 **`loft://`** 链接分享连接配置。

本站提供协议规范。节点和客户端的参考实现见[代码仓库](https://github.com/a3app/loft)，采用 Apache License 2.0。软件版本号见仓库根目录中的 `VERSION` 文件。

## 工作原理

```mermaid
flowchart LR
    subgraph Client["loft 客户端"]
        App["SSH · 浏览器 · curl"] --> In["SOCKS5 / TUN"]
        In --> Mux["mux Open / Data / Close / Dgram"]
        Mux --> Seal["ChaCha20-Poly1305"]
        Seal --> Front["get · ws · h2 · quic · h3"]
    end
    Front -->|"TLS 1.3 HTTPS"| Edge["CDN / 反向代理"]
    Edge --> Node["loft-node"]
    Node --> Dest["实验室 · 机群 · 站点"]
```

1. 应用通过本机 SOCKS5 代理或 TUN 接口发送流量。客户端切换传输方式时，`Holder` 会保持本地代理或接口可用。
2. 多路复用器将多个数据流合并到一个会话中。除 TLS 外，还可以使用 ChaCha20-Poly1305、AES-256-GCM 或 AEGIS-128L 加密数据帧。`get` 始终使用 ChaCha20-Poly1305。
3. 使用 HTTPS 传输时，CDN 或反向代理可以将请求转发到节点。
4. 如果双方都启用了 `hold`，连接中断后节点会将会话状态保留 `gap_hold_ms` 指定的时长（默认 8 秒）。在此期间，客户端使用相同的 `instance_id` 重新发送 `0x02` 消息，即可恢复数据流，无需重新建立 TCP 连接。

## 文档

| 文档 | 内容 |
|--|--|
| [protocol_zh.md](protocol_zh.md) | 客户端和节点的通信协议规范。 |
| [architecture_zh.md](architecture_zh.md) | 源码目录结构及各组件的职责。 |
| [code-tour_zh.md](code-tour_zh.md) | 连接的处理流程、相关源码和术语表。 |
| [guide_zh.md](guide_zh.md) | 编译、配置、运行及 Debian 安装说明。 |
| [panel-api.yaml](panel-api.yaml) | loft-panel 的 HTTP API（`/api/`，OpenAPI 3.1）。用于身份验证的 Bearer 令牌以 `lpt_` 开头。 |
| [panel-names_zh.md](panel-names_zh.md) | 申请免费子域名、续租和部署注册服务。 |
| [yandex-cdn_zh.md](yandex-cdn_zh.md) | Yandex Cloud CDN：控制台配置步骤。 |
| [ndms_zh.md](ndms_zh.md) | KeeneticOS：OpkgTun、优先级、面板登录。 |
| [mikrotik_zh.md](mikrotik_zh.md) | RouterOS 7：容器、SOCKS、策略路由。 |
| [ios_zh.md](ios_zh.md) | iOS：Packet Tunnel，Personal VPN。 |
| [android_zh.md](android_zh.md) | Android：VpnService。 |
| [sailfish_zh.md](sailfish_zh.md) | Sailfish OS：ConnMan 覆盖网络，loft-front。Aurora OS 使用 OMP 软件包。 |
| [share_zh.md](share_zh.md) | 通过 `loft://` 链接、`.loft` 文件或二维码导入连接。一个文件可包含多个连接。 |
| [aurora_zh.md](aurora_zh.md) | 为 Aurora OS 构建 Sailfish OS 客户端软件包。 |
| [codeql_zh.md](codeql_zh.md) | 关闭 SSTP、Trojan、mask 和 probe 相关 CodeQL 警报的原因。 |

| 相关文档 | |
|--|--|
| [../README_zh.md](../README_zh.md) | 总览 |
| [../server/README_zh.md](../server/README_zh.md) | loft-node |
| [../server/debian/README_zh.md](../server/debian/README_zh.md) | 安装脚本和 `.deb` |
| [../clients/README_zh.md](../clients/README_zh.md) | 命令行客户端、Windows、macOS、Keenetic、MikroTik、iOS、Android 和 Sailfish OS |
| [brand/README_zh.md](brand/README_zh.md) | 品牌视觉指南 |

[下载](https://github.com/a3app/loft/releases/latest) · [源码](https://github.com/a3app/loft)
