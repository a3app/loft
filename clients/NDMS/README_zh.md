# loft · KeeneticOS

[English](README.md) · [Русский](README_ru.md) · **中文**

Entware 客户端为每个连接创建独立的 **OpkgTun** 接口。可在 KeeneticOS 中为这些接口设置连接优先级和路由策略。设置页面仅在局域网内提供，使用 Keenetic 管理员会话登录。

协议：[docs/protocol_zh.md](../../docs/protocol_zh.md)。集成说明：[docs/ndms_zh.md](../../docs/ndms_zh.md)。计划：[PLAN.md](PLAN.md)。UX：[design/DESIGN_zh.md](design/DESIGN_zh.md)。原型：[design/index.html](design/index.html)。安装器原型：[design/install.html](design/install.html)。

`loft-ndms` 提供局域网管理页面，并为每个已启用的连接启动一个带 `-session` 参数的子进程。`clients/go/lanui` 中的页面供 MikroTik 使用。

## 范围

| 路由器上 | 角色 |
|---------------|------|
| loft（get / ws / h2 / quic / h3 / l3） | loft 覆盖网络。每个连接一个 OpkgTun。 |
| VLESS、Trojan | 单独的连接，各有自己的 OpkgTun。 |
| SSTP、WireGuard、OpenVPN、IPsec、OpenConnect | 由 KeeneticOS 原生支持。 |

默认路由由 NDM 管理。在执行 `interface OpkgTunN up` 前，客户端通过 `ip route <ipv4>/32 <网关> <ISP>` 将各端点的流量固定到运营商接口。PPP 等直连链路省略网关地址。

## 构建

KeeneticOS **5.0+**（策略里有 OpkgTun）。组件：OPKG 和 TUN/TAP。Entware 在 NAND 或 USB EXT4。

```bash
make -C clients/NDMS test
make -C clients/NDMS ipk       # aarch64：Giga、Peak、Hopper
make -C clients/NDMS ipk-all   # aarch64、armv7 soft-float、mipsel soft-float
make -C clients/NDMS dist      # 三个 ipk 和 .sha256，在 dist/ndms/
```

在路由器上运行 `opkg install ./loft-ndms-<版本>-<架构>.ipk`，请替换为实际下载的文件名。打开 `http://<lan>:8090/`。示例配置 `/opt/etc/loft/client.yaml` 设置了 `keenetic.check_updates: true`，每六小时检查一次更新。省略时，`check_updates` 和各连接的 `enabled` 均默认为 `false`。

`prerm` 仅在卸载软件包时删除 OpkgTun0…OpkgTun15。升级时进程会停止，接口和连接优先级会保留。

Dist 为每种架构发布 `loft-ndms-<version>-{aarch64,armv7,mipsel}.ipk` 和对应的 `.sha256` 校验文件。只有 `a3app/loft` 最新版本同时提供这两个文件时，面板才会安装新版 `.ipk`。

## 布局

```
clients/NDMS/
  cmd/loft-ndms   父进程和 -session 子进程
  web/index.html      软件包内的局域网管理页面
  pack/               S99loft、prerm、postinst、样例、mkipk
  design/             UX 说明和模型
```

## Mac 安装向导

向导使用俄语界面。在仓库根目录运行 `make -C clients/NDMS/macOS`，然后打开 `dist/ndms/wizard/Loft Keenetic.app`。应用使用本地临时签名，内含当前版本的三种架构软件包。Intel Mac 需要 macOS 10.13 或更高版本，搭载 Apple 芯片的 Mac 需要 macOS 11 或更高版本。

请允许应用访问本地网络。向导会在 7 秒内收集名称含 Keenetic、Netcraze、KN- 或 NC- 的 Bonjour 服务公告（HTTP、HTTPS 和 SSH）、UPnP 网关响应和 Mac 的网关地址。每个 IPv4 地址只列出一次。设备名称仅供参考，请核对路由器地址。如果设备未发布服务或网络禁止组播，请选择 **Ввести адрес вручную**（手动输入地址）。

### 通过网页安装

此方式适用于支持 OPKG 且有内置存储的 NDMS 5 设备。请输入路由器的本地 IPv4 地址或域名。对于域名，向导使用 HTTPS 并验证证书。对于未注明协议的私有 IPv4 地址，向导使用 HTTP。核对地址，点击 **Войти и установить**（登录并安装），在同一窗口中以管理员身份登录路由器的网页管理界面。无需另行登录 SSH。

如果 Loft 已能响应请求，向导会提示打开面板。首次安装时，向导会检查处理器和 OPKG 存储分配情况。若尚未选择存储设备，向导会为 MIPSEL 或 ARM64 下载 Entware。ARMv7 需要预先安装 Entware。如果 OPKG 已使用其他存储设备，向导会保留原设置。无法识别平台时，请改用 SSH。

向导通过内置文件管理器传输归档，重新挂载 OPKG 存储设备，并通过网页检查 Loft 版本。此过程会暂时停止 Entware 服务，保留原有的 `client.yaml`。直接解压归档不会在 Entware 软件包数据库中创建安装记录。首次在本地登录新安装的 Entware 时，请更改默认密码。

### 通过 SSH 安装

1. 如果未在 Entware 中更改端口，请保留默认值 222。点击 **Подключиться**（连接）。
2. 如果 Entware 有响应，请在向导中输入 root 密码。首次登录时核对主机密钥指纹。向导会记住该地址对应的设备密钥。
3. 如果无法连接 Entware，请检查端口。输入 Keenetic 管理员账号和密码以配置路由器。仅在可以暂时中断互联网连接时确认安装组件，然后等待路由器重启。首次安装 Entware 时请选择采用 EXT4 格式的 USB 存储设备。如果路由器未报告平台，向导会提示手动选择。请核实后再继续。ARMv7 需要预先安装 Entware。
4. 兼容性检查通过后，点击 **Установить Loft**（安装 Loft）。更新可能会中断现有 Loft 连接。启动后点击 **Настроить Loft**（配置 Loft）。如果出现 Keenetic 登录页，请登录并在同一窗口中点击 **Вернуться в Loft**（返回 Loft）。

管理员密码与 Entware 密码可能不同。应用不会将密码保存到磁盘。要在没有路由器的情况下运行本地测试，请执行 `make -C clients/NDMS/macOS test`。
