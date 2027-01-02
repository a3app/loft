# Loft · Windows 客户端

[English](DESIGN.md) · [Русский](DESIGN_ru.md) · **中文**

客户端在 Windows 通知区域运行，常用操作可通过托盘菜单完成。标志、配色和字体：[`brand/`](../../../docs/brand/)。交互原型：[`index.html`](index.html)。协议：[docs/protocol_zh.md](../../../docs/protocol_zh.md)。

Windows 客户端沿用 [macOS 客户端设计](../../macOS/design/DESIGN_zh.md)中的应用功能（§1）、协议支持（§2）、配置（§3）、路由与 TUN（§4）、分流（§5）、首次启动（§8）、主窗口（§9）和界面文案（§10）。以下各节介绍 Windows 版特有的设计。

---

## 1. 平台

x86 和 x64 最低版本为 **Windows 7 SP1**。arm64 为 **Windows 10 on ARM / Windows 11 ARM**。默认 Loft 外观使用 Ink `#1A1714` 背景、灯光色和圆角控件。系统模式使用 Windows 标准控件和菜单。

界面字体为 **Segoe UI**（Windows Vista 起自带），不内置 Avenir Next。字重沿用品牌：标题 Semibold 600，按钮和标签 500，正文 Regular 400。在“关于”窗口中，两种外观都在 “Made with love” 与 “by A³” 之间显示与 macOS 相同的 7 × 6 金色像素爱心。系统外观使用 Windows 标准文本控件，透明背景的 Loft 标志会根据窗口背景调整颜色。等宽字体为 Consolas。

两种外观都使用 Win32，Loft 模式下由应用自行绘制控件。x86 和 x64 版本使用 mingw-w64 构建，arm64 版本使用 llvm-mingw。

---

## 2. 托盘

图标为 [`docs/brand/svg/loft-tray.svg`](../../../docs/brand/svg/loft-tray.svg)：主体为 Snow `#F3EDE4`，窗口为灯光色（品牌规则 4）；浅色任务栏上主体为墨色（`loft-tray-light*`）。位图位于 [`docs/brand/tray/`](../../../docs/brand/tray/)：16 / 20 / 24 / 32 px，对应 100 / 125 / 150 / 200 % 缩放。请使用对应尺寸的图标，避免直接缩小 1024 像素的原图（规则 2）。

| 状态 | 主体 | 窗口 |
|------|------|------|
| 未连接 | Snow | Snow（`loft-tray-off`） |
| 正在连接 | Snow | 灯光色，闪烁 |
| 已连接 | Snow | 灯光色 `#E8B84A`（`loft-tray`） |
| 出错或流量受限 | Snow | 红色 `#E24B4B`（`loft-tray-err`） |

多连接模式沿用 macOS 的规则（§7）。有会话连接成功时，图标中的窗口显示为黄色。任一会话出错时，窗口变为红色。

鼠标：

| 操作 | 打开 |
|------|------|
| 左键单击 | 托盘面板（§3） |
| 右键单击 | 托盘菜单（§4） |
| 双击 | 打开 Loft（状态窗口） |

悬停提示：`Loft — 已连接：办公室` / `Loft — 没有活动连接`。

---

## 3. 托盘面板

面板的操作与 macOS 弹出窗口相同（§7.1）。标题下方提供“连接”“断开”和“重试”操作。启用断网保护时，还会显示“重置路由”。下方列出连接、外部 IP、覆盖网络地址、路由和 SOCKS5 信息。多连接模式下，每个会话都可以单独展开。底部提供“打开 Loft”“设置”和“退出”。

不同之处：

- 面板贴在任务栏一侧的屏幕边缘，靠近通知区域。任务栏在顶部或侧边时，面板在该边打开。
- 没有箭头。
- 纯色底 `#201c19`，无模糊。
- 失去焦点或按 Esc 时关闭。
- “连接 ›”在面板左侧打开配置列表（macOS 为 `NSMenu`）。

托盘面板宽 340 个逻辑像素，高度随内容变化。

---

## 4. 托盘菜单

Windows 没有应用菜单栏。macOS 的 **Loft**、**连接** 和 **工具** 菜单合并到图标的右键菜单：

```
断开 · 办公室                 （未连接时为“连接”）
连接                     ›    配置：当前项打勾，右侧显示状态
───
打开 Loft
设置
✓ 分流                        与设置中的开关相同
路由
日志
───
语言 (Language)          ›    本地语言名称，当前项打勾
关于 Loft
───
退出 Loft
```

图标与 macOS 菜单相同（窗口、齿轮、分支、文档、地球）。macOS 的 **编辑** 菜单未移入：编辑从连接列表打开。

---

## 5. 窗口

在 Loft 模式下，应用自行绘制边框和标题栏。标题栏高 32 px：16 px 托盘标志、`Loft`，右侧为 **最小化** 和 **关闭** 按钮，各 46 px。没有最大化：窗口尺寸固定（macOS §11）。关闭按钮悬停时为红色 `#C42B1C`。圆角 8 px，阴影由应用绘制。

关闭窗口后，Loft 仍在系统托盘中运行。要退出应用，请在托盘菜单或面板中选择“退出”。

窗口尺寸同 macOS §11，另加 32 px 标题栏。

在 96 DPI 下，**日志**窗口大小为 640 × 512，最大不超过桌面工作区。长消息和网址会自动换行。Loft 外观使用可拖动的细滑块，系统外观使用标准垂直滚动条。**复制**和**导出**保留最近 400 条记录，不包含显示时自动添加的换行。导出文件采用 UTF-8 编码。**清除**会清空内存中的日志。**关闭**遵循任务栏偏好设置。

---

## 6. 设置

在**设置 → 通用 → 外观**中选择默认的 **Loft** 或**系统**。系统模式使用可调整大小的 Windows 窗口、标准控件和原生托盘菜单。单击托盘图标打开状态面板，右键单击打开系统菜单。窗口和托盘菜单的外观会立即更新。简化界面可单独设置。

两种外观共用命令，切换时保留原有输入框。系统模式使用 Common Controls v6、系统字体和 Tab 导航。托盘菜单通过 `TrackPopupMenuEx` 显示带语言和配置子菜单的 `HMENU`。选择保存在 `prefs.yaml` 的 `native_ui` 字段。在 96 DPI 下，Loft 开关为 36 × 22 像素，每行至少高 56 像素，文字换行时自动增高。动画时长为 180 毫秒。使用远程桌面或关闭 Windows 动画时不播放动画。

在系统模式下，设置窗口按三个选项卡中最高的页面确定高度，切换选项卡时窗口大小保持不变。屏幕较小时，先缩小间距，再将说明改为悬停提示。如果空间仍然不足，只有页面内容会滚动。“重置”、“日志”和“关于”按钮始终位于选项卡边框下方。

“通用”选项卡包含平台相关设置。

| macOS | Windows | 说明 |
|-------|---------|------|
| 登录时打开（Login item） | **随 Windows 启动** | 在托盘中，不打开窗口 |
| 显示 Dock 图标：始终 / 窗口打开时 / 从不 | **任务栏按钮**：始终 / 窗口打开时 / 从不 | 托盘图标始终保留 |

“扩展日志”记录 loft 服务的日志行，而非 `loft-priv`。

“通用”标签页末尾有两项 macOS 没有的条目：

| 条目 | 说明 | 默认 |
|------|------|------|
| **打开 .loft 文件** | 双击即用 Loft 打开 | 开 |
| **打开 loft:// 链接** | 浏览器中的链接用 Loft 打开 | 开 |

打开文件或链接时，会显示与连接列表中“导入”命令相同的对话框。两个开关分别控制文件和链接的关联。恢复默认设置会同时启用这两项。

安装程序**默认勾选**“用 Loft 打开 .loft 和 loft://”。取消勾选后，设置中的两项关联都会关闭。

---

## 7. 导入、导出、更新

- 导入和导出使用 Windows 标准的“打开” / “另存为”对话框。样稿中的拖放区表示可以把文件拖到窗口上。
- 更新窗口为“下载并替换这个副本”。与 macOS 版一样，客户端会检查 GitHub 上的最新发行版，并下载 `loft-windows-<版本>-amd64.zip`（或旧名 `loft-<版本>-windows-x86-64.zip` / `windows-x64`）、`loft-windows-<版本>-386.zip` 或 `loft-windows-<版本>-arm64.zip`。如果当前副本拥有 Loft 服务，更新将通过该服务完成，无需 UAC 提示。服务在内存中验证 SHA-256 清单的签名和 ZIP 的哈希值，仅接受适用于本机架构的更高版本，并要求安装目录受保护。独立进程替换文件并重启服务，原用户会话中的辅助进程重启客户端。验证失败或服务不可用时，更新终止。没有对应服务的副本仍使用原有的 ZIP 更新流程，只在需要时请求管理员权限。
- 每个 `v*` 标签的 Dist 都发布三个便携 ZIP、x64 和 x86 安装程序、SHA-256 清单及其独立签名。`make github` 构建这些软件包。`make release` 还生成 Store 布局。
  - 便携版：`loft-windows-<版本>-amd64-portable.zip` 和 `loft-windows-<版本>-386-portable.zip`（Windows 7 SP1+）；`loft-windows-<版本>-arm64-portable.zip`（Windows 10 on ARM / Windows 11 ARM）。解压即用。第一次打开隧道时安装服务。
  - 安装程序：`loft-windows-<ver>-x64-setup.exe` 和 `loft-windows-<ver>-x86-setup.exe`。复制到 Program Files，注册服务，添加开始菜单快捷方式和卸载项。不提供 MSI 安装包。最低系统要求与便携版相同。取消勾选文件关联后，安装程序会在注册表中保存此选择，每个用户首次启动时应用一次。
  - 通过 GitHub 更新时，客户端会从 `a3app/loft` 的最新发行版中下载适用于本机架构的 ZIP 压缩包。安装程序仅用于手动安装。
  - Microsoft Store 是单独的 x64 包，Windows 10 版本 1809 及更高。没有 Wintun，也没有 `loft-service`：商店包不能安装内核驱动和 LocalSystem 服务。SOCKS 可用。更新由 Microsoft Store 提供。`make store` 生成包含 `AppxManifest.xml` 的 `dist/clients/Windows/store/x64`。`makeappx` 和 Partner Center 签名在 Windows 上完成。`Publisher` 的 `CN=a3app` 由商店证书替换。

---

## 8. 存储

| 内容 | 位置 |
|------|------|
| 配置 | `%APPDATA%\loft\profiles\<id>.yaml` |
| 当前配置指针 | `%APPDATA%\loft\active` |
| 会话 | `%APPDATA%\loft\sessions\<id>` |
| 设置 | `%APPDATA%\loft\prefs.yaml` |
| 分流列表 | `%APPDATA%\loft\routes.txt`（格式见 macOS §5.5） |
| 密钥 | Windows 受保护存储（见 §10）。文件和界面常驻字段中不出现明文密钥。 |

---

## 9. 文案

字符串来自 macOS 共用语言包 [`../../macOS/lang/`](../../macOS/lang/)，其上叠加 [`lang/win.lang`](lang/win.lang)：仅包含在 Windows 上措辞不同的键（`login`、`login_d`、`dock`、`dock_d`、`diag_d`、`upd.offer.body`、`win.min`、`win.close`、`assoc_file`、`assoc_link` 及其说明、托盘场景名）。查找顺序：该语言的 Windows 包 → 英文 Windows 包 → macOS 包。已翻译 en / ru / zh；其他语言中这些键暂显示英文。

默认界面语言为英语。英语语言包、Windows 专用字符串和托盘图标内置于 `loft.exe`。语言菜单只显示英语和从 `lang/` 成功加载的语言。如果所选语言文件丢失或损坏，界面会切换至英语。首选语言仍会保留，恢复文件后下次启动时生效。

与 macOS 相同，文案使用 *route*、*direct Internet*、*reset*；不用 “kill switch” 和 “shield”。

---

## 10. 设计决策

版本 1 的源代码位于 [`../`](../)。编译和运行见 [`../README_zh.md`](../README_zh.md)。

1. **界面。** C11、Win32、GDI 和用于 Loft 外观的 GDI+。`_WIN32_WINNT=0x0601`。x86 和 x64 用 mingw-w64；arm64 用 llvm-mingw（`-mwindows -static -municode`）。字体为 Segoe UI 和 Consolas。Windows 7 只带 Regular 和 Bold；界面请求 Medium 和 Semibold，并接受 GDI 的映射。DPI 用 `GetDeviceCaps(LOGPIXELSX)` 加 `SetProcessDPIAware`。清单列出 Windows 7、8、8.1 和 10，`dpiAware` 为 true，`asInvoker`。没有 Vista 的 id。“关于”显示 [`../VERSION`](../VERSION) 里的 `LOFT_VERSION`（1.0.0），不是 macOS 的版本字符串。
2. **会话。** 客户端从 `loft.exe` 所在目录加载 `bin/loft-core.exe`。模块要求 Go 1.26。官方工具链从 Go 1.21 起不再支持为 Windows 7 构建程序，因此 x86 和 x64 版本使用修订版 XTLS/go-win7（`make core GO_WIN7=...`）。arm64 版本在 Dist 覆盖 GOROOT 前使用官方 Go 构建（`make core-arm64`）。Go 代码在独立进程中运行。如果未设置 `GO_WIN7`，`make` 会跳过 Windows 7 版本的构建。已在 Windows 7 SP1 x64 上使用 [`wintun-check`](../wintun-check/) 验证 go1.27.3。
3. **TUN。** 只用 Wintun 0.14.1。不用 songgao/water，也不用 `netsh`。服务创建名为 `Loft`、类型为 `Loft` 的适配器，用 `CreateUnicastIpAddressEntry` 设地址，用 `SetIpInterfaceEntry` 设 MTU（默认 1280），用 `CreateIpForwardEntry2` 设路由。数据包走 `\\.\pipe\loft-tun-<pid>-<id>`，字节模式：u32le 长度加 IP 包，最大 65535。用户态栈由 `loft-core` 运行。`WintunDeleteDriver` 只在 `--uninstall-driver` 时调用。适配器 GUID 与 `wintun-check` 的 16 字节相同（`6c 6f 66 74 2d 77 69 6e 74 75 6e 2d 63 68 6b 01`）；Windows 显示为 `{74666F6C-772D-6E69-7475-6E2D63686B01}`。会话容量 `0x400000`。客户端将覆盖网络地址的掩码设为 /32。默认路由关闭时，还会发送通往覆盖网络的路由 /24。
4. **服务。** 名称 `loft`，显示名 `Loft`，独立进程，自动启动，依赖 Tcpip。二进制 `bin/loft-service.exe`。控制管道 `\\.\pipe\loft-ctl`（消息模式）。如果重启时旧管道仍然打开，服务将使用 `\\.\pipe\loft-ctl-<PID>`。没有 MSI。需要时 `--install` 提权。SOCKS 不需要服务；首次启用隧道时，客户端会提示安装服务。管道 SDDL：`D:P(A;;GA;;;SY)(A;;GA;;;BA)(A;;GA;;;IU)`。服务将隧道绑定到桌面进程和连接尝试编号。控制协议 v3 支持多条隧道。为兼容旧版客户端，服务也接受通过 v2 发送的单隧道完整配置。服务检查数据包管道的核心进程 PID，配置成功后才确认。失败时回滚更改，断开时只删除自己创建的路由。系统默认路由保持不变。断网保护使用临时 WFP 过滤器。 服务优先使用 `SetInterfaceDnsSettings` 配置 DNS。如果系统不支持，服务会更新 Wintun 接口注册表项中的 `NameServer`，将同一适配器的 GUID 传给 `DhcpNotifyConfigChange`，然后调用 `DnsFlushResolverCache`。日志 `%ProgramData%\loft\svc.log`，上限 1 MB，崩溃后不自动重启。
5. **密钥。** 当前用户的 DPAPI `CryptProtectData`，文件 `%APPDATA%\loft\keys\<id>.bin`。配置 YAML 不含 token、uuid 和密码。导出 `.loft` 时会包含密钥，因此客户端会事先提示用户。`loft-core` 仍在命令行收到 `-token`，与 macOS 相同。
6. **存储和首选项。** 配置、当前配置的 ID、实例文件、首选项、路由和日志都在 `%APPDATA%\loft`，如 §8。Windows 版默认使用英语，启用故障转移、默认路由和更新检查，关闭断网保护和分流。共享 SOCKS 端口为 1080。Windows 另加当前用户对 `.loft` 和 `loft://` 的关联（默认开），以及登录启动（`HKCU\...\Run`，值 `Loft`，命令 `"exe" --tray`）。客户端会检查 GitHub 上 `a3app/loft` 的最新发行版。如果有更新的版本且提供了对应的 ZIP 更新包，客户端会使用 `loft-windows-<版本>-amd64.zip`（或旧名 `windows-x86-64` / `windows-x64`）、`loft-windows-<版本>-386.zip` 或 `loft-windows-<版本>-arm64.zip` 更新当前副本。Dist 用仓库 `VERSION` 写入 `LOFT_VERSION`，以便和标签一致。Store 版本不查询 GitHub。
7. **限制。** 客户端会保留 IPv6 默认路由。x86 和 arm64 版 Wintun 尚未在实机上验证。服务日志达到大小上限后停止写入，不进行轮转。已完成图形界面的编译和链接，尚未在 Windows 上运行该版本。

---

## 11. v1 之外

除 macOS 版第 12 节所列的限制外，Windows 版 v1 还不支持系统弹出通知（toast）。
