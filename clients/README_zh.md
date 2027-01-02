# 客户端

[English](README.md) · [Русский](README_ru.md) · **中文**

| 组件 | 用途 |
|--|--|
| [`go/cmd/loft`](go/cmd/loft/) | CLI：SOCKS5、TUN。协议 1.0 参考实现 |
| [`go/cmd/loft-core`](go/cmd/loft-core/) | 会话管理进程。Windows 版生成 `loft-core.exe`，其他平台生成 `loft-front`。 |
| [`go/cmd/loft-probe`](go/cmd/loft-probe/) | 通过已建立的会话测试 ICMP、TCP、UDP、DNS 和 HTTP。 |
| [`go/cmd/loft-bench`](go/cmd/loft-bench/) | 测试 GET 和 WebSocket 的吞吐量，并与 macOS 应用的连接方式进行比较。 |
| [`macOS/`](macOS/) | 菜单栏应用。UX：[`macOS/design/DESIGN_zh.md`](macOS/design/DESIGN_zh.md) |
| [`NDMS/`](NDMS/) | Entware / OpkgTun。`make -C clients/NDMS ipk`。页面 `http://<lan>:8090/`。 |
| [`MikroTik/`](MikroTik/) | RouterOS 7 容器。原型：[`MikroTik/design/index.html`](MikroTik/design/index.html) |
| [`iOS/`](iOS/) | Packet Tunnel。主应用和扩展。原型：[`iOS/design/index.html`](iOS/design/index.html)。Apple TV：[`iOS/PLAN.md`](iOS/PLAN.md) 第 6 阶段 |
| [`Android/`](Android/) | VpnService。Java 主应用。手机和电视构建变体。原型：[`Android/design/index.html`](Android/design/index.html) |
| [`Windows/`](Windows/) | 托盘客户端。x86/x64 为 Win7 SP1+；arm64 为 Win10/11 ARM。Win32 外壳 + loft-service。UX：[`Windows/design/DESIGN_zh.md`](Windows/design/DESIGN_zh.md) |
| [`Sailfish/`](Sailfish/) | ConnMan 覆盖网络。界面使用 QML，后台运行 loft-front。适用于 Aurora OS 的版本使用 OMP RPM 包。原型：[`Sailfish/design/index.html`](Sailfish/design/index.html) |
| [`mobile/`](mobile/) | 共用的 Go 核心库（`gomobile bind`）。无图形界面。 |

共享代码位于 `internal/`。构建生成的可执行文件和软件包保存在 `dist/clients/`。

```bash
make client        # dist/clients/go/loft
make front         # dist/clients/go/loft-front
make probe         # dist/clients/go/loft-probe
make bench         # dist/clients/go/loft-bench
make macos BUMP=0  # dist/clients/macOS/Loft.app
make macos-dmg BUMP=0  # dist/clients/macOS/loft-macos-<ver>-{arm64,amd64}.dmg
make macos-dmgs BUMP=0  # arm64 和 x86_64 两份 DMG（CI）
make android       # dist/clients/Android/loft.app + loft-tv.app + loft-gtv.app + APKs
make ios           # dist/clients/iOS/loft.app（macOS）+ iphonesimulator/loft.app
make windows       # dist/clients/Windows/x64 和 x86
make dist-clients  # dist/clients/go/loft-clients-<ver>-<os>-<arch>.tar.gz
```

协议：[docs/protocol_zh.md](../docs/protocol_zh.md)。运行指南：[docs/guide_zh.md](../docs/guide_zh.md)。
