# loft 在 Android 上

[English](android.md) · [Русский](android_ru.md) · **中文**

本文介绍 loft 在 Android 手机、Android TV 和 Google TV 上的运行方式。目录：[clients/Android/](../clients/Android/)。引擎：[clients/mobile/](../clients/mobile/)。协议：[protocol_zh.md](protocol_zh.md)。导入链接：[share_zh.md](share_zh.md)。UX：[clients/Android/design/DESIGN_zh.md](../clients/Android/design/DESIGN_zh.md)。手机原型：[clients/Android/design/index.html](../clients/Android/design/index.html)。电视原型：[clients/Android/design/tv/](../clients/Android/design/tv/)。

应用界面使用 Java 17 和 Android Views，会话由 Go 核心管理。Android 将 loft 显示为一个 VPN 连接。客户端对隧道套接字调用 `protect(fd)`，通过 `NotifyPathChange` 处理 `NetworkCallback` 事件，并从 Snapshot 读取 IPv4 和 IPv6 配置。

---

## 1. 一个进程

```
应用
  → VpnService 拥有的 tun0
      → LoftVpnService  (app.loft.android)
          → clients/mobile  (gomobile AAR)
              → loft / SSTP / VLESS / Trojan
              → 对传输套接字调用 protect(fd)
```

服务直接管理会话，无需单独启动 `loft-front` 进程。它以 `systemExempted` 类型的前台服务运行（API 34 及以上版本的 VpnService）。

## 2. Java 绑定

`make -C clients/mobile android` 生成 `clients/mobile/build/engine.aar`（`-androidapi 24`，16 KiB 页）。应用依赖这个文件。生成 Java 绑定需要 NDK。若 AAR 缺失或比所绑定的 Go 源码旧（`clients/mobile`、`internal/vless`、`internal/xtls`、`internal/protect`、`clients/go/inbound`），Gradle 拒绝打包。

Java 包 `app.loft.engine`：`Engine`、`Snapshot`、`PacketSink`、`SocketProtector`、`Mobile.parseShare`、`Mobile.parseShareAll`。Snapshot 带 `IP` / `IP6`、`Prefix` / `Prefix6`、`Routes`、`FrontIPs`。

## 3. 防止路由环路与处理网络切换

服务通过 `Engine.SetProtector` 注册 `VpnService.protect(fd)`，防止隧道套接字的流量再次进入 VPN。客户端会从 TUN 路由中排除传输端点的 IP 地址。在 API 33 及以上版本中，还会调用 `excludeRoute`。

默认网络变化时，服务通过 `ConnectivityManager.NetworkCallback` 收到通知，依次调用 `setUnderlyingNetworks` 和 `NotifyPathChange`。GET 会将 HTTP/2 连接池重新绑定到新网络，并保留原来的 sid。其他 Loft 传输方式进入 Park 状态，随后使用新的 `0x02` 和原来的 `instance_id` 恢复会话。覆盖网络 IP 地址保持不变。其他多路复用传输方式通过 `0x04` 加入 GET 会话。SSTP、VLESS 和 Trojan 会重新连接。如果 IPCP 分配了不同的地址，服务将重新创建 TUN 接口。

## 4. 系统要求

| | |
|--|--|
| 引擎 AAR | API **24** |
| 手机应用 | API **26**，target **36** |
| 语言 | Java 17 |
| Android TV / Google TV | 同一个 AAR；flavor `tv`（`app.loft.android.tv`）；适合遥控器操作的电视界面 [`design/tv/`](../clients/Android/design/tv/) |
| 渠道 | `github`（Dist / 手动安装，应用内更新）或 `store`（Play；不包含应用内更新模块） |

## 5. 模拟器

`make android` 把 `loft.app`、`loft-tv.app`、`loft-gtv.app` 以及 `app-debug.apk`、`app-tv-debug.apk` 写到 [`dist/clients/Android/`](../dist/clients/Android/)。Gradle 中间文件在那里的 `gradle/`，不进 `clients/Android/`。内容在 [`clients/Android/emulator/`](../clients/Android/emulator/)。SDK：`ANDROID_HOME` 或 `/usr/local/share/android-commandlinetools`。Intel Mac 配 AMD GPU 时 `-gpu auto`（gfxstream/host GLES）会黑屏；启动器用 `-gpu swiftshader_indirect` 启动各自的 AVD。根据 AVD 名称匹配设备序列号，三个模拟器可以同时运行。电视方向键是 D-pad。电视 AVD：`make -C clients/Android avds`。

| App | AVD | 镜像 | 启动 |
|--|--|--|--|
| `loft.app` | `loft-phone` | AOSP 手机 API 34 | `app.loft.android/.MainActivity`；把 loft、Browser（WebView Shell）、Apps、Settings 固定到主屏幕 |
| `loft-tv.app` | `loft-tv` | AOSP Android TV API 36 x86_64 | `app.loft.android.tv/app.loft.android.TvActivity` |
| `loft-gtv.app` | `loft-gtv` | Google TV API 36 x86_64 | `app.loft.android.tv/app.loft.android.TvActivity` |

日志：`~/Library/Logs/loft-emulator.log`、`loft-tv-emulator.log`、`loft-gtv-emulator.log`。

## 6. 渠道

Gradle 在 `channel` 维度下定义了两种构建变体。两者使用相同的 `applicationId`，但签名密钥不同。

| | `github`（默认，Dist） | `store` |
|--|--|--|
| 应用内更新 | 在“设置 → 关于”中选择“检查”。客户端从 GitHub Releases 下载更新，核对 SHA-256 后使用 `PackageInstaller` 安装。首次安装时需要允许安装未知来源的应用，后续更新可免确认安装（`USER_ACTION_NOT_REQUIRED`、更新所有权）。在非计费网络下每 6 小时自动检查一次。 | 不包含更新模块 |
| 崩溃报告 | 客户端将未捕获的 Java 异常、原生代码崩溃和应用无响应（ANR）记录保存在本地。移除密钥后，客户端会在下次启动时将报告提交为 GitHub 议题。此功能默认启用，可在设置中关闭。由于 APK 包含 `LOFT_ANDROID_CRASH_TOKEN`，该令牌应仅拥有 a3app/loft 仓库的 `issues:write` 权限。如果未设置令牌，报告会留在队列中。 | 仅使用 Play Vitals |
| 权限 | `REQUEST_INSTALL_PACKAGES` | 无 |
| 签名密钥 | `secrets/android-github.p12`（`make -C clients/Android github-key`） | Play App Signing |

`make -C clients/Android release` 写出 `loft-android-{ver}.apk`、`loft-androidtv-{ver}.apk` 和 `loft-android-{ver}-SHA256SUMS.txt`。Dist 在 `v*` 标签上传这些名字，前提是 GitHub secrets 里有 `LOFT_ANDROID_KEYSTORE`（p12 的 base64）和 `LOFT_ANDROID_KEYSTORE_PASSWORD`。调试版可以检查更新，但由于签名证书不同，无法安装正式版 APK。
