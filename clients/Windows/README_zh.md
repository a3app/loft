# Loft · Windows

[English](README.md) · [Русский](README_ru.md) · **中文**

托盘客户端。x86 和 x86-64：Windows 7 SP1 及更高。arm64：Windows 10 on ARM / Windows 11 ARM。窗口是次要的。产品、配置、路由和文案与 macOS 客户端一致。本目录是 Windows 部分：Win32 外壳、持有 Wintun 的服务，以及已有的 `loft-core` 会话。

面向运营方的 overlay，用来维持稳定的管理通道。不是绕过封锁的产品。

## 组成

| 文件 | 运行身份 | 作用 |
|------|----------|------|
| `loft.exe` | 用户 | 托盘、窗口、DPAPI 密钥、启动 `loft-core` |
| `bin/loft-service.exe` | LocalSystem | 每个配置独立的 Wintun 适配器、地址、路由、DNS、WFP 和数据包管道 |
| `bin/loft-core.exe` | 用户 | 会话。独立的 Go 程序，不链进外壳 |
| `bin/wintun.dll` | 由服务加载 | Wintun 0.14.1，与 `loft-service.exe` 同目录。不进 git |

[Go 会话进程](../go/cmd/loft-core/) 在 Windows 下生成 `loft-core.exe`，其他平台生成 `loft-front`。[Windows 服务](service/loft-service.c) 的系统名称仍为 `loft`。

在**设置 → 通用 → 外观**中选择默认的 **Loft** 或**系统**。系统模式使用可调整大小的 Windows 窗口、标准控件和原生托盘菜单。单击托盘图标打开状态面板，右键单击打开系统菜单。窗口和托盘菜单的外观会立即更新。简化界面可单独设置。

在**设置 → 路由 → 隧道服务**中，无需配置文件即可安装服务、迁移旧版便携服务或卸载当前副本的服务。卸载前请先断开连接并关闭断网保护。从设置安装不会启动连接。

没有服务时 SOCKS 仍可用。第一次打开隧道时会提议安装服务。没有 MSI。服务清单是 `asInvoker`，这样 SCM 可以启动它。调用者不是管理员时，`--install` 通过 `runas` 提权。

## 编译

在 `clients/Windows` 下，需要 mingw-w64：

```
make -C wintun-check dist/x64/wintun.dll dist/x86/wintun.dll dist/arm64/wintun.dll
make
make test
make core GO_WIN7=/path/to/go-win7/bin/go GOROOT=/path/to/go-win7
```

`make` 写入 `dist/clients/Windows/x86` 和 `dist/clients/Windows/x64`：`loft.exe`、`bin/loft-service.exe`、`bin/wintun.dll`、`lang/`。有 `LLVM_MINGW` 或 `aarch64-w64-mingw32-clang` 时还会写 `arm64`。`dist/` 被 gitignore。`wintun.dll` 从 `wintun-check/dist` 复制。该测试的 Makefile 下载 `wintun-0.14.1.zip`，并核对 SHA-256 `07c256185d6ee3652e09fa55c0b673e2624b565e02c4b9091c79ca7d2f24ef51`。zip 里还有 `wintun/bin/arm64/wintun.dll`。

`make test` 检查解析器并模拟文件替换和服务管理失败。运行 `make release` 后可通过 `python3 tests/check_package.py --setup ../../dist/clients/Windows/github/*.zip` 核对安装包与 ZIP 的内容。

未设置 `GO_WIN7` 时 `make core` 什么也不做。模块是 Go 1.26。官方 Go 1.21 及更新版本不能以 Windows 7 为目标。使用已在 Windows 7 SP1 x64 上通过 `wintun-check` 验证的补丁工具链（go1.27.3）。`GOROOT` 指向那棵树。

客户端版本是 `clients/Windows/VERSION`（1.0.0）。不是仓库根目录的 `VERSION`。

## 发布

`make release` 产出两个渠道。

### GitHub 发布文件

| 文件 | 是什么 |
|------|--------|
| `loft-windows-<版本>-amd64-portable.zip` 和 `loft-windows-<版本>-386-portable.zip` | Windows 7 SP1 及更高版本。解压后运行 `loft-portable/loft.exe`。首次开启隧道时安装服务。 |
| `loft-windows-<版本>-arm64-portable.zip` | Windows 10 和 11 ARM 版。目录同为 `loft-portable/`。 |
| `loft-windows-<版本>-{amd64,386,arm64}.zip` | 自动更新包。为兼容 1.0.50，`loft.exe`、`bin/` 和 `lang/` 位于压缩包根目录。 |
| `loft-windows-<ver>-x64-setup.exe` 和 `loft-windows-<ver>-x86-setup.exe` | 安装程序。Program Files、loft 服务、开始菜单、卸载。没有 MSI。仅 x86-64 和 x86。 |

`make portable` 生成 `*-portable.zip` 和 SHA-256 校验和文件。每个包的 `loft-portable/` 目录内包含 `loft.exe`、`bin/` 和 `lang/`。运行 `make github` 可以把更新包和安装程序也加入校验和清单。客户端启动时检查 `a3app/loft` 最新发布中适合本机架构的更新包。`v*` 标签上的 Dist 用仓库 `VERSION` 作为 `VER` 编译 zip，并挂到 Release。打包前，每个选定架构都必须有 `bin/loft-core.exe`。请先使用补丁版 SDK 运行 `make core`，如需 ARM64，请使用标准 SDK 运行 `make core-arm64`。

如果当前副本拥有 Loft 服务，更新将通过该服务完成，无需 UAC 提示。服务在内存中验证 SHA-256 清单的签名和 ZIP 的哈希值，仅接受适用于本机架构的更高版本，并要求安装目录受保护。独立进程替换文件并重启服务，原用户会话中的辅助进程重启客户端。验证失败或服务不可用时，更新终止。没有对应服务的副本仍使用原有的 ZIP 更新流程，只在需要时请求管理员权限。

通过“关于”更新时，Loft 会在重启后重新连接更新前已连接或正在连接的配置，保留每个 TUN 的模式、优先级和 SOCKS 端口分配。如果所有连接均已断开，更新后仍保持断开。普通启动时的自动连接设置保持不变。新旧两个版本都必须支持在内存中传递连接列表。

在用户可写的便携版目录中首次启用隧道时，确认一次 UAC 后，Loft 仅将服务和 Wintun 安装到 `%ProgramFiles%\Loft Tunnel\bin`。`owner.dat` 记录所属目录。移动或删除便携版目录前，请先断开连接、关闭断网保护，然后在路由设置中选择“卸载隧道服务”。

如果仍在运行 Program Files\Loft\loft-svc.exe，请先断开旧客户端的隧道并解除流量阻止。在便携版的**设置 → 路由 → 更新服务**中确认 UAC 提示。Loft 会检查旧版安装，将服务与 Wintun 迁移到受保护的目录，启动并验证新服务。若失败，将尝试恢复旧服务的路径和状态。旧应用文件保留。其他副本的新版服务不允许接管。新版发现本目录中注册的旧服务时，会提示通过一次 UAC 确认迁移。此后客户端与服务分别验证签名。SYSTEM 只更新受保护的文件，用户进程更新便携版文件。启动失败时双方回滚。

Dist 在发布标签上用 RSA-3072 和 SHA-256 对完整的校验和文件签名，发布独立签名 `loft-windows-<版本>-update.sig`。服务内置 `res/update-key.pub` 公钥。只有签名任务使用 `windows-release` 环境中的 `WINDOWS_UPDATE_KEY_B64`，其值为 Base64 编码的 PEM 私钥。私钥必须保存在仓库之外。发布前会在 Windows 上测试服务重启和回滚。

如需在本地验证，请把六个 ZIP、两个安装程序、校验和清单和签名放入同一目录，在 `clients/Windows` 下执行以下命令。

```sh
python3 setup/sign_update.py /path/to/release "$(cat ../../VERSION)" --require-all
```

Loft 先在目标磁盘准备文件。替换文件、注册、启动服务或启动客户端失败时，Loft 会尝试恢复原来的文件和设置。如果回滚未完成，错误消息会显示备份路径。卸载只移除清单中的 Loft 文件，保留其他文件、AppData 中的配置和 Wintun 驱动程序。

Microsoft Store，Windows 10 版本 1809 及更高，仅 x64：`dist/clients/Windows/store/x64`。没有 Wintun，也没有服务。SOCKS 可用。隧道留在 GitHub 版本里。这里写出布局和 `AppxManifest.xml`。打包和签名在 Windows 上：

```
makeappx pack /d dist\clients\Windows\store\x64 /p Loft.msix
```

打包前把 `Publisher="CN=a3app"` 换成 Partner Center 证书的 subject。Store 更新取代 GitHub 更新检查。

## 运行

Windows 7 需要 KB4474419 和 KB4490628，否则不接受 Wintun 的签名。将整个压缩包解压至同一文件夹，运行 `loft.exe`。三个辅助文件保留在 `bin/` 下。安装程序还会将卸载程序 `loft-setup.exe` 放入该目录。

默认界面语言为英语。英语语言包、Windows 专用字符串和托盘图标内置于 `loft.exe`。语言菜单只显示英语和从 `lang/` 成功加载的语言。如果所选语言文件丢失或损坏，界面会切换至英语。首选语言仍会保留，恢复文件后下次启动时生效。

`bin/loft-service.exe`（或 `--install`）注册服务 `loft`（显示名 `Loft`，自动启动，依赖 Tcpip）。`--uninstall` 停止并删除它。`--uninstall-driver` 还会调用 `WintunDeleteDriver`。普通断开不卸载驱动。

每次连接隧道时，客户端使用系统 DNS 查询 IPv4，并将相同的地址交给服务和内核。DNS 最多等待 8 秒，Loft 传输方式尝试总计最多 24 秒。接口、IPv4 或网关变化后会重新查询 DNS 并刷新路由。自动重连最多重试 8 次，间隔为 2、4、6 秒，之后为 30 秒。服务器明确拒绝授权时停止重试。

日志记录连接编号、接口、网关、DNS 耗时、IPv4 和 TCP、TLS、QUIC 结果。启用诊断后还会保存到 `%APPDATA%\loft\journal.log`。分享前请检查网络地址和接口名称。

使用内置 DNS 时，`event=primary-failed` 表示向 Cloudflare（`1.1.1.1`）发送的查询失败。接下来的 30 秒内，Loft 优先尝试 Google（`8.8.8.8`）。备用服务器首次成功响应时，日志记录 `event=backup-active`。Cloudflare 恢复正常响应时，日志记录 `event=primary-restored`。这些记录不包含查询的域名。手动指定的 DNS 服务器不会被替换。

服务最多等待 5 秒，直到 Wintun 接口已连接且 Windows 允许使用分配的 IPv4 地址作为源地址。随后服务检查 Windows 是否为每个隧道 DNS 服务器选择了 Wintun，所有服务器共用 1.5 秒的等待时间。发现地址冲突时立即结束等待。检查失败时，服务会尝试恢复原来的配置。

日志中的 `wait=900+50ms` 表示等待地址就绪用了 900 毫秒，检查 DNS 路由用了 50 毫秒。在 `%ProgramData%\loft\svc.log` 中，`dad` 显示重复地址检测的初始和最终状态，`address` 和 `routes` 显示耗时（毫秒）和检查次数。出现 `stage=dns-route` 错误时，请比较隧道接口索引 `tun` 和选中的接口索引 `via`。`via=0` 表示 Windows 未返回路由。即使关闭客户端诊断，服务日志仍可能包含内部地址。

通过注册表配置 DNS 时，服务会记录 Wintun 适配器的 GUID 和两个返回码。`notify` 表示通知 Windows 的结果，`flush` 表示清空 DNS 缓存的结果。零表示成功。请查看 `dns registry set` 和 `dns registry restore` 记录，确认应用和恢复设置的适配器。

双击 `loft.exe`。第二次启动把命令行交给已经在运行的实例（`Local\LoftClient`）。

用户文件在 `%APPDATA%\loft`：配置、DPAPI 密钥、首选项、路由、日志，以及按配置分开的实例文件（`loft-core` 的 `-instance-file`）。配置 YAML 不含密钥。导出为 `.loft` 会带上密钥，并先询问。

### 导入配置

便携版和安装版共用当前用户的 %APPDATA%\loft。导入前检查服务器和监听设置。在系统模式下，选中配置后点击列表下方的“连接”。在 Loft 模式下，点击对应行的“连接”。通过文件或链接启动时跳过自动连接并保留原来的选择。完全相同的配置会跳过。格式错误将取消整个批次。SOCKS 仅允许本地回环地址。

加载旧版配置时，Loft 将地址中的凭据移至 DPAPI。如果密钥冲突或不可读取，将保留原文件并在日志中提示。导出的文件包含明文密钥。当前选择保存在 prefs.yaml。批量写入中断后，重启时会回滚或完成清理。删除配置同时删除密钥和会话文件。

## 隧道管理

请一起更新 `loft.exe`、`bin/loft-core.exe` 和已安装的服务。多隧道需要第三版控制协议。服务仍支持第二版客户端使用单个隧道。SOCKS 可以独立运行。

开启多连接后，同一个客户端进程最多可同时运行八个会话，包括多个 TUN。首次使用某个配置连接 TUN 时，服务根据 Windows 账户和固定配置 ID 创建独立的 Wintun 适配器。重命名配置时保留适配器。仅使用 SOCKS 时无需适配器。

断开时，服务移除地址和路由，恢复 DNS，并保留空闲适配器供下次连接使用。删除配置或停止服务时会移除适配器。服务最多保留 32 个适配器，达到上限时会释放最久未使用的空闲适配器。Windows 7 在服务或系统重启后仍可能将其识别为新网络。

星号标记主隧道。优先级取决于连接顺序。主隧道负责共享分流规则和可选的 IPv4 默认路由。启用故障转移时，下一个活动隧道将接管这些规则，无需重启内核。关闭故障转移时，其他隧道保留各自的网络和 DNS。首选配置恢复连接后，服务会重新计算路由。

每个配置使用本节点的路由。前缀越长，优先级越高。相同的网络前缀或 DNS 地址由先连接的配置使用，断开后可移交给其他配置。服务拒绝重复的本地 IPv4 地址以及与隧道主机路由冲突的服务器地址。多个配置共用的服务器直连路由会保留到最后一个相关配置断开。

服务日志记录适配器创建和复用时的实际 GUID、主隧道标志和被其他配置占用的路由数量。服务确认数据包管道和网络设置后，客户端才会显示已连接。

断网保护从开始连接时生效。断开后，服务阻止除回环以外的 IPv4 和 IPv6 出站流量。连接期间还允许访问已配置的 DNS 服务器的 53 端口和节点的 IPv4 地址。全隧道允许所有活动的 Loft 适配器、服务器地址和明确指定的直连路由。分流时若未设置默认路由，连接期间其他流量可直接访问网络。重置路由会关闭保护并移除过滤器。服务停止时临时过滤器失效，包括更新和重启期间。

## 分流与 DNS

启用默认路由后，IPv4 通过 Loft，分流规则可以指定直连例外。关闭默认路由后，仅覆盖网络、节点下发的路由、隧道 DNS 和选中的网络经过 Loft。旧节点若未发送掩码，客户端使用网关和已知成员地址。必要时可手动添加准确的子网。

每个服务可包含多个网段。相同前缀的手动规则优先于导入规则。删除导入项会保留分区排除项。连接期间的修改由服务确认后保存，保存失败会回滚。最多支持 16 个分区和 256 条记录。

每个配置可选择系统 DNS、服务器 DNS 或自定义 IPv4 地址，重新连接后生效。混合地址列表使用 IPv4。服务检查 DNS 路由是否经过 Wintun。启用隧道 DNS 的全隧道模式只允许通过隧道和回环访问端口 53。分流基于网段，不支持按域名选择 DNS。诊断日志包含路由来源、DNS、接口、网关、修复和回滚信息。分享前请检查内部地址。

## 限制

- 这台编译机没有运行界面。这里核对的是 `make test`，以及 x86 和 x64 的 mingw 链接（`loft.exe` 和 `loft-service.exe`）。
- Wintun 0.14.1 只在 Windows 7 SP1 x64 上做过实机验证。x86 已编译，未在实机上运行。
- 隧道和服务器端点使用 IPv4。全隧道期间限制外部 IPv6，分流且关闭默认路由时允许 IPv6 直连。
- `%ProgramData%\loft\svc.log` 到 1 MB 停止。服务崩溃后不会自行重启。
- TUN 模式显示 Windows 到检测网站的出口 IP，SOCKS 模式显示代理出口。Windows 7 需要兼容的 TLS 配置才能使用 HTTPS。
- “关于”窗口里的 loft 用 Segoe UI 绘制。品牌 SVG 目前仍是文本元素，v1 不描轮廓。

决定记录在 [`design/DESIGN_zh.md`](design/DESIGN_zh.md) §10。
