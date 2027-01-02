# loft · Android

[English](README.md) · [Русский](README_ru.md) · **中文**

Android 应用使用 `VpnService`，由 [`clients/mobile`](../mobile/) 中的 Go 核心管理会话。应用使用 **Java 17** 编写，可直接调用 gomobile 生成的 Java 接口。

协议：[docs/protocol_zh.md](../../docs/protocol_zh.md)。集成说明：[docs/android_zh.md](../../docs/android_zh.md)。导入链接：[docs/share_zh.md](../../docs/share_zh.md)。UX：[design/DESIGN_zh.md](design/DESIGN_zh.md)。手机原型：[design/index.html](design/index.html)。电视原型：[design/tv/](design/tv/)。

Android 通过 `VpnService` 提供一个系统 VPN 连接。客户端使用 `protect(fd)` 保护传输套接字，并从 `Snapshot` 读取 IPv4 和 IPv6 配置。网络变化时，`NetworkCallback` 调用 `NotifyPathChange`。GET 使用原会话 ID 重新建立连接。独立的 mux 传输通过 `0x02` 和原有的 `instance_id` 恢复会话。客户端支持 GET、WS、H2、QUIC、H3 和 L3。

## 项目结构

```
clients/Android/
  design/                  手机界面设计说明和 HTML 原型
  design/tv/               电视界面设计说明和 HTML 原型
  emulator/                macOS loft.app / loft-tv.app / loft-gtv.app 内容
  app/src/main/java/app/loft/android/
    LoftVpnService.java    tun ↔ Engine，路径，双栈，protect
    MainActivity.java      主页 / 连接 / 设置
    EditActivity.java      loft / SSTP / VLESS / Trojan
    ScanActivity.java      相机二维码、粘贴、文件
  ../mobile/               共用的 Go 核心库
```

应用界面和通知渠道要求最低 API 级别为 **26**（minSdk），目标 API 级别为 **36**（targetSdk）。核心库的 AAR 按 API **24** 构建。arm64 的 `.so` 库支持 16 KiB 内存页。

## 编译

```bash
make android                 # 在仓库根目录；需要 Android NDK
# 或：make -C clients/Android
```

构建会生成 `dist/clients/Android/app-debug.apk`、`app-tv-debug.apk`、`loft.app`、`loft-tv.app` 和 `loft-gtv.app`。中间文件保存在 `dist/clients/Android/gradle/`，不会写入源码目录 `clients/Android/`。三个 macOS 启动器各自按序列号选择对应的 Android 虚拟设备（AVD），可以同时运行。在电视模拟器中，键盘方向键对应遥控器的方向键。

| App | AVD | 镜像 | APK | Activity |
|--|--|--|--|--|
| `loft.app` | `loft-phone` | AOSP 手机 API 34 | 手机 | `MainActivity` — 把 loft、Browser、Apps、Settings 固定到主屏幕 |
| `loft-tv.app` | `loft-tv` | AOSP Android TV API 36 x86_64，`tv_1080p` | 电视 | `TvActivity` |
| `loft-gtv.app` | `loft-gtv` | Google TV API 36 x86_64，`tv_1080p` | 电视 | `TvActivity` |

首次使用时，运行 `make -C clients/Android avds`（`emulator/setup-avds`）创建电视虚拟设备。AOSP 不包含 Chrome，因此手机镜像中的 Browser 会打开 WebView Shell。配备 AMD 显卡的 Intel Mac 使用 SwiftShader（`-gpu swiftshader_indirect`），因为使用宿主机的 GLES 会导致黑屏。模拟器日志保存在 `~/Library/Logs/loft-emulator.log`、`loft-tv-emulator.log` 和 `loft-gtv-emulator.log`。

手机版的应用 ID 为 `app.loft.android`，电视版为 `app.loft.android.tv`。应用通过 `VpnService` 在每台设备上注册一个 VPN 连接。`tv` 变体使用 Leanback（`LEANBACK_LAUNCHER`）。默认的 `github` 版本支持直接安装 APK 和应用内更新。面向 Google Play 的 `store` 版本不包含更新模块。首次生成签名密钥时，请运行 `make -C clients/Android github-key`。运行 `make -C clients/Android release` 即可生成 `loft-android-{ver}.apk` 和 `loft-androidtv-{ver}.apk`，并使用 `secrets/android-github.p12` 中的密钥签名。
