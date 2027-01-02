# loft · macOS

**English** · [Русский](README_ru.md) · [中文](README_zh.md)

Loft runs in the menu bar and requires **macOS 10.13** or later. Interface design: [`design/DESIGN.md`](design/DESIGN.md). Prototype: [`design/index.html`](design/index.html).

```
make app          # ../../dist/clients/macOS/Loft.app  (version patch +1)
make app HIAE=1      # same, loft-front with HiAE (`-tags hiae`)
make dmg          # ../../dist/clients/macOS/loft-macos-<ver>-{arm64,amd64}.dmg
make dmg BUMP=0   # same DMG, leave VERSION as-is (CI)
make dmg ARCH=x86_64 BUMP=0   # Intel slice (cross from Apple Silicon)
make dmg ARCH=arm64 BUMP=0    # Apple Silicon slice (cross from Intel)
make dmgs         # both DMGs; first may bump VERSION, second keeps it
make run
make test-crypto  # RFC 8439 vector → dist/clients/macOS/obj/<arch>/test_aead
make shot         # window PNGs → /tmp/loft-shots
make front-probe  # one loft-front handshake, no TUN
```

Experimental Control Center status (Xcode 26+, macOS 26+). Build with `make app BUMP=0 LOFT_CONTROL=1`. The app is in `dist/clients/macOS/control/Loft.app`. Enable status in General and add Loft in Control Center. Switching it off hides the status. Remove the tile in Control Center. The tile cannot change connections.

Build from the repository root with `make macos` / `make macos-dmg`.

The disk image contains `Loft.app`, an **Applications** symlink (drag to install), and [`pack/README.txt`](pack/README.txt).

The default signature is ad hoc. Set `CODESIGN_IDENTITY=auto` to use the first Developer ID Application certificate in the keychain. If none is available, the build falls back to ad hoc signing.

```bash
# local
make dmg

# first Developer ID Application in the keychain
CODESIGN_IDENTITY=auto make dmg

# explicit
CODESIGN_IDENTITY="Developer ID Application: Name (TEAMID)" make dmg

# optional notarization (keychain profile from `xcrun notarytool store-credentials`)
CODESIGN_IDENTITY=auto NOTARY_PROFILE=loft make dmg
```

`pack/sign.sh` signs the Swift libraries, the optional Control Center extension, `loft-priv`, `loft-front`, the main executable and finally the app bundle. Only the extension uses `Control/entitlements.plist`. The script then verifies the bundle.

The build writes `.o` files and `test_aead` to `dist/clients/macOS/obj/<arch>/` next to the app. The AEAD test source is [`tests/test_aead.c`](tests/test_aead.c). `--probe` and `--shot` stay on the app binary because they need AppKit.

By default, `make app` increments the patch number in [`VERSION`](VERSION) (for example, `1.0.0` → `1.0.1` → `1.0.2`) and writes it to `Info.plist`. The About window displays this version. The version sent during the handshake comes from the repository’s root `VERSION` file. Set `BUMP=0` to reuse the current app version. The two disk images are `loft-macos-<ver>-arm64.dmg` and `loft-macos-<ver>-amd64.dmg`. The `ARCH` setting (`arm64` or `x86_64`) defaults to `uname -m`. CI runs `make macos-dmgs BUMP=0` on Apple silicon, building arm64 natively and cross-compiling the Intel version with `ARCH=x86_64`.

The interface uses Swift 5 and AppKit. Go versions after 1.20 cannot target macOS 10.13 in the app process, so **`loft-front`** runs the overlay session in a separate Go process. The build copies the Swift standard library to `Contents/Frameworks` and places the Go executable next to `loft` in `Contents/MacOS/`. [`gooverlay/`](gooverlay/) replaces the Darwin certificate verifier in `crypto/x509` so dyld can load the program without Security symbols introduced in macOS 12. `loft-front` supports GET, WS, H2, QUIC, H3, multiplexing, clockless authentication, mask and CmdLeave. It carries overlay ICMP packets in Dgram frames on `:1`. Hello advertises the profile’s multiplexed transports (GET, `ws`, `h2`, `quic` and `h3`) so another connection can join the session with 0x04. `l3` uses a separate session. The Go client supplies the Hello capabilities.

| Local interface | Network protocol |
|-------|-------------|
| TUN (utun, default route) via loft-front | One connection, mux fronts GET/WS/H2/QUIC/H3, protocol 1.0 |
| SSTP | PPP over HTTPS to a Windows/accel-ppp SSTP server |

On the first connection, macOS asks for an administrator password to run `ifconfig` and `route`. If Hold is enabled, the default route stays disabled after the tunnel disconnects. Choose **Reset routes** to restore it.

Use **Open Loft…** to import, export or edit profiles. Under `~/Library/Application Support/loft/`, Loft stores each profile as `profiles/<UUID>.yaml` and its session as `sessions/<UUID>.instance`. On startup Loft migrates legacy names and updates the selection in `active`. Changing a display name keeps the same UUID. An exported `.loft` file contains the access key.

Choose **When Loft starts** in the profile editor or by right-clicking a connection. New and imported profiles start manually. A crossed-out bolt means “Don’t connect”. A lightning bolt means “Always connect”. A lightning bolt with an A means “Remember state”. Disconnect manually to stop restoration. A network drop preserves it. This preference stays on this Mac.

Multi-profile mode starts all eligible connections. Single-profile mode tries the most recently remembered connection first, then the selected “Always connect” profile, then the first “Always connect” profile in the list.

When you install an update from About or the update prompt, Loft remembers which profiles are connected just before it quits. On the first restart it reconnects only those profiles, including connections started manually. If none were connected, Loft stays disconnected. Subsequent launches use the usual startup settings.

To connect the selected profile once when launching Loft, run `open -a Loft --args --connect` while the app is closed. This leaves the automatic connection preference unchanged.

Icons: `../../docs/brand/` (`app/loft.icns`, `menubar/loftTemplate.png`). Mark, palette, type: [`brand/README.md`](../../docs/brand/README.md).
