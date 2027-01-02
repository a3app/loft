# loft · macOS

[English](README.md) · [Русский](README_ru.md) · **中文**

Loft 在 macOS 菜单栏中运行，需要 **macOS 10.13** 或更高版本。界面设计：[`design/DESIGN_zh.md`](design/DESIGN_zh.md)。原型：[`design/index.html`](design/index.html)。

```
make app          # ../../dist/clients/macOS/Loft.app  （修订号加一）
make app HIAE=1      # 同上，loft-front 带 HiAE（`-tags hiae`）
make dmg          # ../../dist/clients/macOS/loft-macos-<ver>-{arm64,amd64}.dmg
make dmg BUMP=0   # 生成 DMG，保留 VERSION 的值（CI）
make dmg ARCH=x86_64 BUMP=0   # 在搭载 Apple 芯片的 Mac 上交叉编译 Intel 版
make dmg ARCH=arm64 BUMP=0    # 在 Intel Mac 上交叉编译 Apple 芯片版
make dmgs         # 生成两个 DMG 映像，仅在构建第一个时可能更新 VERSION
make run
make test-crypto  # RFC 8439 向量 → dist/clients/macOS/obj/<arch>/test_aead
make shot         # 窗口 PNG → /tmp/loft-shots
make front-probe  # 一次 loft-front 握手，没有 TUN
```

实验性控制中心状态（Xcode 26+，macOS 26+）。使用 `make app BUMP=0 LOFT_CONTROL=1` 构建 `dist/clients/macOS/control/Loft.app`。在通用设置中启用状态显示，并在控制中心添加 Loft。关闭开关可隐藏状态。请在控制中心移除该控件。该控件不能更改连接。

仓库根目录：`make macos` / `make macos-dmg`。

DMG 映像包含 `Loft.app`、**Applications** 符号链接（将应用拖到此处即可安装）和 [`pack/README.txt`](pack/README.txt)。

默认使用 ad hoc 签名。设置 `CODESIGN_IDENTITY=auto` 后，构建脚本会选用钥匙串中的第一个 Developer ID Application 证书。找不到证书时仍使用 ad hoc 签名。

```bash
# 本地
make dmg

# 钥匙串里第一个 Developer ID Application
CODESIGN_IDENTITY=auto make dmg

# 显式
CODESIGN_IDENTITY="Developer ID Application: Name (TEAMID)" make dmg

# 按需公证（钥匙串配置来自 `xcrun notarytool store-credentials`）
CODESIGN_IDENTITY=auto NOTARY_PROFILE=loft make dmg
```

`pack/sign.sh` 依次签署 Swift 动态库、可选的控制中心扩展、`loft-priv`、`loft-front`、主程序和应用包。只有扩展使用 `Control/entitlements.plist`。最后脚本会验证应用包签名。

`.o` 和 `test_aead` 写到 `dist/clients/macOS/obj/<arch>/`，和应用放一起。AEAD 测试源码：[`tests/test_aead.c`](tests/test_aead.c)。`--probe` 和 `--shot` 依赖 AppKit，因此由应用的可执行文件提供。

默认情况下，`make app` 将 [`VERSION`](VERSION) 中的修订号加一（例如 `1.0.0` → `1.0.1` → `1.0.2`），然后写入 `Info.plist`。“关于”窗口显示此版本号。握手时发送的软件版本仍取自仓库根目录的 `VERSION` 文件。设置 `BUMP=0` 可保留当前应用版本。两个磁盘映像分别为 `loft-macos-<ver>-arm64.dmg` 和 `loft-macos-<ver>-amd64.dmg`。`ARCH` 指定目标架构（`arm64` 或 `x86_64`），默认值取自 `uname -m`。CI 在 Apple 芯片上执行 `make macos-dmgs BUMP=0`，原生构建 arm64 版本，并通过 `ARCH=x86_64` 交叉编译 Intel 版本。

界面使用 Swift 5 和 AppKit 开发。Go 1.20 之后的版本无法在面向 macOS 10.13 的应用进程中嵌入 Go 代码，因此覆盖网络会话由独立的 Go 进程 **`loft-front`** 管理。构建时，Swift 标准库会复制到 `Contents/Frameworks`，Go 可执行文件与 `loft` 一起放在 `Contents/MacOS/` 中。[`gooverlay/`](gooverlay/) 替换了 `crypto/x509` 在 Darwin 上的证书验证实现，使 dyld 无需引用 macOS 12 新增的 Security 框架符号。`loft-front` 支持 GET、WS、H2、QUIC、H3、多路复用、无需时钟同步的身份验证、mask 和 CmdLeave。覆盖网络中的 ICMP 数据包通过 `:1` 上的 Dgram 帧传输。客户端在 Hello 中列出配置支持的多路复用传输方式（GET、`ws`、`h2`、`quic` 和 `h3`），其他连接可通过 0x04 加入该会话。`l3` 使用独立会话。Hello 中的能力列表由 Go 客户端生成。

| 本地接口 | 网络协议 |
|------|--------|
| TUN（utun，默认路由）经 loft-front | 一条连接，mux 传输方式 GET/WS/H2/QUIC/H3，协议 1.0 |
| SSTP | 到 Windows/accel-ppp SSTP 服务器的 PPP-over-HTTPS |

首次连接时，macOS 会要求输入管理员密码以运行 `ifconfig` 和 `route`。启用 Hold 后，隧道断开时系统默认路由仍保持禁用。选择**重置路由**即可恢复。

在 **打开 Loft…** 中可以导入、导出或编辑配置。Loft 在 `~/Library/Application Support/loft/` 下将配置保存为 `profiles/<UUID>.yaml`，对应的会话保存为 `sessions/<UUID>.instance`。启动时会自动迁移旧文件名，并更新 `active` 中选中的配置。更改显示名称不会改变 UUID。导出的 `.loft` 文件包含访问密钥。

在配置编辑器或右键菜单中选择 **Loft 启动时**。新建和导入的配置默认手动连接。带斜线的闪电表示“不连接”，闪电表示“始终连接”，带字母 A 的闪电表示“记住连接状态”。手动断开后不再恢复，网络中断不会清除记录。此设置仅保存在本机。

多连接模式会同时启动所有符合条件的连接。单连接模式优先恢复最近记住的连接，其次选择当前选中的“始终连接”配置，最后选择列表中首个“始终连接”配置。

从“关于”窗口或更新提示安装更新时，Loft 会在退出前记录所有已连接的配置。更新后首次启动时，Loft 只恢复这些连接，包括手动建立的连接。如果更新前没有活动连接，Loft 将保持断开状态。之后正常启动时仍使用原来的启动设置。

如需在本次启动时连接所选配置，请先退出 Loft，再运行 `open -a Loft --args --connect`。自动连接设置不会更改。

图标：`../../docs/brand/`（`app/loft.icns`，`menubar/loftTemplate.png`）。标志、色板、字体：[`brand/README_zh.md`](../../docs/brand/README_zh.md)。
