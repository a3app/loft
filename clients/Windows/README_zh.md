# Loft · Windows

[English](README.md) · [Русский](README_ru.md) · **中文**

Windows 客户端在系统托盘中运行。x86 和 x86-64 版本支持 Windows 7 SP1 及以上版本，arm64 版本支持 ARM 版 Windows 10 和 11。配置、路由设置和界面文字与 macOS 客户端一致。Windows 版由 Win32 界面、管理 Wintun 的服务和 `loft-core` 会话进程组成。

客户端为远程管理提供稳定的网络连接，不用于绕过网络限制。

## 组件

| 文件 | 运行身份 | 作用 |
|------|----------|------|
| `loft.exe` | 用户 | 托盘、窗口、DPAPI 密钥、启动 `loft-core` |
| `bin/loft-service.exe` | LocalSystem | 每个配置独立的 Wintun 适配器、地址、路由、DNS、WFP 和数据包管道 |
| `bin/loft-core.exe` | 用户 | 通过独立的 Go 进程管理会话 |
| `bin/wintun.dll` | 由服务加载 | Wintun 0.14.1，与 `loft-service.exe` 同目录。仓库中不包含此文件 |

[Go 会话进程](../go/cmd/loft-core/) 在 Windows 下生成 `loft-core.exe`，其他平台生成 `loft-front`。[Windows 服务](service/loft-service.c) 的系统名称仍为 `loft`。

在**设置 → 通用 → 外观**中选择默认的 **Loft** 或**系统**。系统模式使用可调整大小的 Windows 窗口、标准控件和原生托盘菜单。单击托盘图标打开状态面板，右键单击打开系统菜单。窗口和托盘菜单的外观会立即更新。简化界面可单独设置。

在**设置 → 路由 → 隧道服务**中，无需配置文件即可安装服务、迁移旧版便携服务或卸载当前副本的服务。卸载前请先断开连接并关闭断网保护。从设置安装不会启动连接。

SOCKS 无需安装服务即可使用。如果因缺少服务而无法建立 TUN 连接，请在主窗口、系统托盘面板或右键菜单中选择安装服务，然后在 Windows 提示框中确认。安装完成后，如果仍选中原来的 TUN 配置，应用会自动重试。项目不提供 MSI 安装包。服务清单将执行级别设为 `asInvoker`，以便服务控制管理器（SCM）启动服务。如果当前用户没有管理员权限，`--install` 会通过 `runas` 请求提升权限。

## 编译

安装 mingw-w64 后，在 `clients/Windows` 目录中运行以下命令。

```
make -C wintun-check dist/x64/wintun.dll dist/x86/wintun.dll dist/arm64/wintun.dll
make
make test
make core GO_WIN7=/path/to/go-win7/bin/go GOROOT=/path/to/go-win7
```

`make` 会在 `dist/clients/Windows/x86` 和 `dist/clients/Windows/x64` 中生成 `loft.exe`、`bin/loft-service.exe`、`bin/wintun.dll`、`lang/`。如果设置了 `LLVM_MINGW` 或系统中有 `aarch64-w64-mingw32-clang`，还会生成 `arm64` 目录。Git 会忽略 `dist/`。`wintun.dll` 从 `wintun-check/dist` 复制。该测试的 Makefile 下载 `wintun-0.14.1.zip`，并核对 SHA-256 `07c256185d6ee3652e09fa55c0b673e2624b565e02c4b9091c79ca7d2f24ef51`。压缩包中还包含 `wintun/bin/arm64/wintun.dll`。

`make test` 检查解析器并模拟文件替换和服务管理失败。运行 `make release` 后可通过 `python3 tests/check_package.py --setup ../../dist/clients/Windows/github/*.zip` 核对安装包与 ZIP 的内容。

该模块要求 Go 1.26.0 或更高版本。自 Go 1.21 起，官方工具链不再支持为 Windows 7 构建程序。Dist 使用 XTLS/go-win7 的 `patched-1.27.2` 版本。在 Windows 7 SP1 x64 上进行 `wintun-check` 本地测试时使用的是 go1.27.3。请将 `GOROOT` 设为修订版工具链的安装目录，将 `GO_WIN7` 设为其 Go 可执行文件的路径。未设置 `GO_WIN7` 时，`make core` 会跳过构建。

本地构建默认使用 `clients/Windows/VERSION` 中的版本号（1.0.0）。发布时，Dist 以仓库根目录中的 `VERSION` 覆盖 `VER`。

## 发布

`make release` 会生成 GitHub 发布包和 Microsoft Store 打包目录。请先为各目标架构构建 `bin/loft-core.exe`。x86 和 x64 使用支持 Windows 7 的工具链运行 `make core`。启用 ARM64 时，还需使用标准 Go 工具链运行 `make core-arm64`。

### GitHub 发布文件

| 文件 | 用途 |
|------|--------|
| `loft-windows-<版本>-amd64-portable.zip` 和 `loft-windows-<版本>-386-portable.zip` | Windows 7 SP1 及更高版本。解压后运行 `loft-portable/loft.exe`。首次开启隧道时安装服务。 |
| `loft-windows-<版本>-arm64-portable.zip` | Windows 10 和 11 ARM 版。目录同为 `loft-portable/`。 |
| `loft-windows-<版本>-{amd64,386,arm64}.zip` | 自动更新包。为兼容 1.0.50，`loft.exe`、`bin/` 和 `lang/` 位于压缩包根目录。 |
| `loft-windows-<ver>-x64-setup.exe` 和 `loft-windows-<ver>-x86-setup.exe` | 仅适用于 x86 和 x86-64。安装程序会将 Loft 安装到 Program Files，注册 loft 服务，创建开始菜单快捷方式并添加卸载程序。不提供 MSI 安装包。 |

`make portable` 生成 `*-portable.zip` 和 SHA-256 校验和文件。每个包的 `loft-portable/` 目录内包含 `loft.exe`、`bin/` 和 `lang/`。运行 `make github` 可以把更新包和安装程序也加入校验和清单。如果启用了启动时检查更新的选项，客户端会在 `a3app/loft` 的最新发行版中查找适用于本机架构的更新包。对于 `v*` 标签，Dist 工作流会从仓库根目录的 `VERSION` 文件中读取 `VER` 的值，生成 ZIP 压缩包并将其添加到 GitHub 发行版中。打包前，每个选定架构都必须有 `bin/loft-core.exe`。请先使用补丁版 SDK 运行 `make core`，如需 ARM64，请使用标准 SDK 运行 `make core-arm64`。

在“关于”窗口中点击“检查更新”。按钮会显示检查结果，或提示可安装的版本。再次点击即可开始下载。该窗口会显示进度和错误信息，关闭后重新打开仍可查看进度。只有启动时的自动检查会弹出单独的更新提示。关闭自动检查后，仍可手动检查更新。

如果当前副本拥有 Loft 服务，更新将通过该服务完成，无需 UAC 提示。服务在内存中验证 SHA-256 清单的签名和 ZIP 的哈希值，仅接受适用于本机架构的更高版本，并要求安装目录受保护。独立进程替换文件并重启服务，原用户会话中的辅助进程重启客户端。验证失败或服务不可用时，更新终止。没有对应服务的副本仍使用原有的 ZIP 更新流程，只在需要时请求管理员权限。

通过“关于”更新时，Loft 会在重启后重新连接更新前已连接或正在连接的配置，保留每个 TUN 的模式、优先级和 SOCKS 端口分配。如果所有连接均已断开，更新后仍保持断开。普通启动时的自动连接设置保持不变。新旧两个版本都必须支持在内存中传递连接列表。

在用户可写的便携版目录中首次启用隧道时，确认一次 UAC 后，Loft 仅将 `loft-service.exe` 和 `wintun.dll` 安装到 `%ProgramFiles%\Loft Tunnel\bin`。`owner.dat` 记录所属目录。移动或删除便携版目录前，请先断开连接、关闭断网保护，然后在路由设置中选择“卸载隧道服务”。

如果仍在运行 Program Files\Loft\loft-svc.exe，请先断开旧客户端的隧道并解除流量阻止。在便携版的**设置 → 路由 → 更新服务**中确认 UAC 提示。Loft 会检查旧版安装，将服务与 Wintun 迁移到受保护的目录，启动并验证新服务。若失败，将尝试恢复旧服务的路径和状态。旧应用文件保留。其他副本的新版服务不允许接管。新版发现本目录中注册的旧服务时，会提示通过一次 UAC 确认迁移。此后客户端与服务分别验证签名。SYSTEM 只更新受保护的文件，用户进程更新便携版文件。启动失败时，两个进程都会撤销更改。

Dist 在发布标签上用 RSA-3072 和 SHA-256 对完整的校验和文件签名，发布独立签名 `loft-windows-<版本>-update.sig`。服务内置 `res/update-key.pub` 公钥。只有签名任务使用 `windows-release` 环境中的 `WINDOWS_UPDATE_KEY_B64`，其值为 Base64 编码的 PEM 私钥。私钥必须保存在仓库之外。发布前会在 Windows 上测试服务重启和回滚。

如需在本地验证，请把六个 ZIP、两个安装程序、校验和清单和签名放入同一目录，在 `clients/Windows` 下执行以下命令。

```sh
python3 setup/sign_update.py /path/to/release "$(cat ../../VERSION)" --require-all
```

Loft 先在目标磁盘准备文件。替换文件、注册、启动服务或启动客户端失败时，Loft 会尝试恢复原来的文件和设置。如果回滚未完成，错误消息会显示备份路径。卸载只移除清单中的 Loft 文件，保留其他文件、AppData 中的配置和 Wintun 驱动程序。

Microsoft Store 版本支持 Windows 10 1809 及以上版本（x64）的 SOCKS5。Wintun 和 Loft 服务随 GitHub 版本提供。请将 `dist/clients/Windows/store/x64/AppxManifest.xml` 中的 `Publisher` 设为合作伙伴中心证书的主题。在 Windows 上用 `makepri` 在打包目录内生成 `resources.pri`，然后在仓库根目录运行以下命令。

```
makeappx pack /d dist\clients\Windows\store\x64 /p Loft.msix
```

`makeappx pack` 生成未签名的 MSIX。本地安装前需要单独签名。商店版通过 Microsoft Store 更新。

## 运行

Windows 7 需要 KB4474419 和 KB4490628，否则不接受 Wintun 的签名。将整个压缩包解压至同一文件夹，运行 `loft.exe`。三个辅助文件保留在 `bin/` 下。安装程序还会安装用于卸载的 `bin/loft-setup.exe`。

默认界面语言为英语。英语语言包、Windows 专用字符串和托盘图标内置于 `loft.exe`。语言菜单只显示英语和从 `lang/` 成功加载的语言。如果所选语言文件丢失或损坏，界面会切换至英语。首选语言仍会保留，恢复文件后下次启动时生效。

`bin/loft-service.exe`（或 `--install`）注册服务 `loft`（显示名 `Loft`，自动启动，依赖 Tcpip）。`--uninstall` 停止并删除它。`--uninstall-driver` 还会调用 `WintunDeleteDriver`。断开连接时会保留驱动程序。

每次连接隧道时，客户端使用系统 DNS 查询 IPv4，并将相同的地址交给服务和内核。DNS 最多等待 8 秒，Loft 传输方式尝试总计最多 24 秒。接口、IPv4 或网关变化后会重新查询 DNS 并刷新路由。自动重连最多重试 8 次，间隔为 2、4、6 秒，之后为 30 秒。服务器明确拒绝授权时停止重试。

日志记录连接编号、接口、网关、DNS 耗时、IPv4 和 TCP、TLS、QUIC 结果。启用诊断后还会保存到 `%APPDATA%\loft\journal.log`。分享前请检查网络地址和接口名称。

使用内置 DNS 时，`event=primary-failed` 表示向 Cloudflare（`1.1.1.1`）发送的查询失败。接下来的 30 秒内，Loft 优先尝试 Google（`8.8.8.8`）。备用服务器首次成功响应时，日志记录 `event=backup-active`。Cloudflare 恢复正常响应时，日志记录 `event=primary-restored`。这些记录不包含查询的域名。手动指定的 DNS 服务器不会被替换。

服务最多等待 5 秒，直到 Wintun 接口已连接且 Windows 允许使用分配的 IPv4 地址作为源地址。随后服务检查 Windows 是否为每个隧道 DNS 服务器选择了 Wintun，所有服务器共用 1.5 秒的等待时间。发现地址冲突时立即结束等待。检查失败时，服务会尝试恢复原来的配置。

日志中的 `wait=900+50ms` 表示等待地址就绪用了 900 毫秒，检查 DNS 路由用了 50 毫秒。在 `%ProgramData%\loft\svc.log` 中，`dad` 显示重复地址检测的初始和最终状态，`address` 和 `routes` 显示耗时（毫秒）和检查次数。出现 `stage=dns-route` 错误时，请比较隧道接口索引 `tun` 和选中的接口索引 `via`。`via=0` 表示 Windows 未返回路由。即使关闭客户端诊断，服务日志仍可能包含内部地址。

通过注册表配置 DNS 时，服务会记录 Wintun 适配器的 GUID 和两个返回码。`notify` 表示通知 Windows 的结果，`flush` 表示清空 DNS 缓存的结果。零表示成功。请查看 `dns registry set` 和 `dns registry restore` 记录，确认应用和恢复设置的适配器。

双击 `loft.exe`。再次启动时，命令行参数会传给正在运行的实例（`Local\LoftClient`）。

Loft 在 `%APPDATA%\loft` 中保存配置、受 DPAPI 保护的密钥、偏好设置、路由和日志。每个配置还有一个独立的实例文件，客户端通过 `-instance-file` 参数将其路径传给 `loft-core`。YAML 配置文件不含密钥。导出的 `.loft` 文件包含密钥，因此导出前会要求确认。

### 导入配置

便携版和安装版共用当前用户的 `%APPDATA%\loft`。导入前检查服务器和监听设置。Loft 会选中第一个新增或替换的配置，但不会自动连接。配置和密钥完全相同时可直接选中已有配置，无需重复添加。

遇到同名配置时，可以替换已有配置和密钥、另存为带编号的副本或取消整个导入。在编辑器中将密钥留空会保留原密钥。替换正在使用的配置或输入新密钥时，Loft 会询问是否重新连接。若选择稍后连接，当前连接会继续使用旧设置，直到下次连接。

“已连接”标识当前连接，“已选”标识下次连接使用的配置。在系统模式下，选中配置后点击列表下方的“连接”。在 Loft 模式下，点击对应行的“连接”。通过文件或链接启动时跳过自动连接。格式错误将取消整个批次。SOCKS 仅允许本地回环地址。

加载旧版配置时，Loft 将地址中的凭据移至 DPAPI。如果密钥冲突或不可读取，将保留原文件并在日志中提示。导出的文件包含明文密钥。重新导入前请检查凭据。

当前选择保存在 prefs.yaml。批量写入中断后，重启时会回滚或完成清理。删除配置同时删除密钥和会话文件。

### 托盘图标和配置管理

单击托盘图标打开状态面板，双击打开主窗口，右键单击打开菜单。在系统外观下，配置和语言使用 Windows 标准子菜单。在 Loft 外观下，语言列表会在原菜单中展开。选择“← 返回”、按向左键或 Esc 可返回上一级。在顶层按 Esc 会关闭菜单。勾选标记单独占一列，因此切换分流时文字不会移动。设置页也有独立的语言选择器。

使用 Tab 或方向键切换控件，按 Enter 或空格键触发按钮，用滚轮或 Page Up 和 Page Down 滚动页面。焦点位于文本框时，方向键用于移动光标。

选择配置不会改变当前连接。在系统外观下，选中一行后，使用列表下方的“连接”“断开”或“编辑”按钮。Loft 外观将这些按钮放在每一行内。状态面板的主按钮控制所显示的会话，主隧道优先。当多个会话已连接或正在连接时，面板会显示“全部断开”。重命名配置不会改变文件名、密钥或实例 ID。

在 Windows 7 和其他没有主题偏好设置的任务栏上，托盘图标使用铜色轮廓。图标内的小窗在未连接时为深色，连接后为黄色，出现错误或启用断网保护时为红色。连接过程中图标会闪烁。资源管理器重新创建任务栏后，Loft 会重新注册图标。

### 桌面界面测试

运行 `make test` 执行跨平台检查。运行 `make test-tray` 构建测试程序，然后在 Windows 上运行 `dist/clients/Windows/obj/x64/test-tray.exe`，检查窗口、图标、滚动和配置管理。测试使用临时配置目录，模拟发布服务器的响应和通知区域，还会检查“关于”窗口。如果资源管理器正在运行，测试也会检查实际的托盘。将语言包放在 `lang/` 下并使用 `--appearance` 再次运行该程序，即可在 96、120、144 和 192 DPI 下测试两种外观。Windows 服务更新工作流在 Windows 上执行这两项检查。

手动测试时，保持 Loft 在托盘中运行并重启资源管理器。检查图标是否恢复，单击和双击是否正常。在 Windows 7 上，请分别在浅色和深色背景下检查经典图标。如果有多个缩放比例不同的显示器，请将窗口移到每个显示器上，分别打开语言和配置列表。

## 隧道管理

请一起更新 `loft.exe`、`bin/loft-core.exe` 和已安装的服务。多隧道需要控制协议 v3。服务也允许使用 v2 协议的客户端建立单个隧道。SOCKS 可以独立运行。

自动选择网络接口时，`loft-core` 优先使用经物理接口且 Windows 跃点数最低的可用 IPv4 默认路由。找不到这样的路由时，进程会遍历活动适配器。日志的 `if` 行显示所选接口和源地址。

开启多连接后，同一个客户端进程最多可同时运行八个会话，包括多个 TUN。首次使用某个配置连接 TUN 时，服务根据 Windows 账户和固定配置 ID 创建独立的 Wintun 适配器。重命名配置时保留适配器。仅使用 SOCKS 时无需适配器。

断开时，服务移除地址和路由，恢复 DNS，并保留空闲适配器供下次连接使用。删除配置或停止服务时会移除适配器。服务最多保留 32 个适配器，达到上限时会释放最久未使用的空闲适配器。Windows 7 在服务或系统重启后仍可能将其识别为新网络。

星号标记主隧道。优先级取决于连接顺序。主隧道负责共享分流规则和可选的 IPv4 默认路由。启用故障转移时，下一个活动隧道将接管这些规则，无需重启内核。关闭故障转移时，其他隧道保留各自的网络和 DNS。首选配置恢复连接后，服务会重新计算路由。

每个配置使用本节点的路由。前缀越长，优先级越高。相同的网络前缀或 DNS 地址由先连接的配置使用，断开后可移交给其他配置。服务拒绝重复的本地 IPv4 地址以及与隧道 /32 主机路由冲突的服务器地址。多个配置共用的服务器直连路由会保留到最后一个相关配置断开。

服务日志记录适配器创建和复用时的实际 GUID、主隧道标志和被其他配置占用的路由数量。服务确认数据包管道和网络设置后，客户端才会显示已连接。

断网保护从开始连接时生效。断开后，服务阻止除回环以外的 IPv4 和 IPv6 出站流量。连接期间还允许访问已配置的 DNS 服务器的 53 端口和节点的 IPv4 地址。全隧道允许所有活动的 Loft 适配器、服务器地址和明确指定的直连路由。分流时若未设置默认路由，连接期间其他流量可直接访问网络。重置路由会关闭保护并移除过滤器。服务停止时临时过滤器失效，包括更新和重启期间。

## 分流与 DNS

| 默认路由 | 分区规则 | 通过 Loft 的流量 |
| --- | --- | --- |
| 开启 | 关闭 | 全部 IPv4 流量 |
| 开启 | 开启 | 除直连例外以外的 IPv4 流量 |
| 关闭 | 开启 | Loft 网络、节点下发的路由、隧道 DNS 及设为“经 Loft”的分区 |
| 关闭 | 关闭 | Loft 网络、节点下发的路由及隧道 DNS |

服务器端点始终通过隧道外的路由访问。Loft 使用节点提供的子网掩码。如果旧节点未提供掩码，客户端会添加已知成员地址、网关和节点发布的路由。要访问整个网络，请将准确的子网前缀添加到“经 Loft”分区，或更新节点。

`routes.txt` 中的一个服务可包含多行 `cidr`，编辑器会分别显示各个网段。前缀相同时，手动规则优先于导入规则，节点网络、网关和选定的 DNS 地址优先于对应的分区规则。删除导入项后，所在分区会保留一条 `ignore` 排除项。连接期间的修改由服务确认后保存，写入失败时客户端会重新应用之前保存的设置。最多支持 16 个分区和 256 条记录。客户端不会覆盖格式错误或超出限制的文件。修复后请重启客户端。

每个配置可以单独选择 DNS 模式，下次连接 TUN 时生效。

- **系统 DNS** 保留 Windows 设置（`dns_system: false`）。
- **服务器 DNS** 使用节点提供的地址。如果节点未提供 DNS，则保留 Windows 设置。
- **自定义** 使用以逗号分隔的 IPv4 地址，也适用于普通 Loft 连接。

服务为每个选定的 DNS 服务器添加 /32 路由，并检查 Windows 是否选择了 Wintun。混合地址列表只使用 IPv4 地址。列表中只有 IPv6 地址时，日志会显示错误原因。全隧道模式启用隧道 DNS 后，WFP 只允许通过隧道和回环接口访问端口 53。使用加密 DNS 的应用仍可以自行选择解析服务器。分区规则匹配 IP 网段，Loft 不会根据域名后缀选择 DNS 服务器。

服务会监控路由和接口的变化，并每隔 15 秒复查一次。如果无法接收通知，则每隔 3 秒复查一次。启用诊断后，日志会记录规则来源、网络和 DNS 设置、接口、网关，以及应用、修复和回滚操作的结果。分享日志前，请检查其中是否包含内部地址。

## 限制

- 在构建机上运行了 `make test`，并用 MinGW 验证了 x86 和 x64 版 `loft.exe` 和 `loft-service.exe` 的链接过程。图形界面未在该机器上测试。
- Wintun 0.14.1 只在 Windows 7 SP1 x64 上做过实机验证。x86 已编译，未在实机上运行。
- 隧道和服务器端点使用 IPv4。即使关闭断网保护，全隧道模式下 WFP 仍会限制外部 IPv6 流量。仅启用分流且关闭默认路由时，IPv6 允许直连。
- `%ProgramData%\loft\svc.log` 达到 1 MB 后停止写入。服务崩溃后不会自行重启。
- TUN 模式显示 Windows 到检测网站的出口 IP，SOCKS 模式显示代理出口。Windows 7 需要兼容的 TLS 配置才能使用 HTTPS。
- “关于”窗口里的 loft 用 Segoe UI 绘制。品牌 SVG 目前仍是文本元素，v1 不描轮廓。

设计依据见 [`design/DESIGN_zh.md`](design/DESIGN_zh.md) §10。
