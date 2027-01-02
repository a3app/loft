# Loft · Windows client

**English** · [Русский](DESIGN_ru.md) · [中文](DESIGN_zh.md)

The client runs in the Windows notification area. The tray menu provides the primary controls. Logo, color palette and typography: [`brand/`](../../../docs/brand/). Interactive prototype: [`index.html`](index.html). Protocol: [docs/protocol.md](../../../docs/protocol.md).

The Windows client follows the [macOS design](../../macOS/design/DESIGN.md) for app features (§1), protocol support (§2), profiles (§3), routing and TUN (§4), split routing (§5), first launch (§8), the main window (§9) and interface text (§10). The following sections describe Windows-specific behavior.

---

## 1. Platform

The minimum version is **Windows 7 SP1** for x86 and x64. arm64 is **Windows 10 on ARM / Windows 11 ARM**. The default Loft style uses Ink `#1A1714`, the lamp accent and rounded controls. The System style uses standard Windows controls and menus.

The interface uses **Segoe UI** (in Windows since Vista). Avenir Next is not bundled. Weights follow the brand: headings Semibold 600, buttons and tabs 500, body Regular 400. In About, both styles use the same gold 7 × 6 pixel heart as macOS between “Made with love” and “by A³”. The System style uses standard Windows labels and a transparent Loft mark that adapts to the dialog background. Monospace is Consolas.

Both styles use Win32. The Loft style draws its own controls. The x86 and x64 builds use mingw-w64, and the arm64 build uses llvm-mingw.

---

## 2. Tray

The icon is [`docs/brand/svg/loft-tray.svg`](../../../docs/brand/svg/loft-tray.svg): snow `#F3EDE4` body, lamp window (brand rule 4); on a light taskbar the body is ink (`loft-tray-light*`). Rasters are in [`docs/brand/tray/`](../../../docs/brand/tray/): 16 / 20 / 24 / 32 px for 100 / 125 / 150 / 200 % scale. Do not downscale from 1024 (rule 2).

| State | Body | Window |
|-------|------|--------|
| Disconnected | Snow | Snow (`loft-tray-off`) |
| Connecting | Snow | Blinking Lamp |
| Connected | Snow | Lamp `#E8B84A` (`loft-tray`) |
| Error or blocked traffic | Snow | Red `#E24B4B` (`loft-tray-err`) |

With multiple connections enabled, the icon follows the macOS rules (§7). The window turns yellow when a session connects and red if any session fails.

Mouse actions

| Action | Opens |
|--------|-------|
| Left click | tray flyout (§3) |
| Right click | tray menu (§4) |
| Double click | Open Loft (status window) |

Hover tooltip: `Loft — Connected: Office` / `Loft — No active connections`.

---

## 3. Tray flyout

The panel works like the macOS popover (§7.1). Below the title are the Connect, Disconnect and Retry actions. Reset routes appears when Hold is active. The panel lists Connection, External IP, Overlay, Route and SOCKS5. With multiple connections, each session has an expandable section. Open Loft, Settings and Quit appear at the bottom.

Differences:

- The flyout sits at the screen edge on the taskbar side, next to the notification area. If the taskbar is at the top or a side, the flyout opens at that edge.
- No arrow.
- Solid `#201c19` background, no blur.
- Closes on focus loss and on Esc.
- "Connection ›" opens the profile list to the left of the flyout (macOS uses an `NSMenu`).

The tray panel is 340 logical pixels wide and grows with its contents.

---

## 4. Tray menu

Windows has no app menu bar. The macOS **Loft**, **Connections** and **Tools** menus are gathered into the icon's context menu:

```
Disconnect · Office           (Connect when closed)
Connections              ›    profiles: check on the current one, status on the right
───
Open Loft
Settings
✓ Split routing               the same switch as in Settings
Routes
Journal
───
Language                 ›    native names, check on the current one
About Loft
───
Quit Loft
```

Icons are the same as in the macOS menus (window, gear, branch, document, globe). The macOS **Edit** menu is not carried over: editing opens from the Connections list.

---

## 5. Windows

In the Loft style, the app draws its own frame and title bar. Title bar height is 32 px: the 16 px tray mark, `Loft`, then **Minimize** and **Close** buttons, 46 px each, on the right. No Maximize: windows have a fixed size (macOS §11). Close turns red `#C42B1C` on hover. Corner radius is 8 px. Loft draws the window shadow.

Loft stays in the notification area after you close a window. To exit the app, choose Quit from the tray menu or panel.

Window sizes are as in macOS §11, plus the 32 px title bar.

The **Journal** window is 640 × 512 at 96 DPI, capped to the work area. Long messages wrap, including long URLs. Loft uses a slim draggable thumb and System uses the standard vertical scrollbar. **Copy** and **Export** use the last 400 entries without display wraps. Export saves UTF-8 text. **Clear** empties the in-memory journal. **Close** follows the taskbar preference.

---

## 6. Settings

In **Settings → General → Appearance**, choose **Loft** (default) or **System**. System uses resizable Windows frames, standard controls and native tray menus. The status panel still opens with a single click. The choice applies immediately to windows and tray menus. Simplified interface is a separate option.

Both styles share commands and keep the same edit controls when switching. System uses Common Controls v6, the Windows message font and standard Tab navigation. Right-clicking the tray icon opens an `HMENU` with language and profile submenus via `TrackPopupMenuEx`. The preference is stored as `native_ui` in `prefs.yaml`. Loft uses 36 × 22 switches and 56-pixel minimum row height at 96 DPI. Labels wrap as needed. Switches move for 180 ms unless Windows animations are off or the session is remote.

In System mode, Settings uses the height of the tallest of its three pages. Switching tabs keeps the window the same size. On smaller screens the layout reduces spacing first, then moves descriptions into tooltips. If more space is needed, only the page scrolls. Reset, Journal and About stay below the tab frame.

The following options depend on the platform.

| macOS | Windows | Caption |
|-------|---------|---------|
| Open at login (Login item) | **Start with Windows** | In the tray, no window |
| Show Dock icon: always / when a window is open / never | **Taskbar button**: always / when a window is open / never | The tray icon stays |

"Extended journal" writes lines from the loft service instead of `loft-priv`.

The General tab ends with two items that macOS does not have:

| Item | Caption | Default |
|------|---------|---------|
| **Open .loft files** | Double click opens Loft | on |
| **Open loft:// links** | Links in the browser open Loft | on |

Opening a file or link brings up the same import dialog as Import in Connections. Each switch registers or removes its file or link association. Restoring defaults enables both.

The installer selects “Open .loft and loft:// in Loft” by default. Clearing the checkbox turns off both options in Settings.

---

## 7. Import, export, update

- Import and export use the standard Windows Open / Save As dialogs. The drop zone in the prototype shows that a file can be dropped on the window.
- The update window says "Download and replace this copy." As on macOS, Loft checks the latest release on GitHub. It downloads `loft-windows-<version>-amd64.zip` (or older `loft-<version>-windows-x86-64.zip` / `windows-x64`), `loft-windows-<version>-386.zip`, or `loft-windows-<version>-arm64.zip`. When this copy owns the Loft service, updates use it without UAC. The service verifies the signed Windows SHA-256 list and the ZIP in memory. It accepts only a newer version for its own architecture, in a protected installation folder. A separate worker replaces the files and restarts the service. An observer in the original session restarts the desktop app. A failed check or an unavailable service stops the update. Without a service, the original ZIP updater requests elevation only when needed.
- Dist publishes three portable ZIPs, x64 and x86 installers, a SHA-256 list and its detached signature on each `v*` tag. `make github` builds the packages. `make release` also builds the Store layout.
  - Portable builds for Windows 7 SP1 and later are `loft-windows-<version>-amd64-portable.zip` and `loft-windows-<version>-386-portable.zip`. Use `loft-windows-<version>-arm64-portable.zip` on Windows 10 or 11 on ARM. Extract the archive and run the app. The first tunnel connection prompts you to install the service.
  - Installer: `loft-windows-<ver>-x64-setup.exe` and `loft-windows-<ver>-x86-setup.exe`. Copies into Program Files, registers the service, adds a Start menu shortcut and an uninstaller. The installers have the same Windows requirements as the portable builds. There is no MSI package. Turning off file associations records the choice in the install entry. Each user applies it once.
  - For GitHub updates, Loft downloads the ZIP archive for the current architecture from the latest `a3app/loft` release. The installers are for manual installation.
  - Microsoft Store is a separate x64 package, Windows 10 version 1809 and later. It has no Wintun and no `loft-service`: a Store package cannot install a kernel driver or a LocalSystem service. SOCKS works. Updates come from the Store. `make store` writes `dist/clients/Windows/store/x64` with `AppxManifest.xml`. `makeappx` and the Partner Center signature are done on Windows. The `Publisher` value `CN=a3app` is replaced by the store certificate.

---

## 8. Storage

| What | Where |
|------|-------|
| Profiles | `%APPDATA%\loft\profiles\<id>.yaml` |
| Active pointer | `%APPDATA%\loft\active` |
| Sessions | `%APPDATA%\loft\sessions\<id>` |
| Settings | `%APPDATA%\loft\prefs.yaml` |
| Split lists | `%APPDATA%\loft\routes.txt` (format: macOS §5.5) |
| Key | Windows protected storage (see §10). The key is never in plain text in files or in persistent UI fields. |

---

## 9. Texts

Strings come from the shared macOS packs [`../../macOS/lang/`](../../macOS/lang/). Windows overrides these strings in [`lang/win.lang`](lang/win.lang): only the keys that read differently on Windows (`login`, `login_d`, `dock`, `dock_d`, `diag_d`, `upd.offer.body`, `win.min`, `win.close`, `assoc_file`, `assoc_link` and their captions, tray scene labels). Lookup order: Windows pack for the language → English Windows pack → macOS pack. Translated for en / ru / zh; other languages show these keys in English for now.

English is the default. The shared English pack, Windows-specific strings and tray PNGs are built into `loft.exe`. The picker lists only readable, valid translations in `lang/`. If the saved language is unavailable, the UI uses English and remembers the preference for the next launch.

As on macOS, texts use *route*, *direct Internet*, *reset*; never "kill switch" or "shield".

---

## 10. Decisions

The v1 implementation is in [`../`](../). Build and run notes: [`../README.md`](../README.md).

1. **UI.** C11, Win32, GDI and GDI+ in the Loft style. `_WIN32_WINNT=0x0601`. x86 and x64 with mingw-w64; arm64 with llvm-mingw (`-mwindows -static -municode`). Segoe UI and Consolas. Windows 7 ships Regular and Bold only; the UI asks for Medium and Semibold and takes the GDI mapping. DPI is `GetDeviceCaps(LOGPIXELSX)` plus `SetProcessDPIAware`. The manifest lists Windows 7, 8, 8.1 and 10, `dpiAware` true, `asInvoker`. No Vista id. About shows `LOFT_VERSION` from [`../VERSION`](../VERSION) (1.0.0), not the macOS about string.
2. **Session.** `bin/loft-core.exe` relative to `loft.exe`. The module requires Go 1.26. Official Go 1.21+ cannot target Windows 7, so the x86/x64 core is built with patched XTLS/go-win7 (`make core GO_WIN7=...`). arm64 core uses official Go (`make core-arm64`) before Dist overwrites GOROOT. The Go code runs in a separate process. Without `GO_WIN7`, `make` skips the Win7 binaries. go1.27.3 via that toolchain already ran on Windows 7 SP1 x64 in [`wintun-check`](../wintun-check/).
3. **TUN.** Wintun 0.14.1 only. Not songgao/water and not `netsh`. The service creates an adapter named `Loft`, type `Loft`, sets the address with `CreateUnicastIpAddressEntry`, MTU (default 1280) with `SetIpInterfaceEntry`, and routes with `CreateIpForwardEntry2`. Packets cross `\\.\pipe\loft-tun-<pid>-<id>` in byte mode: u32le length plus the IP packet, maximum 65535. `loft-core` runs the userspace stack. `WintunDeleteDriver` runs only on `--uninstall-driver`. The adapter GUID is the same 16 bytes as `wintun-check` (`6c 6f 66 74 2d 77 69 6e 74 75 6e 2d 63 68 6b 01`); Windows shows `{74666F6C-772D-6E69-7475-6E2D63686B01}`. Session capacity `0x400000`. The UI installs the overlay address as /32. If the default route is off, it also sends the overlay /24.
4. **Service.** Name `loft`, display name `Loft`, own process, auto start, depends on Tcpip. Binary `bin/loft-service.exe`. Control pipe `\\.\pipe\loft-ctl` (message mode). If the previous channel is still open after a restart, the new service uses `\\.\pipe\loft-ctl-<PID>`. No MSI. `--install` elevates when needed. SOCKS does not need the service; the first TUN connect offers to install it. Pipe SDDL `D:P(A;;GA;;;SY)(A;;GA;;;BA)(A;;GA;;;IU)`. The service binds a tunnel to the GUI process and attempt ID. Control protocol v3 supports multiple tunnels. For compatibility, v2 accepts the full configuration for one tunnel. The service verifies the core PID on the packet pipe before applying the settings and acknowledging them. It rolls back failed changes and removes only its own routes on disconnect. The system default route stays in place. Temporary WFP filters implement hold. The service uses `SetInterfaceDnsSettings` where supported. Otherwise it updates the Wintun interface’s `NameServer` value, passes the same adapter GUID to `DhcpNotifyConfigChange` and calls `DnsFlushResolverCache`. Log `%ProgramData%\loft\svc.log`, cap 1 MB, no failure restart.
5. **Keys.** DPAPI `CryptProtectData` for the current user, `%APPDATA%\loft\keys\<id>.bin`. Profile YAML has no token, uuid or password. `.loft` exports include the key, so Loft asks for confirmation. `loft-core` still receives `-token` on its command line, as on macOS.
6. **Storage and settings.** Loft stores profiles, the active profile ID, the instance file, settings, routes and the log in `%APPDATA%\loft`, as §8. The default language is English. Failover, the default route and update checks are enabled. Hold and split routing are disabled. The shared SOCKS port is 1080. Windows adds per-user associations for `.loft` and `loft://` (on by default) and Start with Windows (`HKCU\...\Run`, value `Loft`, command `"exe" --tray`). Update check reads GitHub latest `a3app/loft` and, when the tag is newer and the portable zip is on that release, replaces this copy from `loft-windows-<version>-amd64.zip` (or older `windows-x86-64` / `windows-x64`), `loft-windows-<version>-386.zip`, or `loft-windows-<version>-arm64.zip`. Dist stamps `LOFT_VERSION` from the repository `VERSION` so the tag matches. The Store build does not check GitHub.
7. **Limitations.** The client leaves IPv6 default routes in place. The x86 and arm64 builds of Wintun have yet to be tested on physical devices. The service stops writing to its log at the size limit and does not rotate it. The build host linked the interface executable but did not run it on Windows.

---

## 11. Out of v1

The exclusions listed in the macOS design document, §12, also apply to Windows. Version 1 also lacks Windows toast notifications.
