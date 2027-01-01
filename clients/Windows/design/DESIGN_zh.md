# Loft · Windows 客户端

[English](DESIGN.md) · [Русский](DESIGN_ru.md) · **中文**

通知区域（托盘）代理；窗口是次要的。标志、配色和字体：[`brand/`](../../../docs/brand/)。交互式样稿：[`index.html`](index.html)。协议：[docs/protocol_zh.md](../../../docs/protocol_zh.md)。

本客户端沿用 macOS v1：[`../../macOS/design/DESIGN_zh.md`](../../macOS/design/DESIGN_zh.md)。产品（§1）、协议支持（§2）、配置（§3）、路由与 TUN（§4）、分流（§5）、首次运行（§8）、主窗口（§9）和文案（§10）相同。本文只写 Windows 上的不同之处。

---

## 1. 平台

x86 和 x64 最低版本为 **Windows 7 SP1**。arm64 为 **Windows 10 on ARM / Windows 11 ARM**。默认 Loft 外观使用 Ink `#1A1714` 背景、灯光色和圆角控件。系统模式使用 Windows 标准控件和菜单。

界面字体为 **Segoe UI**（Windows Vista 起自带），不内置 Avenir Next。字重沿用品牌：标题 Semibold 600，按钮和标签 500，正文 Regular 400。在“关于”窗口中，两种外观都在 “Made with love” 与 “by A³” 之间显示与 macOS 相同的 7 × 6 金色像素爱心。系统外观使用 Windows 标准文本控件，透明背景的 Loft 标志会根据窗口背景调整颜色。等宽字体为 Consolas。

构建：**x86、x64 和 arm64**。x86/x64：mingw-w64。arm64：llvm-mingw。两种外观都使用 **Win32**，Loft 模式自行绘制控件。

---

## 2. 托盘

图标为 [`docs/brand/svg/loft-tray.svg`](../../../docs/brand/svg/loft-tray.svg)：主体为 snow `#F3EDE4`，窗口为灯光色（品牌规则 4）；浅色任务栏上主体为墨色（`loft-tray-light*`）。位图位于 [`docs/brand/tray/`](../../../docs/brand/tray/)：16 / 20 / 24 / 32 px，对应 100 / 125 / 150 / 200 % 缩放。不要从 1024 缩小（规则 2）。

| 状态 | 主体 | 窗口 |
|------|------|------|
| disconnected | snow | snow（`loft-tray-off`） |
| connecting | snow | 灯光色，闪烁 |
| connected | snow | 灯光色 `#E8B84A`（`loft-tray`） |
| error / route closed | snow | 红色 `#E24B4B`（`loft-tray-err`） |

多连接模式沿用 macOS §7 的规则：至少一个会话在线为黄色；至少一个出错为红色。

鼠标：

| 操作 | 打开 |
|------|------|
| 左键单击 | 托盘面板（§3） |
| 右键单击 | 托盘菜单（§4） |
| 双击 | 打开 Loft（状态窗口） |

悬停提示：`Loft — 已连接：办公室` / `Loft — 没有活动连接`。

---

## 3. 托盘面板

即 macOS §7.1 的弹窗，内容与行为相同：标题、连接 / 断开 / 重试、hold 生效时的重置路由、连接 / 外部 IP / Overlay / 路由 / SOCKS5 各行、多连接模式下的折叠列表、底部的打开 Loft | 设置 | 退出。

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

边框和标题栏由应用绘制。标题栏高 32 px：16 px 托盘标志、`Loft`，右侧为 **最小化** 和 **关闭** 按钮，各 46 px。没有最大化：窗口尺寸固定（macOS §11）。关闭按钮悬停时为红色 `#C42B1C`。圆角 8 px，阴影由应用绘制。

关闭窗口不会退出 Loft：代理留在托盘。只能从托盘菜单或托盘面板（**退出**）退出。

窗口尺寸同 macOS §11，另加 32 px 标题栏。

---

## 6. 设置

在**设置 → 通用 → 外观**中选择默认的 **Loft** 或**系统**。系统模式使用可调整大小的 Windows 窗口、标准控件和原生托盘菜单。单击托盘图标打开状态面板，右键单击打开系统菜单。窗口和托盘菜单的外观会立即更新。简化界面可单独设置。

两种外观共用命令，切换时保留原有输入框。系统模式使用 Common Controls v6、系统字体和 Tab 导航。托盘菜单通过 `TrackPopupMenuEx` 显示带语言和配置子菜单的 `HMENU`。选择保存在 `prefs.yaml` 的 `native_ui` 字段。在 96 DPI 下，Loft 开关为 36 × 22 像素，每行至少高 56 像素，文字换行时自动增高。动画时长为 180 毫秒。使用远程桌面或关闭 Windows 动画时不播放动画。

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

文件或链接会打开导入（同连接列表中的“导入”）。关闭即取消注册，打开即重新注册。“恢复默认”会同时打开两项。

安装程序：安装步骤中有同样的选项，复选框“用 Loft 打开 .loft 和 loft://”，**默认勾选**。未勾选 = 设置中两项均为关闭。

---

## 7. 导入、导出、更新

- 导入和导出使用 Windows 标准的“打开” / “另存为”对话框。样稿中的拖放区表示可以把文件拖到窗口上。
- 更新窗口为“下载并替换这个副本”。检查方式同 macOS：GitHub latest。下载 `loft-windows-<版本>-amd64.zip`（或旧名 `loft-<版本>-windows-x86-64.zip` / `windows-x64`）、`loft-windows-<版本>-386.zip` 或 `loft-windows-<版本>-arm64.zip`。如果当前副本拥有 Loft 服务，更新将通过该服务完成，无需 UAC 提示。服务在内存中验证 SHA-256 清单的签名和 ZIP 的哈希值，仅接受适用于本机架构的更高版本，并要求安装目录受保护。独立进程替换文件并重启服务，原用户会话中的辅助进程重启客户端。验证失败或服务不可用时，更新终止。没有对应服务的副本仍使用原有的 ZIP 更新流程，只在需要时请求管理员权限。
- 每个 `v*` 标签的 Dist 都发布三个便携 ZIP、x64 和 x86 安装程序、SHA-256 清单及其独立签名。`make github` 构建这些软件包。`make release` 还生成 Store 布局。
  - Portable：`loft-windows-<版本>-amd64.zip` 和 `loft-windows-<版本>-386.zip`（Windows 7 SP1+）；`loft-windows-<版本>-arm64.zip`（Windows 10 on ARM / Windows 11 ARM）。解压即用。第一次打开隧道时安装服务。
  - 安装程序：`loft-windows-<ver>-x64-setup.exe` 和 `loft-windows-<ver>-x86-setup.exe`。复制到 Program Files，注册服务，添加开始菜单快捷方式和卸载项。没有 MSI。系统下限相同。 取消勾选文件关联后，安装程序会在注册表中保存此选择，每个用户首次启动时应用一次。
  - GitHub 渠道是 portable zip。应用读取 `a3app/loft` 的最新发布。安装包不是更新载荷。
  - Microsoft Store 是单独的 x64 包，Windows 10 版本 1809 及更高。没有 Wintun，也没有 `loft-service`：商店包不能安装内核驱动和 LocalSystem 服务。SOCKS 可用。更新来自 Store。`make store` 写出带 `AppxManifest.xml` 的 `dist/clients/Windows/store/x64`。`makeappx` 和 Partner Center 签名在 Windows 上完成。`Publisher` 的 `CN=a3app` 由商店证书替换。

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

## 10. 已定

已在 v1 目录 [`../`](../) 落地。编译和运行见 [`../README_zh.md`](../README_zh.md)。

1. **界面。** C11、Win32、GDI 和用于 Loft 外观的 GDI+。`_WIN32_WINNT=0x0601`。x86 和 x64 用 mingw-w64；arm64 用 llvm-mingw（`-mwindows -static -municode`）。字体为 Segoe UI 和 Consolas。Windows 7 只带 Regular 和 Bold；界面请求 Medium 和 Semibold，并接受 GDI 的映射。DPI 用 `GetDeviceCaps(LOGPIXELSX)` 加 `SetProcessDPIAware`。清单列出 Windows 7、8、8.1 和 10，`dpiAware` 为 true，`asInvoker`。没有 Vista 的 id。“关于”显示 [`../VERSION`](../VERSION) 里的 `LOFT_VERSION`（1.0.0），不是 macOS 的版本字符串。
2. **会话。** `bin/loft-core.exe` 相对于 `loft.exe` 所在目录。模块是 Go 1.26。官方 Go 1.21+ 不能以 Windows 7 为目标，因此 x86/x64 core 用打补丁的 XTLS/go-win7 构建（`make core GO_WIN7=...`）。arm64 core 用官方 Go（`make core-arm64`），在 Dist 覆盖 GOROOT 之前。外壳不链接 Go。未设置 `GO_WIN7` 时 `make` 跳过 Win7 二进制。go1.27.3 经该工具链已在 [`wintun-check`](../wintun-check/) 的 Windows 7 SP1 x64 上跑过。
3. **TUN。** 只用 Wintun 0.14.1。不用 songgao/water，也不用 `netsh`。服务创建名为 `Loft`、类型为 `Loft` 的适配器，用 `CreateUnicastIpAddressEntry` 设地址，用 `SetIpInterfaceEntry` 设 MTU（默认 1280），用 `CreateIpForwardEntry2` 设路由。数据包走 `\\.\pipe\loft-tun-<pid>-<id>`，字节模式：u32le 长度加 IP 包，最大 65535。用户态栈由 `loft-core` 运行。`WintunDeleteDriver` 只在 `--uninstall-driver` 时调用。适配器 GUID 与 `wintun-check` 的 16 字节相同（`6c 6f 66 74 2d 77 69 6e 74 75 6e 2d 63 68 6b 01`）；Windows 显示为 `{74666F6C-772D-6E69-7475-6E2D63686B01}`。会话容量 `0x400000`。外壳把覆盖地址安装为 /32。默认路由关闭时，再发送覆盖网段 /24。
4. **服务。** 名称 `loft`，显示名 `Loft`，独立进程，自动启动，依赖 Tcpip。二进制 `bin/loft-service.exe`。控制管道 `\\.\pipe\loft-ctl`（消息模式）。如果重启时旧管道仍然打开，服务将使用 `\\.\pipe\loft-ctl-<PID>`。没有 MSI。需要时 `--install` 提权。SOCKS 不需要服务；第一次打开隧道时提议安装。管道 SDDL：`D:P(A;;GA;;;SY)(A;;GA;;;BA)(A;;GA;;;IU)`。服务将隧道绑定到桌面进程和连接尝试编号。第二版协议发送完整配置。服务检查数据包管道的核心进程 PID，配置成功后才确认。失败时回滚更改，断开时只删除自己创建的路由。系统默认路由保持不变。断网保护使用临时 WFP 过滤器。 服务优先使用 `SetInterfaceDnsSettings` 配置 DNS。如果系统不支持，服务会更新 Wintun 接口注册表项中的 `NameServer`，将同一适配器的 GUID 传给 `DhcpNotifyConfigChange`，然后调用 `DnsFlushResolverCache`。日志 `%ProgramData%\loft\svc.log`，上限 1 MB，崩溃后不自动重启。
5. **密钥。** 当前用户的 DPAPI `CryptProtectData`，文件 `%APPDATA%\loft\keys\<id>.bin`。配置 YAML 不含 token、uuid 和密码。导出 `.loft` 会带上密钥并先警告。`loft-core` 仍在命令行收到 `-token`，与 macOS 相同。
6. **存储和首选项。** 配置、当前 id、实例文件、首选项、路由和日志都在 `%APPDATA%\loft`，如 §8。Windows 默认值（语言 en、hold 关、failover 开、split 关、默认路由开、共享 SOCKS 1080、检查更新开）。Windows 另加当前用户对 `.loft` 和 `loft://` 的关联（默认开），以及登录启动（`HKCU\...\Run`，值 `Loft`，命令 `"exe" --tray`）。更新检查读取 GitHub `a3app/loft` 的最新发布；标签更新且发布里有 portable zip 时，用 `loft-windows-<版本>-amd64.zip`（或旧名 `windows-x86-64` / `windows-x64`）、`loft-windows-<版本>-386.zip` 或 `loft-windows-<版本>-arm64.zip` 替换本副本。Dist 用仓库 `VERSION` 写入 `LOFT_VERSION`，以便和标签一致。Store 版本不查询 GitHub。
7. **仍保留的限制。** 不删除 IPv6 默认路由。x86 和 arm64 的 Wintun 这里未做实机验证。服务日志超过上限后不再滚动。本树的界面已链接，未在 Windows 上运行。

---

## 11. v1 之外

同 macOS §12。另外：Windows 通知（toast）不在 v1 内。
