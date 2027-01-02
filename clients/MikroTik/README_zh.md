# loft · RouterOS

[English](README.md) · [Русский](README_ru.md) · **中文**

MikroTik **RouterOS 7** 客户端以容器镜像发布，在 RouterOS 的 `/container` 中运行 Linux 版 `loft` 命令行程序，无需安装 MikroTik `.npk` 软件包。

协议：[docs/protocol_zh.md](../../docs/protocol_zh.md)。集成说明：[docs/mikrotik_zh.md](../../docs/mikrotik_zh.md)。UX：[design/DESIGN_zh.md](design/DESIGN_zh.md)。原型：[design/index.html](design/index.html)。

## 客户端功能

| | |
|--|--|
| SOCKS5 `172.31.20.2:1080` | 当容器状态为 `running` 且日志中出现 `socks5` 时，无论是否启用 TUN，均可使用代理。代理无需密码。可通过 `listen.socks5: off` 或局域网管理页面关闭代理，也可在该页面修改端口。 |
| LAN 页 `http://172.31.20.2:8090/` | 状态、成员密钥、节点 URL、**RouterOS 出口**（`ether1`、`lte1` …）。写 YAML 和 `uplink.rsc`。 |
| LAN 网关 | 待日志中出现 `tun up` 后，运行 `policy.rsc`。来自局域网地址列表的流量将使用 `loft` 路由表。 |
| 传输方式 | 客户端将 GET、WS、H2、QUIC 和 H3 连接绑定到 `veth-loft`（`loft -if 172.31.20.1`），避免隧道本身的流量再次进入覆盖网络。 |

RouterOS 根据 mangle 规则、路由表和地址列表转发数据包。loft 客户端负责隧道传输。

## 设备兼容性

| | |
|--|--|
| 支持 | arm、arm64、x86 / CHR — RB5009、hAP ax²/ax³、CCR2004+、CHR |
| 不支持 | mipsbe / mmips / smips — hEX、hAP lite 和大部分入门级设备 |

需要 RouterOS 7.12 或更高版本、`container` 扩展包和磁盘。启用 `device-mode container=yes` 后，按一次 Reset 确认。使用 `/disk/print` 查看磁盘名称，通常为 `disk1`。

## 目录

```
clients/MikroTik/
  README.md          本文件
  design/            UX 和 HTML 走查
  pack/              Dockerfile、client.yaml、*.rsc
  Makefile           linux loft + docker save
```

## 安装

从 GitHub Releases 下载适用于设备的 `loft-mikrotik-<ver>-<arch>.tar` 镜像。CHR 和 x86 请选择 amd64，ARM 设备请选择 arm64 或 armv7。也可在安装了 Docker 的电脑上自行构建。

```bash
make -C clients/MikroTik image GOARCH=arm64   # 或 arm | amd64
```

将发布包或本地构建的 `pack/loft-linux-<arch>.tar` 上传为 `<disk>/loft/loft.tar`。在 `pack/client.yaml` 中将 `token` 设为成员密钥，将 `url` 设为节点网址。将该文件上传为 `<disk>/loft/data/client.yaml`。

在路由器上打开 New Terminal，按以下步骤操作。

1. `pack/check.rsc`
2. `pack/install.rsc`（改 `:local disk`）
3. 等 `/container/print` 显示 `status=stopped` 后，运行 `/container/start loft`。
4. 打开 `http://172.31.20.2:8090/`，输入成员密钥、节点 URL 和 WAN 接口名称。如果更改了 WAN 接口，请运行 `/import disk1/loft/data/uplink.rsc`。
5. 将 SOCKS 代理地址设为 `172.31.20.2:1080`。如需启用网关，请等待日志中出现 `tun up` 后再运行 `pack/policy.rsc`。

运行 `pack/uninstall.rsc` 可移除容器。磁盘上的 YAML 文件会保留。

## 适用范围

项目不提供厂商专用的 `.npk` 软件包，不在 Winbox 中添加原生的“添加 loft”选项，也不在同一台路由器上运行 loft-node 作为 HTTPS 源站。SSTP、WireGuard 和 IPsec 使用 RouterOS 自带的客户端。
