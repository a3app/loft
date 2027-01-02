# Loft · Windows

**English** · [Русский](README_ru.md) · [中文](README_zh.md)

The Windows client runs in the notification area. The x86 and x86-64 builds support Windows 7 SP1 and later. The arm64 build supports Windows 10 and 11 on ARM. Profiles, routing and interface labels follow the macOS client. The Windows components are a Win32 interface, a service that manages Wintun and the `loft-core` session process.

The client provides a persistent connection for remote administration. It is not designed to bypass network restrictions.

## Components

| File | Runs as | Role |
|------|---------|------|
| `loft.exe` | the user | tray, windows, DPAPI keys, starts `loft-core` |
| `bin/loft-service.exe` | LocalSystem | per-profile Wintun adapters, addresses, routes, DNS, WFP and packet pipes |
| `bin/loft-core.exe` | the user | manages the session in a separate Go process |
| `bin/wintun.dll` | loaded by the service | Wintun 0.14.1, same directory as `loft-service.exe`. Excluded from the repository |

The [Go session process](../go/cmd/loft-core/) builds as `loft-core.exe` on Windows and `loft-front` elsewhere. The [Windows service](service/loft-service.c) keeps the system name `loft`.

In **Settings → General → Appearance**, choose **Loft** (default) or **System**. System uses resizable Windows frames, standard controls and native tray menus. The status panel still opens with a single click. The choice applies immediately to windows and tray menus. Simplified interface is a separate option.

In **Settings → Route → Tunnel service**, you can install the service without a profile, move an older portable service, or remove this copy’s service. Disconnect and release Hold before removal. Installing from Settings leaves connections unchanged.

SOCKS works without the service. If a TUN connection fails because the service is missing, choose **Install service** in the main window, tray panel or right-click menu. Approve the Windows prompt to install it. Loft retries the connection if the same TUN profile is still selected. The service manifest is `asInvoker` so the SCM can start it. The `--install` command elevates with `runas` when the caller is not an administrator.

## Build

Install mingw-w64 and run these commands from `clients/Windows`.

```
make -C wintun-check dist/x64/wintun.dll dist/x86/wintun.dll dist/arm64/wintun.dll
make
make test
make core GO_WIN7=/path/to/go-win7/bin/go GOROOT=/path/to/go-win7
```

`make` creates `loft.exe`, `bin/loft-service.exe`, `bin/wintun.dll` and the `lang/` directory in both `dist/clients/Windows/x86` and `dist/clients/Windows/x64`. If `LLVM_MINGW` is set or `aarch64-w64-mingw32-clang` is available, it also builds the `arm64` version. Git ignores `dist/`. `wintun.dll` is copied from `wintun-check/dist`. That Makefile fetches `wintun-0.14.1.zip` and checks SHA-256 `07c256185d6ee3652e09fa55c0b673e2624b565e02c4b9091c79ca7d2f24ef51`. The zip also contains `wintun/bin/arm64/wintun.dll`.

`make test` runs the parsers and simulates failures in the file transaction and service manager. Use `python3 tests/check_package.py --setup ../../dist/clients/Windows/github/*.zip` after `make release` to compare the installers and ZIPs.

The module requires Go 1.26.0 or later. Official Go builds from 1.21 onward do not target Windows 7. Dist uses XTLS/go-win7 `patched-1.27.2`. Local tests with `wintun-check` on Windows 7 SP1 x64 used go1.27.3. Set `GOROOT` to the patched toolchain’s installation directory and `GO_WIN7` to its Go executable. Without `GO_WIN7`, `make core` skips the build.

Local builds default to the version in `clients/Windows/VERSION` (1.0.0). Dist overrides `VER` with the repository’s `VERSION` for releases.

## Release packages

`make release` prepares GitHub packages and the Microsoft Store layout. First build `bin/loft-core.exe` for every target. Run `make core` with the Windows 7 toolchain for x86 and x64. If ARM64 is enabled, also run `make core-arm64` with the standard Go toolchain.

### GitHub release files

| File | Purpose |
|------|------------|
| `loft-windows-<version>-amd64-portable.zip` and `loft-windows-<version>-386-portable.zip` | Windows 7 SP1 and later. Extract the archive and run `loft-portable/loft.exe`. Choose **Install service** when prompted for TUN. |
| `loft-windows-<version>-arm64-portable.zip` | Windows 10 and 11 on ARM. Same `loft-portable/` folder. |
| `loft-windows-<version>-{amd64,386,arm64}.zip` | Automatic updates. Version 1.0.50 requires `loft.exe`, `bin/` and `lang/` at the archive root. |
| `loft-windows-<ver>-x64-setup.exe` and `loft-windows-<ver>-x86-setup.exe` | The x86 and x86-64 installers place Loft in Program Files, register the loft service and add a Start menu shortcut and an uninstaller. No MSI package is available. |

`make portable` creates the `*-portable.zip` archives and a SHA-256 file. Each archive contains `loft.exe`, `bin/` and `lang/` inside `loft-portable/`. Use `make github` to include update packages and installers in the same manifest. When launch checks are enabled the client checks the latest `a3app/loft` release for the update package matching its architecture. For `v*` tags, the Dist workflow reads `VER` from the repository’s `VERSION` file and attaches the ZIP archives to the GitHub release. Packaging requires `bin/loft-core.exe` for every selected architecture. Run `make core` with the patched SDK first and, for ARM64, `make core-arm64` with the stock SDK.

In About, select **Check for updates** to check manually. The same button shows the result or offers to install a specific version. Select it again to start the download. Progress and errors appear in the same window. Reopen About during an update to see its progress. Only the automatic check at launch opens a separate offer. Turning off launch checks leaves manual checks available.

When this copy owns the Loft service, updates use it without UAC. The service verifies the signed Windows SHA-256 list and the ZIP in memory. It accepts only a newer version for its own architecture, in a protected installation folder. A separate worker replaces the files and restarts the service. An observer in the original session restarts the desktop app. A failed check or an unavailable service stops the update. Without a service, the original ZIP updater requests elevation only when needed.

When you update from About, Loft reconnects the profiles that were connected or connecting before the restart. It preserves TUN modes, priorities and SOCKS port assignments. If you disconnected all profiles, they stay disconnected. The auto-connect setting still applies to ordinary launches and stays unchanged. Both versions must support passing the list in memory.

For a writable portable copy, enabling TUN installs only `loft-service.exe` and `wintun.dll` in `%ProgramFiles%\Loft Tunnel\bin` with one UAC prompt. An `owner.dat` file records the original folder. Before moving or deleting that folder, disconnect, disable Hold and choose **Remove tunnel service** in the routing settings.

If the previous installation still runs Program Files\Loft\loft-svc.exe, disconnect its tunnel and release Hold. Open **Settings → Route → Update service** in the portable client and approve UAC. Loft checks the old installation, stages the service and Wintun under Program Files, restarts the service and checks its reply. If startup or verification fails, Loft attempts to restore the previous service path and state. The old application files stay in place. A modern service managed by another copy cannot be taken over. A new client that detects a legacy service in its own writable folder offers a one-time elevated migration. Subsequent updates verify the release on both sides. SYSTEM replaces the protected pair and the user process updates the portable files. If launch fails, both processes roll back.

The Dist workflow signs the exact bytes of the SHA-256 file with RSA-3072 and SHA-256 on release tags. It publishes the detached signature as `loft-windows-<version>-update.sig`. The service embeds `res/update-key.pub`. Only the signing job uses `WINDOWS_UPDATE_KEY_B64`, the Base64-encoded private PEM in the `windows-release` environment. Keep the private key outside the repository. The Windows job tests restart and rollback before publication.

To check a downloaded release locally, put its six ZIPs, both installers, the checksum file and signature together and run the following command from `clients/Windows`.

```sh
python3 setup/sign_update.py /path/to/release "$(cat ../../VERSION)" --require-all
```

Loft stages files on the destination drive. If replacement, registration, service startup or client startup fails, Loft tries to restore the previous files and settings. If recovery fails, the error shows the backup location. Uninstall removes known Loft files and leaves other files, profiles in AppData and the Wintun driver in place.

The Microsoft Store build supports SOCKS5 on x64 from Windows 10 version 1809. Wintun and the Loft service are available in the GitHub build. In `dist/clients/Windows/store/x64/AppxManifest.xml`, set `Publisher` to the certificate subject from Partner Center. On Windows, generate `resources.pri` in the package directory with `makepri` before running this command from the repository root.

```
makeappx pack /d dist\clients\Windows\store\x64 /p Loft.msix
```

`makeappx pack` creates an unsigned MSIX. Sign it separately for local installation. Store builds receive updates through Microsoft Store.

## Run

Windows 7 needs KB4474419 and KB4490628, or it rejects the Wintun signature. Extract the entire archive into one folder. Launch `loft.exe` and keep the three helpers together in `bin/`. Setup also installs `bin/loft-setup.exe` for uninstall.

English is the default. The shared English pack, Windows-specific strings and tray PNGs are built into `loft.exe`. The picker lists only readable, valid translations in `lang/`. If the saved language is unavailable, the UI uses English and remembers the preference for the next launch.

`bin/loft-service.exe` (or `--install`) registers the service `loft` (display name `Loft`, auto start, depends on Tcpip). `--uninstall` stops and deletes it. `--uninstall-driver` also calls `WintunDeleteDriver`. A normal disconnect does not remove the driver.

For each TUN attempt Windows resolves IPv4 once for the service and core. DNS has an eight-second deadline and the Loft transport round has a 24-second deadline. A change of interface, IPv4 or gateway refreshes DNS and routes. Automatic reconnection retries up to eight times after 2, 4, 6 and then 30 seconds. An explicit authorization rejection stops retries.

The journal shows attempt IDs, uplink, gateway, DNS timing, IPv4, TCP, TLS and QUIC results. Diagnostics also saves `%APPDATA%\loft\journal.log`. Review network addresses and interface names before sharing it.

For built-in DNS, `event=primary-failed` means a query to Cloudflare (`1.1.1.1`) failed. Loft tries Google (`8.8.8.8`) first for the next 30 seconds. The journal records `event=backup-active` on the first successful backup reply and `event=primary-restored` when Cloudflare responds successfully again. These events omit queried names. Manually configured resolvers are never substituted.

The service waits up to 5 seconds for the Wintun IPv4 address to become a usable source on a connected interface. It then allows up to 1.5 seconds for Windows to select Wintun for every tunnel DNS server combined. A duplicate address fails immediately. If either check fails, the service tries to restore the previous configuration.

In the journal, `wait=900+50ms` means 900 ms for the address and 50 ms for DNS routes. In `%ProgramData%\loft\svc.log`, `dad` shows the initial and final duplicate address detection states. `address` and `routes` show elapsed milliseconds and probe counts. For `stage=dns-route`, compare `tun` with the selected interface `via`. A value of `via=0` means the lookup did not return a route. The service log can include internal addresses even when desktop diagnostics are off.

When Loft configures DNS through the registry, the service logs the Wintun adapter GUID and separate results for notifying Windows (`notify`) and flushing the resolver cache (`flush`). A zero means success. Check the `dns registry set` and `dns registry restore` entries to confirm which adapter was updated.

Double-click `loft.exe`. A second launch passes its command line to the running instance (`Local\LoftClient`).

Loft stores profiles, DPAPI-protected keys, preferences, routes and the journal in `%APPDATA%\loft`. Each profile also has an instance file that Loft passes to `loft-core` with `-instance-file`. The YAML profile omits the key. Loft asks for confirmation before exporting a `.loft` file because the export includes the key.

### Import and profile storage

Portable and installed copies share the Windows user’s `%APPDATA%\loft` directory. Review the servers and listener settings before importing. Loft selects the first new or replaced profile without connecting. An exact match can be selected without creating a duplicate.

When a name matches, replace the saved profile and key, keep a numbered copy, or cancel the entire import. Leaving the key field blank in the editor keeps the saved key. When you replace a running profile or enter a new key, Loft offers to reconnect. If you decline, the existing connection keeps its previous settings until it restarts.

**Online** identifies the current connection. **Selected** shows the profile for the next start. To switch, click **Connect** on the desired row. Opening a file or link skips auto-connect for that launch. A malformed item rejects the batch. SOCKS listeners are limited to loopback.

On loading an older profile Loft moves embedded credentials to DPAPI. A conflicting or unreadable key leaves the original file untouched and produces a journal warning. Check credentials before reimporting. Treat every exported profile as a plaintext secret.

The selection is saved in prefs.yaml. An interrupted batch rolls back on the next launch or finishes cleanup if already committed. Deleting a profile also removes its key and session file.

### Tray and profile controls

Click the tray icon once for the status panel, double-click for the main window, or right-click for the menu. System uses standard profile and language submenus. In Loft, Language opens in the same menu. Choose **← Back**, press Left or press Escape to return. Escape at the top level closes the menu. Checkmarks have a dedicated column so toggling split routing keeps the text aligned. Settings retains its separate language picker.

Use Tab or the arrow keys to navigate, Enter or Space to activate a button, and the wheel or Page Up and Page Down to scroll. Arrow keys edit text when a text field has focus.

Selecting a profile leaves the current connection unchanged. In System, select a row and use the Connect, Disconnect or Edit action below the list. Loft keeps these actions on each row. The main status action targets the named session, with the primary tunnel taking priority. Disconnect all appears when several sessions are connected or connecting. Renaming a profile keeps its existing filename, key and instance ID.

On Windows 7 and other taskbars without a theme preference, the tray uses an outlined copper mark. Its small window is dark when disconnected, yellow when connected, and red on error or hold. The icon blinks during connection. Loft registers it again when Explorer recreates the taskbar.

### Desktop checks

Run `make test` for the portable checks. Build `make test-tray` and run `dist/clients/Windows/obj/x64/test-tray.exe` on Windows for the window, icon, scrolling and profile checks. The test uses a temporary profile folder, simulated release responses and a simulated notification area. It checks the About window and also exercises the live tray when Explorer is available. Run the same executable with `--appearance` and the language packs in `lang/` to exercise both styles at 96, 120, 144 and 192 DPI. The Windows service update workflow runs both checks on Windows.

For a desktop check, restart Explorer with Loft running in the tray, then verify the restored icon and its single and double click actions. Check the classic icon against both light and dark wallpapers on Windows 7. On a system with multiple displays, move the window between monitors with different scales and open the language and profile lists on each.

## Tunnel lifecycle

Update `loft.exe`, `bin/loft-core.exe` and the installed service together. Multiple tunnels require control protocol v3. The service also supports a single tunnel for v2 clients. SOCKS can run without the service.

For automatic interface selection, `loft-core` prefers the usable physical IPv4 default route with the lowest Windows metric. If no such route is available it falls back to enumerating active adapters. The `if` line in the journal shows the selected interface and source address.

Multiple connections allow one desktop process to run up to eight sessions, including concurrent TUNs. The first TUN connection creates a Wintun adapter keyed by Windows account and stable profile ID. Renaming a profile keeps its adapter. SOCKS-only connections need no adapter.

Disconnecting removes the address and owned routes and restores adapter DNS. The idle adapter stays available for reconnects until profile deletion or service shutdown. The service can keep 32 adapters and evicts the least recently used idle adapter when full. Windows 7 may identify a new network after a service restart or reboot.

The star marks the primary TUN. Connection order determines priority. The primary tunnel receives the shared split rules and the optional IPv4 default route. With failover enabled, the next live TUN takes over without restarting its core. With failover disabled, surviving tunnels keep their own networks and DNS. The service recalculates ownership when the preferred profile returns.

Each profile retains its node routes. Windows prefers the longest matching prefix. For identical prefixes or shared DNS addresses the profile that connected first takes precedence, and the next profile can reclaim them when the owner leaves. Duplicate local IPv4 addresses and conflicts between server endpoints and /32 tunnel routes are rejected. A shared server bypass remains until its last user disconnects.

The service logs the actual adapter GUID on creation and reuse, the primary flag and the number of shadowed routes. The desktop reports Connected after the service confirms the packet pipe and network configuration.

Hold takes effect when a connection starts. While disconnected, the service blocks outbound IPv4 and IPv6 except loopback. During setup, only configured resolvers receive port 53 exceptions. Server IPv4 addresses are also allowed. A full tunnel allows all active Loft adapters, server addresses and explicit direct routes. In split mode without a default route, other traffic goes directly while connected. Reset routes disables hold and removes the filters. Stopping the service, including during updates and reboots, removes these temporary filters.

## Split routing and DNS

| Default route | Zone rules | Traffic through Loft |
| --- | --- | --- |
| On | Off | All IPv4 traffic |
| On | On | IPv4 traffic except direct routes |
| Off | On | Loft networks, node routes, tunnel DNS and zones set to Through Loft |
| Off | Off | Loft networks, node routes and tunnel DNS |

Server endpoints stay outside the tunnel. Loft uses the subnet mask from the node. If an older node omits it, the client adds known peer addresses, the gateway and advertised routes. To reach the entire network, add its exact prefix to a Through Loft zone or update the node.

A service in `routes.txt` can have several `cidr` lines. The editor displays each network separately. For equal prefixes, manual entries override imports. The node’s network, gateway and selected DNS servers take precedence over matching zone rules. Deleting an imported entry leaves an `ignore` exception in its zone. The client saves live changes after the service confirms them and reapplies saved settings if writing fails. The limits are 256 entries and 16 zones. The client will not overwrite a malformed or oversized file. Correct it and restart the client.

Choose a DNS mode for each profile. Changes apply on the next TUN connection.

- **Windows DNS** keeps the Windows settings (`dns_system: false`).
- **Server DNS** uses the node’s addresses. Windows settings remain in effect if the node supplies none.
- **Custom** accepts a comma-separated list of IPv4 addresses. This option also works with standard Loft connections.

The service adds a /32 route to each selected resolver and checks that Windows routes queries through Wintun. Mixed lists use the IPv4 entries. An IPv6-only list produces an error in the journal. In full tunnel mode with tunnel DNS, WFP restricts port 53 to the tunnel and loopback. Applications with their own encrypted DNS can choose their own resolvers. Zone rules match IP networks. Loft does not choose DNS servers by domain suffix.

The service monitors changes to interfaces and routes. It also checks them every 15 seconds, or every 3 seconds if notifications are unavailable. Enable diagnostics to log rule sources, network and DNS settings, the interface and gateway, and the results of applying, repairing or rolling back changes. Check for internal addresses before sharing the log.

## Limits

- Tests on the build host covered `make test` and linking `loft.exe` and `loft-service.exe` for x86 and x64 with MinGW. The graphical interface was not tested on that host.
- Wintun 0.14.1 has been tested on physical hardware only under Windows 7 SP1 x64. The x86 build has yet to be tested on a physical machine.
- The tunnel and server endpoints use IPv4. Full tunnels restrict external IPv6 even with hold off. Split-only mode allows direct IPv6.
- `%ProgramData%\loft\svc.log` stops at 1 MB. The service does not restart automatically after a failure.
- External IP reflects the Windows route to the probe URL in TUN mode and proxy egress in SOCKS mode. HTTPS requires a compatible TLS configuration on Windows 7.
- About draws the word loft in Segoe UI. The brand SVG is still a text element, so v1 does not stroke outlines.

Decisions are recorded in [`design/DESIGN.md`](design/DESIGN.md) §10.
