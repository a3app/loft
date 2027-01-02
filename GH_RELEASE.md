# loft 1.0.77

**English** · [Русский](#русский) · [中文](#中文)

loft connects devices and networks over TLS 1.3. Applications use a local SOCKS5 proxy or TUN interface. The client multiplexes streams over GET, WebSocket, HTTP/2, QUIC or HTTP/3 and encrypts frames with ChaCha20-Poly1305 by default. You can deploy a CDN or reverse proxy in front of the node. The protocol remains **loft/1.0**. Use `loft://` links to share connections and `kind: loft` in YAML.

Common uses include remote access to a lab network, server administration and site-to-site networking.

**SSTP server in 1.0.77.** Install SSTP server in Packages and enable it on a member card. Show key provides a QR code, a .loft file and manual credentials. Allow TCP 4435 and use a certificate valid for the node hostname.

**Before renewing a certificate with HTTP-01**, check that the domain resolves to a public IP on this server. If the server is behind NAT and has no public IP on its interfaces, use DNS-01 or upload a certificate.

For a standard installation, use the [x64 installer](https://github.com/a3app/loft/releases/download/v1.0.77/loft-windows-1.0.77-x64-setup.exe) or [x86 installer](https://github.com/a3app/loft/releases/download/v1.0.77/loft-windows-1.0.77-x86-setup.exe).

For manual extraction, choose [x64](https://github.com/a3app/loft/releases/download/v1.0.77/loft-windows-1.0.77-amd64-portable.zip), [x86](https://github.com/a3app/loft/releases/download/v1.0.77/loft-windows-1.0.77-386-portable.zip) or [ARM64](https://github.com/a3app/loft/releases/download/v1.0.77/loft-windows-1.0.77-arm64-portable.zip) and open `loft-portable/loft.exe`. The built-in updater uses the other three ZIPs. The Windows checksum list comes with a detached signature, `loft-windows-1.0.77-update.sig`.

## Release files

| Platform | ARM | x86 and other architectures |
|--|--|--|
| macOS app (10.13+, ad-hoc signed) | `loft-macos-1.0.77-arm64.dmg` | `loft-macos-1.0.77-amd64.dmg` |
| macOS CLI | `loft-clients-1.0.77-darwin-arm64.tar.gz` | `loft-clients-1.0.77-darwin-amd64.tar.gz` |
| Linux CLI | `loft-clients-1.0.77-linux-arm64.tar.gz` | `loft-clients-1.0.77-linux-amd64.tar.gz` |
| Node | `loft-node-1.0.77-linux-arm64.tar.gz` · `loft-node_1.0.77_arm64.deb` | `loft-node-1.0.77-linux-amd64.tar.gz` · `loft-node_1.0.77_amd64.deb` |
| Panel | `loft-panel-1.0.77-linux-arm64.tar.gz` · `loft-panel_1.0.77_arm64.deb` | `loft-panel-1.0.77-linux-amd64.tar.gz` · `loft-panel_1.0.77_amd64.deb` |
| Android (sideload, GitHub channel) | `loft-android-1.0.77.apk` · `loft-androidtv-1.0.77.apk` | Same universal APKs |
| Windows portable (GitHub) | `loft-windows-1.0.77-arm64-portable.zip` | `loft-windows-1.0.77-amd64-portable.zip` · `loft-windows-1.0.77-386-portable.zip` |
| Windows automatic updates | `loft-windows-1.0.77-arm64.zip` | `loft-windows-1.0.77-amd64.zip` · `loft-windows-1.0.77-386.zip` |
| Windows setup | — | `loft-windows-1.0.77-x64-setup.exe` · `loft-windows-1.0.77-x86-setup.exe` |
| MikroTik container | `loft-mikrotik-1.0.77-arm64.tar` · `loft-mikrotik-1.0.77-armv7.tar` | `loft-mikrotik-1.0.77-amd64.tar` |
| Keenetic Entware | `loft-ndms-1.0.77-aarch64.ipk` · `loft-ndms-1.0.77-armv7.ipk` | `loft-ndms-1.0.77-mipsel.ipk` |

Checksum files include `loft-clients-1.0.77-SHA256SUMS.txt`, `loft-node-1.0.77-SHA256SUMS.txt`, `loft-panel-1.0.77-SHA256SUMS.txt`, `loft-android-1.0.77-SHA256SUMS.txt`, `loft-windows-1.0.77-SHA256SUMS.txt`, `loft-mikrotik-1.0.77-SHA256SUMS.txt`, `loft-ndms-1.0.77-SHA256SUMS.txt`.

The CLI archives include `loft`, `loft-front`, `loft-probe` and `loft-bench`. The Windows amd64 and 386 builds require Windows 7 SP1 or later. The arm64 build runs on Windows 10 and 11 for ARM. The MikroTik image is also available at `ghcr.io/a3app/loft-mikrotik:1.0.77`. Keenetic packages target Entware aarch64-3.10, armv7-3.2 (soft-float) and mipsel-3.4 (soft-float). Each package has a matching `.sha256` file.

The iOS and Sailfish clients have catalogue entries and prototypes. This release does not include binaries for them.

## Applications and tools

- **macOS app** — menu bar. Named connections, import `loft://` or `.loft`, local SOCKS5 and TUN, split routes, reconnect, failover.
- **Android** — phone `VpnService` and Leanback TV. Named connections, `loft://` / `.loft` import, overlay as one system VPN. GitHub APKs self-update from Dist; Play builds compile the updater out.
- **Windows** — tray client. x86-64 and x86: Windows 7 SP1 and later. arm64: Windows 10/11 ARM. Unzip and run. The GitHub build replaces the files in the installation directory with those at the root of the update ZIP. The Store build updates through Microsoft Store.
- **MikroTik** — RouterOS container. Upload a tar archive created with `docker save`, or pull `ghcr.io/a3app/loft-mikrotik`.
- **Keenetic** — Entware package. Use `opkg install` to install the package for aarch64-3.10, armv7-3.2 (soft-float), or mipsel-3.4 (soft-float). The LAN page is `http://<lan>:8090/`.

| Home | Connections |
|:--:|:--:|
| <img src="https://raw.githubusercontent.com/a3app/loft/main/docs/img/android/en-home.png" alt="loft Android home" width="240"> | <img src="https://raw.githubusercontent.com/a3app/loft/main/docs/img/android/en-conns.png" alt="loft Android connections" width="240"> |

<img src="https://raw.githubusercontent.com/a3app/loft/main/docs/img/android/en-tv.png" alt="loft on Android TV" width="640">

- **loft / loft-front** — Command-line clients with the same transports as the app.
- **loft-node** — controller or relay. Debian package or POSIX tarball. Decoy splice, borrowed-cert mask, signed roster and address lists, member keys.
- **loft-panel** — web admin on the node: wizard, members, packages, domains, release updates.
- **loft-probe / loft-bench** — overlay ICMP/TCP/HTTP checks and GET/WS throughput.

## Release history

These notes describe each version at the time of release. All use **loft/1.0**. For current downloads, see the release files above.

## 1.0.77

- The optional Accel-PPP server runs in a private network namespace. Loft assigns IPv4 and DNS from the primary untagged segment and applies inter-segment ACLs. ACL changes close active SSTP sessions.
- The switch shows SSTP devices and traffic. TCP and UDP port forwarding can target a specific account. Each login supports one active connection. Reissuing a key changes the device selector.

## 1.0.76

- Reset, Journal and About stay below the tab frame. Only the settings inside the page scroll when you shrink the window.
- On small displays the System layout reduces spacing, then moves descriptions into tooltips. Hover over a control to read its description.

## 1.0.74

- The panel sends HTTP-01 probes only to public IP addresses assigned to this server. It ignores proxy settings and does not follow redirects.
- Connection logs and loft-bench reports use error categories instead of raw server replies. Keenetic session status files are accessible only to their owner.
- The SSTP client rejects TLS versions below 1.2. The macOS installer verifies the KeeneticOS certificate and no longer falls back to HTTP.
- Shadowsocks 2022 reuses a bounded buffer for large writes and counts only fully written chunks.

## 1.0.73

- Loft devices accept TCP, UDP and ping subject to VLAN and ACL rules. Device-specific forwarding works on shared ports.
- The panel distinguishes member profiles from proxy links. Windows accepts longer profiles, including those with long server names.

## 1.0.72

- VLESS with REALITY and Vision (TCP 4433 by default), Trojan with node TLS (TCP 4434) and Shadowsocks 2022 (TCP and UDP 8388) authenticate through Xray. The node applies member admission, VLANs, ACLs, DNS and egress policies. Check these ports on your firewall.
- Each member and protocol pair shares a switch session. Its lease starts with the first flow and expires after 30 seconds of inactivity. A proxy profile cannot distinguish devices sharing a link. Use a native Loft client for incoming port forwarding and ICMP.
- The panel checks service startup, preserves existing VLESS UUIDs on upgrade and reconciles assigned profiles. Revoking a protocol closes its flows. Reissuing the member key rotates the links.

## 1.0.71

- Shared ports support separate rules for individual devices. When a device disconnects, another device using the same profile or IP will not receive its traffic.
- Open a switch port to see connected devices, addresses, platforms and device IDs. Older clients count towards the total. Update them to select them individually.
- The panel owner can configure HTTP, HTTPS, TLS, RDP, TCP, UDP and IP protocol forwarding. Check the source restrictions before enabling a public rule.

## 1.0.70

- On small Windows screens, Loft reduces the spacing between settings while keeping the text and switches at their usual size.
- With the Loft theme, only the list scrolls. Reset, the tabs, Journal and About stay in place. Page Up and Page Down keep one row in view.
- Windows tests cover both appearances on x64 and x86 with a 1024 × 768 desktop at 100%, 125%, 150% and 200% scaling.

## 1.0.69

**Windows 1.0.69** brings native Windows controls to every window and the tray menu in **System** mode. Resize windows, navigate with Tab and open profile and language submenus from the tray. Choose **Settings → General → Appearance** to switch between **Loft** and **System**. Open forms keep their text and selection. Loft remains the default.

- The Windows System appearance uses standard window frames, tabs, checkboxes, lists, scrollbars and tray menus.
- In the System profile list, select a profile and use the buttons below the list to connect, disconnect or edit it. Selecting a row leaves running connections unchanged.
- Windows tests cover both appearances on x86 and x64 at 100%, 125%, 150% and 200% scaling, including keyboard navigation, tray menus and access to controls after scrolling.

## 1.0.68

**Windows 1.0.68** keeps the first tunnel running when a second Wintun adapter is added on Windows 7. The main window and tray now show upload ↑ and download ↓ speeds for each connection, including small transfers. When SOCKS5 is disabled, its row says “off”. Deleting a profile also clears the old selection file if it points to that profile.

Update the Windows client and tunnel service together to get the adapter fix.

**macOS 1.0.68** gives profile names more room by hiding the startup badge for manual connections.

- The Windows service reopens Wintun packet rings after an adapter change on Windows 7. Profiles on the same subnet can share a server and DNS resolver while keeping distinct local addresses.
- Desktop clients measure traffic from the first second and account for delayed samples. Windows shows independent rates for each session and follows the shared SOCKS5 port when it changes owners.
- Windows removes a matching legacy `active` file in the same transaction as the profile, encrypted key and session. A failed deletion restores the previous state.

## 1.0.67

- Enlarged Loft QR codes are easier to scan. They align with physical pixels and resize when the window changes size or the device rotates.
- The panel applies the saved link and activity indicator mode on the first switch view after sign-in, including when opening a bookmarked segment.
- The horizontal scroll area leaves room for the gold highlight on all four sides of a port when you hover over it.

## 1.0.66

**Node 1.0.66** fixes a deadlock that could stop traffic and leave the panel showing stale connections when the node refreshed its status during a gateway ping over GET.

**Panel 1.0.66** adds a contour around the logo in Loft connection QR codes. In Settings, choose Loft, brass, a transparent custom logo or no logo. Click a code to enlarge it. Existing keys keep working.

- The node takes a snapshot of the peer table before reading GET session details. A gateway echo reply can proceed while the panel reads peer status.
- The panel follows the outline of the selected logo and limits the area it covers. It uses a plain QR code for links that need the extra capacity.
- Preview changes with a sample link in Settings. Open an enlarged QR code from a member's key or the setup wizard.

## 1.0.65

**Windows 1.0.65** lets you run several TUN profiles at once. Each profile gets its own Wintun adapter, routes and DNS settings. The star marks the primary tunnel. With failover enabled, another active tunnel can take over the default route without reconnecting.

Update the Windows app, core and tunnel service together. Each active tunnel needs a different local IPv4 address.

- Windows supports up to eight simultaneous sessions, including multiple TUN profiles. The service keeps each idle adapter for reuse across reconnects and profile renames until profile deletion, service shutdown or cache eviction.
- More specific routes win. When profiles advertise the same prefix or DNS address, the earlier connection takes priority. Disconnecting one profile preserves the routes and packet filters needed by the others.
- The shared SOCKS listener can move to a running session. Updates preserve the tunnel priorities and local SOCKS ports.

## 1.0.64

- On macOS, startup cleanup checks for a loopback blackhole before removing a default route. After an in-app update, Loft attempts to restore a missing default route when the kill switch is off and there is no pair of /1 default routes.
- Journal buttons keep their icons in two columns during presses and copy confirmation.

## 1.0.63

**Panel 1.0.63** shows loading progress and offers a retry button if loading fails again. The switch and its menu use a regular-weight gold T for tagged VLANs.

**Windows 1.0.63** reconnects active profiles after an in-app update and logs DNS fallback. **macOS 1.0.63** shows download and installation progress on both update buttons.

- The panel revalidates cached files and loads translations on demand. A slow overview no longer delays other sections.
- At startup, the panel retries interrupted script downloads and read requests.

## 1.0.62

**VLAN support in 1.0.62**. A port can join one untagged segment and multiple tagged segments. Loft routes IPv4 traffic through the tunnel. Update the node and client before adding VLANs. Older clients use only the untagged segment.

- Assign VLANs in the switch grid and route each segment through its own IPv4 address.
- The switch scrolls more smoothly, the sidebar collapses on narrow screens, and the panel retains the restore status after a restart.

## 1.0.61

### Windows

- The service refreshes the IPv4 path cache when it changes routes, including during rollback and disconnect. Windows 7 could keep sending traffic to `1.1.1.1` over the physical adapter. Update both the app and the service.
- Link checks now read the local route table. They no longer open connections to public DNS addresses outside the tunnel.

### DNS

- The built-in TUN resolver sends queries through the tunnel. It tries Cloudflare (`1.1.1.1`), then Google (`8.8.8.8`) on timeout, connection failure, SERVFAIL or REFUSED. The backup takes priority for 30 seconds. Both providers may see queried names. NXDOMAIN and successful empty replies are final.
- Without a session, gateway queries stay local. Concurrent requests with the same DNS ID get their own replies. Explicit DNS addresses are preserved.
- The node defaults to Cloudflare and Google over HTTPS. An explicit `dns.upstream` list takes precedence.

### macOS

**macOS 1.0.61** aligns Journal button icons with their labels.

- The Journal shows a checkmark for 1.5 seconds after a successful copy.

## 1.0.60

### Windows

- The service waits up to five seconds for Wintun and its IPv4 address to become usable, then checks the route to each tunnel DNS server. Logs show how long each step took and which interface Windows chose.
- When DNS settings are applied or restored through the registry, the service passes the Wintun adapter GUID to Windows. This fixes the `notify=87` warning on Windows 7.
- The wider Journal wraps messages and long URLs. The Loft theme has a narrow scrollbar. Scrolling up or selecting text keeps your place as new events arrive. Copy and Export preserve the original line breaks. Export saves up to 400 entries as UTF-8.
- About uses the same “Made with love ♥ by A³” credit and pixel heart as the Mac app.

### macOS

- Profile startup icons now align with text height. A cursor means manual startup, a bolt means always connect and a bolt with an A means remember the previous state.

## 1.0.59

### Windows

**Windows 1.0.59** refreshes the settings, profile editor and tray. Choose **Settings → General → Appearance** to switch between **Loft** and **System**. System uses Windows colours and checkboxes without animation. You can change the appearance while connected. The simplified interface is a separate setting.

- Loft uses rounded switches and buttons. Labels wrap, and you can click anywhere in a settings row. The taskbar, speed units, language and protocol selectors open lists of choices.
- System appearance uses Win32 controls drawn in system colours. It works independently of the simplified interface. Loft also skips switch animations over Remote Desktop and when Windows animations are off.
- Tested the windows and tray on x86 and x64 at 100%, 125%, 150% and 200% scaling.

### macOS

**macOS 1.0.59** restores the profiles connected before an update from **About**, including those started manually.

**Upgrading from 1.0.58 on Mac?** If you start this update from About, you may need to reconnect once. The fix applies to updates started from 1.0.59 onward.

- About and the automatic update prompt now share the same restart logic. If you have disconnected all profiles, Loft stays disconnected after the update. The next normal launch follows each profile’s startup preference.
- In the editor and connection menus, a circled minus marks **Don’t connect**, a bolt marks **Always connect** and a clock marks **Remember state**.

## 1.0.58

### macOS

- Set a startup preference for each profile in the editor or connection menu. A lightning bolt marks profiles that always connect. A clock marks profiles that remember their state. Disconnecting manually clears that state. Losing the network preserves it.
- New and imported profiles start manually. Startup preferences stay on this Mac. If automatic connection was enabled before the update, Loft carries it over to the selected profile.
- In multiple connection mode, all eligible profiles connect. In single connection mode, Loft prefers the last remembered profile, then the selected always-on profile, then the first always-on profile by name.
- The automatic update prompt restores the connections that were active before the restart. Version 1.0.59 extends this to About.

## 1.0.57

### macOS

- **macOS 1.0.57** fixes an issue where a profile filename could contain an access key. On first launch, Loft renames profiles and session files with random UUIDs. Migration preserves the selected profile, saved labels and connection settings. If interrupted, it resumes on the next launch.
- Export suggests a UUID filename. Saved YAML and exported `.loft` files still contain credentials. If someone else saw an old filename containing your key, replace that key.
- To connect the selected profile once at startup, quit Loft and run `open -a Loft --args --connect`. The automatic connection setting stays unchanged.

## 1.0.56

### Windows

If your portable client reports that another copy manages the service, check whether you have the old `Program Files\Loft\loft-svc.exe`. Disconnect the old client, turn off traffic blocking and exit it. Open the new portable client, choose **Settings → Route → Update service** and approve the Windows prompt once. The button appears only for a recognized legacy installation. Update the desktop and core together.

- The portable app can migrate a legacy service and Wintun to `Program Files\Loft Tunnel`. It checks that the tunnel and traffic hold are off, verifies the new service and attempts to restore the previous service if startup fails. Other current installations keep control of their services.
- Review names, servers, TUN and SOCKS before importing. Exact duplicates are skipped. Opening a file or link keeps your selection and skips automatic connection on that launch. SOCKS listeners are limited to loopback.
- Fixed multi-profile YAML imports, per-transport paths, explicit ports and credentials in SSTP, Trojan and VLESS links. On loading an old profile, Loft moves URL credentials into Windows DPAPI. If keys conflict, Loft skips the profile and retains the original file. Exported profiles still include the secret.
- The desktop sends the key to the core through a private pipe. Interrupted batches recover on startup. Deleting a profile also removes its saved key and session file. Starting another copy preserves existing file associations and startup registrations.

## 1.0.55

### Windows

- **Windows 1.0.55** lets you choose system DNS, the node's DNS or your own IPv4 resolvers in each profile. Reconnect TUN to apply the change. The service verifies the route to each selected resolver through Wintun.
- Manual routes take priority over imported rules for identical subnets. Removing an imported route saves an exclusion. The service restores missing routes and DNS settings, and diagnostics show where rules came from and which took effect.
- In full tunnel mode, WFP blocks external IPv6 traffic and, when tunnel DNS is configured, port 53 outside the tunnel except on loopback. Split mode still allows direct IPv6.
- After a connection drops, a new core keeps the profile identity and starts fresh streams. This fixes a timeout on the first SOCKS request after reconnecting.

### Node

- Nodes can now tell Windows the overlay prefix. With an older node, Loft routes known peers, the gateway and advertised networks. To reach the entire overlay, update the node or add the exact subnet to the tunnel rules.

## 1.0.54

### Windows

- **Windows 1.0.54** lets you install the tunnel service before creating a profile. In **Settings → Route → Tunnel service**, you can install, move or remove the service that belongs to this copy of Loft. Disconnect and release the traffic block before removal.
- A portable app in a user-writable folder keeps only the service and Wintun in `%ProgramFiles%\Loft Tunnel\bin`. The desktop and the service each check the signed update. The desktop replaces its own files, and the service replaces the protected files.
- If the new app fails to start, both sides roll back. A restarted service can accept another update while the previous update channel is still open.
- TUN now uses the same IPv4 addresses for routes and connections. Loft limits DNS and connection attempts, refreshes routes when the network changes and retries temporary failures up to eight times. The journal shows the adapter and the duration of each attempt. A manual disconnect or an explicit authentication rejection stops retries.

## 1.0.53

### Windows

- Choose **Language** in the tray menu to see the list in the same window. Select **← Back** or press Left or Esc to return. The language picker in Settings still opens separately.
- Checkmarks have a dedicated column. The **Split routing** label stays aligned when you turn the option on or off.
- If the Loft service is missing, a TUN connection offers **Install service** in the main window, tray panel and right-click menu. Repeated attempts add only one warning to the log. After installation, Loft retries only if the same TUN profile is still selected. SOCKS works without the service.
- Automatic interface selection now prefers the usable physical IPv4 default route with the lowest Windows metric. Loft also recognizes physical adapters named `Local Area Connection` on older Windows systems.

## 1.0.52

### Windows

- In **Windows 1.0.52**, open **About** and select **Check for updates** to see whether you have the latest version. If an update is available, the button shows the target version. Select it again to install. You can reopen the window to follow the download or retry after an error.
- Only automatic checks at startup display a separate update prompt. Turning off startup checks leaves manual checks available.
- On Windows 7, the tray icon now has a copper outline and a status light. Loft restores the icon after Explorer recreates the taskbar. Click once for status, double-click for the main window or right-click for the menu.
- Choose a profile and use its own connect, disconnect or edit button. You can also disconnect all active sessions. Renaming a profile keeps its saved key.
- Scroll long lists with the mouse wheel or Page Up and Page Down. Use Tab or the arrow keys to reach controls and Escape to close tray menus.

## 1.0.51

### Windows

- Fixed a Windows 7 crash when reopening the tray menu or changing focus. Service requests run in the background so the window stays responsive.
- One connection owns the tunnel. Loft confirms the packet pipe and network settings before showing Connected. Late replies from a previous connection cannot close a new tunnel.
- Failed network changes roll back. If the desktop exits or the packet pipe breaks, the service removes its own routes and restores adapter DNS. A connected backup profile can take over when failover is enabled.
- SSTP, VLESS and Trojan can use the Windows service’s Wintun adapter.
- With hold enabled, temporary Windows Filtering Platform rules block outbound IPv4 and IPv6 after disconnection, except loopback. Reconnection allows port 53 and the server addresses. Stopping the service removes these filters, including during updates and restarts.

The Windows control protocol is now v2. The network protocol remains **loft/1.0**.

## 1.0.50

### Windows

- The Windows release now includes x64 and x86 installers. The detached signature `loft-windows-1.0.50-update.sig` authenticates the SHA-256 list for both installers and all three ZIPs.
- For an existing service, run the [x64](https://github.com/a3app/loft/releases/download/v1.0.50/loft-windows-1.0.50-x64-setup.exe) or [x86](https://github.com/a3app/loft/releases/download/v1.0.50/loft-windows-1.0.50-x86-setup.exe) installer once. ARM64 is available as a ZIP.
- After the one-time service upgrade, the service checks the signature, ZIP hash, architecture and version before starting a separate worker. Updates in protected installation folders run without a UAC prompt. Copies without their own service keep the existing update path.
- Setup and updates share rollback logic. If the replacement fails or the new client or service does not start, Loft attempts to restore the previous files and service. Uninstall preserves user profiles, unrelated files and the Wintun driver.
- Helpers now live in `bin/` and translations in `lang/`. The app embeds tray images and falls back to English if the selected translation is unavailable.

### Connectivity and routers

- DNS follows active tunnel sessions. GET and SOCKS5 handle pending uploads and connection shutdown more reliably.
- Keenetic packages use the Entware archive format. The Loft panel integrates with the router’s web server and authentication.

## 1.0.49

### macOS

- In multi-profile mode, a slow handshake no longer holds up the next profile.
- Failed GET and WebSocket handshakes retain HTTP status codes such as 504 and 403.
- An early failure no longer generates a spurious 25-second timeout entry.
- The journal drops HTML markup from gateway error pages.

## 1.0.48

### macOS

- The release includes `Loft.app`. The build runs `SetFile -a B` after signing and again on the disk image so Finder recognises the app as a package.
- In the Journal window, Copy and Export appear above the log, and Clear and Back appear below it.
- The journal stores English messages from `loft-front`. The window, clipboard and exported file use the interface language. A GET reset retains the sequence number (for example, `GET seq=12 · the front reset the connection`).

### GET

- `ClampGetDown` and `ClampPadMax` now check the range of each `int` before converting it to `uint32` or `byte`. Setting `LOFT_STAND_PADMAX=256` no longer causes an overflow that restores the default of 8.

## 1.0.47

### macOS

- Clearing or redrawing the Journal no longer crashes the app with SIGILL. The previous combination of `text.string=` and `ensureLayout(for: container)` left gaps in the glyph layout. Filling those gaps in `drawRect` (`okToFillHoles`) triggered AppKit’s `_crashOnException`. The app now replaces the text storage atomically, lays out the affected range with `forCharacterRange` and handles drawing exceptions with `LoftCatch`.
- Export saves the output of `dump()` as a UTF-8 file named `loft-journal.txt`.

## 1.0.46

### GET

- The `get_down` setting in `node.conf` limits the size of a GET response body. The default is 256 KiB and the range is 16 KiB to 1 MiB. The node reports the current limit in Status during the GET handshake.
- In Status, `pad_max` limits concurrent padding requests when the connection is idle. The default is 8. Byte 6 of CmdTune MAY lower this limit. Clients running 1.0.43 ignore the extra bytes and keep their local `padMax` at 4.
- The origin HTTP server no longer sets `TCP_NOTSENT_LOWAT`. The previous 16 KiB limit held GET and WebSocket downloads to about 11 Mbit/s.

## 1.0.45

### GET

- Bidirectional transfers no longer reduce the GET response limit to 96 KiB. For large uploads in Cookie headers, the node already responds without waiting for mux data (`pullHold` is 0). The download limit remains 256 KiB, or 192 KiB with multiple streams.

## 1.0.44

### Keenetic

- The client installs the route through the ISP gateway before connecting. Previously, a pinned Ethernet route without a next hop used 0.0.0.0 as its gateway. The client sent ARP requests for the node directly on the WAN, and publishing the interface with `ndmc` did not repair the route.
- NDM retains the OpkgTun object after `interface down`, so it does not call `create` again. The process opens the persistent `opkgtunN` interface and sets `IFF_UP` before running `ip address`.

### Dist

- GitHub releases now include APKs with a version number at the end of the filename, such as `loft-android-1.0.44.apk`. The publishing script previously required `-ver-` or `_ver_` and skipped these files.

## 1.0.43

### macOS

- TUN now uses the Unix socket `/tmp/loft-tun-<pid>-<fnv>.sock`. Long imported profile IDs could exceed Darwin’s 104-byte `sun_path` limit. In that case `bind` failed and `loft-priv` could not connect, even though the overlay and SOCKS started successfully.

### Panel

- VLESS inbound (Reality + Vision, TCP) listens on a dedicated port, default 4433. The member key dialog issues `vless://` when the VLESS package is on.

### Dist

- Asset names are `loft-<product>-<ver>[-<os>]-<arch>` (`loft-macos-1.0.43-arm64.dmg`, `loft-windows-1.0.43-amd64.zip`, `loft-android-1.0.43.apk`). Debian `.deb` keeps underscores. Updaters still accept the 1.0.42 names.

### Keenetic

- ndmc registers OpkgTun before the process opens the TUN interface. Updates follow the build channel.

## 1.0.42

### Node

- Prometheus metrics at `/metrics` are disabled by default. Set `metrics HOST:PORT` to enable the listener, typically on `127.0.0.1:9101`. An empty value or `off` disables it. The public origin does not serve metrics.

### Panel

- Existing HTTP `/api/` is described in `docs/panel-api.yaml` (OpenAPI 3.1). Scripts use `Authorization: Bearer lpt_…`. No new routes.

### Inner

- IDs 4, 7 and 8 are reserved. No cipher has been assigned to them. GET does not negotiate inner cipher IDs 0, 2, 3 or 5.

### macOS

- Dist DMG packing retries `hdiutil detach` when the volume is busy (hdiutil 16).

### Keenetic

- Entware packages `loft-ndms-1.0.42-{aarch64,armv7,mipsel}.ipk`, each with a `.sha256` sidecar. The panel installs a newer ipk from the latest release when both files are there.

## 1.0.41

### Inner

- AEGIS-128L (RFC 10032) is data-plane id 3. Direct fronts may confirm it after Status. GET never confirms inner 0, 2, 3, 5, or 8.
- Reel-256 has been removed from the main branch. ID 8 remains reserved for an experimental cipher.
- ChaCha20-Poly1305 and AES-256-GCM AEAD objects are kept per session key.

### GET

- The specification now matches the node settings for `plain` and `tight`. The respective concurrency limits are 8 and 16, and the data timeouts are 15 and 6 seconds. Both profiles use a 16 KiB Cookie limit, a 20-second handshake timeout and a maximum mux wait of 1 second on the node. HTTP 413 halves the Cookie limit down to 1024 bytes. Idle padding requests return immediately. Three retries with HTTP 404 for the same GET sequence number invalidate the session ID.

### Node

- The node exposes Prometheus metrics in text format 0.0.4 at `127.0.0.1:9101/metrics`. Set `metrics off` to disable them. The public origin does not serve this endpoint.

## 1.0.40

### Panel

- The member window has a Connections tab: one card per attached device (instance_id, overlay IP, front, path, client address, since, last activity, traffic). The overlay uses instance_id to identify a device. It has no Ethernet layer or MAC addresses.
- The tab used to show mock sample data, so an online member looked empty. `/api/presence` now returns the per-device list the node already writes in node-status.json, instead of collapsing it to one line per member. Program and version stay blank until the node report carries them.

## 1.0.39

### Node

- Fixed a goroutine leak on controllers and relays. For HTTP/1.1 hub connections and masked connections, the single-use listener blocked on a second `Accept` call after handing the connection to the HTTP server. The call now returns when the connection closes. Previously, each WebSocket reconnection left another goroutine waiting.
- Only one standby relay can have `auto_promote` enabled. If two standbys of the same generation took over after a controller outage, both would act as controller. The fencing rule can only resolve conflicts between different generations.

## 1.0.38

### Android

- The launch splash is no longer clipped. On Android 12 and later the system masks the splash icon to a circle; it held the full lockup, so the mark and wordmark ends were cut off. The splash icon is now the mark alone, sized to sit inside the circle.

## 1.0.37

### Android

- The Settings footer links no longer bunch in the middle: Reset sits at the left, Log in the centre, About at the right, each taking an equal third of the width.

## 1.0.36

### Android

- On Android 15 and later the app is drawn edge to edge. Some screens put their top row — a title, the Route lists button, the back arrow — under the status bar and the camera cutout, where it could not be tapped. Every screen now keeps its content below the system bars and above the navigation bar and the keyboard.

## 1.0.35

### Android

- Apps no longer crash while loft is connected with split routing on. Big lists gave the VPN about 7,000 routes, and Android could not deliver a route table that large to apps watching the network. The route table now stays under 1,200 routes: lists that fit are unchanged, larger ones are merged into wider blocks at the edges. Blocked addresses are still checked exactly.

## 1.0.34

### Android — smoothness and stability (UI hangs on Xiaomi HyperOS)

- The VPN session runs on its own thread. The once-a-second poll no longer re-reads the route lists, re-saves the route profiles or rebuilds the notification on the UI thread.
- Route lists and route profiles moved out of shared preferences into their own files, written atomically in the background. Changing one setting no longer rewrites several megabytes of data.
- Settings changes are merged into one tunnel rebuild. Screens redraw only what changed, at most ten times a second.
- The TUN reader no longer leaks a thread on every tunnel rebuild, allocates nothing per packet, and checks the block list by binary search.
- Saved connections are written atomically. A temporary keystore failure at startup can no longer wipe them.
- Apps, Lists, Scan, Share QR, TV and the self-updater do disk, network and system work in the background. On TV, D-pad focus no longer jumps every second.
- Fixed: quick-settings tile on Android 14+, duplicate import after rotation, stop during the handshake, list download racing with edits.
- Every Android source file is commented for newcomers.

### Engine

- The engine no longer retries blocked network interface lookups every second on Android 11 and later.

## 1.0.33

### Dist

- The macOS DMGs use `macos-arm` and `macos-intel`. The Windows ZIPs use `windows-x86-64`, `x86` and `arm64`. CLI and Debian packages keep the Go and Debian architecture names. The updater still accepts older suffixes.
- MikroTik container tarballs (amd64, arm64, armv7) and `ghcr.io/a3app/loft-mikrotik`.

### Android

- The Scan screen accepts multiline text. The Add Connection sheet uses two floating cards, as shown in the prototype.
- Settings, About, and Scan reflow at a large system font.
- The connections list no longer shows the SOCKS port.

### MikroTik / LAN page

- SOCKS5 can be off. LAN gateway is nat (default) or route.

### Node

- Overlay leases survive a restart. Linux TUN is configured over netlink.
- The ping check uses the VLAN member’s own gateway and reports when the member cannot reach the internet.

### macOS

- Georgian UI language.

### Panel

- Set the HELO name and sign in to Roundcube with one click.

## 1.0.32

### Panel

- Deleting a mail domain can also delete the DNS records the panel made for it (MX, mail A/AAAA, SPF, DKIM, DMARC). The confirmation box is checked by default. Hand-made or hand-edited records stay. The `mail.<domain>` certificate goes with the domain.
- Namecheap records now use HostId values. Saved IDs no longer point at other records after a deletion (leftover ACME challenges, the address-change update). Old saved IDs are repaired on the next read of the zone.

### Node

- Built with Go 1.27+, the node turns on HTTP/2 extended CONNECT itself (re-exec once with GODEBUG=http2xconnect=1), so the h2 and l3 fronts keep working.

### Dist

- SHA256SUMS of node, panel and CLI list bare file names, so `sha256sum -c` works in the download folder. CI checks it.

### Android

- Users can submit redacted crash reports as GitHub issues. The interface adapts to larger system fonts, the launcher icon fits within the safe area, and the catalogue no longer opens to a blank screen.

## 1.0.31

### Route profiles

- The lists_inline capability uses bit 30. The mux command CmdLists has ID 13. The node signs the list data together with the profile header. Types 4–6 carry metadata (`dir`, `label`, `dns`). A set with an empty name serves as the profile header.
- Operator profiles (`src=op`) are read-only. Choose **Make a copy** to edit a profile. Share it with a `loft://routes/` link. The panel includes an editor for node lists, and Android stores profiles in `ProfileStore`.

### Android

- Android now supports a block zone, local DNS and per-app tunnel exclusions.
- Lists now support swipe gestures, multiple selection, undo and exclusions.

### Congestion

- The client requests a mode in Hello. The node replies in Status (`off`, `bbr` or `fixed`). QUIC transports switch modes through the a3app/quic-go fork. TCP keeps the kernel default. The installer and the `.deb` package load `tcp_bbr` and allow the loft user to use it.

### Windows

- The Win32 tray client runs on Windows 7 SP1. The portable GitHub build replaces the contents of its own folder during updates. This release adds icons for the app, `.loft` files, the installer, loft-svc and loft-front.

### Mux / panel / macOS

- When a stream closes while data is being sent, the mux no longer writes to the closed channel.
- The panel now supports VLAN isolation, port sorting and switch status lights. The MTProto TLS domain defaults to the node name.
- On macOS, closing one utun interface preserves the other session’s default route.

### P2P / VLESS

- The encrypted P2P handshake omits the LFT preface. ChaCha20-Poly1305 protects the data. Peers reject replayed and stale Hello messages. Witness reports travel over TLS.
- VLESS reads ALPN from the share link. XHTTP uses a single h2 ClientConn in auto and stream-one modes.

## 1.0.30

### VLESS client

- XHTTP `stream-up` is a GET for download and a POST for upload on one HTTP/2 connection. `stream-one` stays a single POST. `packet-up` is refused.
- Vision writes the VLESS header and the empty UUID padding frame in one TLS record. Application data ends padding with command end. Command direct is not sent: Xray would read the TCP under REALITY and the site would see ciphertext. When the server sends direct, the client reads the raw socket.
- Ordinary TLS uses the fingerprint from the share link. The macOS status line follows `xhttp`, `reality`, `vision`, or `tcp`, and the route pin is the host after `@`.

### Fleet

- Draining or removing a relay closes its trunk. Clients on that relay fail over. A drained relay cannot open a trunk again.
- Hello carries `controller_pin`, the controller key the client trusts. The node identifies members that still use the previous key.
- When a standby takes over, Takeover carries the signed generation number of the new controller.
- During key rotation, the panel shows how many connected devices already trust the new controller key.

## 1.0.29

### Inner data cipher

- A direct front may confirm 0 (clear), 1 (ChaCha20-Poly1305), 2 (AES-256-GCM), or 5 (HiAE) after Status. A missing byte is ChaCha. GET stays ChaCha. Node `inner` lists extra ids. ChaCha cannot be turned off. HiAE builds on iOS, Android and macOS need `-tags hiae`. Id 8 is reserved for an experimental data cipher.

### Spec

- §13 lists capability bits, mux commands and status codes, including reserved and experimental ranges.
- §11 covers security considerations and §12 covers privacy.
- Corrected the title of RFC 10024 on the PQ/T hybrid. The X25519MLKEM768 group ID is 4588 (0x11EC).
- Added handshake test vectors.

### GET / transport

- Additional mux lanes can join a live session, even after it switches from GET to another transport.
- The tight profile requests four HTTP/2 connections and responds before the origin’s five-second timeout. Status carries the edge byte.
- The kernel tunes socket buffers automatically. The limit for unsent data is 16 KiB. A full stream can buffer up to 8 MiB before a Reset.
- The client removes sensitive information from WebSocket URLs. After a held session moves, the old connection no longer sends Leave.

### Share

- The authority in a `loft://` link identifies the node. The optional `edge` field contains the absolute URL for the first GET request.

### Panel / egress

- Segments open as tabs, with a per-segment IP. Each VLAN has its own layer 3 settings. The VLAN ID is a configurable property.
- Added a ping check. The available egress checks are ping, TLS, auto and direct.

### macOS / Android

- SOCKS no longer shares the limit of 32 concurrent copy operations. The app retrieves `mask_pub` and excludes the edge host from the 0/1 route.
- Android splash shows the mark and wordmark. TV settings have language chips. `loft-tv.app` and `loft-gtv.app` pack beside `loft.app`.

## 1.0.28

### Android

- Dist publishes signed GitHub-channel APKs: phone `loft-1.0.28-android.apk` (`app.loft.android`) and TV `loft-1.0.28-android-tv.apk` (`app.loft.android.tv`). Flavor `github` has the in-app updater; `store` compiles it out. Asset names include the version.

### GET / fronts

- The client attaches additional mux transports in the background. The overlay status continues to reflect the GET session.
- A GET session through a CDN does not open direct WS, H2, QUIC or H3 connections to the origin.
- Tune404 now uses the same logic as Calm to reduce the number of concurrent requests after repeated HTTP 404 responses.
- In loft-front, `-fronts` advertises additional mux transports in Hello over a single outbound GET connection.

### macOS

- The client uses one outbound GET connection and takes the transport list for Hello from `-fronts`. A CDN host uses GET only.
- Enable each transport separately and share SSTP connections with `sstp://` links.

### Panel

- The Internet section now includes Adapters, External channels and Connection priorities.
- The panel caches channel snapshots. Saving SSTP settings no longer waits for a host snapshot. The panel retries the save when the node reloads its configuration.

### Node

- Origin GET uses the node `cdn:` profile.
- `egress-status.json` is written on load. SSTP initially shows a connection in progress.

## 1.0.27

### Android

- The phone app uses native Java Views and follows the DESIGN prototype, including the Home sparkline, connections list, sheets opened by the floating action button and split routing lists.
- The `tv` build (`app.loft.android.tv`) uses a Leanback interface designed for viewing from a distance. It shares the phone app’s AAR and VpnService.
- `make release` builds ad hoc signed APKs for manual installation. This release removes PLAN.md.
- Emulator `loft.app` pins loft, Browser, Apps (launcher drawer), and Settings.

### GET / CI

- An HTTP 404 from the origin clears the GET session ID. After a wireless outage, the client replaces the GET connection pool. GitHub Actions now deploys the Pages site.

### Panel

- In Settings, choose which fields to include in a `.loft` outbound name. The options are host, member and transport. The default combines member and transport.

## 1.0.26

### Android phone (GET overlay)

- The client handles DNS queries to port 53 on the overlay gateway outside TUN so the browser can resolve names during the 80 ms GET hold. AAAA queries return NODATA until the overlay supports IPv6.
- PreferGo resolver bypasses overlay/private nameservers on protected sockets.
- RoutePlan omits `::/0` without overlay IPv6 (gVisor is IPv4-only).
- The client retains `instance_id` after the process is terminated. The network monitor uses `NOT_VPN`. The client skips socket protection until TUN starts and stops retrying after a permanent authentication failure.
- The foreground service uses the systemExempted type. This release adds the `loft.app` emulator.

### Front / macOS

- Overlay sockets bind to the physical uplink. The Home status indicator displays `auth_bad_key`.
- If TUN fails to start, routing traffic through loft no longer leaves the default route unusable.

### Identity / panel

- Existing member tokens remain valid until the new network settings take effect.
- Member and node edits apply without a Save button.

## 1.0.25

### macOS

- loft-front now starts on macOS 10.13. Go 1.22 and later linked to `SecTrustCopyCertificateChain` from macOS 12, causing dyld to abort before `main`. A standard library overlay uses `SecTrustEvaluate` to eliminate the dependency on those macOS 12.0 Security symbols.
- Routes through loft stay on utun when 0/1 handles default traffic.

### Fronts

- The optional `l3` transport carries batches of AEAD-protected IP datagrams over HTTP/2 CONNECT. It is absent from FrontOrder. GET remains the default.
- A GET-only node no longer listens on UDP.

### Panel

- Overview, My account, zone page, search, help, and the system log are live.
- Connection priorities now include multipath lists, per-channel speed limits and link checks.
- The node’s list of transports now includes `l3`.

## 1.0.24

### Panel

- The panel can keep a copy of each member key so the operator can show the link, QR code or `.loft` file again without issuing a new key. This option is off by default. Turning it off deletes the panel’s copies and leaves `members.keys` on the node intact.
- In the Domain and DNS step, choose Cloudflare, DigitalOcean, Namecheap or manual setup. The wizard adds the provider, zone, A/AAAA and CAA records before saving the names.
- The Domains page now supports zones, records, HTTP-01 and DNS-01.

## 1.0.23

The protocol version remains **loft/1.0**. Auth is DH 0x02 only.

- Omitting `fronts` enables GET only. An empty GET path defaults to `/static/v3/build` (`DefaultGETPath`). An explicit `/static/js` stays unchanged.
- GET rebinds after an egress change without Park.
- A single congested stream no longer blocks the mux. The mux drops datagrams, buffers Data frames temporarily and resets the stream if the backlog persists.
- TUN keeps reading utun when mux or TUN write is congested.
- HMAC-only 0x02 and 0x03 tickets from 1.0.16 are gone. A 1.0.16 client cannot join.
- HTTP/2 and HTTP/3 CONNECT require Match on the tunnel path.

### macOS

- The `-path` option applies only to GET. The client no longer reuses a saved GET cover path for h2 CONNECT.
- At startup, the app uses `libproc` to stop leftover bundled `loft-front` processes. This avoids blocking on output from `ps`.
- `--probe` walks every saved profile and fails closed on an empty overlay.
- The updater treats an HTTP 404 from GitHub’s `/releases/latest` endpoint as “up to date” instead of reporting a network error.

## 1.0.22

- Origin CONNECT is no longer an open TCP proxy. Cap `connect` is off unless `fronts` lists `connect`.
- To resume a held session, the node retains the mux under the authenticated member’s identity and `instance_id`.
- The `rate_bps` setting applies a per-session token bucket to bulk Data/Dgram traffic. The node reloads `network.conf` and `members.keys` on SIGHUP.
- The macOS client now supports split routing exclusions. loft-priv asks for the administrator password once.
- The first Dist packages for the panel include the setup wizard, member management, mail and MTProto (`mtg`).

---

## Русский

[English](#loft-1074) · **Русский** · [中文](#中文)

loft объединяет устройства и сети через TLS 1.3. Приложения передают трафик через локальный прокси SOCKS5 или интерфейс TUN. Клиент мультиплексирует потоки через GET, WebSocket, HTTP/2, QUIC или HTTP/3 и по умолчанию шифрует кадры с помощью ChaCha20-Poly1305. Перед узлом можно разместить CDN или обратный прокси. Версия протокола — **loft/1.0**. Для передачи настроек используйте ссылки `loft://`, в YAML укажите `kind: loft`.

Loft подходит для удалённого доступа к лабораторной сети, администрирования серверов и объединения сетей между площадками.

**Сервер SSTP в 1.0.77.** Установите «Сервер SSTP» в «Пакетах» и включите протокол в карточке участника. В окне «Показать ключ» доступны QR-код, файл .loft и данные для ручной настройки. Откройте TCP-порт 4435 и используйте сертификат для имени ноды.

**Перед продлением сертификата через HTTP-01** убедитесь, что домен указывает на публичный IP-адрес этого сервера. Если сервер находится за NAT и на его сетевых интерфейсах нет публичного адреса, используйте DNS-01 или загрузите сертификат.

Для обычной установки выберите установщик [x64](https://github.com/a3app/loft/releases/download/v1.0.77/loft-windows-1.0.77-x64-setup.exe) или [x86](https://github.com/a3app/loft/releases/download/v1.0.77/loft-windows-1.0.77-x86-setup.exe).

Для ручной установки скачайте архив для [x64](https://github.com/a3app/loft/releases/download/v1.0.77/loft-windows-1.0.77-amd64-portable.zip), [x86](https://github.com/a3app/loft/releases/download/v1.0.77/loft-windows-1.0.77-386-portable.zip) или [ARM64](https://github.com/a3app/loft/releases/download/v1.0.77/loft-windows-1.0.77-arm64-portable.zip) и запустите `loft-portable/loft.exe`. Остальные три ZIP-архива использует программа обновления. К списку контрольных сумм для Windows прилагается отдельная подпись `loft-windows-1.0.77-update.sig`.

## Файлы выпуска

| Платформа | ARM | x86 и другие архитектуры |
|--|--|--|
| Приложение для macOS (10.13 и новее, подпись ad hoc) | `loft-macos-1.0.77-arm64.dmg` | `loft-macos-1.0.77-amd64.dmg` |
| Клиент командной строки для macOS | `loft-clients-1.0.77-darwin-arm64.tar.gz` | `loft-clients-1.0.77-darwin-amd64.tar.gz` |
| Клиент командной строки для Linux | `loft-clients-1.0.77-linux-arm64.tar.gz` | `loft-clients-1.0.77-linux-amd64.tar.gz` |
| Узел | `loft-node-1.0.77-linux-arm64.tar.gz` · `loft-node_1.0.77_arm64.deb` | `loft-node-1.0.77-linux-amd64.tar.gz` · `loft-node_1.0.77_amd64.deb` |
| Панель | `loft-panel-1.0.77-linux-arm64.tar.gz` · `loft-panel_1.0.77_arm64.deb` | `loft-panel-1.0.77-linux-amd64.tar.gz` · `loft-panel_1.0.77_amd64.deb` |
| Android (ручная установка, канал GitHub) | `loft-android-1.0.77.apk` · `loft-androidtv-1.0.77.apk` | Те же универсальные APK |
| Портативная версия для Windows (GitHub) | `loft-windows-1.0.77-arm64-portable.zip` | `loft-windows-1.0.77-amd64-portable.zip` · `loft-windows-1.0.77-386-portable.zip` |
| Автоматическое обновление для Windows | `loft-windows-1.0.77-arm64.zip` | `loft-windows-1.0.77-amd64.zip` · `loft-windows-1.0.77-386.zip` |
| Установщики для Windows | — | `loft-windows-1.0.77-x64-setup.exe` · `loft-windows-1.0.77-x86-setup.exe` |
| Контейнер MikroTik | `loft-mikrotik-1.0.77-arm64.tar` · `loft-mikrotik-1.0.77-armv7.tar` | `loft-mikrotik-1.0.77-amd64.tar` |
| Пакет Entware для Keenetic | `loft-ndms-1.0.77-aarch64.ipk` · `loft-ndms-1.0.77-armv7.ipk` | `loft-ndms-1.0.77-mipsel.ipk` |

Файлы с контрольными суммами — `loft-clients-1.0.77-SHA256SUMS.txt`, `loft-node-1.0.77-SHA256SUMS.txt`, `loft-panel-1.0.77-SHA256SUMS.txt`, `loft-android-1.0.77-SHA256SUMS.txt`, `loft-windows-1.0.77-SHA256SUMS.txt`, `loft-mikrotik-1.0.77-SHA256SUMS.txt`, `loft-ndms-1.0.77-SHA256SUMS.txt`.

В архивы для командной строки входят `loft`, `loft-front`, `loft-probe` и `loft-bench`. Сборкам для Windows amd64 и 386 нужна Windows 7 SP1 или новее, а сборке arm64 — Windows 10 или 11 для ARM. Образ MikroTik также доступен по адресу `ghcr.io/a3app/loft-mikrotik:1.0.77`. Пакеты Keenetic рассчитаны на Entware aarch64-3.10, armv7-3.2 (soft-float) и mipsel-3.4 (soft-float). К каждому прилагается файл `.sha256`.

Для iOS и Sailfish есть прототипы и страницы в каталоге. Готовых сборок для этих систем в выпуске нет.

## Приложения и утилиты

- **macOS**. Приложение в строке меню поддерживает именованные подключения, импорт из `loft://` и `.loft`, локальный SOCKS5, TUN, раздельную маршрутизацию, переподключение и переход на резервное соединение.
- **Android**. На телефоне используется `VpnService`, на телевизоре — интерфейс Leanback. Подключениям можно давать имена и импортировать их из `loft://` и `.loft`. Оверлейная сеть работает через одно системное VPN-подключение. APK с GitHub обновляются через Dist. В сборках для Google Play встроенного обновления нет.
- **Windows**. Клиент работает в области уведомлений. Для x86-64 и x86 нужна Windows 7 SP1 или новее, для arm64 — Windows 10 или 11 для ARM. Распакуйте архив и запустите клиент. Версия с GitHub при обновлении заменяет файлы в каталоге установки содержимым ZIP без вложенной папки. Версия из Microsoft Store обновляется через магазин.
- **MikroTik**. Для запуска контейнера в RouterOS загрузите tar-архив, созданный командой `docker save`, или скачайте образ `ghcr.io/a3app/loft-mikrotik`.
- **Keenetic**. Установите пакет Entware для aarch64-3.10, armv7-3.2 (soft-float) или mipsel-3.4 (soft-float) командой `opkg install`. В локальной сети панель доступна по адресу `http://<lan>:8090/`.

| Главная | Подключения |
|:--:|:--:|
| <img src="https://raw.githubusercontent.com/a3app/loft/main/docs/img/android/ru-home.png" alt="Главный экран loft для Android" width="240"> | <img src="https://raw.githubusercontent.com/a3app/loft/main/docs/img/android/ru-conns.png" alt="Подключения loft для Android" width="240"> |

<img src="https://raw.githubusercontent.com/a3app/loft/main/docs/img/android/ru-tv.png" alt="loft на Android TV" width="640">

- **loft / loft-front** — клиенты командной строки. Поддерживают те же транспорты, что и приложение.
- **loft-node** — контроллер или ретранслятор. Доступен в виде пакета Debian и tar-архива для POSIX. Поддерживает перенаправление на сайт прикрытия, маскировку с заимствованным сертификатом, подписанные списки участников и адресов, а также ключи участников.
- **loft-panel** — веб-панель узла. В ней есть мастер настройки, управление участниками, пакетами и доменами, а также установка обновлений.
- **loft-probe / loft-bench** — утилиты для проверки связи в оверлейной сети по ICMP, TCP и HTTP и измерения пропускной способности GET и WebSocket.

## История выпусков

Здесь описано поведение каждой версии на момент выпуска. Все они используют **loft/1.0**. Файлы текущей версии перечислены выше.

## 1.0.77

- Дополнительный сервер Accel-PPP работает в отдельном сетевом пространстве. Loft выдаёт IPv4 и DNS основного сегмента без тега VLAN и применяет межсегментные ACL. При изменении ACL сессии SSTP завершаются.
- Свич показывает устройства SSTP и трафик. Переадресацию TCP и UDP можно направить на конкретную учётную запись. На логин разрешено одно подключение. После перевыпуска ключа обновите привязку переадресации.

## 1.0.76

- Кнопки «Сбросить», «Журнал» и «О программе» остаются под рамкой вкладок. При уменьшении окна прокручивается только содержимое страницы.
- На небольших экранах в системном оформлении сначала уменьшаются отступы. Если места по-прежнему мало, пояснения появляются при наведении на элемент управления.

## 1.0.74

- Панель отправляет проверочные запросы HTTP-01 только на публичные IP-адреса сетевых интерфейсов этого сервера. При проверке она игнорирует настройки прокси и не следует перенаправлениям.
- В журналах подключений и отчётах loft-bench вместо полных ответов сервера выводятся категории ошибок. Файлы состояния сеансов Keenetic доступны только владельцу.
- Клиент SSTP отклоняет соединения с TLS ниже 1.2. Установщик для macOS проверяет сертификат KeeneticOS и больше не переключается на HTTP.
- При записи больших объёмов данных Shadowsocks 2022 повторно использует буфер ограниченного размера и учитывает только полностью записанные блоки.

## 1.0.73

- Устройства Loft принимают TCP, UDP и ping с учётом VLAN и ACL. На общем порту можно выбрать конкретное устройство для переадресации.
- Панель различает профили участника и прокси. Windows поддерживает длинные ключи, в том числе для серверов с длинными доменными именами.

## 1.0.72

- VLESS, Trojan и Shadowsocks 2022 подключаются через ноду с адресами и правилами доступа своих сегментов. Ссылки и QR-коды доступны в карточке участника.
- Один участник занимает одну сессию на каждый активный протокол. Для входящей переадресации и ICMP нужен клиент Loft.
- Панель проверяет запуск служб, сохраняет действующие UUID VLESS и отзывает доступ при отключении протокола.

## 1.0.71

- Выбор устройства для переадресации по постоянному идентификатору и счётчик активных устройств на свиче.

## 1.0.70

- На небольших экранах Windows расстояние между настройками уменьшается, а размер текста и переключателей остаётся прежним.
- В оформлении Loft прокручивается только список. Кнопки «Сбросить», «Журнал» и «О программе» и вкладки остаются на месте. При прокрутке клавишами Page Up и Page Down одна строка предыдущей страницы остаётся видна.
- В Windows оба варианта оформления проверены на x64 и x86 при разрешении 1024 × 768 и масштабе 100%, 125%, 150% и 200%.

## 1.0.69

**Windows 1.0.69** использует стандартные элементы Windows во всех окнах и меню трея в режиме **«Системное»**. Можно менять размер окон, переходить между полями клавишей Tab и выбирать профиль и язык в подменю трея. Переключайте оформление в разделе **Настройки → Общие → Оформление**. Введённый текст и выделение сохраняются. По умолчанию остаётся **Loft**.

- В системном оформлении используются стандартные рамки окон, вкладки, флажки, списки, полосы прокрутки и меню области уведомлений Windows.
- В системном оформлении выберите профиль и нажмите кнопку подключения, отключения или редактирования под списком. Сам выбор строки не влияет на активные подключения.
- В Windows на x86 и x64 при масштабе 100%, 125%, 150% и 200% для обоих вариантов оформления проверены навигация с клавиатуры, меню трея и доступность элементов после прокрутки.

## 1.0.68

**Windows 1.0.68** сохраняет работу первого туннеля при создании второго адаптера Wintun на Windows 7. В главном окне и трее видны скорости отправки ↑ и приёма ↓ для каждого подключения, даже при передаче небольших объёмов данных. Если SOCKS5 отключён, в его строке отображается «выкл». При удалении профиля клиент также убирает старый файл выбора, если он указывает на этот профиль.

Чтобы применить исправление для адаптеров, обновите клиент и службу туннеля Windows вместе.

**macOS 1.0.68** освобождает место для названий профилей с ручным подключением. Значок автозапуска рядом с ними больше не отображается.

- При изменении состава адаптеров в Windows 7 служба заново открывает кольцевые буферы пакетов Wintun. Профили одной подсети с разными локальными адресами могут использовать один сервер и один DNS-резолвер.
- Настольные клиенты измеряют трафик с первой секунды и учитывают задержки между замерами. В Windows скорость отображается отдельно для каждого сеанса. При передаче общего порта SOCKS5 другому сеансу сведения о порте обновляются.
- В Windows старый файл `active`, если он указывает на удаляемый профиль, удаляется в одной транзакции с профилем, зашифрованным ключом и файлом сеанса. При ошибке восстанавливается прежнее состояние.

## 1.0.67

- Увеличенные QR-коды Loft легче сканировать. Границы ячеек совпадают с физическими пикселями экрана. Размер кода меняется при повороте устройства и изменении размера окна.
- Уже при первом открытии коммутатора после входа панель применяет сохранённый режим индикации связи и активности портов, даже если открыть сегмент из закладок.
- В области горизонтальной прокрутки оставлено место для золотистой рамки. При наведении на порт видны все четыре стороны рамки.

## 1.0.66

**Узел 1.0.66.** Устранена взаимная блокировка при одновременном обновлении состояния узла и проверке доступности шлюза через GET. Раньше в этом случае передача данных могла остановиться, а список подключений в панели переставал обновляться.

**Панель 1.0.66** добавляет «Контур» для QR-кодов подключения Loft. В настройках можно выбрать обычный или латунный знак Loft, загрузить свой логотип с прозрачным фоном либо убрать знак. Нажмите на код, чтобы увеличить его. Перевыпускать ключи не нужно.

- Перед чтением сведений о сеансах GET узел делает снимок таблицы соседей. Шлюз может ответить на эхо-запрос, пока панель запрашивает состояние соседей.
- Панель учитывает форму логотипа и ограничивает площадь, которую он закрывает. Если для длинной ссылки нужно больше места, панель выводит QR-код без логотипа.
- В настройках можно увидеть результат на примере тестовой ссылки. Увеличить QR-код можно в окне ключа участника и в мастере настройки.

## 1.0.65

**Windows 1.0.65** позволяет подключать несколько профилей через TUN одновременно. У каждого профиля свой адаптер Wintun, маршруты и настройки DNS. Звёздочка отмечает основной туннель. Если включено автоматическое переключение, другой активный туннель принимает маршрут по умолчанию без переподключения.

Обновите приложение, ядро и службу туннеля вместе. Каждому активному туннелю нужен отдельный локальный IPv4-адрес.

- В Windows можно запустить до восьми сеансов одновременно, в том числе несколько профилей TUN. Служба сохраняет свободные адаптеры для повторного использования после переподключения или переименования профиля. Адаптер освобождается при удалении профиля, остановке службы или вытеснении из кеша.
- Приоритет у маршрута с более длинным префиксом. Если префикс или адрес DNS совпадает, приоритет получает профиль, подключённый раньше. При отключении одного профиля сохраняются маршруты и фильтры пакетов, необходимые остальным.
- Общий порт SOCKS можно передать уже работающему сеансу. При обновлении сохраняются приоритеты туннелей и локальные порты SOCKS.

## 1.0.64

- В macOS перед удалением маршрута по умолчанию при запуске Loft проверяет, что это отбрасывающий маршрут на петлевом интерфейсе. Если после обновления из приложения маршрут по умолчанию пропал, Loft пытается его восстановить при отключённой блокировке трафика и отсутствии двух маршрутов /1.
- Значки на кнопках журнала остаются в двух колонках при нажатии и при подтверждении копирования.

## 1.0.63

**Панель 1.0.63** показывает ход загрузки. При повторном сбое на странице появляется кнопка повтора. На схеме коммутатора и в меню VLAN с тегами отмечены золотистой буквой T обычного начертания.

**Windows 1.0.63** восстанавливает активные подключения после обновления из приложения и записывает в журнал переход на резервный DNS. **macOS 1.0.63** показывает ход скачивания и установки на обеих кнопках обновления.

- Панель повторно проверяет актуальность кешированных файлов и загружает переводы по мере необходимости. Если обзор загружается долго, остальные разделы открываются без задержки.
- При запуске панель повторяет прерванные загрузки скриптов и запросы на чтение.

## 1.0.62

**VLAN в 1.0.62**. Один порт может входить в один сегмент без тега и в несколько сегментов с тегами VLAN. Loft маршрутизирует IPv4 через туннель. Перед добавлением VLAN обновите узел и клиент. Старые клиенты работают только с сегментом без тега.

- Назначайте VLAN в таблице портов коммутатора. Для маршрутизации в каждом сегменте используется отдельный IPv4-адрес.
- Прокрутка коммутатора стала плавнее, на узких экранах боковое меню сворачивается. После перезапуска панель сохраняет результат восстановления.

## 1.0.61

### Windows

- Служба обновляет кеш путей IPv4 при изменении маршрутов, в том числе при откате и отключении. В Windows 7 трафик к `1.1.1.1` мог по-прежнему идти через физический адаптер. Обновите приложение и службу вместе.
- Для проверки связи теперь используется локальная таблица маршрутов. Подключения к публичным DNS-серверам в обход туннеля больше не нужны.

### DNS

- Встроенный резолвер TUN сначала отправляет запросы через туннель в Cloudflare (`1.1.1.1`). При тайм-ауте, ошибке подключения, SERVFAIL или REFUSED он пробует Google (`8.8.8.8`) и следующие 30 секунд обращается к нему первым. Оба провайдера могут видеть запрашиваемые имена. После NXDOMAIN и успешных ответов без записей повторного запроса нет.
- Без активного сеанса запросы к шлюзу обрабатываются локально. Одновременные запросы с одинаковым идентификатором DNS получают отдельные ответы. Явно заданные адреса DNS сохраняются.
- По умолчанию узел использует DNS через HTTPS от Cloudflare и Google. Явно заданный список `dns.upstream` имеет приоритет.

### macOS

В **macOS 1.0.61** значки на кнопках журнала выровнены по тексту.

- После успешного копирования в журнале на 1,5 секунды появляется галочка.

## 1.0.60

### Windows

- Служба до пяти секунд ждёт готовности Wintun и его IPv4-адреса, затем проверяет маршрут к каждому DNS-серверу туннеля. В журнале видны длительность каждого этапа и интерфейс, который выбрала Windows.
- При применении и восстановлении настроек DNS через реестр служба передаёт Windows идентификатор GUID адаптера Wintun. Это устраняет предупреждение `notify=87` в Windows 7.
- Окно журнала стало шире, длинные сообщения и ссылки переносятся по ширине окна. В оформлении Loft появилась тонкая полоса прокрутки. Если прокрутить журнал вверх или выделить текст, при поступлении новых событий положение прокрутки сохраняется. При копировании и экспорте сохраняются исходные переносы строк. Экспорт сохраняет до 400 записей в UTF-8.
- В окне «О программе» появились подпись «Made with love ♥ by A³» и пиксельное сердце, как в версии для Mac.

### macOS

- Курсор означает «Не подключать», молния — «Подключать всегда», молния с буквой A — «Запоминать состояние». Значки выровнены по высоте текста.

## 1.0.59

### Windows

**Windows 1.0.59** обновляет настройки, редактор профилей и меню трея. В разделе **Настройки → Общие → Оформление** можно выбрать **Loft** или **Системное**. В системном режиме используются цвета Windows и флажки без анимации. Оформление можно менять во время подключения. Упрощённый интерфейс включается отдельно.

- В оформлении Loft закруглены кнопки и переключатели. Подписи переносятся по ширине строки. Нажать можно в любом месте строки настройки. Для панели задач, единиц скорости, языка и протокола доступны раскрывающиеся списки.
- В системном оформлении используются элементы Win32 в системных цветах. Упрощённый интерфейс включается отдельно. При работе через удалённый рабочий стол и при отключённой анимации Windows переключатели срабатывают без анимации.
- Окна и меню трея проверены на x86 и x64 при масштабе 100%, 125%, 150% и 200%.

### macOS

**macOS 1.0.59** восстанавливает подключения после обновления через окно «О программе», включая запущенные вручную.

При переходе с 1.0.58 через «О программе» может потребоваться один раз подключиться вручную. Исправление действует при запуске обновления из 1.0.59 и более новых версий.

- Обновление из окна «О программе» и из автоматического уведомления теперь одинаково восстанавливает подключения. Если перед обновлением вы отключили все профили, после перезапуска они останутся отключёнными. При следующем обычном запуске действуют настройки каждого профиля.
- В редакторе и меню подключений минус в круге означает «Не подключать», молния — «Подключать всегда», часы — «Запоминать состояние».

## 1.0.58

### macOS

- Выберите режим запуска для каждого профиля в редакторе или меню подключений. Молния означает «Подключать всегда», часы — «Запоминать состояние». При ручном отключении запомненное состояние сбрасывается, при потере сети сохраняется.
- Новые и импортированные профили подключаются вручную. Настройки запуска хранятся только на этом Mac. Если до обновления было включено автоподключение, Loft переносит эту настройку в выбранный профиль.
- В режиме нескольких подключений запускаются все подходящие профили. В режиме одного подключения Loft сначала выбирает последний запомненный профиль, затем текущий профиль с режимом «Подключать всегда», затем первый по алфавиту профиль с этим режимом.
- При обновлении из автоматического уведомления восстанавливаются подключения, активные перед перезапуском. С версии 1.0.59 это работает и при обновлении из окна «О программе».

## 1.0.57

### macOS

- **macOS 1.0.57** исправляет ошибку, из-за которой ключ доступа мог попасть в имя файла. При первом запуске Loft присваивает профилям и связанным файлам сеансов случайные UUID. Выбранный профиль, заданные названия и параметры подключения сохраняются. Если перенос прервётся, Loft продолжит его при следующем запуске.
- При экспорте Loft предлагает имя на основе UUID. В файлах YAML и экспортированных файлах `.loft` по-прежнему есть ключи. Если прежнее имя файла с ключом стало известно посторонним, замените ключ.
- Чтобы один раз подключить выбранный профиль при запуске, закройте Loft и выполните `open -a Loft --args --connect`. Настройка автоподключения останется прежней.

## 1.0.56

### Windows

Если портативная версия клиента сообщает, что службой управляет другая копия, проверьте, осталась ли старая служба `Program Files\Loft\loft-svc.exe`. В прежней копии отключите туннель, снимите блокировку трафика и закройте приложение. В новой выберите **Настройки → Маршрут → Обновить службу** и один раз подтвердите запрос Windows. Кнопка появляется только для распознанной старой установки. Обновляйте приложение и ядро вместе.

- Портативная версия может перенести старую службу и Wintun в `Program Files\Loft Tunnel`. Loft проверяет, что туннель и блокировка трафика отключены, затем проверяет запуск новой службы. При ошибке он пытается вернуть прежнюю службу. Другие актуальные копии Loft сохраняют управление своими службами.
- Перед импортом проверьте названия профилей, серверы, TUN и SOCKS. Точные дубликаты пропускаются. При открытии файла или ссылки Loft сохраняет текущий выбор и пропускает автоподключение при этом запуске. SOCKS принимает подключения только через петлевой интерфейс.
- Исправлены импорт нескольких профилей из YAML, пути отдельных транспортов, явно заданные порты и обработка учётных данных в ссылках SSTP, Trojan и VLESS. При загрузке старого профиля Loft переносит учётные данные из URL в хранилище Windows DPAPI. При конфликте ключей клиент пропускает профиль и сохраняет исходный файл. При экспорте ключ по-прежнему попадает в файл.
- Приложение передаёт ключ ядру через закрытый канал. При запуске Loft восстанавливает прерванные пакетные операции. Вместе с профилем удаляются его ключ и файл сеанса. Запуск другой копии сохраняет существующие файловые ассоциации и настройки автозапуска.

## 1.0.55

### Windows

- **Windows 1.0.55** позволяет выбрать DNS для каждого профиля. Можно оставить системные настройки, получить адреса от сервера или указать свои IPv4-адреса. После изменения переподключите TUN. Служба проверит маршрут до каждого выбранного DNS-сервера через Wintun.
- Для одинаковых подсетей ручное правило имеет приоритет над импортированным. При удалении импортированного правила Loft сохраняет исключение. Служба восстанавливает пропавшие маршруты и настройки DNS. В журнале диагностики видны источники правил и результат их применения.
- В режиме полного туннеля WFP блокирует внешний трафик IPv6. Если задан DNS туннеля, WFP также блокирует обращения к порту 53 вне туннеля, кроме локальной петли. При раздельной маршрутизации IPv6 может идти напрямую.
- После обрыва связи новый процесс ядра сохраняет идентификатор профиля и заново открывает потоки. Это устраняет тайм-аут первого запроса SOCKS после переподключения.

### Узел

- Узел теперь передаёт префикс оверлейной сети. Со старым узлом клиент добавляет маршруты к известным участникам, шлюзу и объявленным сетям. Для доступа ко всей сети обновите узел или добавьте точную подсеть в зону «Через Loft».

## 1.0.54

### Windows

- **Windows 1.0.54**. В разделе **Настройки → Маршрут → Служба туннеля** можно установить службу без профиля, перенести или удалить службу этой копии Loft. Перед удалением отключитесь и снимите блокировку трафика.
- Если папка портативной версии доступна для записи пользователю, в `%ProgramFiles%\Loft Tunnel\bin` размещаются только служба и Wintun. Приложение и служба независимо проверяют подпись обновления. Приложение заменяет собственные файлы, служба — защищённые.
- Если новая версия не запускается, приложение и служба возвращаются к прежней версии. После перезапуска служба может принять следующее обновление, даже если канал предыдущего обновления ещё открыт.
- Для TUN ядро и служба используют один список IPv4-адресов. При смене сети Loft обновляет маршруты. Время ожидания DNS и подключения ограничено, в журнале видны длительность попытки и выбранный адаптер. При временной ошибке Loft делает до восьми повторов. Ручное отключение и явный отказ в авторизации останавливают повторы.

## 1.0.53

### Windows

- Выберите «Язык» в меню трея. Список откроется в том же окне. Для возврата выберите «← Назад» или нажмите ← либо Esc. В настройках список языков по-прежнему открывается отдельно.
- Для галочек выделена отдельная колонка, поэтому при переключении надпись «Раздельная маршрутизация» остаётся на месте.
- Если служба TUN не установлена, нажмите «Установить службу» в главном окне, в панели трея или в контекстном меню. Предупреждение в журнале появится один раз. После установки Loft повторит подключение, если выбран тот же профиль с TUN. Для SOCKS служба не нужна.
- При автоматическом выборе адаптера Loft отдаёт предпочтение физическому интерфейсу с наименьшей метрикой среди доступных маршрутов IPv4 по умолчанию. Исправлена обработка имени `Local Area Connection` в старых версиях Windows.

## 1.0.52

### Windows

- **Windows 1.0.52**. В окне «О программе» нажмите «Проверить обновления». Кнопка покажет результат проверки или предложит обновиться до конкретной версии. Повторное нажатие запускает установку. В этом же окне виден ход загрузки, а после ошибки можно повторить попытку.
- Отдельное предложение обновиться появляется только при автоматической проверке при запуске. Если её отключить, проверять обновления вручную по-прежнему можно.
- На Windows 7 у значка в трее появилась медная обводка и цветной индикатор состояния. После перезапуска Проводника Loft восстанавливает значок. Один щелчок открывает панель состояния, двойной — главное окно, правый — меню.
- У каждого профиля свои кнопки подключения, отключения и редактирования. Можно отключить все соединения сразу. При переименовании профиля сохраняется ключ.
- Прокручивайте длинные списки колёсиком мыши или клавишами Page Up и Page Down. Для перехода между элементами используйте Tab и стрелки, для закрытия меню трея — Esc.

## 1.0.51

### Windows

- Исправлен сбой меню трея при смене фокуса и повторном открытии в Windows 7. Запросы к службе выполняются в фоне, окно остаётся доступным.
- Туннелем управляет одно подключение. Loft показывает статус «Подключено» после проверки канала передачи пакетов и настроек сети. Запоздалые ответы от прошлого подключения не могут закрыть новый туннель.
- При ошибке изменения сети откатываются. При выходе из приложения или обрыве канала передачи пакетов служба удаляет свои маршруты и восстанавливает DNS адаптера. Если включено автоматическое переключение, подключённый резервный профиль может принять трафик.
- SSTP, VLESS и Trojan могут использовать адаптер Wintun службы Windows.
- В режиме «Без VPN — без интернета» временные фильтры WFP блокируют исходящий IPv4 и IPv6 при разрыве связи, кроме локальной петли. На время подключения разрешены порт 53 и адреса серверов. При остановке службы, в том числе во время обновления или перезагрузки, фильтры снимаются.

Версия протокола управления в Windows — v2. Сетевой протокол по-прежнему **loft/1.0**.

## 1.0.50

### Windows

- В выпуск для Windows вошли установщики x64 и x86. Отдельная подпись `loft-windows-1.0.50-update.sig` удостоверяет список контрольных сумм SHA-256 для обоих установщиков и трёх ZIP-архивов.
- Если служба уже установлена, один раз запустите установщик [x64](https://github.com/a3app/loft/releases/download/v1.0.50/loft-windows-1.0.50-x64-setup.exe) или [x86](https://github.com/a3app/loft/releases/download/v1.0.50/loft-windows-1.0.50-x86-setup.exe). Для ARM64 доступен ZIP.
- После однократного обновления службы она проверяет подпись, хеш ZIP, архитектуру и версию перед запуском отдельного процесса обновления. В защищённых папках обновления проходят без запроса UAC. Копии без своей службы обновляются по-прежнему.
- Установка и обновление используют один механизм отката. Если файлы заменить не удалось или новый клиент либо служба не запускаются, Loft пытается вернуть прежние файлы и службу. При удалении программы сохраняются профили, посторонние файлы и драйвер Wintun.
- Вспомогательные программы перенесены в `bin/`, переводы — в `lang/`. Значки трея встроены в приложение. Если выбранного перевода нет, Loft использует английский.

### Сеть и маршрутизаторы

- DNS-запросы проходят через активные туннели. В GET и SOCKS5 исправлена обработка незавершённых отправок и закрытия соединений.
- Пакеты Keenetic используют формат архивов Entware. Панель Loft работает через веб-сервер и систему аутентификации маршрутизатора.

## 1.0.49

### macOS

- При одновременном подключении нескольких профилей медленное рукопожатие одного профиля больше не задерживает следующий.
- При сбое рукопожатия GET или WebSocket сохраняется код ответа HTTP, например 504 или 403.
- При досрочном обрыве в журнале больше не появляется ложное сообщение о 25-секундном тайм-ауте.
- Из сообщений об ошибках шлюза в журнале удаляется HTML-разметка.

## 1.0.48

### macOS

- В выпуск входит `Loft.app`. Сборка выполняет `SetFile -a B` после подписания и повторно на образе диска, чтобы Finder распознавал приложение как пакет.
- Кнопки «Копировать» и «Экспорт» расположены над журналом, «Очистить» и «Назад» — под ним.
- Журнал хранит сообщения `loft-front` на английском. В окне, буфере обмена и файле экспорта они выводятся на языке интерфейса. При сбросе GET сохраняется порядковый номер, например `GET seq=12 · фронт сбросил соединение`.

### GET

- `ClampGetDown` и `ClampPadMax` проверяют диапазон `int` до преобразования в `uint32` или `byte`. Значение `LOFT_STAND_PADMAX=256` больше не вызывает переполнения со сбросом к значению по умолчанию 8.

## 1.0.47

### macOS

- При очистке и перерисовке журнала приложение больше не завершается с сигналом SIGILL. После `text.string=` и `ensureLayout(for: container)` в раскладке глифов оставались пропуски. При их заполнении в `drawRect` (`okToFillHoles`) срабатывал `_crashOnException` в AppKit. Теперь приложение атомарно заменяет содержимое хранилища текста, пересчитывает изменённый диапазон с помощью `forCharacterRange` и обрабатывает исключения отрисовки в `LoftCatch`.
- При экспорте результат `dump()` сохраняется в файле `loft-journal.txt` в кодировке UTF-8.

## 1.0.46

### GET

- Параметр `get_down` в `node.conf` ограничивает размер тела ответа GET. Диапазон — от 16 КиБ до 1 МиБ, по умолчанию 256 КиБ. При рукопожатии GET узел передаёт текущий предел в Status.
- Поле `pad_max` в Status ограничивает число одновременных запросов с заполнением в режиме простоя. По умолчанию их 8. Шестой байт CmdTune может снизить предел. Клиенты 1.0.43 игнорируют дополнительные байты и сохраняют локальное значение `padMax` равным 4.
- HTTP-сервер источника больше не задаёт `TCP_NOTSENT_LOWAT`. Прежнее ограничение в 16 КиБ снижало скорость загрузки по GET и WebSocket примерно до 11 Мбит/с.

## 1.0.45

### GET

- При двусторонней передаче по GET размер ответа больше не ограничивается 96 КиБ. Когда в заголовках Cookie много исходящих данных, узел и так отвечает сразу, не дожидаясь данных мультиплексора (`pullHold` равен 0). Предел загрузки остался прежним — 256 КиБ для одного потока и 192 КиБ для нескольких.

## 1.0.44

### Keenetic

- До подключения клиент устанавливает маршрут через шлюз провайдера. Раньше в закреплённом маршруте Ethernet без следующего перехода шлюзом становился 0.0.0.0. Клиент отправлял ARP-запросы к узлу напрямую в WAN, а регистрация интерфейса через `ndmc` не исправляла маршрут.
- После `interface down` NDM сохраняет объект OpkgTun, поэтому повторного вызова `create` нет. Процесс открывает постоянный интерфейс `opkgtunN` и устанавливает флаг `IFF_UP` до выполнения `ip address`.

### Dist

- В выпуски на GitHub теперь попадают APK с версией в конце имени, например `loft-android-1.0.44.apk`. Раньше скрипт публикации искал `-ver-` или `_ver_` и пропускал такие файлы.

## 1.0.43

### macOS

- TUN использует сокет Unix `/tmp/loft-tun-<pid>-<fnv>.sock`. С длинными идентификаторами импортированных профилей путь мог превышать ограничение Darwin для `sun_path` в 104 байта. Тогда `bind` завершался ошибкой и `loft-priv` не мог подключиться, хотя оверлейная сеть и SOCKS запускались.

### Панель

- Входящие подключения VLESS (Reality + Vision, TCP) используют отдельный порт, по умолчанию 4433. Если включён пакет VLESS, в окне ключа участника можно получить ссылку `vless://`.

### Dist

- Файлы выпуска именуются по шаблону `loft-<product>-<ver>[-<os>]-<arch>`, например `loft-macos-1.0.43-arm64.dmg`, `loft-windows-1.0.43-amd64.zip` и `loft-android-1.0.43.apk`. Пакеты Debian `.deb` сохранили подчёркивания. Программы обновления по-прежнему распознают имена версии 1.0.42.

### Keenetic

- ndmc регистрирует OpkgTun до открытия интерфейса TUN. Канал обновлений определяется сборкой.

## 1.0.42

### Узел

- Метрики Prometheus по умолчанию отключены. Чтобы открыть доступ к `/metrics`, задайте `metrics HOST:PORT`, обычно `127.0.0.1:9101`. Пустое значение и `off` отключают метрики. На публичном сервере источника они недоступны.

### Панель

- Существующий HTTP API `/api/` описан в `docs/panel-api.yaml` (OpenAPI 3.1). Скрипты передают `Authorization: Bearer lpt_…`. Новых маршрутов нет.

### Внутреннее шифрование

- Идентификаторы 4, 7 и 8 зарезервированы, алгоритмы им не назначены. GET не согласует алгоритмы внутреннего шифрования с идентификаторами 0, 2, 3 и 5.

### macOS

- При создании DMG в Dist команда `hdiutil detach` повторяется, если том занят (код hdiutil 16).

### Keenetic

- Для каждого пакета Entware `loft-ndms-1.0.42-{aarch64,armv7,mipsel}.ipk` публикуется отдельный файл `.sha256`. Панель устанавливает более новый пакет из последнего выпуска, если доступны оба файла.

## 1.0.41

### Внутреннее шифрование

- Для AEGIS-128L (RFC 10032) выделен идентификатор 3. После Status прямые транспорты могут подтвердить его для шифрования данных. GET не подтверждает 0, 2, 3, 5 и 8.
- Reel-256 удалён из основной ветки. Идентификатор 8 оставлен для экспериментального алгоритма.
- Объекты AEAD для ChaCha20-Poly1305 и AES-256-GCM кешируются для каждого ключа сеанса.

### GET

- В спецификации уточнены параметры GET. Для `plain` и `tight` лимиты одновременных запросов составляют 8 и 16, тайм-ауты передачи — 15 и 6 с соответственно. В обоих режимах лимит Cookie равен 16 КиБ, тайм-аут рукопожатия — 20 с, ожидание данных mux на узле — до 1 с. При HTTP 413 лимит Cookie уменьшается вдвое, но не ниже 1024 байт. В режиме простоя узел сразу отвечает на запросы с заполнением. После трёх повторных ответов 404 для одного номера GET клиент сбрасывает sid.

### Узел

- Узел публикует метрики Prometheus в текстовом формате 0.0.4 по адресу `127.0.0.1:9101/metrics`. Для отключения укажите `metrics off`. На публичном сервере источника этот адрес недоступен.

## 1.0.40

### Панель

- На вкладке «Подключения» в окне участника у каждого подключённого устройства своя карточка. В ней видны instance_id, адрес в оверлейной сети, транспорт, путь, адрес клиента, время подключения, последняя активность и объём трафика. Устройство определяется по instance_id. В оверлейной сети нет Ethernet и MAC-адресов.
- Раньше на вкладке были демонстрационные данные и устройства подключённого участника не отображались. Теперь `/api/presence` возвращает список устройств из node-status.json без группировки по участникам. Поля программы и версии остаются пустыми, пока узел не передаст эти сведения.

## 1.0.39

### Узел

- На контроллерах и ретрансляторах устранена утечка горутин. При соединениях с узлом-концентратором по HTTP/1.1 и соединениях с маскировкой одноразовый обработчик передавал соединение HTTP-серверу и зависал на повторном вызове `Accept`. Теперь вызов завершается при закрытии соединения. Раньше каждое переподключение по WebSocket оставляло ещё одну ожидающую горутину.
- Параметр `auto_promote` разрешён только для одного резервного ретранслятора. Если после сбоя контроллера два резервных узла одного поколения одновременно возьмут на себя его функции, оба станут контроллерами. По номеру поколения можно разрешить конфликт только между разными поколениями.

## 1.0.38

### Android

- В Android 12 и новее система обрезает значок на заставке по кругу. Теперь на заставке отображается только графический знак без надписи, и он целиком помещается в круг.

## 1.0.37

### Android

- Внизу экрана настроек Android каждая ссылка занимает треть ширины. «Сброс» находится слева, «Журнал» — по центру, «О приложении» — справа.

## 1.0.36

### Android

- В Android 15 и новее приложение занимает весь экран. Раньше строка состояния и вырез камеры перекрывали заголовки, кнопку «Списки маршрутов» и стрелку возврата, мешая нажимать на них. Теперь содержимое каждого экрана располагается ниже строки состояния и выше панели навигации и клавиатуры.

## 1.0.35

### Android

- Исправлен сбой приложений при раздельной маршрутизации на Android. Из-за крупных списков в таблице VPN было около 7000 маршрутов, и система не могла передать её приложениям, отслеживающим состояние сети. Теперь в таблице меньше 1200 маршрутов. Небольшие списки сохраняются, а в крупных граничные подсети объединяются в более широкие блоки. Блокировка адресов по-прежнему проверяется по точному списку.

## 1.0.34

### Android — устранение зависаний интерфейса в Xiaomi HyperOS

- Сеанс VPN работает в отдельном потоке. При ежесекундном опросе поток интерфейса больше не перечитывает списки маршрутов, не сохраняет профили заново и не пересоздаёт уведомление.
- Списки и профили маршрутов перенесены из общих настроек в отдельные файлы. Запись выполняется атомарно в фоне. При изменении одной настройки больше не перезаписывается несколько мегабайт данных.
- После нескольких изменений настроек туннель перестраивается один раз. Перерисовываются только изменившиеся элементы экрана, не чаще десяти раз в секунду.
- При перестроении туннеля освобождается поток чтения TUN. Для каждого пакета больше не требуется выделять память. Список блокировки проверяется двоичным поиском.
- Подключения сохраняются атомарно. Временный сбой хранилища ключей при запуске больше не удаляет их.
- На экранах приложений, списков, сканирования и отправки QR-кода, а также в версии для телевизоров и программе обновления операции с диском, сетью и системой выполняются в фоне. На телевизорах фокус при управлении пультом больше не перескакивает каждую секунду.
- Исправлены работа плитки быстрых настроек на Android 14 и новее, повторный импорт после поворота экрана, остановка во время рукопожатия и конфликт загрузки списка с его редактированием.
- Во все файлы исходного кода Android добавлены пояснения для новых разработчиков.

### Ядро

- В Android 11 и новее ядро больше не повторяет каждую секунду запросы сведений о сетевых интерфейсах, запрещённые системой.

## 1.0.33

### Dist

- В именах DMG используются `macos-arm` и `macos-intel`, в именах ZIP для Windows — `windows-x86-64`, `x86` и `arm64`. Для утилит командной строки и пакетов Debian сохранились обозначения архитектур Go и Debian. Программа обновления по-прежнему распознаёт старые суффиксы.
- Контейнер MikroTik доступен в tar-архивах для amd64, arm64 и armv7 и в реестре `ghcr.io/a3app/loft-mikrotik`.

### Android

- На экране сканирования можно вставлять многострочный текст. Форма добавления подключения состоит из двух плавающих карточек, как в макете.
- Экраны настроек, сведений о приложении и сканирования адаптируются к крупному системному шрифту.
- Порт SOCKS больше не отображается в списке подключений.

### MikroTik и панель в локальной сети

- SOCKS5 можно отключить. Для шлюза локальной сети доступны режимы nat (по умолчанию) и route.

### Узел

- Узел сохраняет аренду адресов оверлейной сети при перезапуске и настраивает TUN в Linux через netlink.
- Для проверки связи по ping используется шлюз VLAN самого участника. Если у участника нет доступа в интернет, проверка сообщает об этом.

### macOS

- Добавлен грузинский язык интерфейса.

### Панель

- Добавлены настройка имени HELO и вход в Roundcube одним нажатием.

## 1.0.32

### Панель

- При удалении почтового домена панель может удалить созданные ею записи DNS (MX, A/AAAA для почты, SPF, DKIM, DMARC). В окне подтверждения этот флажок по умолчанию установлен. Записи, созданные или изменённые вручную, сохраняются. Сертификат `mail.<domain>` удаляется вместе с доменом.
- Для записей Namecheap используются идентификаторы HostId вместо порядковых номеров в зоне. После удаления записи сохранённые идентификаторы больше не указывают на чужие записи при очистке проверок ACME и обновлении адреса. Старые идентификаторы исправляются при следующем чтении зоны.

### Узел

- Сборки узла на Go 1.27 и новее автоматически включают расширенный HTTP/2 CONNECT для h2 и l3. Для этого узел один раз перезапускается с GODEBUG=http2xconnect=1.

### Dist

- В SHA256SUMS для узла, панели и утилит командной строки указаны имена файлов без путей. Команда `sha256sum -c` работает в каталоге загрузки. Это проверяется в CI.

### Android

- Из приложения можно отправить в GitHub Issues отчёт о сбое без конфиденциальных данных. Интерфейс поддерживает крупный системный шрифт, значок помещается в безопасную область. Исправлен пустой экран при открытии каталога.

## 1.0.31

### Профили маршрутизации

- Флаг lists_inline занимает бит 30, команда мультиплексора CmdLists имеет номер 13. Узел подписывает блок списков вместе с заголовком профиля. Типы 4–6 содержат метаданные (`dir`, `label`, `dns`). Набор с пустым именем служит заголовком профиля.
- Профили оператора (`src=op`) доступны только для чтения. Чтобы изменить профиль, выберите «Создать копию». Поделиться им можно по ссылке `loft://routes/`. В панели есть редактор списков узла, на Android профили хранятся в `ProfileStore`.

### Android

- Появились зона блокировки, локальный DNS и выбор приложений, которые работают в обход туннеля.
- В списках доступны жесты смахивания, выделение записей, отмена действий и исключения.

### Управление перегрузкой

- Клиент запрашивает режим в Hello, узел отвечает в Status (`off`, `bbr`, `fixed`). Для QUIC режим переключается через форк a3app/quic-go. TCP использует настройки ядра. Установщик и пакет `.deb` загружают `tcp_bbr` и разрешают его пользователю loft.

### Windows

- Клиент Win32 для Windows 7 SP1 работает в области уведомлений. Портативная версия с GitHub при обновлении заменяет содержимое своей папки. Добавлены значки приложения, файлов `.loft`, установщика, loft-svc и loft-front.

### Мультиплексор, панель и macOS

- Если поток закрывается во время отправки, мультиплексор больше не пишет в закрытый канал.
- В панели появились изоляция VLAN, сортировка портов и индикаторы коммутатора. По умолчанию домен TLS для MTProto совпадает с именем узла.
- В macOS закрытие одного интерфейса utun сохраняет маршрут по умолчанию другого сеанса.

### P2P / VLESS

- Защищённое рукопожатие P2P проходит без префикса LFT. Данные шифруются с помощью ChaCha20-Poly1305. Повторные и устаревшие сообщения Hello отклоняются. Отчёты witness передаются внутри TLS.
- VLESS получает ALPN из ссылки для импорта. В режимах auto и stream-one XHTTP использует один h2 ClientConn.

## 1.0.30

### Клиент VLESS

- В режиме XHTTP `stream-up` загрузка идёт через GET, отправка — через POST по одному соединению HTTP/2. Режим `stream-one` по-прежнему использует один POST. Режим `packet-up` отклоняется.
- Vision передаёт заголовок VLESS и пустой кадр заполнения с UUID в одной записи TLS. При отправке данных приложения заполнение завершается командой end. Клиент не отправляет direct, иначе Xray читал бы TCP под REALITY, а сайт получал бы шифротекст. Получив direct от сервера, клиент читает данные напрямую из сокета.
- Обычный TLS использует отпечаток из ссылки для импорта. Строка состояния macOS показывает режим `xhttp`, `reality`, `vision` или `tcp`. Маршрут закрепляется за хостом после `@`.

### Управление узлами

- При выводе ретранслятора из эксплуатации или его удалении магистральное соединение закрывается. Клиенты переходят на резервный путь. Выведенный из эксплуатации ретранслятор не может снова открыть магистральное соединение.
- В Hello передаётся `controller_pin` — ключ контроллера, которому доверяет клиент. Узел отмечает, какие участники используют текущий ключ, а какие — прежний.
- После перехода на резервный контроллер сообщение Takeover передаёт подписанный номер поколения контроллера.
- При смене ключа контроллера панель показывает, сколько подключённых устройств уже доверяют новому ключу.

## 1.0.29

### Шифрование данных

- После Status прямой транспорт может подтвердить режим 0 (без шифрования), 1 (ChaCha20-Poly1305), 2 (AES-256-GCM) или 5 (HiAE). Отсутствие байта означает ChaCha. GET использует ChaCha. Поле `inner` узла перечисляет дополнительные идентификаторы. Отключить ChaCha нельзя. Для HiAE в iOS, Android и macOS при сборке нужен флаг `-tags hiae`. Идентификатор 8 зарезервирован для экспериментального алгоритма.

### Спецификация

- В §13 добавлены реестры битов возможностей, команд мультиплексора и кодов состояния с зарезервированными и экспериментальными диапазонами.
- В §11 рассматривается безопасность, в §12 — конфиденциальность.
- Уточнено название RFC 10024 о гибридном обмене PQ/T. Номер группы X25519MLKEM768 — 4588 (0x11EC).
- Добавлены тестовые векторы рукопожатия.

### GET и транспортный уровень

- Дополнительные каналы мультиплексора подключаются к активному сеансу, в том числе после перехода с GET на другой транспорт.
- Профиль tight запрашивает четыре соединения HTTP/2 и позволяет ответить до истечения пятисекундного тайм-аута источника. В Status передаётся байт edge.
- Размер буферов сокетов регулирует ядро. Лимит неотправленных данных — 16 КиБ. При заполнении потока до Reset временно сохраняется до 8 МиБ.
- Из URL подключения WebSocket удаляются чувствительные данные. После переноса удерживаемого сеанса прежнее соединение не отправляет Leave.

### Ссылки для импорта

- В ссылке `loft://` поле authority указывает на узел. Необязательное поле `edge` содержит абсолютный URL первого запроса GET.

### Панель и исходящие подключения

- Сегменты открываются на вкладках. У каждого сегмента свой IP-адрес, у каждой VLAN свои настройки L3. Идентификатор VLAN задаётся как свойство.
- Добавлена проверка доступности по ping. Для исходящих подключений доступны режимы проверки ping, TLS, auto и direct.

### macOS / Android

- На SOCKS больше не распространяется ограничение в 32 одновременные операции копирования. Приложение получает `mask_pub` и не направляет трафик к пограничному серверу через маршрут 0/1.
- На заставке Android знак отображается вместе с названием. В настройках ТВ появились кнопки выбора языка. Вместе с `loft.app` собираются `loft-tv.app` и `loft-gtv.app`.

## 1.0.28

### Android

- Dist публикует подписанные APK канала GitHub с номером версии в имени. Для телефонов — `loft-1.0.28-android.apk` (`app.loft.android`), для телевизоров — `loft-1.0.28-android-tv.apk` (`app.loft.android.tv`). В сборке `github` есть встроенное обновление, из сборки `store` оно исключено.

### GET и другие транспорты

- Клиент подключает дополнительные транспорты мультиплексора в фоне. Состояние оверлейной сети по-прежнему определяется сеансом GET.
- При работе через CDN по GET клиент не подключает WS, H2, QUIC и H3 напрямую к источнику.
- При повторных ответах HTTP 404 Tune404 уменьшает число одновременных запросов по тому же правилу, что и Calm.
- Параметр `-fronts` в loft-front позволяет предложить в Hello дополнительные транспорты мультиплексора для одного исходящего подключения GET.

### macOS

- Используется одно исходящее подключение GET. Список транспортов в Hello задаётся через `-fronts`. Для хоста CDN используется только GET.
- Каждый транспорт можно включать отдельно. Подключениями SSTP можно делиться по ссылке `sstp://`.

### Панель

- В разделе «Интернет» появились «Адаптеры», «Внешние каналы» и «Приоритеты подключений».
- Панель кеширует состояние каналов. Сохранение настроек SSTP не дожидается получения сведений о хосте. При перезагрузке конфигурации узла сохранение повторяется.

### Узел

- При прямом запросе GET к источнику используется профиль `cdn:` узла.
- При загрузке записывается `egress-status.json`. Сначала для SSTP отображается статус «Подключение».

## 1.0.27

### Android

- Интерфейс для телефонов реализован на стандартных компонентах Java Views по макету DESIGN. В нём есть мини-график на главном экране, список подключений, панели по нажатию плавающей кнопки и списки раздельной маршрутизации.
- Сборка `tv` (`app.loft.android.tv`) использует интерфейс Leanback для просмотра с расстояния. Библиотека AAR и служба VpnService общие с версией для телефонов.
- Команда `make release` создаёт APK с подписью ad hoc для ручной установки. Файл PLAN.md удалён.
- В эмуляторе `loft.app` закреплены loft, браузер, список приложений и настройки.

### GET / CI

- При ответе 404 от источника клиент сбрасывает идентификатор сеанса GET. После обрыва радиосвязи пул соединений GET создаётся заново. GitHub Pages развёртывается через Actions.

### Панель

- В настройках можно выбрать, из чего составлять имя исходящего подключения в `.loft`. Доступны хост, участник и транспорт. По умолчанию используются участник и транспорт.

## 1.0.26

### Android для телефонов (оверлейная сеть через GET)

- Клиент отвечает на DNS-запросы к шлюзу оверлейной сети на порту 53 вне TUN. Браузер может разрешать имена при удержании GET на 80 мс. Пока в оверлейной сети нет IPv6, на запросы AAAA возвращается NODATA.
- При работе через защищённые сокеты резолвер PreferGo пропускает DNS-серверы оверлейной и частных сетей.
- Если в оверлейной сети нет IPv6, RoutePlan не добавляет `::/0`. В этой версии gVisor работает только с IPv4.
- Идентификатор `instance_id` сохраняется после завершения процесса. Монитор сети использует `NOT_VPN`. Клиент не включает защиту сокетов до запуска TUN и прекращает попытки подключения после окончательного отказа в аутентификации.
- Служба переднего плана использует тип systemExempted. Добавлен эмулятор `loft.app`.

### Транспорт и macOS

- Сокеты оверлейной сети привязаны к физическому внешнему интерфейсу. Индикатор на главном экране показывает ошибку `auth_bad_key`.
- Если TUN не запустился, выбор маршрутизации через loft больше не нарушает работу маршрута по умолчанию.

### Идентификация и панель

- Старые ключи участников действуют до применения настроек сети.
- Изменения участников и узла применяются без нажатия кнопки «Сохранить».

## 1.0.25

### macOS

- loft-front запускается на macOS 10.13. Начиная с Go 1.22 в бинарный файл попадала ссылка на `SecTrustCopyCertificateChain` из macOS 12, и dyld завершал процесс до `main`. Подмена кода стандартной библиотеки на вариант с `SecTrustEvaluate` исключает из бинарного файла эти символы Security из macOS 12.0.
- Маршруты через loft остаются на utun, когда маршрут 0/1 используется по умолчанию.

### Транспорты

- Дополнительный транспорт `l3` передаёт по HTTP/2 CONNECT сгруппированные IP-дейтаграммы с защитой AEAD. Он не включён в FrontOrder. По умолчанию используется GET.
- Узел, на котором включён только GET, больше не открывает UDP-порт для приёма соединений.

### Панель

- В панели заработали обзор, личный кабинет, страница зоны, поиск, справка и системный журнал.
- В приоритетах подключений появились списки для многопутевой маршрутизации, ограничения скорости по каналам и проверки связи.
- В списке транспортов узла появился `l3`.

## 1.0.24

### Панель

- Хранение ключей участников в панели включается отдельно. Тогда оператор может повторно показать ссылку, QR-код или файл `.loft` без перевыпуска ключа. По умолчанию хранение отключено. При отключении панель удаляет свои копии ключей, файл `members.keys` на узле сохраняется.
- На шаге «Домен и DNS» мастер предлагает Cloudflare, DigitalOcean, Namecheap или ручную настройку. Перед сохранением имён мастер добавляет провайдера, зону и записи A/AAAA и CAA.
- На странице «Домены» доступны зоны, записи, HTTP-01 и DNS-01.

## 1.0.23

Версия протокола по-прежнему **loft/1.0**. Для аутентификации используется только DH 0x02.

- Если `fronts` не указан, используется только GET. При пустом пути GET применяется `/static/v3/build` (`DefaultGETPath`). Явно заданный `/static/js` сохраняется.
- При смене исходящего канала GET заново привязывается без Park.
- Перегрузка одного потока больше не блокирует мультиплексор. Он отбрасывает дейтаграммы, временно буферизует кадры Data и сбрасывает поток, если очередь не сокращается.
- При перегрузке мультиплексора или записи в TUN чтение из utun продолжается.
- Удалена поддержка билетов 0x02 и 0x03 из 1.0.16, защищённых только HMAC. Клиент 1.0.16 подключиться не может.
- Для HTTP/2 и HTTP/3 CONNECT путь туннеля должен пройти проверку Match.

### macOS

- Параметр `-path` действует только для GET. Сохранённый путь прикрытия GET больше не передаётся в h2 CONNECT.
- При запуске приложение через `libproc` завершает оставшиеся процессы встроенного `loft-front`, не дожидаясь вывода `ps`.
- Режим `--probe` проверяет все сохранённые профили и завершает проверку с ошибкой при пустой оверлейной сети.
- Ответ HTTP 404 от `/releases/latest` на GitHub программа обновления трактует как отсутствие обновлений. Сообщение об ошибке сети больше не появляется.

## 1.0.22

- CONNECT на сервере источника больше не работает как открытый TCP-прокси. Возможность `connect` отключена, если в `fronts` не указан `connect`.
- Для возобновления удерживаемого сеанса мультиплексор сохраняется по паре из аутентифицированного участника и `instance_id`.
- Параметр `rate_bps` задаёт ограничение скорости массовой передачи Data/Dgram по алгоритму маркерной корзины отдельно для каждого сеанса. По SIGHUP узел перечитывает `network.conf` и `members.keys`.
- В macOS появились исключения для раздельной маршрутизации. loft-priv запрашивает пароль администратора один раз.
- В первые пакеты панели в Dist вошли мастер настройки, управление участниками, почта и MTProto (`mtg`).

---

## 中文

[English](#loft-1074) · [Русский](#русский) · **中文**

loft 通过 TLS 1.3 连接设备和网络。应用通过本机 SOCKS5 代理或 TUN 接口发送流量。客户端通过 GET、WebSocket、HTTP/2、QUIC 或 HTTP/3 复用数据流，默认使用 ChaCha20-Poly1305 加密数据帧。节点前可部署 CDN 或反向代理。协议版本为 **loft/1.0**。用 `loft://` 链接分享连接，在 YAML 中指定 `kind: loft`。

Loft 可用于远程访问实验室网络、管理服务器或连接不同站点的网络。

**1.0.77 新增 SSTP 服务器。** 在软件包中安装 SSTP 服务器并为成员启用该协议。打开“显示密钥”即可获取二维码、.loft 文件和手动配置凭据。请放行 TCP 4435 端口并使用与节点主机名匹配的证书。

**通过 HTTP-01 续签证书前**，请确认域名解析到本机网络接口上的公网 IP 地址。如果服务器位于 NAT 后面，且网络接口没有公网 IP 地址，请改用 DNS-01 或上传证书。

常规安装请选择 [x64 安装程序](https://github.com/a3app/loft/releases/download/v1.0.77/loft-windows-1.0.77-x64-setup.exe) 或 [x86 安装程序](https://github.com/a3app/loft/releases/download/v1.0.77/loft-windows-1.0.77-x86-setup.exe)。

如需手动解压，请下载 [x64](https://github.com/a3app/loft/releases/download/v1.0.77/loft-windows-1.0.77-amd64-portable.zip)、[x86](https://github.com/a3app/loft/releases/download/v1.0.77/loft-windows-1.0.77-386-portable.zip) 或 [ARM64](https://github.com/a3app/loft/releases/download/v1.0.77/loft-windows-1.0.77-arm64-portable.zip) 压缩包，解压后运行 `loft-portable/loft.exe`。另外三个 ZIP 包供内置更新程序使用。Windows 校验和列表附有独立签名 `loft-windows-1.0.77-update.sig`。

## 下载文件

| 平台 | ARM | x86 及其他架构 |
|--|--|--|
| macOS 应用（10.13 及以上，临时签名） | `loft-macos-1.0.77-arm64.dmg` | `loft-macos-1.0.77-amd64.dmg` |
| macOS 命令行客户端 | `loft-clients-1.0.77-darwin-arm64.tar.gz` | `loft-clients-1.0.77-darwin-amd64.tar.gz` |
| Linux 命令行客户端 | `loft-clients-1.0.77-linux-arm64.tar.gz` | `loft-clients-1.0.77-linux-amd64.tar.gz` |
| 节点 | `loft-node-1.0.77-linux-arm64.tar.gz` · `loft-node_1.0.77_arm64.deb` | `loft-node-1.0.77-linux-amd64.tar.gz` · `loft-node_1.0.77_amd64.deb` |
| 管理面板 | `loft-panel-1.0.77-linux-arm64.tar.gz` · `loft-panel_1.0.77_arm64.deb` | `loft-panel-1.0.77-linux-amd64.tar.gz` · `loft-panel_1.0.77_amd64.deb` |
| Android（手动安装，GitHub 渠道） | `loft-android-1.0.77.apk` · `loft-androidtv-1.0.77.apk` | 同一组通用 APK |
| Windows 便携版（GitHub） | `loft-windows-1.0.77-arm64-portable.zip` | `loft-windows-1.0.77-amd64-portable.zip` · `loft-windows-1.0.77-386-portable.zip` |
| Windows 自动更新 | `loft-windows-1.0.77-arm64.zip` | `loft-windows-1.0.77-amd64.zip` · `loft-windows-1.0.77-386.zip` |
| Windows 安装程序 | — | `loft-windows-1.0.77-x64-setup.exe` · `loft-windows-1.0.77-x86-setup.exe` |
| MikroTik 容器 | `loft-mikrotik-1.0.77-arm64.tar` · `loft-mikrotik-1.0.77-armv7.tar` | `loft-mikrotik-1.0.77-amd64.tar` |
| Keenetic Entware 软件包 | `loft-ndms-1.0.77-aarch64.ipk` · `loft-ndms-1.0.77-armv7.ipk` | `loft-ndms-1.0.77-mipsel.ipk` |

校验和文件包括 `loft-clients-1.0.77-SHA256SUMS.txt`、`loft-node-1.0.77-SHA256SUMS.txt`、`loft-panel-1.0.77-SHA256SUMS.txt`、`loft-android-1.0.77-SHA256SUMS.txt`、`loft-windows-1.0.77-SHA256SUMS.txt`、`loft-mikrotik-1.0.77-SHA256SUMS.txt`、`loft-ndms-1.0.77-SHA256SUMS.txt`。

命令行工具压缩包包含 `loft`、`loft-front`、`loft-probe` 和 `loft-bench`。Windows 版的 amd64 和 386 构建要求 Windows 7 SP1 或更高版本，arm64 构建适用于 ARM 版 Windows 10 和 11。也可从 `ghcr.io/a3app/loft-mikrotik:1.0.77` 获取 MikroTik 镜像。Keenetic 软件包适用于 Entware aarch64-3.10、armv7-3.2（软浮点）和 mipsel-3.4（软浮点），每个包都附有对应的 `.sha256` 文件。

iOS 和 Sailfish 客户端已有原型和目录页面，本次未提供这两个平台的安装包。

## 应用和工具

- **macOS** 菜单栏应用支持为连接命名、导入 `loft://` 链接和 `.loft` 文件、本机 SOCKS5、TUN、分流、重连和故障转移。
- **Android** 手机版使用 `VpnService`，电视版采用 Leanback 界面。支持为连接命名，导入 `loft://` 链接和 `.loft` 文件。整个覆盖网络共用一个系统 VPN 连接。GitHub 版 APK 可通过 Dist 自行更新，Google Play 版编译时移除了内置更新功能。
- **Windows** 客户端在系统托盘中运行。x86-64 和 x86 版支持 Windows 7 SP1 及以上版本，arm64 版支持 ARM 版 Windows 10 和 11。解压即可运行。GitHub 版更新时用 ZIP 包根目录下的文件替换安装目录中的文件。商店版通过 Microsoft Store 更新。
- **MikroTik** 在 RouterOS 容器中运行。可上传 `docker save` 生成的 tar 包，也可拉取 `ghcr.io/a3app/loft-mikrotik` 镜像。
- **Keenetic** 使用 `opkg install` 安装适用于 aarch64-3.10、armv7-3.2（软浮点）或 mipsel-3.4（软浮点）的 Entware 包。在局域网内访问 `http://<lan>:8090/` 即可打开管理页面。

| 主页 | 连接 |
|:--:|:--:|
| <img src="https://raw.githubusercontent.com/a3app/loft/main/docs/img/android/zh-home.png" alt="loft 安卓版主页" width="240"> | <img src="https://raw.githubusercontent.com/a3app/loft/main/docs/img/android/zh-conns.png" alt="loft 安卓版连接" width="240"> |

<img src="https://raw.githubusercontent.com/a3app/loft/main/docs/img/android/zh-tv.png" alt="Android TV 上的 loft" width="640">

- **loft / loft-front** 是命令行客户端，支持的传输方式与应用相同。
- **loft-node** 可充当控制器或中继节点，提供 Debian 包和 POSIX 系统用的 tar 包。支持转接至伪装站点、借用证书进行伪装、为成员和地址列表签名，以及管理成员密钥。
- **loft-panel** 是节点的网页管理面板，提供配置向导、成员管理、软件包和域名管理以及版本更新功能。
- **loft-probe / loft-bench** 用于通过 ICMP、TCP 和 HTTP 检查覆盖网络的连通性，测量 GET 和 WebSocket 的吞吐量。

## 版本历史

以下记录描述各版本发布时的行为。所有版本均使用 **loft/1.0**。当前版本的下载文件见上表。

## 1.0.77

- 可选的 Accel-PPP 服务器使用独立的网络命名空间。Loft 从不带标签的主网段分配 IPv4 和 DNS 并执行网段间 ACL。更改 ACL 时会断开 SSTP 会话。
- 交换机显示 SSTP 设备和流量。TCP 和 UDP 端口转发可以指定账号。每个账号支持一个并发连接。重新签发密钥后请更新设备绑定。

## 1.0.76

- “重置”、“日志”和“关于”按钮固定在选项卡边框下方。缩小窗口时，只有页面内容会滚动。
- 在小屏幕上，系统外观会先缩小间距。如果空间仍然不足，将鼠标悬停在控件上即可查看说明。

## 1.0.74

- 管理面板仅向本机网络接口上的公网 IP 地址发送 HTTP-01 检查请求，忽略代理设置，也不会跟随重定向。
- 连接日志和 loft-bench 报告仅记录错误类别，不再输出服务器的原始响应。Keenetic 会话状态文件仅允许文件所有者访问。
- SSTP 客户端拒绝使用低于 TLS 1.2 的版本。macOS 安装程序会验证 KeeneticOS 的证书，不再回退到 HTTP。
- Shadowsocks 2022 在写入大量数据时复用大小受限的缓冲区，只统计完整写入的数据块。

## 1.0.73

- Loft 设备可以根据 VLAN 和 ACL 规则接收入站 TCP、UDP 和 ping。共享端口支持按设备转发。
- 面板区分成员配置与代理链接。Windows 支持较长的密钥和服务器域名。

## 1.0.72

- VLESS、Trojan 和 Shadowsocks 2022 使用成员所属网段的地址和访问规则。成员设置中提供链接和二维码。
- 每个成员每种协议占用一个会话。入站端口转发和 ICMP 需要使用 Loft 客户端。
- 面板检查服务启动状态，保留现有 VLESS UUID，禁用协议时撤销访问权限。

## 1.0.71

- 支持按设备标识符转发流量，并在交换机端口上显示在线设备数量。

## 1.0.70

- 在 Windows 小屏设备上，设置项之间的间距会缩小，文字和开关保持原有大小。
- 在 Loft 外观下，只有列表会滚动。“重置”、“日志”、“关于”按钮和选项卡位置固定。用 Page Up 或 Page Down 翻页时会保留上一页的一行内容。
- 在 x64 和 x86 版 Windows 上，以 1024 × 768 分辨率和 100%、125%、150%、200% 缩放比例测试了两种外观。

## 1.0.69

**Windows 1.0.69** 在**系统**外观下为所有窗口和托盘菜单采用 Windows 原生控件。可以调整窗口大小，用 Tab 键在控件之间切换，并从托盘子菜单选择配置和语言。在**设置 → 通用 → 外观**中切换外观时，已输入的文字和选区会保留。默认外观仍为 **Loft**。

- 系统外观使用 Windows 原生窗口边框、选项卡、复选框、列表、滚动条和托盘菜单。
- 在系统外观下，选中配置后可用列表下方的按钮连接、断开或编辑。仅选中一行不会改变已有连接。
- 在 x86 和 x64 版 Windows 上，以 100%、125%、150%、200% 缩放比例测试了两种外观下的键盘导航、托盘菜单和滚动后各控件的可用性。

## 1.0.68

**Windows 1.0.68** 修复了在 Windows 7 上创建第二个 Wintun 适配器时第一条隧道可能中断的问题。主窗口和托盘现在会分别显示每个连接的上传 ↑ 和下载 ↓ 速率，即使传输量很小也能显示。停用 SOCKS5 后，对应行显示“关”。删除配置时，如果旧版选择文件指向该配置，客户端也会将其清除。

请同时更新 Windows 客户端和隧道服务，使适配器修复生效。

**macOS 1.0.68** 隐藏了手动连接配置旁的启动标记，为配置名称留出更多空间。

- 在 Windows 7 上，适配器变化后服务会重新打开 Wintun 数据包环形缓冲区。同一子网内的配置可共用服务器和 DNS 解析器，各自保留独立的本地地址。
- 桌面客户端从第一秒开始统计流量，并计入采样延迟。Windows 版分别显示各会话的速率，并在共享 SOCKS5 端口转交给其他会话时更新端口信息。
- 在 Windows 上，如果旧版 `active` 文件指向要删除的配置，客户端会在同一事务中删除该文件、配置、加密密钥和会话文件。删除失败时恢复原状。

## 1.0.67

- 放大后的 Loft 二维码更易扫描。二维码与屏幕物理像素对齐，窗口大小或设备方向变化时会自动调整。
- 登录后首次打开交换机页面时，面板就会应用已保存的链路和活动指示灯模式。从书签直接打开网段也一样。
- 横向滚动区域为端口的金色边框留出空间。悬停在端口上时，四边都清晰可见。

## 1.0.66

**节点 1.0.66** 修复了通过 GET 检测网关连通性时并发刷新状态可能引发的死锁。该问题可能导致流量中断，面板中的连接状态也会停止更新。

**面板 1.0.66** 让 Loft 连接二维码沿标志轮廓留白。在设置中可选择 Loft、黄铜色 Loft、自定义透明背景标志或无标志。点击二维码即可放大。现有密钥仍可使用。

- 节点先为对等节点表创建快照，再读取 GET 会话详情。面板读取对等节点状态时，网关仍能响应回显请求。
- 面板沿标志轮廓留白，并限制标志占用的面积。链接较长、需要更多编码空间时，会改用不带标志的二维码。
- 在设置中可用示例链接预览效果。在成员密钥窗口或配置向导中可放大二维码。

## 1.0.65

**Windows 1.0.65** 支持同时连接多个 TUN 配置。每个配置都有独立的 Wintun 适配器、路由和 DNS 设置。星号标记主隧道。启用故障转移后，另一个活动隧道可以接管默认路由，无需重新连接。

请同时更新 Windows 客户端、核心和隧道服务。每条活动隧道都需要不同的本地 IPv4 地址。

- Windows 最多支持八个并发会话，可同时运行多个 TUN 配置。服务会保留空闲适配器，供重连或配置改名后复用，直至配置被删除、服务停止或适配器被移出缓存。
- 前缀更长的路由优先。多个配置发布相同前缀或 DNS 地址时，先连接的配置优先。断开一个配置后，其他配置所需的路由和数据包过滤规则仍然保留。
- 共享的 SOCKS 监听端口可转交给正在运行的会话。更新时会保留隧道优先级和本地 SOCKS 端口。

## 1.0.64

- 在 macOS 上，Loft 启动清理时会先确认默认路由是指向回环接口的黑洞路由，再将其删除。应用内更新后，如果默认路由缺失、断网保护已关闭且没有分成两条 /1 的默认路由，Loft 会尝试恢复默认路由。
- 按下日志按钮或显示复制成功提示时，图标仍按两列对齐。

## 1.0.63

**面板 1.0.63** 显示加载进度，再次失败时页面会显示重试按钮。交换机视图和菜单用常规字重的金色 T 标记带标签的 VLAN。

**Windows 1.0.63** 在应用内更新后恢复活动连接，并在日志中记录切换到备用 DNS 的情况。**macOS 1.0.63** 的两个更新按钮均显示下载和安装进度。

- 面板会重新验证缓存文件并按需加载翻译。概览页加载缓慢时，仍可打开其他页面。
- 启动时，面板会重试中断的脚本下载和读取请求。

## 1.0.62

**1.0.62 的 VLAN 支持**。一个端口可加入一个不带标签的网段和多个带 VLAN 标签的网段。Loft 通过隧道路由 IPv4 流量。添加 VLAN 前请先更新节点和客户端。旧版客户端只能使用不带标签的网段。

- 可在交换机表格中分配 VLAN。每个网段的流量通过各自的 IPv4 地址路由。
- 交换机视图滚动更流畅，窄屏下侧边栏会自动收起。面板重启后保留恢复状态。

## 1.0.61

### Windows

- 服务会在更改路由时刷新 IPv4 路径缓存，回滚和断开连接时也会刷新。此前 Windows 7 可能继续通过物理网卡向 `1.1.1.1` 发送流量。请同时更新应用和服务。
- 连通性检查改为读取本机路由表，不再从隧道外连接公共 DNS 服务器。

### DNS

- TUN 内置解析器通过隧道先向 Cloudflare（`1.1.1.1`）查询。若超时、连接失败或收到 SERVFAIL、REFUSED，则尝试 Google（`8.8.8.8`），并在接下来的 30 秒内优先使用它。两家提供商都可能看到查询的域名。收到 NXDOMAIN 或成功但无记录的响应后不再重试。
- 没有活动会话时，发往网关的查询在本机处理。并发查询即使使用相同的 DNS ID，也会分别收到响应。手动设置的 DNS 地址保持不变。
- 节点默认使用 Cloudflare 和 Google 的 DNS over HTTPS 服务。手动指定的 `dns.upstream` 列表优先。

### macOS

**macOS 1.0.61** 对齐了日志按钮的图标和文字。

- 复制成功后，日志窗口会显示对勾，持续 1.5 秒。

## 1.0.60

### Windows

- 服务最多等待五秒，待 Wintun 及其 IPv4 地址可用后，逐一检查通往隧道 DNS 服务器的路由。日志记录每个步骤的耗时和 Windows 选择的接口。
- 通过注册表应用或恢复 DNS 设置时，服务会向 Windows 传递 Wintun 适配器的 GUID，解决了 Windows 7 上的 `notify=87` 警告。
- 日志窗口加宽，长消息和网址会自动换行。Loft 外观采用细滚动条。向上滚动或选中文字后，新事件不会改变阅读位置。复制和导出保留原始换行。最多可导出 400 条 UTF-8 编码的记录。
- “关于”窗口采用与 Mac 版相同的“Made with love ♥ by A³”署名和像素心形图案。

### macOS

- 光标表示不连接，闪电表示始终连接，带 A 的闪电表示记住上次的状态。图标与文字高度对齐。

## 1.0.59

### Windows

**Windows 1.0.59** 更新了设置、配置编辑器和托盘菜单。打开**设置 → 通用 → 外观**，可在 **Loft** 和**系统**之间切换。系统模式使用 Windows 配色和复选框，关闭动画。更改外观不会中断连接。简化界面仍可单独设置。

- Loft 外观采用圆角开关和按钮。标签会自动换行，点击设置项的任意位置均可操作。任务栏、速率单位、语言和协议选项均可从下拉列表中选择。
- 系统外观使用按系统配色绘制的 Win32 控件。简化界面可单独设置。通过远程桌面使用或关闭 Windows 动画时，开关也不显示动画。
- 在 x86 和 x64 上，以 100%、125%、150%、200% 缩放比例测试了窗口和托盘菜单。

### macOS

**macOS 1.0.59** 会在通过“关于”窗口更新后恢复更新前的连接，包括手动建立的连接。

从 1.0.58 的“关于”窗口升级时，可能仍需手动连接一次。此修复适用于从 1.0.59 或更高版本发起的更新。

- 从“关于”窗口和自动更新提示安装更新时，重启后的连接恢复逻辑已统一。若更新前已断开所有配置，更新后仍保持断开。下次正常启动时按各配置的启动设置连接。
- 在编辑器和连接菜单中，圆圈中的减号表示“不连接”，闪电表示“始终连接”，时钟表示“记住状态”。

## 1.0.58

### macOS

- 可在编辑器或连接菜单中为每个配置设置启动方式。闪电表示“始终连接”，时钟表示“记住状态”。手动断开会清除已记住的连接状态，网络中断则保留该状态。
- 新建和导入的配置默认手动连接。启动设置只保存在这台 Mac 上。若更新前已启用自动连接，Loft 会将此设置应用到当前选中的配置。
- 多连接模式会连接所有符合条件的配置。单连接模式优先使用上次记住的配置，其次是当前选中且设为“始终连接”的配置，最后按名称排序选择第一个设为“始终连接”的配置。
- 通过自动更新提示安装更新后，会恢复重启前的活动连接。从 1.0.59 起，通过“关于”窗口更新也会恢复连接。

## 1.0.57

### macOS

- **macOS 1.0.57** 修复了访问密钥可能出现在文件名中的问题。首次启动时，Loft 会为已保存的配置及对应的会话文件分配随机 UUID，同时保留当前选择、已设置的显示名称和连接参数。若迁移中断，下次启动时会继续。
- 导出时默认使用 UUID 作为文件名。YAML 和导出的 `.loft` 文件中仍包含密钥。如果其他人看到了含密钥的旧文件名，请更换密钥。
- 如需仅在本次启动时连接所选配置，请先退出 Loft，再运行 `open -a Loft --args --connect`。自动连接设置不会更改。

## 1.0.56

### Windows

如果便携版提示服务由其他副本管理，请检查是否仍有旧版 `Program Files\Loft\loft-svc.exe`。请先断开旧客户端的隧道，关闭断网保护并退出。在新版中选择**设置 → 路由 → 更新服务**，确认一次 Windows 权限请求。仅检测到旧版安装时才会显示此按钮。请一起更新客户端和核心。

- 便携版可将旧版服务和 Wintun 迁移至 `Program Files\Loft Tunnel`。Loft 会确认隧道和断网保护均已关闭，再验证新服务能否启动。若启动失败，会尝试恢复旧服务。其他新版安装仍各自管理自己的服务。
- 导入前可核对配置名称、服务器、TUN 和 SOCKS。完全重复的配置会被跳过。通过文件或链接启动时，Loft 保留当前选择且本次不自动连接。SOCKS 只监听回环接口。
- 修复了多配置 YAML 导入、各传输方式的路径、显式指定的端口及 SSTP、Trojan、VLESS 链接中凭据的处理问题。加载旧配置时，Loft 会将网址中的凭据移至 Windows DPAPI。密钥冲突时跳过该配置并保留原文件。导出文件仍包含密钥。
- 桌面应用通过专用管道向核心传递密钥。启动时会恢复中断的批量操作。删除配置时也会删除已保存的密钥和会话文件。启动其他副本不会更改已有的文件关联和开机启动项。

## 1.0.55

### Windows

- **Windows 1.0.55** 支持为每个配置单独选择系统 DNS、节点提供的 DNS 或自定义 IPv4 地址。更改后请重新连接 TUN。服务会检查到每个所选 DNS 服务器的路由是否经过 Wintun。
- 同一子网的手动规则优先于导入规则。删除导入规则时，Loft 会保留排除项。服务会恢复丢失的路由和 DNS 设置。诊断日志会记录规则来源和应用结果。
- 全局隧道模式下，WFP 会阻止外部 IPv6 流量。设置隧道 DNS 后，除本机回环外，WFP 还会阻止隧道外的 53 端口流量。分流模式仍允许 IPv6 直连。
- 断线后，新核心进程保留配置标识并重新建立数据流，解决了重连后首次 SOCKS 请求超时的问题。

### 节点

- 节点现在会发送覆盖网络的地址前缀。使用旧节点时，客户端会添加已知成员、网关和已通告网络的路由。若需访问整个网络，请更新节点或手动添加准确的隧道子网。

## 1.0.54

### Windows

- **Windows 1.0.54**。在**设置 → 路由 → 隧道服务**中，无需创建配置文件即可安装服务，也可以迁移或卸载当前副本的服务。卸载前请先断开连接并关闭断网保护。
- 如果便携版目录允许用户写入，Loft 只将服务和 Wintun 安装到 `%ProgramFiles%\Loft Tunnel\bin`。桌面应用和服务分别验证更新签名。应用替换自身文件，服务替换受保护的文件。
- 如果新应用启动失败，应用和服务都会回滚。服务重启后，即使上次更新使用的管道尚未关闭，也可以接受下一次更新。
- TUN 路由和核心进程建立的连接使用同一份 IPv4 地址列表。网络变化时，Loft 会刷新路由。DNS 查询和连接尝试设有超时限制，日志记录网卡和耗时。遇到临时故障时最多重试八次，手动断开或服务器明确拒绝认证后停止重试。

## 1.0.53

### Windows

- 在托盘菜单选择“语言”，即可在同一窗口中查看语言列表。选择“← 返回”或按左方向键、Esc 键返回。设置中的语言列表仍单独打开。
- 勾选标记单独占一列，切换“分流”时文字位置保持不变。
- 如果 TUN 连接需要安装 Loft 服务，可在主窗口、托盘面板或右键菜单中选择“安装服务”。多次尝试只记录一次提示。安装完成后，若仍选中同一份启用 TUN 的配置，Loft 会重试连接。SOCKS 无需安装服务。
- 自动选择网卡时，Loft 会优先使用可用的 IPv4 默认路由中路由度量值最低的物理网卡。旧版 Windows 上名为 `Local Area Connection` 的网卡也能正确识别。

## 1.0.52

### Windows

- **Windows 1.0.52**。在“关于”窗口中检查更新，按钮会显示当前已是最新版本，或提示可更新到的版本号。再次点击即可安装。下载进度和错误信息都显示在同一窗口中，失败后可以重试。
- 只有启动时的自动检查会弹出单独的更新提示。关闭自动检查后，仍可手动检查更新。
- Windows 7 的托盘图标增加了铜色轮廓和彩色状态灯。资源管理器重启后，Loft 会恢复托盘图标。单击查看状态，双击打开主窗口，右击打开菜单。
- 每个配置都有独立的连接、断开和编辑按钮，也可以一次断开所有活动连接。重命名配置时保留密钥。
- 用鼠标滚轮或 Page Up、Page Down 键滚动长列表。用 Tab 或方向键切换控件，按 Esc 关闭托盘菜单。

## 1.0.51

### Windows

- 修复了 Windows 7 上托盘菜单在焦点切换或重新打开时崩溃的问题。服务请求在后台执行，窗口可继续操作。
- 隧道由一个连接独占。Loft 确认数据包管道和网络设置就绪后才显示“已连接”。上次连接迟到的响应不会关闭新隧道。
- 网络配置失败时会回滚更改。桌面应用退出或数据包管道中断时，服务会删除自己添加的路由并恢复网卡的 DNS 设置。启用故障转移后，已连接的备用配置可以接管流量。
- SSTP、VLESS 和 Trojan 可使用 Windows 服务的 Wintun 适配器。
- 启用断网保护后，临时 WFP 过滤器会在断线时阻止除回环以外的 IPv4 和 IPv6 出站流量。重新连接期间允许端口 53 和服务器地址。服务停止时过滤器失效，包括更新和重启期间。

Windows 控制协议升级到 v2，网络协议仍为 **loft/1.0**。

## 1.0.50

### Windows

- Windows 版新增 x64 和 x86 安装程序。独立签名 `loft-windows-1.0.50-update.sig` 用于验证两个安装程序和三个 ZIP 包的 SHA-256 校验和列表。
- 已安装旧版服务的用户需先运行一次 [x64 安装程序](https://github.com/a3app/loft/releases/download/v1.0.50/loft-windows-1.0.50-x64-setup.exe) 或 [x86 安装程序](https://github.com/a3app/loft/releases/download/v1.0.50/loft-windows-1.0.50-x86-setup.exe)。ARM64 提供便携 ZIP。
- 服务升级一次后，每次更新都会先检查签名、ZIP 哈希值、架构和版本，再启动独立进程执行更新。在受保护的安装目录中，后续更新不再触发 UAC 提示。没有独立服务的副本仍沿用原更新流程。
- 安装和更新共用回滚机制。若文件替换失败或新客户端、服务无法启动，Loft 会尝试恢复旧文件和服务。卸载时会保留用户配置、其他文件和 Wintun 驱动程序。
- 辅助程序移至 `bin/`，翻译移至 `lang/`。托盘图标已内置于应用中。所选语言不可用时，Loft 会使用英语。

### 网络和路由器

- DNS 查询通过活动隧道发送。改进了 GET 和 SOCKS5 对未完成上传和连接关闭的处理。
- Keenetic 软件包采用 Entware 归档格式。Loft 面板接入路由器的网页服务和身份验证系统。

## 1.0.49

### macOS

- 同时连接多个配置时，一个配置握手缓慢不会再拖延下一个配置的连接。
- GET 或 WebSocket 握手失败时会保留 HTTP 状态码，如 504、403。
- 连接提前失败时，日志不再误报 25 秒超时。
- 日志会过滤网关错误页中的 HTML 标记。

## 1.0.48

### macOS

- 发布包包含 `Loft.app`。构建脚本签名后执行 `SetFile -a B`，再对磁盘映像中的应用执行一次，以便 Finder 将其识别为应用程序包。
- “复制”和“导出”位于日志上方，“清除”和“返回”位于下方。
- 日志以英语保存 `loft-front` 消息。窗口、剪贴板和导出文件使用界面语言。GET 连接重置时保留序列号，例如 `GET seq=12 · 前置重置了连接`。

### GET

- `ClampGetDown` 和 `ClampPadMax` 在将 `int` 转换为 `uint32` 或 `byte` 前检查取值范围。设置 `LOFT_STAND_PADMAX=256` 后，不再因溢出而恢复默认值 8。

## 1.0.47

### macOS

- 清空或重绘日志时，应用不再因 SIGILL 退出。此前连续调用 `text.string=` 和 `ensureLayout(for: container)` 会使部分字形未完成布局。`drawRect` 补全布局时（`okToFillHoles`）会触发 AppKit 的 `_crashOnException`。现在应用会以原子操作替换文本存储内容，用 `forCharacterRange` 重新布局受影响的范围，并用 `LoftCatch` 处理绘制异常。
- 导出时，`dump()` 的输出会以 UTF-8 编码保存到 `loft-journal.txt`。

## 1.0.46

### GET

- `node.conf` 中的 `get_down` 限制 GET 响应体大小，默认值为 256 KiB，范围为 16 KiB 到 1 MiB。节点在 GET 握手期间通过 Status 告知当前上限。
- Status 中的 `pad_max` 限制空闲时的并发填充请求数，默认值为 8。CmdTune 的第 6 个字节可调低上限。1.0.43 客户端忽略新增字节，本地 `padMax` 仍为 4。
- 源站 HTTP 服务器不再设置 `TCP_NOTSENT_LOWAT`。此前的 16 KiB 限制将 GET 和 WebSocket 下载速率压到约 11 Mbit/s。

## 1.0.45

### GET

- GET 双向传输不再将响应体限制为 96 KiB。Cookie 头携带大量上行数据时，节点会直接响应，无需等待 mux 数据（`pullHold` 为 0）。下载上限仍为 256 KiB，多流时为 192 KiB。

## 1.0.44

### Keenetic

- 客户端在连接前设置经运营商网关的路由。此前固定的以太网路由若未指定下一跳，就会采用 0.0.0.0 作为网关，导致客户端直接在 WAN 上为节点发出 ARP 请求。用 `ndmc` 注册接口也无法修正路由。
- 执行 `interface down` 后，NDM 保留 OpkgTun 对象，不会再次调用 `create`。进程打开持久接口 `opkgtunN`，在执行 `ip address` 前设置 `IFF_UP`。

### Dist

- GitHub 发布包现在也包含文件名以版本号结尾的 APK，例如 `loft-android-1.0.44.apk`。此前发布脚本只匹配 `-ver-` 或 `_ver_`，会跳过这类文件。

## 1.0.43

### macOS

- TUN 改用 Unix 套接字 `/tmp/loft-tun-<pid>-<fnv>.sock`。导入的配置 ID 过长时，路径可能超出 Darwin 对 `sun_path` 的 104 字节限制，导致 `bind` 失败。此时覆盖网络和 SOCKS 虽已启动，`loft-priv` 却无法连接。

### 面板

- VLESS 入站连接（Reality + Vision，TCP）使用独立端口，默认为 4433。启用 VLESS 软件包后，可在成员密钥窗口生成 `vless://` 链接。

### Dist

- 发布文件采用 `loft-<product>-<ver>[-<os>]-<arch>` 命名格式，例如 `loft-macos-1.0.43-arm64.dmg`、`loft-windows-1.0.43-amd64.zip`、`loft-android-1.0.43.apk`。Debian 的 `.deb` 包名保留下划线。更新程序仍识别 1.0.42 的文件名。

### Keenetic

- ndmc 先注册 OpkgTun，再打开 TUN 接口。更新渠道与构建渠道一致。

## 1.0.42

### 节点

- 节点默认不提供 Prometheus 指标。指定 `metrics HOST:PORT`（通常为 `127.0.0.1:9101`）即可访问 `/metrics`。留空或设为 `off` 可关闭指标。公网源站不提供此接口。

### 面板

- 现有的 HTTP 接口 `/api/` 已在 `docs/panel-api.yaml` 中按 OpenAPI 3.1 描述。脚本使用 `Authorization: Bearer lpt_…`。本次未新增路由。

### 内层加密

- 编号 4、7、8 为保留值，尚未分配给任何算法。GET 不协商编号为 0、2、3、5 的内层加密算法。

### macOS

- Dist 制作 DMG 时，若卷正被占用（hdiutil 错误码 16），会重试 `hdiutil detach`。

### Keenetic

- 每个 Entware 包 `loft-ndms-1.0.42-{aarch64,armv7,mipsel}.ipk` 都附有 `.sha256` 文件。最新版本同时提供这两个文件时，面板会安装新版软件包。

## 1.0.41

### 内层加密

- AEGIS-128L（RFC 10032）的数据加密算法编号为 3。直连时可在 Status 后确认使用该算法。GET 不接受 0、2、3、5、8。
- 主分支已移除 Reel-256，编号 8 留作实验性加密算法使用。
- ChaCha20-Poly1305 和 AES-256-GCM 的 AEAD 对象按会话密钥缓存。

### GET

- 规范更新了 GET 参数。`plain` 和 `tight` 的并发上限分别为 8 和 16，数据超时分别为 15 秒和 6 秒。两者的 Cookie 上限均为 16 KiB，握手超时为 20 秒。节点最多等待 mux 数据 1 秒。收到 HTTP 413 后，Cookie 上限减半，最低为 1024 字节。空闲时节点立即响应填充请求。同一 GET 序列号重试三次均返回 404 时，客户端会丢弃 sid。

### 节点

- 节点在 `127.0.0.1:9101/metrics` 提供 Prometheus 0.0.4 文本格式的指标。可用 `metrics off` 关闭。公网源站不提供此接口。

## 1.0.40

### 面板

- 成员窗口的“连接”选项卡为每台在线设备显示一张卡片，列出 instance_id、覆盖网络 IP 地址、传输方式、路径、客户端地址、连接时间、最近活动时间和流量。设备由 instance_id 标识。覆盖网络不使用以太网，因此没有 MAC 地址。
- 此前该选项卡使用示例数据，无法显示在线成员的设备。现在 `/api/presence` 按设备返回 node-status.json 中的记录，不再将每个成员的设备合并成一行。节点上报程序名称和版本前，这两个字段留空。

## 1.0.39

### 节点

- 修复了控制器和中继节点上的 goroutine 泄漏。处理 HTTP/1.1 集线器连接或伪装连接时，一次性监听器将连接交给 HTTP 服务器后会阻塞在第二次 `Accept` 调用上。现在连接关闭时该调用会返回。此前每次 WebSocket 重连都会留下一个等待中的 goroutine。
- 只允许一个备用中继启用 `auto_promote`。控制器故障时，若同一代的两个备用节点同时接管，两者都会成为控制器。只有代号不同时，系统才能根据代号解决冲突。

## 1.0.38

### Android

- Android 12 及以上版本会将启动图标裁成圆形。启动画面现在只显示图形标志，移除了容易被裁剪的文字，整个图标都能显示在圆内。

## 1.0.37

### Android

- Android 设置页底部的三个链接各占三分之一宽度。“重置”靠左，“日志”居中，“关于”靠右。

## 1.0.36

### Android

- 在 Android 15 及以上版本中，应用采用全面屏布局。此前状态栏和摄像头开孔会遮挡标题、“路由列表”按钮和返回箭头，导致无法点击。现在所有页面的内容都位于状态栏下方、导航栏和键盘上方。

## 1.0.35

### Android

- 修复了 Android 启用分流时其他应用崩溃的问题。大列表曾使 VPN 路由数达到约 7000 条，系统无法将整张路由表传给监听网络变化的应用。现在路由数少于 1200 条。小列表保持不变，大列表边缘的网段会合并为更大的地址块。拦截规则仍按原始列表精确匹配。

## 1.0.34

### Android 界面流畅性和稳定性（修复小米 HyperOS 卡顿）

- VPN 会话在独立线程中运行。每秒轮询时，界面线程不再重新读取路由列表、保存路由配置或重建通知。
- 路由列表和路由配置从共享偏好设置移至独立文件，在后台以原子方式写入。更改一项设置不再需要重写数兆字节的数据。
- 多项设置变更只触发一次隧道重建。界面仅重绘变化的部分，每秒最多十次。
- 重建隧道时会释放 TUN 读取线程。读取器无需再为每个数据包分配内存，并使用二分查找检查拦截列表。
- 连接信息以原子方式保存，启动时密钥库暂时不可用也不会清空已保存的连接。
- 应用、列表、扫描和分享二维码页面，以及电视版和内置更新程序，均在后台执行磁盘、网络和系统操作。电视上使用方向键时，焦点不再每秒跳动。
- 修复了 Android 14 及以上版本的快捷设置磁贴、旋转屏幕后重复导入、握手期间停止连接及列表下载和编辑冲突的问题。
- 所有 Android 源文件都添加了方便新开发者理解的注释。

### 核心

- 在 Android 11 及以上版本中，核心不再每秒重试系统禁止的网络接口查询。

## 1.0.33

### Dist

- DMG 文件名使用 `macos-arm` 和 `macos-intel`，Windows ZIP 文件名使用 `windows-x86-64`、`x86` 和 `arm64`。命令行工具和 Debian 包沿用 Go 和 Debian 的架构名称。更新程序仍识别旧后缀。
- MikroTik 容器提供 amd64、arm64 和 armv7 的 tar 包，也可从 `ghcr.io/a3app/loft-mikrotik` 获取。

### Android

- 扫描页支持输入多行文本。添加连接的面板按原型设计采用两张浮动卡片。
- 设置、关于和扫描页面会根据较大的系统字号调整布局。
- 连接列表不再显示 SOCKS 端口。

### MikroTik 和局域网管理页面

- 可关闭 SOCKS5。局域网网关支持 nat（默认）和 route 模式。

### 节点

- 节点重启后保留覆盖网络地址租约，并通过 netlink 配置 Linux TUN。
- ping 检测使用成员所在 VLAN 的网关，成员无法访问互联网时会给出提示。

### macOS

- 界面新增格鲁吉亚语。

### 面板

- 新增 HELO 名称设置和一键登录 Roundcube 功能。

## 1.0.32

### 面板

- 删除邮件域名时，面板也可删除为其创建的 DNS 记录（MX、邮件主机的 A/AAAA、SPF、DKIM、DMARC）。确认对话框中默认勾选此项。手动创建或修改的记录会保留。`mail.<domain>` 证书随域名一起删除。
- Namecheap 记录改用 HostId 标识。删除记录后，清理遗留的 ACME 验证记录或更新地址时，保存的 ID 不会再因区域内的记录顺序改变而指向其他记录。下次读取区域时会修正旧 ID。

### 节点

- 使用 Go 1.27 及以上版本构建的节点会自动启用 HTTP/2 扩展 CONNECT，以支持 h2 和 l3。节点会设置 GODEBUG=http2xconnect=1 并重新执行一次。

### Dist

- 节点、面板和命令行工具的 SHA256SUMS 只列出文件名，不含路径，可在下载目录中运行 `sha256sum -c`。CI 会对此进行检查。

### Android

- 可将已隐去敏感信息的崩溃报告提交至 GitHub Issues。界面适配较大的系统字号，启动图标位于安全区域内。修复了目录打开后显示空白页的问题。

## 1.0.31

### 路由配置

- lists_inline 使用能力位 30，复用命令 CmdLists 编号为 13。节点将列表数据与配置头一起签名。类型 4–6 为元数据（`dir`、`label`、`dns`）。名称为空的集合用作配置头。
- 运营方配置（`src=op`）为只读。如需编辑，请选择“创建副本”。可用 `loft://routes/` 链接分享配置。面板提供节点列表编辑器，Android 将配置保存在 `ProfileStore` 中。

### Android

- 新增拦截区域、本地 DNS 和绕过隧道的应用设置。
- 列表支持滑动操作、多选、撤销和添加排除项。

### 拥塞控制

- 客户端通过 Hello 请求模式，节点通过 Status 返回选择结果（`off`、`bbr`、`fixed`）。QUIC 通过 a3app/quic-go 分支切换模式，TCP 沿用内核默认设置。安装程序和 `.deb` 包加载 `tcp_bbr` 并允许 loft 用户使用。

### Windows

- 适用于 Windows 7 SP1 的 Win32 客户端在系统托盘中运行。GitHub 便携版更新时会替换自身目录中的文件。新增应用、`.loft` 文件、安装程序、loft-svc 和 loft-front 图标。

### 复用器、面板和 macOS

- 数据发送期间流关闭时，复用器不再向已关闭的通道写入。
- 面板新增 VLAN 隔离、端口排序和交换机指示灯。MTProto 的 TLS 域名默认为节点名称。
- 在 macOS 上，关闭一个 utun 接口不会删除另一会话的默认路由。

### P2P / VLESS

- 加密的 P2P 握手不再使用 LFT 前缀。数据由 ChaCha20-Poly1305 加密，重放或过期的 Hello 消息会被拒绝。witness 报告通过 TLS 传输。
- VLESS 从分享链接读取 ALPN。XHTTP 的 auto 和 stream-one 模式共用一个 h2 ClientConn。

## 1.0.30

### VLESS 客户端

- XHTTP 的 `stream-up` 模式在同一条 HTTP/2 连接上用 GET 下载、POST 上传。`stream-one` 仍只使用一个 POST。客户端不接受 `packet-up`。
- Vision 将 VLESS 请求头和带 UUID 的空填充帧写入同一条 TLS 记录。发送应用数据时，客户端用 end 命令结束填充。客户端不发送 direct，否则 Xray 会读取 REALITY 下层的 TCP 数据，站点收到的将是密文。若服务器发送 direct，客户端会直接读取底层套接字。
- 普通 TLS 使用分享链接中的指纹。macOS 状态栏显示 `xhttp`、`reality`、`vision` 或 `tcp` 模式。路由固定到 `@` 后的主机。

### 节点管理

- 中继节点停止接收新连接或被移除时，干线连接随之关闭，客户端切换到备用路径。已停用的中继无法重新建立干线连接。
- Hello 携带 `controller_pin`，即客户端信任的控制器密钥。节点标记每个成员使用的是当前密钥还是旧密钥。
- 备用节点接管后，Takeover 消息会提供经签名的控制器代号。
- 轮换控制器密钥时，面板会显示已信任新密钥的在线设备数。

## 1.0.29

### 数据加密

- 直连时可在 Status 后确认使用 0（明文）、1（ChaCha20-Poly1305）、2（AES-256-GCM）或 5（HiAE）。缺少该字节时使用 ChaCha。GET 仍用 ChaCha。节点的 `inner` 列出可选编号，ChaCha 无法禁用。iOS、Android 和 macOS 构建时需加 `-tags hiae` 才能使用 HiAE。编号 8 留作实验性数据加密算法使用。

### 协议规范

- §13 新增能力位、复用命令和状态码登记表，并列明保留范围和实验范围。
- §11 介绍安全注意事项，§12 介绍隐私。
- 更正了有关 PQ/T 混合方案的 RFC 10024 标题。X25519MLKEM768 组编号为 4588（0x11EC）。
- 新增握手测试向量。

### GET 和传输层

- 可在现有会话上添加复用通道，从 GET 切换到其他传输方式后也可以。
- tight 配置请求四条 HTTP/2 连接，在源站的五秒超时前返回响应。Status 携带 edge 字节。
- 内核自动调整套接字缓冲区。未发送数据上限为 16 KiB。流已满时，在发出 Reset 前最多可暂存 8 MiB 数据。
- WebSocket 连接网址会移除敏感信息。处于保持状态的会话迁移后，原连接不再发送 Leave。

### 分享链接

- 在 `loft://` 链接中，authority 指向节点，可选字段 `edge` 包含首次 GET 请求的绝对 URL。

### 面板和出站连接

- 网段以选项卡形式打开，每个网段有独立的 IP 地址。每个 VLAN 都有自己的 L3 设置，VLAN ID 作为属性配置。
- 新增 ping 连通性检测。出站检测可选 ping、TLS、auto 和 direct。

### macOS / Android

- SOCKS 不再受 32 个并发复制任务的限制。应用获取 `mask_pub`，并将边缘服务器排除在 0/1 路由之外。
- Android 启动画面同时显示图形标志和名称。电视设置中新增语言选择按钮。`loft-tv.app` 和 `loft-gtv.app` 与 `loft.app` 一起打包。

## 1.0.28

### Android

- Dist 发布带签名的 GitHub 渠道 APK，文件名包含版本号。手机版为 `loft-1.0.28-android.apk`（`app.loft.android`），电视版为 `loft-1.0.28-android-tv.apk`（`app.loft.android.tv`）。`github` 版内置更新程序，`store` 版编译时移除了该功能。

### GET 和其他传输方式

- 客户端在后台添加其他复用传输连接。覆盖网络状态仍以 GET 会话为准。
- 通过 CDN 使用 GET 时，客户端不会再直连源站的 WS、H2、QUIC 或 H3。
- 多次收到 HTTP 404 响应后，Tune404 会按与 Calm 相同的规则降低并发请求数。
- loft-front 通过 `-fronts` 在单个 GET 出站连接的 Hello 中声明可用于复用的其他传输方式。

### macOS

- 只使用一个 GET 出站连接。Hello 中的传输方式由 `-fronts` 指定。CDN 主机仅使用 GET。
- 可分别启用各传输方式，并通过 `sstp://` 链接分享 SSTP 连接。

### 面板

- “互联网”下新增“适配器”、“外部通道”和“连接优先级”。
- 面板会缓存通道状态快照。保存 SSTP 设置时无需等待主机快照。节点重新加载配置时会重试保存。

### 节点

- 直接向源站发送 GET 请求时使用节点的 `cdn:` 配置。
- 加载时写入 `egress-status.json`。SSTP 的初始状态显示为“正在连接”。

## 1.0.27

### Android

- 手机版按 DESIGN 原型使用原生 Java Views 实现，包含主页迷你图、连接列表、悬浮操作按钮打开的面板和分流列表。
- `tv` 版（`app.loft.android.tv`）采用适合远距离观看的 Leanback 界面，与手机版共用 AAR 库和 VpnService。
- `make release` 生成带临时签名、可手动安装的 APK。已移除 PLAN.md。
- 模拟器 `loft.app` 固定显示 loft、浏览器、应用抽屉和设置。

### GET / CI

- 源站返回 404 时会丢弃 GET 会话 ID。无线连接中断后会重建 GET 连接池。GitHub Pages 改用 Actions 部署。

### 面板

- 可在设置中选择用主机、成员、传输方式中的哪些字段组成 `.loft` 出站连接名称。默认使用成员和传输方式。

## 1.0.26

### Android 手机版（GET 覆盖网络）

- 覆盖网络网关 53 端口的 DNS 查询在 TUN 外处理，GET 等待 80 毫秒时浏览器仍能解析域名。覆盖网络支持 IPv6 前，AAAA 查询返回 NODATA。
- 在受保护的套接字上，PreferGo 解析器会跳过覆盖网络和私有网络的 DNS 服务器。
- 覆盖网络没有 IPv6 时，RoutePlan 不添加 `::/0`。此版本的 gVisor 仅使用 IPv4。
- 进程终止后仍保留 `instance_id`。网络监视器使用 `NOT_VPN`。客户端在 TUN 启动前跳过套接字保护，收到明确的认证拒绝后停止重试。
- 前台服务采用 systemExempted 类型。新增模拟器 `loft.app`。

### 传输与 macOS

- 覆盖网络套接字绑定至物理上行接口。主页状态标签会显示 `auth_bad_key` 错误。
- 即使 TUN 启动失败，选择经 loft 路由也不会再导致默认路由失效。

### 身份管理和面板

- 旧成员令牌在应用网络设置前仍然有效。
- 编辑成员或节点后自动应用更改，无需点击“保存”。

## 1.0.25

### macOS

- loft-front 可在 macOS 10.13 上启动。Go 1.22 及以上版本会链接 macOS 12 的 `SecTrustCopyCertificateChain`，导致 dyld 在进入 `main` 前终止进程。标准库覆盖文件改用 `SecTrustEvaluate`，从而去除了二进制文件中对这些 macOS 12.0 Security 符号的依赖。
- 由 0/1 接管默认路由时，经 loft 的路由仍指向 utun。

### 传输方式

- 可选传输方式 `l3` 通过 HTTP/2 CONNECT 批量发送受 AEAD 保护的 IP 数据报。FrontOrder 不包含该方式，默认仍使用 GET。
- 仅启用 GET 的节点不再监听 UDP 端口。

### 面板

- 概览、我的账户、区域页面、搜索、帮助和系统日志现已可用。
- 连接优先级页面新增多路径列表、各通道的限速设置和连通性检测。
- 节点传输方式列表新增 `l3`。

## 1.0.24

### 面板

- 可选择让面板保存签发的成员密钥副本，以便管理员再次展示链接、二维码或 `.loft` 文件，无需重新签发密钥。此功能默认关闭。关闭时会清除面板中的副本，节点上的 `members.keys` 文件保留。
- 向导的“域名和 DNS”步骤可选 Cloudflare、DigitalOcean、Namecheap 或手动设置。保存名称前，向导会添加服务商、区域以及 A/AAAA 和 CAA 记录。
- “域名”页面现已支持区域、记录、HTTP-01 和 DNS-01。

## 1.0.23

协议版本仍为 **loft/1.0**。认证仅支持 DH 0x02。

- 未指定 `fronts` 时仅使用 GET。GET 路径为空时使用 `/static/v3/build`（`DefaultGETPath`）。显式指定的 `/static/js` 保持不变。
- 出站通道变化后，GET 无需 Park 即可重新绑定。
- 单个流拥塞不再阻塞复用器。复用器会丢弃数据报、暂存 Data 帧，若积压持续则重置该流。
- 即使复用器拥塞或写入 TUN 受阻，TUN 仍会继续读取 utun。
- 已移除 1.0.16 中仅使用 HMAC 保护的 0x02 和 0x03 票据。1.0.16 客户端无法接入。
- HTTP/2 和 HTTP/3 CONNECT 要求隧道路径通过 Match 检查。

### macOS

- `-path` 仅用于 GET。已保存的 GET 伪装路径不会再用于 h2 CONNECT。
- 应用启动时通过 `libproc` 结束残留的内置 `loft-front` 进程，避免阻塞在 `ps` 输出上。
- `--probe` 检查所有已保存的配置，覆盖网络为空时判定检查失败。
- 更新程序收到 GitHub `/releases/latest` 返回的 HTTP 404 时，会提示已是最新版本，不再报告网络错误。

## 1.0.22

- 源站的 CONNECT 不再充当开放的 TCP 代理。只有 `fronts` 列出 `connect` 时才启用 `connect` 能力。
- 为恢复保持中的会话，系统以已认证成员和 `instance_id` 的组合作为索引暂存复用器。
- `rate_bps` 通过令牌桶对各会话的批量 Data/Dgram 传输分别限速。节点收到 SIGHUP 后重新加载 `network.conf` 和 `members.keys`。
- macOS 新增分流排除项。loft-priv 只请求一次管理员密码。
- Dist 首批面板软件包包含配置向导、成员管理、邮件和 MTProto（`mtg`）。
