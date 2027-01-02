# ConnMan 插件 · loft

[English](README.md) · [Русский](README_ru.md) · **中文**

本文介绍 loft 插件与 ConnMan 的接口及安装路径。

`connman-vpnd` 管理 TUN 接口。插件注册 **loft** 类型，启动 `loft-connman`，并通过通知脚本将覆盖网络 IP 地址、DNS 设置和 MTU 返回给 ConnMan。`loft-front` 使用 `-tun NAME -tun-noexec` 连接指定的 TUN 接口，不负责配置地址或路由。

## 组件

| 文件 | 作用 | 安装 |
|------|------|---------|
| `loft-plugin.c` | ConnMan VPN 驱动。类型名 `loft`。 | `%{_libdir}/connman/plugins-vpn/loft.so` |
| `loft-connman.c` | VPN 客户端：启动 loft-front，将 STATUS 字段转换为脚本的环境变量。 | `%{_libexecdir}/harbour-loft/loft-connman`（Aurora：`app.loft.aurora`） |
| `loft-script.c` | D-Bus notify `ss a{ss}`（OpenVPN 约定）。 | `%{_libdir}/connman/scripts/loft-script` |
| `loft.conf` | `[VPNBinary]` User/Group。 | `/etc/connman/vpn-plugin/loft.conf` |
| `../settings/*.qml` | 设置 → 网络，类型 **Loft**。 | `%{_datadir}/sailfish-vpn/loft/` |

插件将 `Host`、`Loft.Token`、`Loft.URL`、`Loft.Type`、`Loft.Path`、`Loft.CDN`、`Loft.User` 和 `Loft.SNI` 传给辅助程序。辅助程序通过 `--config` 接收 `Loft.Config`，但不会读取该文件。

为避免路由环路，ConnMan 将 `Host` 或 `--host` 的值用作 `trusted_ip`。在更改默认路由前，ConnMan 会先设置一条绕过隧道的路由，供客户端访问该地址。

图形界面不会直接打开 `/dev/net/tun`。请使用 Sailfish 或 Aurora SDK（`connman-devel`）编译 `.so`。macOS 上的 Dist 工作流不构建此插件。

方案：[../PLAN.md](../PLAN.md)。集成说明：[../../../docs/sailfish_zh.md](../../../docs/sailfish_zh.md)。
