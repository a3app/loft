# Clients

**English** · [Русский](README_ru.md) · [中文](README_zh.md)

| Component | Purpose |
|--|--|
| [`go/cmd/loft`](go/cmd/loft/) | CLI: SOCKS5, TUN. Protocol 1.0 reference |
| [`go/cmd/loft-core`](go/cmd/loft-core/) | Session manager. Builds as `loft-core.exe` on Windows and `loft-front` on other platforms. |
| [`go/cmd/loft-probe`](go/cmd/loft-probe/) | Tests ICMP, TCP, UDP, DNS and HTTP over an active session. |
| [`go/cmd/loft-bench`](go/cmd/loft-bench/) | Compares GET and WebSocket throughput with the connection method used by the macOS app. |
| [`macOS/`](macOS/) | Menu-bar app. UX: [`macOS/design/DESIGN.md`](macOS/design/DESIGN.md) |
| [`NDMS/`](NDMS/) | Entware / OpkgTun. `make -C clients/NDMS ipk`. Page `http://<lan>:8090/`. |
| [`MikroTik/`](MikroTik/) | RouterOS 7 container. Prototype: [`MikroTik/design/index.html`](MikroTik/design/index.html) |
| [`iOS/`](iOS/) | Packet Tunnel. Host app and Packet Tunnel extension. Prototype: [`iOS/design/index.html`](iOS/design/index.html). Apple TV: [`iOS/PLAN.md`](iOS/PLAN.md) phase 6 |
| [`Android/`](Android/) | VpnService. Java app with separate phone and TV builds. Prototype: [`Android/design/index.html`](Android/design/index.html) |
| [`Windows/`](Windows/) | Tray client. x86/x64 Win7 SP1+; arm64 Win10/11 ARM. Win32 shell + loft-service. UX: [`Windows/design/DESIGN.md`](Windows/design/DESIGN.md) |
| [`Sailfish/`](Sailfish/) | ConnMan overlay. QML interface with loft-front. The OMP RPM package targets Aurora OS. Prototype: [`Sailfish/design/index.html`](Sailfish/design/index.html) |
| [`mobile/`](mobile/) | Shared Go engine (`gomobile bind`). No GUI. |

Shared code is in `internal/`. The build writes binaries and packages to `dist/clients/`.

```bash
make client        # dist/clients/go/loft
make front         # dist/clients/go/loft-front
make probe         # dist/clients/go/loft-probe
make bench         # dist/clients/go/loft-bench
make macos BUMP=0  # dist/clients/macOS/Loft.app
make macos-dmg BUMP=0  # dist/clients/macOS/loft-macos-<ver>-{arm64,amd64}.dmg
make macos-dmgs BUMP=0  # both arm64 and x86_64 DMGs (CI)
make android       # dist/clients/Android/loft.app + loft-tv.app + loft-gtv.app + APKs
make ios           # dist/clients/iOS/loft.app (macOS) + iphonesimulator/loft.app
make windows       # dist/clients/Windows/x64 and x86
make dist-clients  # dist/clients/go/loft-clients-<ver>-<os>-<arch>.tar.gz
```

Protocol: [docs/protocol.md](../docs/protocol.md). Run: [docs/guide.md](../docs/guide.md).
