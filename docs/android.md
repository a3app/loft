# loft on Android

**English** · [Русский](android_ru.md) · [中文](android_zh.md)

The Android client supports phones, Android TV and Google TV. Catalog: [clients/Android/](../clients/Android/). Engine: [clients/mobile/](../clients/mobile/). Protocol: [protocol.md](protocol.md). Import URI: [share.md](share.md). UX: [clients/Android/design/DESIGN.md](../clients/Android/design/DESIGN.md). Phone prototype: [clients/Android/design/index.html](../clients/Android/design/index.html). TV prototype: [clients/Android/design/tv/](../clients/Android/design/tv/).

The app uses Android Views with Java 17 and a Go session engine. Android lists loft as a single VPN. The client calls `protect(fd)` for tunnel sockets, forwards `NetworkCallback` events to `NotifyPathChange` and reads IPv4 and IPv6 settings from Snapshot.

---

## 1. One process

```
apps
  → tun0 owned by VpnService
      → LoftVpnService  (app.loft.android)
          → clients/mobile  (gomobile AAR)
              → loft / SSTP / VLESS / Trojan
              → protect(fd) on front sockets
```

The service manages the session directly, without a separate `loft-front` process. It runs as a foreground service of type `systemExempted` (VpnService on API 34 and later).

## 2. Java bindings

`make -C clients/mobile android` writes `clients/mobile/build/engine.aar` (`-androidapi 24`, 16 KiB pages). The app depends on that file. NDK is required for the bind. Gradle refuses to assemble if the AAR is missing or older than the Go it binds (`clients/mobile`, `internal/vless`, `internal/xtls`, `internal/protect`, `clients/go/inbound`).

Java package `app.loft.engine`: `Engine`, `Snapshot`, `PacketSink`, `SocketProtector`, `Mobile.parseShare`, `Mobile.parseShareAll`. Snapshot carries `IP` / `IP6`, `Prefix` / `Prefix6`, `Routes`, `FrontIPs`.

## 3. Routing loops and network changes

The service registers `VpnService.protect(fd)` through `Engine.SetProtector` to keep tunnel sockets out of the VPN. The client excludes transport endpoint addresses from the TUN routes. On API 33 and later it also calls `excludeRoute`.

When `ConnectivityManager.NetworkCallback` signals a change of default network, the service calls `setUnderlyingNetworks` and then `NotifyPathChange`. GET rebinds its HTTP/2 connection pool and keeps the same sid. Other Loft transports enter Park and resume with a new `0x02` and the same `instance_id`. The overlay IP stays the same. Additional multiplexed transports join the GET session using `0x04`. SSTP, VLESS and Trojan reconnect. If IPCP assigns a different address, the service recreates the TUN interface.

## 4. Platform requirements

| | |
|--|--|
| Engine AAR | API **24** |
| Phone app | API **26**, target **36** |
| Language | Java 17 |
| Android TV / Google TV | same AAR; flavor `tv` (`app.loft.android.tv`); interface for remote controls [`design/tv/`](../clients/Android/design/tv/) |
| Channel | `github` (Dist / sideload, in-app update) or `store` (Play; updater compiled out) |

## 5. Emulator

`make android` writes `loft.app`, `loft-tv.app`, and `loft-gtv.app` next to `app-debug.apk` and `app-tv-debug.apk` in [`dist/clients/Android/`](../dist/clients/Android/). Gradle intermediates stay there under `gradle/`, not in `clients/Android/`. The launcher files are in [`clients/Android/emulator/`](../clients/Android/emulator/). SDK: `ANDROID_HOME` or `/usr/local/share/android-commandlinetools`. On Intel Mac with an AMD GPU the window stays black with `-gpu auto` (gfxstream/host GLES); the launchers start each AVD with `-gpu swiftshader_indirect`. Serial is matched by AVD name, so the three can run together. TV arrows are the D-pad. Create TV AVDs with `make -C clients/Android avds`.

| App | AVD | Image | Starts |
|--|--|--|--|
| `loft.app` | `loft-phone` | AOSP phone API 34 | `app.loft.android/.MainActivity`; pins loft, Browser (WebView Shell), Apps, Settings |
| `loft-tv.app` | `loft-tv` | AOSP Android TV API 36 x86_64 | `app.loft.android.tv/app.loft.android.TvActivity` |
| `loft-gtv.app` | `loft-gtv` | Google TV API 36 x86_64 | `app.loft.android.tv/app.loft.android.TvActivity` |

Logs: `~/Library/Logs/loft-emulator.log`, `loft-tv-emulator.log`, `loft-gtv-emulator.log`.

## 6. Channels

Gradle defines two product flavors in the `channel` dimension. Both use the same `applicationId` but different signing keys.

| | `github` (default, Dist) | `store` |
|--|--|--|
| In-app updates | Settings → About → Check retrieves the release from GitHub Releases. The app verifies SHA-256 and uses `PackageInstaller`. Grant permission to install from unknown sources once. Subsequent updates can run without prompting (`USER_ACTION_NOT_REQUIRED`, update ownership). Automatic checks run every 6 hours on unmetered networks. | Updater omitted |
| Crash reports | The app queues uncaught Java exceptions, native crashes and ANRs on disk. It removes keys and submits the report as a GitHub issue at the next launch. Reporting is on by default and can be disabled in Settings. The APK contains `LOFT_ANDROID_CRASH_TOKEN`, which should have only `issues:write` access to a3app/loft. If the token is empty, reports stay queued. | Play Vitals only |
| Permission | `REQUEST_INSTALL_PACKAGES` | none |
| Key | `secrets/android-github.p12` (`make -C clients/Android github-key`) | Play App Signing |

`make -C clients/Android release` writes `loft-android-{ver}.apk`, `loft-androidtv-{ver}.apk`, and `loft-android-{ver}-SHA256SUMS.txt`. Dist uploads those names on a `v*` tag when GitHub secrets `LOFT_ANDROID_KEYSTORE` (base64 of the p12) and `LOFT_ANDROID_KEYSTORE_PASSWORD` are set. Debug builds can check; they refuse to install a release APK (different cert).
