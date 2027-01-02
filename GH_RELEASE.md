# loft 1.0.72

**English** · [Русский](#русский) · [中文](#中文)

loft is an overlay that runs inside TLS 1.3. Apps talk to local SOCKS5 or TUN. Streams share one mux, sealed with ChaCha20-Poly1305, and ride ordinary HTTPS: GET, WebSocket, HTTP/2, QUIC, or HTTP/3. A CDN or reverse proxy can sit in front of the node. Protocol **loft/1.0** (unchanged). Share URI `loft://`, YAML `kind: loft`.

Typical use is operator access: a lab LAN from outside, a server fleet, site-to-site.

**Member protocols in 1.0.72.** VLESS, Trojan and Shadowsocks 2022 now use Loft member addresses, VLANs and access rules. Enable the server component and select its protocol on the member card. Show the key to get the link and QR code. Check the firewall and the node TLS certificate before connecting.

**Windows 1.0.70** fixes scrolling in Settings on small screens. In the **Loft** appearance, **Reset** and the tabs stay at the top. You can scroll to the last switch without the bottom buttons covering it.

**Windows 1.0.69** brings native Windows controls to every window and the tray menu in **System** mode. Resize windows, navigate with Tab and open profile and language submenus from the tray. Choose **Settings → General → Appearance** to switch between **Loft** and **System**. Open forms keep their text and selection. Loft remains the default.

**Windows 1.0.68** keeps the first tunnel running when a second Wintun adapter is added on Windows 7. The main window and tray now show upload ↑ and download ↓ speeds for each connection, including small transfers. When SOCKS5 is disabled, its row says “off”. Deleting a profile also clears its old selection file.

Update the Windows client and tunnel service together to get the adapter fix.

**macOS 1.0.68** gives profile names more room by hiding the startup badge for manual connections.

**Panel 1.0.67** makes enlarged Loft QR codes easier to scan. The switch shows the saved link and activity indicators as soon as you sign in. Hovering over a port now highlights all four sides.

**Node 1.0.66** fixes a deadlock that could stop traffic and leave the panel showing stale connections when the node refreshed its status during a gateway ping over GET.

**Panel 1.0.66** adds a contour around the logo in Loft connection QR codes. In Settings, choose Loft, brass, a transparent custom logo or no logo. Click a code to enlarge it. Existing keys keep working.

**Windows 1.0.65** lets you run several TUN profiles at once. Each profile gets its own Wintun adapter, routes and DNS settings. The star marks the primary tunnel. With failover enabled, another active tunnel can take over the default route without reconnecting.

Update the Windows app, core and tunnel service together. Each active tunnel needs a different local IPv4 address.

**macOS 1.0.64** preserves the default route at startup and checks for a missing gateway after an in-app update. Journal icons stay aligned when you press a button or copy the log.

**Panel 1.0.63** shows loading progress and retries interrupted downloads and requests. You can retry from the page if loading still fails. Tagged ports now use a regular-weight gold T in the switch and its menu.

**Windows 1.0.63** reconnects active profiles after an in-app update and logs DNS fallback. **macOS 1.0.63** shows download and installation progress on both update buttons.

**VLANs in 1.0.62**. A port can join one untagged segment and multiple tagged segments. Loft routes IPv4 traffic through the tunnel. Update the node and client before adding VLANs. Older clients use only the untagged segment.

**Panel**. Assign VLANs in the switch grid. The sidebar collapses on narrow screens. Completed restores keep their status across restarts.

**Windows 1.0.61** fixes stale routes after switching to Wintun. The built-in TUN resolver sends queries through Loft and tries Google DNS if Cloudflare fails.

**macOS 1.0.61** aligns Journal button icons with their labels and confirms successful copies.

**Windows 1.0.60** fixes a race during tunnel startup and the DNS notification warning on Windows 7. The wider **Journal** wraps long messages and exports the last 400 entries to a text file. **About** now matches the Mac app.

**macOS 1.0.60** uses a cursor for manual startup, a bolt for always connecting and a bolt with an A for remembering the last state. The icons align with the profile names.

**Windows 1.0.59** refreshes the settings, profile editor and tray. Choose **Settings → General → Appearance** to switch between **Loft** and **System**. System uses Windows colours and checkboxes without animation. You can change the appearance while connected.

**macOS 1.0.59** fixes connection recovery when you install an update from **About**. Loft reconnects the profiles that were active before the restart, including those started manually. A circled minus marks **Don’t connect**.

**Upgrading from 1.0.58 on Mac?** If you start this update from About, you may need to reconnect once. The fix applies to updates started from 1.0.59 onward.

**macOS 1.0.57** fixes an issue where a profile filename could contain an access key. On first launch, Loft renames saved profiles and their session files automatically. You can keep using the selected profile without importing it again.

**Windows 1.0.56** adds a service upgrade for older installations, shows a preview before importing profiles and recovers interrupted profile changes.

If your portable client reports that another copy manages the service, check whether you have the old `Program Files\Loft\loft-svc.exe`. Disconnect the old client, turn off traffic blocking and exit it. Open the new portable client, choose **Settings → Route → Update service** and approve the Windows prompt once. The button appears only for a recognized legacy installation. Update the desktop and core together.

For a standard installation, use the [x64 installer](https://github.com/a3app/loft/releases/download/v1.0.72/loft-windows-1.0.72-x64-setup.exe) or [x86 installer](https://github.com/a3app/loft/releases/download/v1.0.72/loft-windows-1.0.72-x86-setup.exe).

For manual extraction, choose [x64](https://github.com/a3app/loft/releases/download/v1.0.72/loft-windows-1.0.72-amd64-portable.zip), [x86](https://github.com/a3app/loft/releases/download/v1.0.72/loft-windows-1.0.72-386-portable.zip) or [ARM64](https://github.com/a3app/loft/releases/download/v1.0.72/loft-windows-1.0.72-arm64-portable.zip) and open `loft-portable/loft.exe`. The built-in updater uses the other three ZIPs. The Windows checksum list comes with a detached signature, `loft-windows-1.0.72-update.sig`.

## In this Dist

| | Apple Silicon / arm64 | Intel / amd64 |
|--|--|--|
| macOS app (10.13+, ad-hoc signed) | `loft-macos-1.0.72-arm64.dmg` | `loft-macos-1.0.72-amd64.dmg` |
| macOS CLI | `loft-clients-1.0.72-darwin-arm64.tar.gz` | `loft-clients-1.0.72-darwin-amd64.tar.gz` |
| Linux CLI | `loft-clients-1.0.72-linux-arm64.tar.gz` | `loft-clients-1.0.72-linux-amd64.tar.gz` |
| Node | `loft-node-1.0.72-linux-arm64.tar.gz` · `loft-node_1.0.72_arm64.deb` | `loft-node-1.0.72-linux-amd64.tar.gz` · `loft-node_1.0.72_amd64.deb` |
| Panel | `loft-panel-1.0.72-linux-arm64.tar.gz` · `loft-panel_1.0.72_arm64.deb` | `loft-panel-1.0.72-linux-amd64.tar.gz` · `loft-panel_1.0.72_amd64.deb` |
| Android (sideload, GitHub channel) | `loft-android-1.0.72.apk` · `loft-androidtv-1.0.72.apk` | same fat APKs |
| Windows portable (GitHub) | `loft-windows-1.0.72-arm64-portable.zip` | `loft-windows-1.0.72-amd64-portable.zip` · `loft-windows-1.0.72-386-portable.zip` |
| Windows automatic updates | `loft-windows-1.0.72-arm64.zip` | `loft-windows-1.0.72-amd64.zip` · `loft-windows-1.0.72-386.zip` |
| Windows setup | — | `loft-windows-1.0.72-x64-setup.exe` · `loft-windows-1.0.72-x86-setup.exe` |
| MikroTik container | `loft-mikrotik-1.0.72-arm64.tar` · `loft-mikrotik-1.0.72-armv7.tar` | `loft-mikrotik-1.0.72-amd64.tar` |
| Keenetic Entware | `loft-ndms-1.0.72-aarch64.ipk` · `loft-ndms-1.0.72-armv7.ipk` | `loft-ndms-1.0.72-mipsel.ipk` |

Checksum files include `loft-clients-1.0.72-SHA256SUMS.txt`, `loft-node-1.0.72-SHA256SUMS.txt`, `loft-panel-1.0.72-SHA256SUMS.txt`, `loft-android-1.0.72-SHA256SUMS.txt`, `loft-windows-1.0.72-SHA256SUMS.txt`, `loft-mikrotik-1.0.72-SHA256SUMS.txt`, `loft-ndms-1.0.72-SHA256SUMS.txt`.

CLI archives contain `loft`, `loft-front`, `loft-probe`, `loft-bench`. Windows amd64 and 386 are Win7 SP1+; arm64 is Win10/11 ARM. MikroTik image is also `ghcr.io/a3app/loft-mikrotik:1.0.72`. Keenetic ipk arches are Entware aarch64-3.10, armv7-3.2 soft-float, and mipsel-3.4 soft-float. Each ipk has a `.sha256` sidecar of the same name.

Not in Dist: iOS / Sailfish clients (catalog and mocks).

## What it does

- **macOS app** — menu bar. Named connections, import `loft://` or `.loft`, local SOCKS5 and TUN, split routes, reconnect, failover.
- **Android** — phone `VpnService` and Leanback TV. Named connections, `loft://` / `.loft` import, overlay as one system VPN. GitHub APKs self-update from Dist; Play builds compile the updater out.
- **Windows** — tray client. x86-64 and x86: Windows 7 SP1 and later. arm64: Windows 10/11 ARM. Unzip and run. The GitHub build uses the flat update ZIPs. The Store build updates through Microsoft Store.
- **MikroTik** — RouterOS container. Upload a docker-save tarball, or pull `ghcr.io/a3app/loft-mikrotik`.
- **Keenetic** — Entware package. `opkg install` the ipk for aarch64-3.10, armv7-3.2 (soft-float), or mipsel-3.4 (soft-float). The LAN page is `http://<lan>:8090/`.

| Home | Connections |
|:--:|:--:|
| <img src="https://raw.githubusercontent.com/a3app/loft/main/docs/img/android/en-home.png" alt="loft Android home" width="240"> | <img src="https://raw.githubusercontent.com/a3app/loft/main/docs/img/android/en-conns.png" alt="loft Android connections" width="240"> |

<img src="https://raw.githubusercontent.com/a3app/loft/main/docs/img/android/en-tv.png" alt="loft on Android TV" width="640">

- **loft / loft-front** — CLI session. Same fronts as the app.
- **loft-node** — controller or relay. Debian package or POSIX tarball. Decoy splice, borrowed-cert mask, signed roster and address lists, member keys.
- **loft-panel** — web admin on the node: wizard, members, packages, domains, release updates.
- **loft-probe / loft-bench** — overlay ICMP/TCP/HTTP checks and GET/WS throughput.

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
- In the Loft appearance, only the list scrolls. Reset, the tabs, Journal and About stay in place. Page Up and Page Down keep one row in view.
- Windows tests cover both appearances on x64 and x86 with a 1024 × 768 desktop at 100%, 125%, 150% and 200% scaling.

## 1.0.69

- The Windows System appearance uses standard window frames, tabs, checkboxes, lists, scrollbars and tray menus.
- In the System profile list, select a profile and use the buttons below the list to connect, disconnect or edit it. Selecting a row leaves running connections unchanged.
- Windows tests cover both appearances on x86 and x64 at 100%, 125%, 150% and 200% scaling, including keyboard navigation, tray menus and access to controls after scrolling.

## 1.0.68

- The Windows service reopens Wintun packet rings after an adapter change on Windows 7. Profiles on the same subnet can share a server and DNS resolver while keeping distinct local addresses.
- Desktop clients measure traffic from the first second and account for delayed samples. Windows shows independent rates for each session and follows the shared SOCKS5 port when it changes owners.
- Windows removes a matching legacy `active` file in the same transaction as the profile, encrypted key and session. A failed deletion restores the previous state.
- On macOS, profiles set to connect manually use the full space available for their names.

## 1.0.67

- Enlarged QR codes align with the screen’s physical pixels and adjust when the window changes size or the device rotates.
- The panel applies the saved port indicator mode on the first switch view after sign-in, including when opening a bookmarked segment.
- The horizontal scroll area leaves room for the full highlight around each port.

## 1.0.66

- The node takes a snapshot of the peer table before reading GET session details. A gateway echo reply can proceed while the panel reads peer status.
- The panel follows the outline of the selected logo and limits the area it covers. It uses a plain QR code for links that need the extra capacity.
- Preview changes with a sample link in Settings. Open an enlarged QR code from a member's key or the setup wizard.

## 1.0.65

- Windows supports up to eight simultaneous sessions, including multiple TUN profiles. The service keeps each idle adapter for reuse across reconnects and profile renames until profile deletion, service shutdown or cache eviction.
- More specific routes win. When profiles advertise the same prefix or DNS address, the earlier connection takes priority. Disconnecting one profile preserves the routes and packet filters needed by the others.
- The shared SOCKS listener can move to a running session. Updates preserve the tunnel priorities and local SOCKS ports.

## 1.0.64

- On macOS, startup cleanup checks for a loopback blackhole before removing a default route. After an in-app update, Loft attempts to restore a missing default route when the kill switch is off and no split default is present.
- Journal buttons keep their icons in two columns during presses and copy confirmation.

## 1.0.63

- The panel revalidates cached files and loads translations on demand. A slow overview no longer delays other sections.
- Startup retries interrupted script downloads and read requests. The page offers a retry button if loading fails again.
- The switch and menu show a gold T in regular weight for tagged VLANs.
- Windows restores active profiles after an in-app update and records DNS fallback in the journal. Both macOS update buttons show progress.

## 1.0.62

- Assign multiple VLANs to one port and route each segment through its own IPv4 address. Older clients keep their untagged connection.
- Improve switch scrolling, compact navigation and restore status after a restart.

## 1.0.61

### Windows

- The service refreshes the IPv4 path cache when it changes routes, including during rollback and disconnect. Windows 7 could keep sending traffic to `1.1.1.1` over the physical adapter. Update both the app and the service.
- Link checks now read the local route table. They no longer open connections to public DNS addresses outside the tunnel.

### DNS

- The built-in TUN resolver tries Cloudflare (`1.1.1.1`), then Google (`8.8.8.8`) on timeout, connection failure, SERVFAIL or REFUSED. The backup takes priority for 30 seconds. Both providers may see queried names. NXDOMAIN and successful empty replies are final.
- Without a session, gateway queries stay local. Concurrent requests with the same DNS ID get their own replies. Explicit DNS addresses are preserved.
- The node defaults to Cloudflare and Google over HTTPS. An explicit `dns.upstream` list takes precedence.

### macOS

- The Journal shows a checkmark for 1.5 seconds after a successful copy.

## 1.0.60

### Windows

- The service waits up to five seconds for Wintun and its IPv4 address to become usable, then checks the route to each tunnel DNS server. Logs show how long each step took and which interface Windows chose.
- When DNS settings are applied or restored through the registry, the service passes the Wintun adapter GUID to Windows. This fixes the `notify=87` warning on Windows 7.
- The wider Journal wraps messages and long URLs. Scrolling up or selecting text keeps your place as new events arrive. Copy and Export preserve the original line breaks. Export saves up to 400 entries as UTF-8.
- About uses the same “Made with love ♥ by A³” credit and pixel heart as the Mac app.

### macOS

- Profile startup icons now align with text height. A cursor means manual startup, a bolt means always connect and a bolt with an A means remember the previous state.

## 1.0.59

### Windows

- Loft uses rounded switches and buttons. Labels wrap, and you can click anywhere in a settings row. The taskbar, speed units, language and protocol selectors open lists of choices.
- System appearance uses Win32 controls drawn in system colours. It works independently of the simplified interface. Loft also skips switch animations over Remote Desktop and when Windows animations are off.
- Tested the windows and tray on x86 and x64 at 100%, 125%, 150% and 200% scaling.

### macOS

- About and the automatic update prompt now share the same restart logic. If you have disconnected all profiles, Loft stays disconnected after the update. The next normal launch follows each profile’s startup preference.
- A circled minus, lightning bolt and clock identify the three startup modes in the editor and connection menus.

## 1.0.58

### macOS

- Set a startup preference for each profile in the editor or connection menu. A lightning bolt marks profiles that always connect. A clock marks profiles that remember their state. Disconnecting manually clears that state. Losing the network preserves it.
- New and imported profiles start manually. Startup preferences stay on this Mac. If automatic connection was enabled before the update, Loft carries it over to the selected profile.
- In multiple connection mode, all eligible profiles connect. In single connection mode, Loft prefers the last remembered profile, then the selected always-on profile, then the first always-on profile by name.
- The automatic update prompt restores the connections that were active before the restart. Version 1.0.59 extends this to About.

## 1.0.57

### macOS

- Profile and session filenames now use random UUIDs. Migration preserves the selected profile, saved labels and connection settings. If interrupted, it resumes on the next launch.
- Export suggests a UUID filename. Saved YAML and exported `.loft` files still contain credentials. If someone else saw an old filename containing your key, replace that key.
- To connect once at startup, quit Loft and run `open -a Loft --args --connect`. The automatic connection setting stays unchanged.

## 1.0.56

### Windows

- The portable app can migrate a legacy service to `Program Files\Loft Tunnel`. It checks that the tunnel and traffic hold are off, verifies the new service and attempts to restore the previous service if startup fails. Other current installations keep control of their services.
- Review names, servers, TUN and SOCKS before importing. Exact duplicates are skipped. Opening a file or link keeps your selection and skips automatic connection on that launch. SOCKS listeners are limited to loopback.
- Fixed multi-profile YAML imports, per-transport paths, explicit ports and credentials in SSTP, Trojan and VLESS links. On loading an old profile, Loft moves URL credentials into Windows DPAPI. If keys conflict, Loft skips the profile and retains the original file. Exported profiles still include the secret.
- The desktop sends the key to the core through a private pipe. Interrupted batches recover on startup. Deleting a profile also removes its saved key and session file. Starting another copy preserves existing file associations and startup registrations.

## 1.0.55

### Windows

- Choose system DNS, the node's DNS or your own IPv4 resolvers in each profile. Reconnect TUN to apply the change. The service verifies the route to each selected resolver through Wintun.
- Manual routes take priority over imported rules for identical subnets. Removing an imported route saves an exclusion. The service restores missing routes and DNS settings, and diagnostics show which rules took effect.
- In full tunnel mode, WFP blocks external IPv6 traffic and, when tunnel DNS is configured, port 53 outside the tunnel except on loopback. Split mode still allows direct IPv6.
- After a connection drops, a new core keeps the profile identity and starts fresh streams. This fixes a timeout on the first SOCKS request after reconnecting.

### Node

- Nodes can now tell Windows the overlay prefix. With an older node, Loft routes known peers, the gateway and advertised networks. To reach the entire overlay, update the node or add the exact subnet to the tunnel rules.

## 1.0.54

### Windows

- Install the tunnel service before creating a profile. Settings also lets you move or remove the service that belongs to this copy of Loft. Disconnect and release the traffic block before removal.
- A portable app in a user-writable folder keeps only the service and Wintun in `%ProgramFiles%\Loft Tunnel\bin`. The desktop and the service each check the signed update. The desktop replaces its own files, and the service replaces the protected files.
- If the new app fails to start, both sides roll back. A restarted service can accept another update while the previous update channel is still open.
- TUN now uses the same IPv4 addresses for routes and connections. Loft limits DNS and connection attempts, refreshes routes when the network changes and retries temporary failures up to eight times. A manual disconnect or an explicit authentication rejection stops retries.

## 1.0.53

### Windows

- Choose **Language** in the tray menu to see the list in the same window. Select **← Back** or press Left or Esc to return. The language picker in Settings still opens separately.
- Checkmarks have a dedicated column. The **Split routing** label stays aligned when you turn the option on or off.
- If the Loft service is missing, a TUN connection offers **Install service** in the main window, tray panel and right-click menu. Repeated attempts add only one warning to the log. After installation, Loft retries only if the same TUN profile is still selected. SOCKS works without the service.
- Automatic interface selection now prefers the usable physical IPv4 default route with the lowest Windows metric. Loft also recognizes physical adapters named `Local Area Connection` on older Windows systems.

## 1.0.52

### Windows

- In **About**, select **Check for updates** to see whether you have the latest version. If an update is available, the button shows the target version. Select it again to install. You can reopen the window to follow the download or retry after an error.
- Only a check at startup opens a separate offer. Turning off startup checks leaves manual checks available.
- On Windows 7, the tray icon now has a copper outline and a status light. Loft restores the icon after Explorer recreates the taskbar. Click once for status, double-click for the main window or right-click for the menu.
- Choose a profile and use its own connect, disconnect or edit button. You can also disconnect all active sessions. Renaming a profile keeps its saved key.
- Scroll long lists with the mouse wheel or Page Up and Page Down. Use Tab or the arrow keys to reach controls and Escape to close tray menus.

The network protocol remains **loft/1.0**.

## 1.0.51

### Windows

- The tray menu handles focus changes and reopening safely. Service requests run in the background so the window stays responsive.
- One connection owns the tunnel. Loft confirms the packet pipe and network settings before showing Connected. Late replies from a previous connection cannot close a new tunnel.
- Failed network changes roll back. If the desktop exits or the packet pipe breaks, the service removes its own routes and restores adapter DNS. A connected backup profile can take over when failover is enabled.
- SSTP, VLESS and Trojan can use the Windows service’s Wintun adapter.
- With hold enabled, temporary Windows Filtering Platform rules block outbound IPv4 and IPv6 after disconnection, except loopback. Reconnection allows port 53 and the server addresses. Stopping the service removes these filters, including during updates and restarts.

The Windows control protocol is now v2. The network protocol remains **loft/1.0**.

## 1.0.50

### Windows

- The Windows release now includes x64 and x86 installers. The detached signature `loft-windows-1.0.50-update.sig` authenticates the SHA-256 list for both installers and all three ZIPs.
- After the one-time service upgrade, the service checks the signature, ZIP hash, architecture and version before starting a separate worker. Updates in protected installation folders run without a UAC prompt. Copies without their own service keep the existing update path.
- Setup and updates share rollback logic. If the replacement fails or the new client or service does not start, Loft attempts to restore the previous files and service. Uninstall preserves user profiles, unrelated files and the Wintun driver.
- Helpers now live in `bin/` and translations in `lang/`. The app embeds tray images and falls back to English if the selected translation is unavailable.

### Connectivity and routers

- DNS follows active tunnel sessions. GET and SOCKS5 handle pending uploads and connection shutdown more reliably.
- Keenetic packages use the Entware archive format. The Loft panel integrates with the router’s web server and authentication.

Protocol remains **loft/1.0**.

## 1.0.49

### macOS

- In multi-profile mode, a slow handshake no longer holds up the next profile.
- Failed GET and WebSocket handshakes retain HTTP status codes such as 504 and 403.
- An early failure no longer generates a spurious 25-second timeout entry.
- The journal drops HTML markup from gateway error pages.

Protocol remains **loft/1.0**.

## 1.0.48

Protocol stays **loft/1.0**.

macOS:

- Dist bundle is `Loft.app`. `SetFile -a B` after sign and again on the DMG (Finder package bit).
- Journal: Copy / Export above the log, Clear / Back below.
- Journal stores loft-front English; the window, copy, and export show the UI language. GET reset keeps seq (`GET seq=12 · the front reset the connection`).

GET:

- `ClampGetDown` / `ClampPadMax` take int and clip before uint32/byte. `LOFT_STAND_PADMAX=256` no longer wraps to default 8.

## 1.0.47

Protocol stays **loft/1.0**.

macOS:

- Journal Clear and CA draw no longer SIGILL. `text.string=` plus `ensureLayout(for: container)` left NSLayoutManager glyph holes; `drawRect` filled them (`okToFillHoles`) and AppKit `_crashOnException`. Storage is replaced atomically, layout is `forCharacterRange`, `LoftCatch` wraps draw.
- Journal footer Export writes `dump()` as UTF-8 `loft-journal.txt`.

## 1.0.46

Protocol stays **loft/1.0**.

GET:

- Status `get_down` (node.conf) is the GET body cap: default 256 KiB, floor 16 KiB, ceiling 1 MiB. Handshake GET advertises the live cap.
- Status `pad_max` (default 8) is idle pad GETs in flight. CmdTune 6th byte MAY lower it. 1.0.43 clients ignore the trailing bytes (local padMax stays 4).
- Origin HTTP drops TCP_NOTSENT_LOWAT. That 16 KiB cap on GET/WS held download at ~11 Mbit.

## 1.0.45

Protocol stays **loft/1.0**.

GET:

- Duplex no longer caps the GET body at 96 KiB. Fat Cookie uplink already returns without waiting for mux (`pullHold` 0). Download stays 256 KiB (192 KiB with several streams).

## 1.0.44

Protocol stays **loft/1.0**.

Keenetic:

- An Ethernet pin with no next hop was stored as gateway 0.0.0.0, so the dial ARPed the node on the WAN and ndmc publish never repaired the route. The ISP next hop is installed before the dial.
- After interface down the NDM OpkgTun object stays; create does not run again. The process opens a persistent `opkgtunN` and sets IFF_UP before `ip address`.

Dist:

- GitHub Release attaches APKs whose version is last in the name (`loft-android-1.0.44.apk`). Publish used to require `-ver-` or `_ver_` and dropped them.

## 1.0.43

Protocol stays **loft/1.0**.

macOS:

- TUN unix socket is `/tmp/loft-tun-<pid>-<fnv>.sock`. A long imported profile id overflowed Darwin `sun_path` (104 bytes); bind failed and loft-priv had nothing to connect to. Overlay and SOCKS still came up.

Panel:

- VLESS inbound (Reality + Vision, TCP) listens on a dedicated port, default 4433. The member key dialog issues `vless://` when the VLESS package is on.

Dist:

- Asset names are `loft-<product>-<ver>[-<os>]-<arch>` (`loft-macos-1.0.43-arm64.dmg`, `loft-windows-1.0.43-amd64.zip`, `loft-android-1.0.43.apk`). debian `.deb` keeps underscores. Updaters still accept the 1.0.42 names.

Keenetic:

- ndmc publishes OpkgTun before the process opens the tun. Updates follow the build channel.

## 1.0.42

Protocol stays **loft/1.0**.

Node:

- Prometheus scrape is off unless `metrics HOST:PORT` is set (usual listen `127.0.0.1:9101`). Empty and `off` leave no listener. It is not on the public origin.

Panel:

- Existing HTTP `/api/` is described in `docs/panel-api.yaml` (OpenAPI 3.1). Scripts use `Authorization: Bearer lpt_…`. No new routes.

Inner:

- Ids `4`, `7`, and `8` are reserved. This specification has not given them a cipher. GET never confirms inner `0`, `2`, `3`, or `5`.

macOS:

- Dist DMG packing retries `hdiutil detach` when the volume is busy (hdiutil 16).

Keenetic:

- Entware packages `loft-ndms-1.0.42-{aarch64,armv7,mipsel}.ipk`, each with a `.sha256` sidecar. The panel installs a newer ipk from the latest release when both files are there.

## 1.0.41

Protocol stays **loft/1.0**.

Inner:

- AEGIS-128L (RFC 10032) is data-plane id 3. Direct fronts may confirm it after Status. GET never confirms inner 0, 2, 3, 5, or 8.
- Reel-256 is off main. Id 8 stays reserved for an experimental cipher.
- ChaCha20-Poly1305 and AES-256-GCM AEAD objects are kept per session key.

GET:

- `plain` and `tight` numbers in the spec match the node: inflight 8 / 16, Cookie 16 KiB, handshake trip 20 s, data trip 15 s / 6 s, node mux hold at most 1 s. HTTP 413 halves the Cookie budget (floor 1024). An idle pad returns at once. Three retry 404s of the same GET sequence drop the sid.

Node:

- Prometheus text 0.0.4 at `127.0.0.1:9101/metrics`. `metrics off` turns it off. It is not on the public origin.

## 1.0.40

Protocol stays **loft/1.0**.

Panel:

- The member window has a Connections tab: one card per attached device (instance_id, overlay IP, front, path, client address, since, last activity, traffic). A device is named by instance_id; the overlay has no Ethernet, so there is no MAC.
- The tab used to show mock sample data, so an online member looked empty. `/api/presence` now returns the per-device list the node already writes in node-status.json, instead of collapsing it to one line per member. Program and version stay blank until the node report carries them.

## 1.0.39

Protocol stays **loft/1.0**.

Node:

- A controller or relay no longer leaks a goroutine on every HTTP/1.1 hub or masked connection. The one-shot listener that hands the connection to the HTTP server never woke its second Accept, so the server parked forever and held the connection; it now returns when the connection closes. The leak grew without bound as WebSocket-front clients reconnected.
- The config now rejects more than one standby relay with `auto_promote` set. Two standbys of the same generation would both promote on a controller outage and split-brain, which the fencing rule (newer generation wins) cannot resolve.

## 1.0.38

Protocol stays **loft/1.0**.

Android:

- The launch splash is no longer clipped. On Android 12 and later the system masks the splash icon to a circle; it held the full lockup, so the mark and wordmark ends were cut off. The splash icon is now the mark alone, sized to sit inside the circle.

## 1.0.37

Protocol stays **loft/1.0**.

Android:

- The Settings footer links no longer bunch in the middle: Reset sits at the left, Log in the centre, About at the right, each taking an equal third of the width.

## 1.0.36

Protocol stays **loft/1.0**.

Android:

- On Android 15 and later the app is drawn edge to edge. Some screens put their top row — a title, the Route lists button, the back arrow — under the status bar and the camera cutout, where it could not be tapped. Every screen now keeps its content below the system bars and above the navigation bar and the keyboard.

## 1.0.35

Protocol stays **loft/1.0**.

Android:

- Apps no longer crash while loft is connected with split routing on. Big lists gave the VPN about 7,000 routes, and Android could not deliver a route table that large to apps watching the network. The route table now stays under 1,200 routes: lists that fit are unchanged, larger ones are merged into wider blocks at the edges. Blocked addresses are still checked exactly.

## 1.0.34

Protocol stays **loft/1.0**.

Android — smoothness and stability (UI hangs on Xiaomi HyperOS):

- The VPN session runs on its own thread. The once-a-second poll no longer re-reads the route lists, re-saves the route profiles or rebuilds the notification on the UI thread.
- Route lists and route profiles moved out of shared preferences into their own files, written atomically in the background. Settings changes no longer rewrite megabytes.
- Settings changes are merged into one tunnel rebuild. Screens redraw only what changed, at most ten times a second.
- The TUN reader no longer leaks a thread on every tunnel rebuild, allocates nothing per packet, and checks the block list by binary search.
- Saved connections are written atomically. A keystore hiccup at start can no longer wipe them.
- Apps, Lists, Scan, Share QR, TV and the self-updater do disk, network and system work in the background. On TV, D-pad focus no longer jumps every second.
- Fixed: quick-settings tile on Android 14+, duplicate import after rotation, stop during the handshake, list download racing with edits.
- Every Android source file is commented for newcomers.

Engine:

- No more retrying interface lookups that Android 11+ denies once a second.

## 1.0.33

Protocol stays **loft/1.0**.

Dist:

- Dist names: `loft-<product>-<ver>[-<os>]-<arch>.<ext>` (channel not in the name). GUI: `loft-macos-<ver>-{arm64,amd64}.dmg`, `loft-windows-<ver>-{amd64,386,arm64}.zip`. CLI: `loft-clients-<ver>-{darwin,linux}-{arm64,amd64}.tar.gz`. Android: `loft-android-<ver>.apk` / `loft-androidtv-<ver>.apk`. debian `.deb` stays `loft-node_<ver>_<arch>.deb`. Updaters still accept the older filenames.
- MikroTik container tarballs (amd64, arm64, armv7) and `ghcr.io/a3app/loft-mikrotik`.

Android:

- Scan paste is a textarea. The add-connection sheet is two floating cards, as in the mock.
- Settings, About, and Scan reflow at a large system font.
- The connections list no longer shows the SOCKS port.

MikroTik / LAN page:

- SOCKS5 can be off. LAN gateway is nat (default) or route.

Node:

- Overlay leases survive a restart. Linux TUN is configured over netlink.
- Ping to a VLAN member's own gateway; member internet ping says when it cannot.

macOS:

- Georgian UI language.

Panel:

- HELO name and one-click Roundcube login.

## 1.0.32

Protocol stays **loft/1.0**.

Panel:

- Deleting a mail domain can also delete the DNS records the panel made for it (MX, mail A/AAAA, SPF, DKIM, DMARC); a box in the confirmation, on by default. Hand-made or hand-edited records stay. The mail.<domain> certificate goes with the domain.
- Namecheap: record ids are HostIds, not positions in the zone. Saved ids no longer point at other records after a deletion (leftover ACME challenges, the address-change update). Old saved ids are repaired on the next read of the zone.

Node:

- Built with Go 1.27+, the node turns on HTTP/2 extended CONNECT itself (re-exec once with GODEBUG=http2xconnect=1), so the h2 and l3 fronts keep working.

Dist:

- SHA256SUMS of node, panel and CLI list bare file names, so `sha256sum -c` works in the download folder. CI checks it.

Android:

- Redacted crash reports as GitHub issues. Chrome reflows at a large system font; launcher mark inside the safe zone; the catalog no longer opens blank.

## 1.0.31

Protocol stays **loft/1.0**.

Route profiles:

- lists_inline is cap bit 30. Mux CmdLists is 13. The node signs the lists blob with a profile header. Kinds 4–6 are metadata (`dir`, `label`, `dns`). An empty-name set is the profile header.
- Operator copy is read-only (`src=op`); Make a copy. Share URI `loft://routes/`. Panel editor on node lists. Android `ProfileStore`.

Android:

- Block zone, Local DNS, and Apps around the tunnel.
- Lists extras: swipe, select, undo, exclusions.

Congestion:

- Hello asks, Status answers (`off`, `bbr`, `fixed`). QUIC fronts switch via the a3app/quic-go fork. TCP stays on the kernel default. The installer and `.deb` load `tcp_bbr` and allow it for user loft.

Windows:

- Win32 tray client, Windows 7 SP1. GitHub portable zip replaces its own directory. App, `.loft`, installer, loft-svc and loft-front icons.

Mux / panel / macOS:

- Data pushed while a stream dies no longer sends on its closed channel.
- Panel: VLAN isolate, port sort, switch LEDs. MTProto TLS domain defaults to the node name.
- macOS: leave the other session's default when one utun exits.

P2P / VLESS:

- Sealed P2P handshake: no LFT preface, data under ChaCha20-Poly1305, replayed or stale hellos refused. Witness reports inside TLS.
- VLESS ALPN from the share URL. XHTTP auto/stream-one on one h2 ClientConn.

## 1.0.30

Protocol stays **loft/1.0**.

VLESS client:

- XHTTP `stream-up` is a GET for download and a POST for upload on one HTTP/2 connection. `stream-one` stays a single POST. `packet-up` is refused.
- Vision writes the VLESS header and the empty UUID padding frame in one TLS record. Application data ends padding with command end. Command direct is not sent: Xray would read the TCP under REALITY and the site would see ciphertext. When the server sends direct, the client reads the raw socket.
- Ordinary TLS uses the fingerprint from the share link. The macOS status line follows `xhttp`, `reality`, `vision`, or `tcp`, and the route pin is the host after `@`.

Fleet:

- Draining or removing a relay closes its trunk. Clients on that relay fail over. A drained relay cannot open a trunk again.
- Hello carries `controller_pin`, the controller key the client trusts. The node marks members current or old.
- Takeover is the signed controller generation after a standby promotion.
- The panel key roll shows how many connected devices already trust the new key.

## 1.0.29

Protocol stays **loft/1.0**.

Inner data cipher:

- A direct front may confirm 0 (clear), 1 (ChaCha20-Poly1305), 2 (AES-256-GCM), or 5 (HiAE) after Status. A missing byte is ChaCha. GET stays ChaCha. Node `inner` lists extra ids. ChaCha cannot be turned off. iOS/Android/macOS need `-tags hiae`. Id 8 is reserved for an experimental data cipher.

Spec:

- §13 registries for cap bits, mux commands, and status codes, with reserved and experimental ranges.
- §11 Security Considerations. §12 Privacy.
- RFC 10024 title is the PQ/T hybrid. Group X25519MLKEM768 is 4588 (0x11EC).
- Handshake test vectors.

GET / transport:

- Mux lanes attach on the live session, including after GET moves to another front.
- A tight edge asks for four HTTP/2 connections and answers before the 5s origin cut. Status carries the edge byte.
- Socket buffers stay on kernel autotune. The unsent cap is 16 KiB. A full stream parks 8 MiB before Reset.
- WebSocket dial URLs are sanitized. A hold that already moved does not send Leave.

Share:

- `loft://` authority is the node. Optional `edge` is the absolute URL of the first GET.

Panel / egress:

- Segments open as tabs, with a per-segment IP. A VLAN has its own L3. VLAN ID is a property.
- Ping check. Egress checks are ping, TLS, auto, and direct.

macOS / Android:

- SOCKS leaves the 32-slot copy gate. The app learns `mask_pub` and does not put the edge host on 0/1.
- Android splash uses the lockup. TV settings have language chips. `loft-tv.app` and `loft-gtv.app` pack beside `loft.app`.

## 1.0.28

Protocol stays **loft/1.0**.

Android:

- Dist publishes signed GitHub-channel APKs: phone `loft-1.0.28-android.apk` (`app.loft.android`) and TV `loft-1.0.28-android-tv.apk` (`app.loft.android.tv`). Flavor `github` has the in-app updater; `store` compiles it out. Asset names include the version.

GET / fronts:

- Extra mux fronts attach in the background so overlay STATUS is the GET session.
- A CDN GET does not attach origin WS/H2/QUIC/H3.
- Tune404 shares Calm: inflight drops after repeated 404.
- loft-front `-fronts` offers Hello mux fronts on a single GET outbound.

macOS:

- One GET outbound; Hello fronts from `-fronts`. A CDN host stays GET-only.
- Per-front enable switches. Share `sstp://`.

Panel:

- Internet: Adapters, External channels, Connection priorities.
- Channel snapshot cache. SSTP save does not wait on the host snapshot. Node reload retries the save.

Node:

- Origin GET uses the node `cdn:` profile.
- `egress-status.json` is written on load. SSTP starts as connecting.

## 1.0.27

Protocol stays **loft/1.0**.

Android:

- Phone GUI is native Java Views matching the DESIGN mock (Home spark, connections, FAB sheets, split lists).
- Flavor `tv` (`app.loft.android.tv`) is Leanback 10-foot UI. Same AAR and VpnService.
- `make release` writes ad-hoc-signed sideload APKs. PLAN.md dropped.
- Emulator `loft.app` pins loft, Browser, Apps (launcher drawer), and Settings.

GET / CI:

- Origin 404 drops the GET sid. A radio gap replaces the GET pool. Pages deploys from Actions.

Panel:

- Settings pick which parts go into the `.loft` outbound name: host, member, front (default member+front).

## 1.0.26

Protocol stays **loft/1.0**.

Android phone (GET overlay):

- Overlay DNS on gateway:53 is answered off-TUN so the browser resolves while GET hold is 80ms. AAAA is NODATA until overlay IPv6 exists.
- PreferGo resolver bypasses overlay/private nameservers on protected sockets.
- RoutePlan omits `::/0` without overlay IPv6 (gVisor is IPv4-only).
- `instance_id` persists across process kill. Path watch uses NOT_VPN. Protect before TUN is skipped. Fatal auth is not retried.
- systemExempted foreground service; emulator `loft.app`.

Front / macOS:

- Overlay sockets pin to the physical uplink. `auth_bad_key` surfaces on the Home pill.
- Through-loft no longer blackholes the default when tun-up misses.

Identity / panel:

- Old member tokens stay until network apply.
- Member and node edits apply without a Save button.

## 1.0.25

Protocol stays **loft/1.0**.

macOS:

- loft-front loads on 10.13. Go 1.22+ bound `SecTrustCopyCertificateChain` (macOS 12); dyld aborted before `main`. A stdlib overlay uses `SecTrustEvaluate` so those 12.0 Security symbols are not in the binary.
- Through-loft routes stay on utun when 0/1 owns default.

Fronts:

- Opt-in front `l3`: HTTP/2 CONNECT carrying corked AEAD IP datagrams. Not in FrontOrder. GET stays the default.
- A GET-only node no longer starts a UDP listen.

Panel:

- Overview, My account, zone page, search, help, and the system log are live.
- Connection priorities: multipath lists, per-channel speed limits, link checks.
- Node fronts list `l3`.

## 1.0.24

Protocol stays **loft/1.0**.

Panel:

- Keep member keys is opt-in. The panel can store a copy of the issued secret so the operator can show the link, QR, or `.loft` again without reissuing. Default off. Turning it off wipes the panel copy; `members.keys` on the node stays.
- Wizard step Domain and DNS: Cloudflare, DigitalOcean, Namecheap, or manual. Creates the provider, zone, A/AAAA, and CAA before names are saved.
- Domains page is live: zones, records, HTTP-01 and DNS-01.

## 1.0.23

Protocol stays **loft/1.0**. Auth is DH 0x02 only.

- Omitted `fronts` is GET only. Empty GET path is `/static/v3/build` (`DefaultGETPath`). An explicit `/static/js` is left as written.
- GET rebinds after an egress change without Park.
- Mux ingest never blocks on one hog stream: datagrams drop, parked Data then RST.
- TUN keeps reading utun when mux or TUN write is congested.
- HMAC-only 0x02 and 0x03 tickets from 1.0.16 are gone. A 1.0.16 client cannot join.
- HTTP/2 and HTTP/3 CONNECT require Match on the tunnel path.

macOS:

- `-path` is GET only. A leftover GET cover is not sent as h2 CONNECT.
- Boot reaps bundled `loft-front` via libproc (no `ps` pipe stall).
- `--probe` walks every saved profile and fails closed on an empty overlay.
- GitHub `/releases/latest` 404 is “current”, not “no network”.

## 1.0.22

- Origin CONNECT is no longer an open TCP proxy. Cap `connect` is off unless `fronts` lists `connect`.
- Hold resume parks the mux by the authenticated member plus `instance_id`.
- `rate_bps` is a per-session token bucket on bulk Data/Dgram. Node reloads `network.conf` and `members.keys` on SIGHUP.
- macOS split ignore entries; loft-priv asks for the admin password once.
- Panel first Dist packages: wizard, members, mail, MTProto (`mtg`).

---

## Русский

Оверлей внутри TLS 1.3. Приложения ходят в локальные SOCKS5 или TUN. Потоки в одном mux, ChaCha20-Poly1305, снаружи обычный HTTPS: GET, WebSocket, HTTP/2, QUIC или HTTP/3. Перед нодой может стоять CDN. Протокол **loft/1.0**. Ссылка `loft://`.

В Dist: приложение macOS (DMG `macos-arm` и `macos-intel`), CLI Linux/macOS (`loft`, `loft-front`, `loft-probe`, `loft-bench`), нода (tar.gz и .deb amd64/arm64), панель (tar.gz и .deb), Android sideload APK (телефон и TV), установщики Windows x64 и x86, архивы Windows для amd64, 386 и arm64, контейнер MikroTik, пакет Entware Keenetic (`loft-ndms` aarch64, armv7, mipsel, у каждого `.sha256`). Сборка GitHub заменяет свой каталог из zip следующего релиза. iOS и Sailfish в этот Dist не входят.

**Подключение участников в 1.0.72.** VLESS, Trojan и Shadowsocks 2022 теперь используют адреса, VLAN и правила доступа Loft. Установите сервер протокола, включите его в карточке участника и нажмите «Показать ключ» для получения ссылки и QR-кода. Перед подключением проверьте сетевой экран и сертификат ноды.

**Windows 1.0.70** исправляет прокрутку настроек на небольших экранах. В оформлении **Loft** кнопка **«Сбросить»** и вкладки остаются вверху. Список можно прокрутить до конца, и нижние кнопки больше не перекрывают последний переключатель.

**Windows 1.0.69** использует стандартные элементы Windows во всех окнах и меню трея в режиме **«Системное»**. Можно менять размер окон, переходить между полями клавишей Tab и выбирать профиль и язык в подменю трея. Переключайте оформление в разделе **Настройки → Общие → Оформление**. Введённый текст и выделение сохраняются. По умолчанию остаётся **Loft**.

**Windows 1.0.68** сохраняет работу первого туннеля при создании второго адаптера Wintun на Windows 7. В главном окне и трее видны скорости отправки ↑ и приёма ↓ для каждого подключения, включая небольшой трафик. Если SOCKS5 отключён, в его строке отображается «выкл». При удалении профиля клиент также убирает старый файл выбора, если он указывает на этот профиль.

Чтобы применить исправление для адаптеров, обновите клиент и службу туннеля Windows вместе.

**macOS 1.0.68** освобождает место для названий профилей с ручным подключением. Значок автозапуска рядом с ними больше не отображается.

**Панель 1.0.67** улучшает считывание увеличенных QR-кодов Loft. Сразу после входа свич показывает индикаторы связи и активности согласно настройкам. При наведении на порт видна вся золотая рамка.

**Нода 1.0.66** устраняет зависание при одновременном обновлении статуса и пинге шлюза через GET. Из-за него мог прерываться трафик, а панель переставала показывать актуальные подключения.

**Панель 1.0.66** добавляет «Контур» для QR-кодов подключения Loft. В настройках можно выбрать обычный или латунный знак Loft, загрузить свой логотип с прозрачным фоном либо убрать знак. Нажмите на код, чтобы увеличить его. Перевыпускать ключи не нужно.

**Windows 1.0.65** позволяет подключать несколько профилей через TUN одновременно. У каждого профиля свой адаптер Wintun, маршруты и настройки DNS. Звёздочка отмечает основной туннель. Если включено автоматическое переключение, другой активный туннель принимает маршрут по умолчанию без переподключения.

Обновите приложение, ядро и службу туннеля вместе. Каждому активному туннелю нужен отдельный локальный IPv4-адрес.

**macOS 1.0.64** сохраняет основной маршрут при запуске и проверяет, доступен ли шлюз после обновления из приложения. Иконки в журнале остаются на месте при нажатии кнопок и копировании записей.

**Панель 1.0.63** показывает ход загрузки и повторяет запросы при обрыве связи. Если загрузка снова прервётся, её можно повторить кнопкой на странице. В свиче и меню буква T осталась золотистой и теперь отображается обычным шрифтом.

**Windows 1.0.63** восстанавливает активные подключения после обновления из приложения и записывает в журнал переход на резервный DNS. **macOS 1.0.63** показывает ход скачивания и установки на обеих кнопках обновления.

**VLAN в 1.0.62**. Один порт может входить в один сегмент без тега и в несколько сегментов с тегами VLAN. Loft маршрутизирует IPv4 через туннель. Перед добавлением VLAN обновите ноду и клиент. Старые клиенты работают только с сегментом без тега.

**Панель**. Назначайте VLAN в таблице свича. На узких экранах боковое меню сворачивается автоматически. После перезапуска сохраняется результат завершённого восстановления.

**Windows 1.0.61** исправляет выбор маршрута после переключения на Wintun. В Windows 7 трафик к `1.1.1.1` мог продолжать идти через физический адаптер. Обновите и клиент, и службу.

**Встроенный DNS** в режиме TUN отправляет запросы через сессию Loft. При таймауте, SERVFAIL или REFUSED от Cloudflare (`1.1.1.1`) он пробует Google (`8.8.8.8`) и следующие 30 секунд обращается к нему первым. Оба провайдера могут видеть запрашиваемые имена. Явно заданные DNS-серверы сохраняются.

**macOS 1.0.61** выравнивает значки на кнопках журнала. При успешном копировании ненадолго появляется галочка.

**Windows 1.0.60** исправляет преждевременную ошибку при запуске туннеля и предупреждение `notify=87` при настройке DNS на Windows 7. Служба дожидается готовности IPv4-адреса Wintun и проверяет маршруты к DNS-серверам. В журнале видны этапы запуска и время ожидания.

Окно **Журнал** стало шире. Длинные сообщения и ссылки переносятся по ширине окна. В оформлении Loft появился тонкий ползунок. **Экспорт** сохраняет до 400 последних записей в UTF-8 без экранных переносов. В окне **О программе** появилась подпись «Made with love ♥ by A³», как на Mac.

**macOS 1.0.60** обновляет значки режимов запуска. Курсор означает «Не подключать», молния — «Подключать всегда», молния с буквой A — «Запоминать состояние». Значки выровнены по высоте текста.

**Windows 1.0.59** обновляет настройки, редактор профилей и меню трея. В разделе **Настройки → Общие → Оформление** можно выбрать **Loft** или **Системное**. В системном режиме используются цвета Windows и флажки без анимации. Оформление можно менять во время подключения. Упрощённый интерфейс включается отдельно.

**macOS 1.0.59** исправляет восстановление подключений при обновлении через «О программе». После перезапуска Loft один раз подключает только те профили, которые были активны перед выходом, в том числе запущенные вручную. Настройки обычного запуска сохраняются. Режим «Не подключать» отмечен минусом в круге.

При переходе с 1.0.58 через «О программе» может потребоваться один раз подключиться вручную. Исправление действует при запуске обновления из 1.0.59 и более новых версий.

**macOS 1.0.57** исправляет ошибку, из-за которой ключ доступа мог попасть в имя файла. При первом запуске Loft присваивает профилям и связанным файлам сессий случайные UUID. Выбранный профиль, заданные названия и параметры подключения сохраняются. Если перенос прервётся, Loft продолжит его при следующем запуске.

При экспорте Loft предлагает имя на основе UUID. Внутри YAML и экспортированных файлов `.loft` по-прежнему есть ключи. Если прежнее имя файла с ключом стало известно посторонним, замените ключ.

Чтобы один раз подключить выбранный профиль при запуске, закройте Loft и выполните `open -a Loft --args --connect`. Настройка автоподключения останется прежней.

**Windows 1.0.56**. Если portable-клиент сообщает, что службой управляет другая копия, проверьте, осталась ли старая служба `Program Files\Loft\loft-svc.exe`. В прежней копии отключите туннель, снимите блокировку трафика и закройте приложение. В новой выберите **Настройки → Маршрут → Обновить службу** и один раз подтвердите запрос Windows.

Кнопка появляется только для распознанной старой установки. Loft переносит службу и Wintun в `Program Files\Loft Tunnel`, проверяет запуск и при ошибке пытается вернуть прежнюю службу. Обновляйте приложение и ядро вместе.

Перед импортом Loft показывает профили, серверы, TUN и SOCKS, пропускает точные дубликаты и сохраняет текущий выбор. Открытие файла или ссылки пропускает автоподключение при этом запуске. Исправлены импорт нескольких профилей из YAML, пути транспортов и явные порты. SOCKS принимает подключения только с этого компьютера.

Loft переносит реквизиты из адресов SSTP, Trojan и VLESS в хранилище Windows DPAPI и передаёт ключ ядру через отдельный канал. При конфликте ключей клиент пропускает профиль и сохраняет исходный файл. Экспортированный файл по-прежнему содержит ключ. После прерванной записи Loft восстанавливает данные при запуске. При удалении профиля удаляются ключ и файл сессии.

Для обычной установки выберите установщик [x64](https://github.com/a3app/loft/releases/download/v1.0.72/loft-windows-1.0.72-x64-setup.exe) или [x86](https://github.com/a3app/loft/releases/download/v1.0.72/loft-windows-1.0.72-x86-setup.exe). Для ручной распаковки выберите архив с окончанием `-portable.zip` и откройте `loft-portable/loft.exe`.

**Windows 1.0.55** позволяет выбрать DNS для каждого профиля. Можно оставить системные настройки, получить адреса от сервера или указать свои IPv4-адреса. После изменения переподключите TUN. Служба проверит маршрут до каждого выбранного DNS через Wintun.

Для одинаковых подсетей ручное правило имеет приоритет над импортированным. При удалении импортированного правила Loft сохраняет исключение. Служба восстанавливает пропавшие маршруты и настройки DNS. В журнале диагностики видны источники правил и результат их применения.

В режиме полного туннеля WFP блокирует внешний трафик IPv6. Если задан DNS туннеля, WFP также блокирует обращения к порту 53 вне туннеля, кроме локальной петли. При раздельной маршрутизации IPv6 может идти напрямую. Исправлен таймаут первого запроса SOCKS после перезапуска ядра.

Узел теперь передаёт маску сети Loft. Со старым узлом клиент добавляет маршруты к известным участникам, шлюзу и объявленным сетям. Для доступа ко всей сети обновите узел или добавьте точную подсеть в зону «Через Loft».

**Windows 1.0.54**. В разделе **Настройки → Маршрут → Служба туннеля** можно установить службу без профиля, перенести её или удалить. Перед удалением отключитесь и снимите блокировку трафика.

Если папка portable доступна пользователю для записи, Loft помещает в `%ProgramFiles%\Loft Tunnel\bin` только службу и Wintun. Приложение и служба проверяют подпись обновления независимо. Если новая версия не запускается, обе части возвращаются к прежней версии. Исправлено повторное обновление после отката.

Для TUN ядро и служба используют один список IPv4-адресов. При смене сети Loft обновляет маршруты. Время ожидания DNS и подключения ограничено, в журнале видны длительность попытки и выбранный адаптер. При временной ошибке Loft делает до восьми повторов. Ручное отключение и явный отказ в авторизации останавливают повторы.

**Windows 1.0.53** открывает список языков в том же меню трея. Для возврата выберите «← Назад» или нажмите ← либо Esc. Галочки занимают отдельную колонку, поэтому надпись «Раздельная маршрутизация» остаётся на месте.

Если для TUN не хватает службы, нажмите «Установить службу» в главном окне, в панели трея или в контекстном меню. Предупреждение в журнале появится один раз. После установки Loft повторит подключение, если выбран тот же профиль с TUN. Для SOCKS служба не нужна.

При автоматическом выборе адаптера Loft отдаёт предпочтение физическому интерфейсу с наименьшей метрикой среди доступных маршрутов IPv4 по умолчанию. Исправлена обработка имени `Local Area Connection` в старых версиях Windows.

**Windows 1.0.52**. В окне «О программе» нажмите «Проверить обновления». Кнопка покажет результат проверки или предложит обновиться до конкретной версии. Повторное нажатие запускает установку. В этом же окне виден ход загрузки, а после ошибки можно повторить попытку. Отдельное предложение появляется только при автоматической проверке при запуске.

На Windows 7 у значка в трее появилась медная обводка и цветной индикатор состояния. После перезапуска Проводника Loft восстанавливает значок. Один щелчок открывает панель состояния, двойной — главное окно, правый — меню. У каждого профиля есть свои кнопки подключения и редактирования. Можно отключить все соединения сразу. При переименовании профиля сохраняется ключ. Длинные списки можно прокручивать колёсиком и с клавиатуры.

**Windows 1.0.51** исправляет сбой при открытии меню в трее на Windows 7. Клиент работает со службой в фоновом режиме и показывает подключение после проверки канала пакетов и сетевых настроек. При ошибке служба откатывает изменения, при обрыве удаляет свои маршруты и восстанавливает DNS. Добавлена поддержка Wintun для SSTP, VLESS и Trojan.

В режиме «Без VPN — без интернета» временные фильтры WFP блокируют исходящий IPv4 и IPv6 при разрыве связи, кроме локальной петли. На время подключения разрешены порт 53 и адреса серверов. При остановке службы, в том числе во время обновления или перезагрузки, фильтры снимаются.

**Windows 1.0.50**. Если служба уже установлена, один раз запустите установщик [x64](https://github.com/a3app/loft/releases/download/v1.0.50/loft-windows-1.0.50-x64-setup.exe) или [x86](https://github.com/a3app/loft/releases/download/v1.0.50/loft-windows-1.0.50-x86-setup.exe). Для ARM64 доступен ZIP. Новая служба проверяет подпись, хеш, версию и архитектуру пакета. В защищённой папке последующие обновления идут без UAC. При ошибке замены или запуска Loft пытается восстановить прежние файлы и службу. Для копий без службы сохраняется прежний порядок обновления.

Вспомогательные файлы перенесены в `bin/`, переводы в `lang/`. Если выбранный перевод недоступен, Loft использует встроенный английский. DNS следует за активным туннелем. Исправлена обработка незавершённых загрузок в GET и SOCKS5. Пакеты Keenetic используют формат Entware, а панель работает через веб-сервер и авторизацию роутера.

**1.0.49 для macOS** — В режиме нескольких профилей можно запускать подключения параллельно. При ошибках GET и WebSocket виден код HTTP. Журнал больше не сообщает о тайм-ауте при досрочном сбое и отбрасывает HTML-разметку страниц ошибок шлюза.

1.0.48: macOS — бандл Loft.app, SetFile -a B. Журнал: Копировать/Экспорт сверху, Очистить/Назад снизу. loft-front пишет по-английски, окно показывает язык интерфейса (`GET seq=… · фронт сбросил соединение`). GET — ClampGetDown/ClampPadMax с int, без wrap uint32/byte. Протокол loft/1.0.

1.0.47: macOS — журнал: Clear и отрисовка больше не роняют приложение (дыры NSLayoutManager → NSException → SIGILL). Кнопка «Экспорт» пишет журнал в .txt. Протокол loft/1.0.

1.0.46: GET — Status get_down (node.conf) потолок тела, по умолчанию 256 КиБ (пол 16, потолок 1 МиБ). Status pad_max — idle-Pad в inflight, по умолчанию 8; 6-й байт CmdTune может снизить. Клиенты 1.0.43 хвост игнорируют (padMax 4). Origin HTTP снимает TCP_NOTSENT_LOWAT (16 КиБ держал GET/WS ~11 Мбит/с). Протокол loft/1.0.

1.0.45: GET — дуплекс больше не режет тело до 96 КиБ; при жирном Cookie нода и так не ждёт mux, скачка 256 КиБ (192 при нескольких потоках). Протокол loft/1.0.

1.0.44: Keenetic — ISP next hop ставится до dial (пин без шлюза был 0.0.0.0, ARP шёл на ноду в WAN). После down объект OpkgTun остаётся: persistent opkgtunN и IFF_UP до ip address. Dist — APK с версией в конце имени (`loft-android-1.0.44.apk`) попадают в GitHub Release. Протокол loft/1.0.

1.0.43: macOS — unix-сокет TUN в `/tmp/loft-tun-<pid>-<fnv>.sock`, длинный id импорта больше не ломает bind (Darwin sun_path 104). Панель — inbound VLESS (Reality/Vision, TCP) на порту 4433, в диалоге ключа `vless://`. Dist — имена `loft-<продукт>-<ver>[-<os>]-<arch>`; апдейтеры ещё принимают имена 1.0.42. Keenetic — ndmc публикует OpkgTun до открытия tun, обновления с канала сборки. Протокол loft/1.0.

1.0.42: нода — Prometheus `/metrics` выкл, пока не задано `metrics HOST:PORT` (обычно 127.0.0.1:9101). Панель — OpenAPI 3.1 существующего `/api/` в docs/panel-api.yaml, Bearer `lpt_`. Внутренние id 4, 7 и 8 зарезервированы без назначенного шифра; GET не подтверждает 0, 2, 3, 5. Dist macOS — повтор `hdiutil detach` при EBUSY. Keenetic — Entware ipk `loft-ndms-1.0.42-{aarch64,armv7,mipsel}.ipk` и sidecar `.sha256`; панель ставит более новый ipk из latest, когда оба файла на месте. Протокол loft/1.0.

1.0.41: внутренний AEGIS-128L (RFC 10032) — id 3, прямые фронты могут подтвердить после Status; GET не подтверждает 0, 2, 3, 5 и 8. Reel-256 убран с main, id 8 зарезервирован под экспериментальный шифр. AEAD ChaCha20-Poly1305 и AES-256-GCM кэшируются на ключ сессии. Спека GET `plain`/`tight` совпадает с нодой: inflight 8/16, Cookie 16 КиБ, handshake 20 с, data 15/6 с, hold mux не больше 1 с; HTTP 413 делит бюджет Cookie пополам (пол 1024); idle pad отвечает сразу; три повторных 404 одной GET-последовательности забывают sid. Нода отдаёт Prometheus text 0.0.4 на 127.0.0.1:9101/metrics (`metrics off` выключает). Протокол loft/1.0.

1.0.40: панель — в окне участника вкладка «Подключения»: карточка на каждое живое устройство (instance_id, overlay IP, фронт, путь, адрес, с какого момента, трафик); имя устройства — instance_id, у overlay нет Ethernet, MAC не выдумывается. Вкладка брала макетную выборку, поэтому онлайн-участник выглядел пустым; `/api/presence` теперь отдаёт список устройств из node-status.json, а не схлопывает его в одну строку на участника. Программа и версия клиента пока пустые. Протокол loft/1.0.

1.0.39: нода — контроллер или релей больше не теряет горутину на каждом HTTP/1.1 hub- или замаскированном соединении: одноразовый listener, который отдаёт соединение HTTP-серверу, не будил второй Accept, сервер парковался навсегда и держал соединение; теперь он возвращается при закрытии соединения (утечка росла без предела при переподключениях ws-клиентов). Конфиг — отклоняется больше одного резервного релея с `auto_promote`: два резерва одного поколения при простое контроллера оба повысились бы и дали split-brain, который fencing («новее поколение — побеждает») не разрешает. Протокол loft/1.0.

1.0.38: Android — заставка при запуске больше не обрезается. На Android 12+ система обрезает иконку splash по кругу, а там был полный lockup — края знака и надписи срезало; теперь на splash только знак, вписанный в круг. Протокол loft/1.0.

1.0.37: Android — ссылки в подвале «Настроек» больше не жмутся к центру: «Сброс» слева, «Журнал» по центру, «О приложении» справа, каждая занимает треть ширины. Протокол loft/1.0.

1.0.36: Android — на Android 15+ приложение рисуется «от края до края», и у части экранов верхний ряд (заголовок, кнопка «Списки маршрутов», стрелка «назад») уходил под статус-бар и вырез камеры, где его нельзя было нажать; теперь каждый экран держит контент ниже системных панелей и выше навигации и клавиатуры. Протокол loft/1.0.

1.0.35: Android — с включённой раздельной маршрутизацией приложения больше не вылетают: большие списки давали VPN около 7000 маршрутов, и Android не мог передать такую таблицу приложениям; теперь маршрутов не больше 1200, списки, которые помещаются, не меняются, большие объединяются в более широкие блоки по краям; блок-лист по-прежнему проверяется точно. Протокол loft/1.0.

1.0.34: Android — плавность и стабильность (подвисания на Xiaomi HyperOS): сессия VPN на своём потоке, ежесекундный опрос больше не перечитывает списки и не пересохраняет профили на потоке интерфейса; списки и профили маршрутов — в отдельных файлах с атомарной записью в фоне; изменения настроек сливаются в одну пересборку туннеля, экраны перерисовывают только изменившееся; поток чтения TUN не утекает при пересборке и не выделяет память на пакет; сохранённые подключения пишутся атомарно и не теряются при сбое хранилища ключей; плитка на Android 14+, повторный импорт после поворота, стоп во время рукопожатия исправлены; на TV фокус пульта больше не прыгает. Движок не повторяет запрещённые Android 11+ запросы интерфейсов. Протокол loft/1.0.

1.0.33: Dist — имена GUI `macos-arm`/`macos-intel` и `windows-x86-64`/`x86`/`arm64`, контейнер MikroTik; Android — многострочная вставка ссылки, шит добавления двумя карточками, крупный шрифт на Настройках/О программе/Scan, без порта SOCKS в списке; MikroTik — SOCKS можно выключить, LAN nat или route; нода — аренды overlay после рестарта, TUN через netlink; macOS — грузинский UI; панель — HELO и вход в Roundcube. Протокол loft/1.0.

1.0.32: панель — при удалении почтового домена можно удалить и его DNS-записи, созданные панелью (галочка, включена по умолчанию), сертификат mail.<домен> уходит вместе с доменом; Namecheap — id записей теперь HostId, а не позиция, старые id чинятся при чтении зоны; нода на Go 1.27+ сама включает расширенный CONNECT HTTP/2 (фронты h2 и l3); SHA256SUMS с голыми именами файлов; Android — отчёты о сбоях в GitHub, крупный системный шрифт, значок в безопасной зоне. Протокол loft/1.0.

1.0.31: профили маршрутов — cap 30 lists_inline, CmdLists 13, kinds 4–6, копия оператора, loft://routes; Android — зона Block, локальный DNS, приложения вокруг туннеля, свайп/выбор/отмена; QUIC — BBR или фиксированная скорость через форк a3app/quic-go, TCP остаётся на ядре; Windows — трей Win7 SP1; mux больше не пишет в закрытый канал; панель — изоляция VLAN, сортировка портов, светодиоды; P2P — запечатанное рукопожатие, witness внутри TLS. Протокол loft/1.0.

1.0.30: VLESS — XHTTP stream-up, кадр Vision с UUID в одной TLS-записи с заголовком, на application data command end, а не direct; macOS подписывает сессию xhttp, reality, vision или tcp. Слив или удаление релея закрывает его транк. Hello несёт controller_pin. Takeover — подписанное поколение контроллера после повышения standby. Панель при смене ключа показывает, сколько уже подключённых устройств ему доверяет. Протокол loft/1.0.

1.0.29: прямой фронт может подтвердить clear или AES-256-GCM после Status, GET остаётся ChaCha20-Poly1305; реестры номеров, вопросы безопасности и конфиденциальность; буферы сокета на autotune, unsent 16 КиБ, park потока 8 МиБ; линии mux на живой сессии; tight — четыре HTTP/2; в loft:// authority — нода, edge — URL первого GET; панель — сегменты вкладками, у VLAN свой L3, проверка ping. Протокол loft/1.0.

1.0.28: Dist публикует подписанные GitHub APK, имена файлов с версией; GET вешает лишние фронты в фоне и не цепляет их на CDN; macOS — один GET outbound и `sstp://`; панель — Адаптеры / Внешние каналы. Протокол loft/1.0.

---

## 中文

loft 是跑在 TLS 1.3 里面的覆盖网。应用走本机 SOCKS5 或 TUN。流复用，ChaCha20-Poly1305，外面是普通 HTTPS：GET、WebSocket、HTTP/2、QUIC、HTTP/3。节点前面可以接 CDN。协议 **loft/1.0**。分享 URI `loft://`。

本 Dist：macOS 应用（`macos-arm` / `macos-intel` DMG）、Linux/macOS CLI（`loft`、`loft-front`、`loft-probe`、`loft-bench`）、节点（tar.gz 和 .deb）、面板（tar.gz 和 .deb）、Android 旁路 APK（手机和电视）、Windows x64 和 x86 安装程序、amd64、386 和 arm64 压缩包、MikroTik 容器、Keenetic Entware 包（`loft-ndms` aarch64、armv7、mipsel，各带 `.sha256`）。GitHub 版本用下一份发布里的 zip 替换自己的目录。iOS / Sailfish 不在这次包里。

**1.0.72 成员接入。** VLESS、Trojan 和 Shadowsocks 2022 支持使用 Loft 成员的地址、VLAN 和访问规则。安装相应的服务端，在成员设置中启用协议，点击“显示密钥”获取链接和二维码。连接前请检查防火墙和节点的 TLS 证书。

**Windows 1.0.70** 修复了小屏幕上设置窗口的滚动问题。在 **Loft** 外观下，**重置**按钮和选项卡固定在顶部。将列表滚动到底部时，最后一个开关可以完整显示。

**Windows 1.0.69** 在**系统**外观下为所有窗口和托盘菜单采用 Windows 原生控件。可以调整窗口大小，用 Tab 键在控件之间切换，并从托盘子菜单选择配置和语言。在**设置 → 通用 → 外观**中切换外观时，已输入的文字和选区会保留。默认外观仍为 **Loft**。

**Windows 1.0.68** 修复了在 Windows 7 上创建第二个 Wintun 适配器时第一个隧道可能中断的问题。主窗口和托盘现在会分别显示每个连接的上传 ↑ 和下载 ↓ 速率，低速流量也能看到。停用 SOCKS5 后，对应行显示“关”。删除配置时，如果旧版选择文件指向该配置，客户端也会将其清除。

请同时更新 Windows 客户端和隧道服务，使适配器修复生效。

**macOS 1.0.68** 隐藏了手动连接配置旁的启动标记，为配置名称留出更多空间。

**面板 1.0.67** 改进了放大后的 Loft 二维码显示，方便扫描。登录后，交换机立即按已保存的设置显示链路和活动指示灯。将鼠标悬停在端口上时，金色边框的四条边都清晰可见。

**节点 1.0.66** 修复了通过 GET 检测网关连通性时并发刷新状态可能引发的死锁。该问题可能导致流量中断，面板中的连接状态也会停止更新。

**面板 1.0.66** 让 Loft 连接二维码沿标志轮廓留白。在设置中可选择 Loft、黄铜色 Loft、自定义透明背景标志或无标志。点击二维码即可放大。现有密钥仍可使用。

**Windows 1.0.65** 支持同时连接多个 TUN 配置。每个配置都有独立的 Wintun 适配器、路由和 DNS 设置。星号标记主隧道。启用故障转移后，另一个活动隧道可以接管默认路由，无需重新连接。

请同时更新 Windows 客户端、核心和隧道服务。每条活动隧道都需要不同的本地 IPv4 地址。

**macOS 1.0.64** 在启动时保留默认路由，并在应用内更新后检查默认网关是否缺失。点击按钮或复制日志时，日志窗口中的图标保持对齐。

**管理面板 1.0.63** 显示加载进度，并自动重试中断的下载和请求。如果重试失败，可以点击页面上的按钮再次加载。交换机和菜单中表示带标签 VLAN 的金色 T 改用常规字重。

**Windows 1.0.63** 在应用内更新后恢复活动连接，并在日志中记录切换到备用 DNS 的情况。**macOS 1.0.63** 的两个更新按钮均显示下载和安装进度。

**1.0.62 的 VLAN 支持**。一个端口可加入一个不带标签的网段和多个带 VLAN 标签的网段。Loft 通过隧道路由 IPv4 流量。添加 VLAN 前请先更新节点和客户端。旧版客户端只能使用不带标签的网段。

**管理面板**。可在交换机表格中分配 VLAN。窄屏下侧边栏会自动收起。重启后会保留已完成的恢复任务状态。

**Windows 1.0.61** 修复了切换到 Wintun 后仍沿用旧路径的问题。Windows 7 曾通过物理网卡访问 `1.1.1.1`。请同时更新客户端和服务。

**DNS** 内置 TUN 解析器通过 Loft 会话发送查询。若 Cloudflare（`1.1.1.1`）超时或返回 SERVFAIL、REFUSED，客户端会尝试 Google（`8.8.8.8`），并在接下来的 30 秒内优先使用它。两家提供商都可能看到查询的域名。手动设置的 DNS 地址保持不变。

**macOS 1.0.61** 对齐了日志按钮的图标和文字。复制成功后，按钮会短暂显示对勾。

**Windows 1.0.60** 修复了隧道启动过早报错的问题，以及 Windows 7 配置 DNS 时的 `notify=87` 警告。服务会等待 Wintun 的 IPv4 地址可用，然后检查通往各个 DNS 服务器的路由。日志会显示启动阶段和等待时间。

加宽的**日志**窗口会自动换行，长网址也无需横向滚动。Loft 外观采用细滚动条。**导出**可将最近的 400 条记录保存为 UTF-8 文本，保留原始换行。**关于**窗口与 Mac 版一样显示“Made with love ♥ by A³”。

**macOS 1.0.60** 更新了启动模式图标。光标表示不连接，闪电表示始终连接，带 A 的闪电表示记住上次的状态。图标与文字高度对齐。

**Windows 1.0.59** 更新了设置、配置编辑器和托盘菜单。打开**设置 → 通用 → 外观**，可在 **Loft** 和**系统**之间切换。系统模式使用 Windows 配色和复选框，关闭动画。更改外观不会中断连接。简化界面仍可单独设置。

**macOS 1.0.59** 修复了从“关于”窗口更新后连接未恢复的问题。更新后首次启动时，Loft 只恢复退出前已连接的配置，包括手动建立的连接。正常启动设置保持不变。圆圈中的减号表示“不连接”。

从 1.0.58 的“关于”窗口升级时，可能仍需手动连接一次。此修复适用于从 1.0.59 或更高版本发起的更新。

**macOS 1.0.57** 修复了访问密钥可能出现在文件名中的问题。首次启动时，Loft 会为已保存的配置及对应的会话文件分配随机 UUID，同时保留当前选择、已设置的显示名称和连接参数。若迁移中断，下次启动时会继续。

导出时默认使用 UUID 作为文件名。YAML 和导出的 `.loft` 文件中仍包含密钥。如果其他人看到了含密钥的旧文件名，请更换密钥。

如需仅在本次启动时连接所选配置，请先退出 Loft，再运行 `open -a Loft --args --connect`。自动连接设置不会更改。

**Windows 1.0.56**。如果便携版提示服务由其他副本管理，请检查是否仍有旧版 `Program Files\Loft\loft-svc.exe`。请先断开旧客户端的隧道，关闭断网保护并退出。在新版中选择**设置 → 路由 → 更新服务**，确认一次 Windows 权限请求。

仅检测到旧版安装时才会显示此按钮。Loft 会将服务和 Wintun 迁移到 `Program Files\Loft Tunnel`，验证启动结果，失败时尝试恢复旧服务。请一起更新客户端和核心。

导入前可预览配置、服务器、TUN 和 SOCKS。完全重复的配置会跳过，当前选择保持不变。通过文件或链接启动时不会自动连接。修复了多配置 YAML、各传输方式路径及指定端口的解析。SOCKS 仅监听本机回环地址。

Loft 会将 SSTP、Trojan 和 VLESS 地址中的凭据移至 Windows DPAPI，通过独立管道向核心传递密钥。密钥冲突时跳过该配置并保留原文件。导出文件仍包含密钥。写入中断后会在下次启动时恢复，删除配置时也会删除密钥和会话文件。

常规安装请选择 [x64 安装程序](https://github.com/a3app/loft/releases/download/v1.0.72/loft-windows-1.0.72-x64-setup.exe) 或 [x86 安装程序](https://github.com/a3app/loft/releases/download/v1.0.72/loft-windows-1.0.72-x86-setup.exe)。手动解压请选择以 `-portable.zip` 结尾的文件，然后运行 `loft-portable/loft.exe`。

**Windows 1.0.55** 支持为每个配置单独选择系统 DNS、节点提供的 DNS 或自定义 IPv4 地址。更改后请重新连接 TUN。服务会检查到每个所选 DNS 服务器的路由是否经过 Wintun。

同一子网的手动规则优先于导入规则。删除导入规则时，Loft 会保留排除项。服务会恢复丢失的路由和 DNS 设置。诊断日志会记录规则来源和应用结果。

全局隧道模式下，WFP 会阻止外部 IPv6 流量。设置隧道 DNS 后，除本机回环外，WFP 还会阻止隧道外的 53 端口流量。分流模式仍允许 IPv6 直连。此版本修复了内核重启后首次 SOCKS 请求超时的问题。

节点现在会发送 Loft 网络前缀。使用旧节点时，客户端会添加已知成员、网关和已通告网络的路由。若需访问整个网络，请更新节点或手动添加准确的隧道子网。

**Windows 1.0.54**。在**设置 → 路由 → 隧道服务**中，无需创建配置文件即可安装服务，也可以迁移或卸载当前副本的服务。卸载前请先断开连接并关闭断网保护。

如果便携版目录允许用户写入，Loft 只将服务和 Wintun 安装到 `%ProgramFiles%\Loft Tunnel\bin`。客户端和服务分别验证更新签名。新版本启动失败时，两者都会回滚。此版本修复了回滚后再次更新时无法连接服务的问题。

TUN 路由和内核连接使用同一份 IPv4 地址列表。网络变化时，Loft 会刷新路由。DNS 查询和连接尝试设有超时限制，日志记录网卡和耗时。遇到临时故障时最多重试八次，手动断开或服务器明确拒绝认证后停止重试。

**Windows 1.0.53** 现在可以直接在托盘菜单中选择语言。点击“← 返回”或按左方向键、Esc 键即可返回。勾选标记单独占一列，切换“分流”时文字位置保持不变。

如果 TUN 连接需要安装 Loft 服务，可在主窗口、托盘面板或右键菜单中选择“安装服务”。多次尝试只记录一次提示。安装完成后，若仍选中同一份启用 TUN 的配置，Loft 会重试连接。SOCKS 无需安装服务。

自动选择网卡时，Loft 会优先使用可用的 IPv4 默认路由中总跃点数最低的物理网卡。旧版 Windows 上名为 `Local Area Connection` 的网卡也能正确识别。

**Windows 1.0.52**。在“关于”窗口中检查更新，按钮会显示当前已是最新版本，或提示可更新到的版本号。再次点击即可安装。下载进度和错误信息都显示在同一窗口中，失败后可以重试。只有启动时的自动检查会弹出单独的更新提示。

Windows 7 的托盘图标增加了铜色轮廓和彩色状态灯。资源管理器重启后，Loft 会恢复托盘图标。单击查看状态，双击打开主窗口，右击打开菜单。每个配置都有独立的连接和编辑按钮，也可以一次断开所有连接。重命名配置时保留密钥。长列表支持鼠标滚轮和键盘滚动。

**Windows 1.0.51** 修复了 Windows 7 打开托盘菜单时的崩溃。客户端在后台与服务通信，确认数据包管道和网络配置后才显示已连接。配置失败时会回滚更改，断开后会删除自身路由并恢复 DNS。SSTP、VLESS 和 Trojan 现在支持 Wintun。

启用断网保护后，临时 WFP 过滤器会在断线时阻止除回环以外的 IPv4 和 IPv6 出站流量。重新连接期间允许端口 53 和服务器地址。服务停止时过滤器失效，包括更新和重启期间。

**Windows 1.0.50**。已安装旧版服务的用户需先运行一次 [x64 安装程序](https://github.com/a3app/loft/releases/download/v1.0.50/loft-windows-1.0.50-x64-setup.exe) 或 [x86 安装程序](https://github.com/a3app/loft/releases/download/v1.0.50/loft-windows-1.0.50-x86-setup.exe)。ARM64 提供便携 ZIP。新版服务会检查签名、哈希值、版本和架构。在受保护的目录中，后续更新无需 UAC 提示。替换文件或启动失败时，Loft 会尝试恢复旧文件和服务。无服务时沿用原更新流程。

辅助程序移至 `bin/`，翻译移至 `lang/`。选定语言不可用时使用内置英语。DNS 查询通过活动隧道发送。改进了 GET 和 SOCKS5 对未完成上传的处理。Keenetic 软件包采用 Entware 格式，面板接入路由器的网页服务和身份验证。

**macOS 1.0.49** 支持多个配置并行等待连接。GET 和 WebSocket 握手失败时会保留 HTTP 状态码。日志不再将提前失败误报为 25 秒超时，并过滤网关错误页中的 HTML 标记。

1.0.48：macOS — 包名为 Loft.app，SetFile -a B。日志：上方复制/导出，下方清除/返回。loft-front 写英文，窗口按界面语言显示（`GET seq=… · 前置重置了连接`）。GET — ClampGetDown/ClampPadMax 收 int，不再经 uint32/byte 回绕。协议仍是 loft/1.0。

1.0.47：macOS — 日志窗口：Clear 与绘制不再因 NSLayoutManager 填洞抛 NSException 而 SIGILL。导出按钮把日志写成 .txt。协议仍是 loft/1.0。

1.0.46：GET — Status get_down（node.conf）为响应体上限，默认 256 KiB（下限 16 KiB，上限 1 MiB）。Status pad_max 为空闲 Pad 在途数，默认 8；CmdTune 第 6 字节可下调。1.0.43 客户端忽略尾部（本地 padMax 仍为 4）。Origin HTTP 去掉 TCP_NOTSENT_LOWAT（16 KiB 曾把 GET/WS 下载钉在约 11 Mbit）。协议仍是 loft/1.0。

1.0.45：GET — 双向不再把 body 封顶 96 KiB；胖 Cookie 上行本来就不加 mux 等待，下载仍是 256 KiB（多流 192 KiB）。协议仍是 loft/1.0。

1.0.44：Keenetic — 拨号前写入 ISP next hop（无网关的 pin 曾是 0.0.0.0，ARP 打到 WAN 上的节点）。down 之后 NDM OpkgTun 对象仍在：persistent opkgtunN，在 `ip address` 前 IFF_UP。Dist — 版本在文件名末尾的 APK（`loft-android-1.0.44.apk`）会进 GitHub Release。协议仍是 loft/1.0。

1.0.43：macOS — TUN unix 套接字改为 `/tmp/loft-tun-<pid>-<fnv>.sock`，导入指纹过长不再撑爆 Darwin sun_path（104）。面板 — VLESS inbound（Reality/Vision，TCP）默认 4433，成员密钥对话框发 `vless://`。Dist — 文件名 `loft-<product>-<ver>[-<os>]-<arch>`；更新器仍接受 1.0.42 旧名。Keenetic — ndmc 先发布 OpkgTun 再打开 tun，更新跟构建通道。协议仍是 loft/1.0。

1.0.42：节点 — Prometheus `/metrics` 默认关，仅当设置 `metrics HOST:PORT`（通常 127.0.0.1:9101）。面板 — 现有 `/api/` 的 OpenAPI 3.1 见 docs/panel-api.yaml，Bearer `lpt_`。内部 id 4、7、8 保留，未指定密码；GET 不确认 0、2、3、5。Dist macOS — `hdiutil detach` 在 EBUSY 时重试。Keenetic — Entware ipk `loft-ndms-1.0.42-{aarch64,armv7,mipsel}.ipk` 及 `.sha256`；两个文件都在最新发布里时，面板安装更新的 ipk。协议仍是 loft/1.0。

1.0.41：数据面 AEGIS-128L（RFC 10032）为 id 3，直连前置可在 Status 后确认；GET 不确认 0、2、3、5、8。Reel-256 已离开 main，id 8 仍留给实验密码。ChaCha20-Poly1305 与 AES-256-GCM 的 AEAD 按会话密钥缓存。GET `plain`/`tight` 规格与节点一致：inflight 8/16，Cookie 16 KiB，握手 20 秒，数据 15/6 秒，节点 mux hold 最多 1 秒；HTTP 413 把 Cookie 预算减半（下限 1024）；空闲 pad 立刻返回；同一 GET 序号三次重试 404 则丢弃 sid。节点在 127.0.0.1:9101/metrics 提供 Prometheus text 0.0.4（`metrics off` 关闭）。协议仍是 loft/1.0。

1.0.40：面板 — 成员窗口增加「连接」页：每台在线设备一张卡片（instance_id、overlay IP、前置、路径、地址、起始时间、流量）；设备名是 instance_id，overlay 没有以太网，不编造 MAC。该页原先用的是样例数据，在线成员看起来是空的；`/api/presence` 现在返回 node-status.json 里的逐设备列表，而不再压成每个成员一行。客户端程序与版本暂时留空。协议仍是 loft/1.0。

1.0.39：节点 — 控制器或中继不再在每条 HTTP/1.1 hub 连接或伪装连接上泄漏一个 goroutine：把连接交给 HTTP 服务器的一次性 listener 不会唤醒第二次 Accept，服务器永远停驻并占住连接；现在连接关闭时它会返回（随着 WebSocket 前置客户端重连，泄漏无上限增长）。配置 — 拒绝多于一个带 `auto_promote` 的备用中继：同一世代的两个备用在控制器故障时会同时提升而脑裂，fencing（“更新世代胜出”）无法解决。协议仍是 loft/1.0。

1.0.38：Android — 启动闪屏不再被裁剪。Android 12+ 会把闪屏图标裁成圆形，而那里放的是完整标志组合，标记与文字的边缘被切掉；现在闪屏只用标记本身，正好落在圆内。协议仍是 loft/1.0。

1.0.37：Android — 设置底部的链接不再挤在中间："重置"靠左、"日志"居中、"关于"靠右，各占三分之一宽度。协议仍是 loft/1.0。

1.0.36：Android — 在 Android 15 及以上系统应用全屏绘制到边缘，部分界面的顶部（标题、"路由列表"按钮、返回箭头）会被状态栏和摄像头挖孔遮住、无法点击；现在每个界面都把内容保持在系统栏下方、导航栏与键盘上方。协议仍是 loft/1.0。

1.0.35：Android — 开启分流路由时其他应用不再闪退：大型列表让 VPN 有约 7000 条路由，Android 无法把这么大的路由表传给应用；现在路由不超过 1200 条，放得下的列表不变，过大的在边缘合并为更宽的网段；封锁列表仍逐包精确检查。协议仍是 loft/1.0。

1.0.34：Android 流畅度与稳定性（小米 HyperOS 卡顿）— VPN 会话跑在独立线程，每秒轮询不再在界面线程重读路由列表或重存配置；路由列表与路由配置移到独立文件，后台原子写入；设置改动合并为一次隧道重建，界面只重绘变化部分；TUN 读线程不再在重建时泄漏、每包不分配内存；已存连接原子写入，密钥库故障不再清空；修复 Android 14+ 快捷开关、旋转后重复导入、握手中停止；电视遥控焦点不再跳动。引擎不再反复尝试 Android 11+ 禁止的网卡查询。协议仍是 loft/1.0。

1.0.33：Dist — GUI 文件名改为 `macos-arm`/`macos-intel` 和 `windows-x86-64`/`x86`/`arm64`，加入 MikroTik 容器；Android — 粘贴栏改为多行、添加连接为两张卡片、大号系统字体下的设置/关于/扫描、连接列表不再写 SOCKS 端口；MikroTik — SOCKS 可关，LAN nat 或 route；节点 — overlay 租约跨重启，Linux TUN 走 netlink；macOS — 格鲁吉亚语界面；面板 — HELO 与 Roundcube 一键登录。协议仍是 loft/1.0。

1.0.32：面板 — 删除邮件域名时可一并删除面板为其创建的 DNS 记录（确认框中的勾选，默认开启），mail.<域名> 证书随域名删除；Namecheap 记录 id 改用 HostId 而非位置，旧 id 在读取区域时修复；Go 1.27+ 构建的节点自行开启 HTTP/2 扩展 CONNECT（h2、l3 前端）；SHA256SUMS 只写文件名；Android — 崩溃报告发到 GitHub、大号系统字体、图标在安全区内。协议仍是 loft/1.0。

1.0.31：路由配置 — cap 30 lists_inline、CmdLists 13、kinds 4–6、运营方副本、loft://routes；Android — Block 区、本机 DNS、隧道周边应用、滑动/多选/撤销；QUIC 经 a3app/quic-go 分叉切 BBR 或固定速率，TCP 仍走内核默认；Windows 托盘 Win7 SP1；mux 不再往已关闭通道写；面板 VLAN 隔离、端口排序、指示灯；P2P 密封握手，witness 走 TLS。协议仍是 loft/1.0。

1.0.30：VLESS 支持 XHTTP stream-up；Vision 的 UUID 填充帧与请求头在同一条 TLS 记录里，application data 用 command end 结束填充，不发 direct；macOS 状态行按 xhttp、reality、vision 或 tcp 标注。排空或删除中继会关掉它的 trunk。Hello 携带 controller_pin。Takeover 是 standby 提升后经过签名的控制器世代。面板换钥时显示已有多少在线设备信任新钥。协议仍是 loft/1.0。

1.0.29：直连前置可在 Status 之后确认 clear 或 AES-256-GCM，GET 仍是 ChaCha20-Poly1305；编号表、安全考虑与隐私；套接字缓冲交给内核 autotune，unsent 上限 16 KiB，流 park 8 MiB；mux 线路挂在活会话上；tight 要四条 HTTP/2；loft:// 的 authority 是节点，edge 只是第一次 GET 的 URL；面板里网段以标签打开，VLAN 自有 L3，有 ping 检查。协议仍是 loft/1.0。

1.0.28：Dist 发布已签名 GitHub APK，文件名带版本；GET 在后台挂额外前置、CDN 上不挂；macOS 单 GET outbound 和 `sstp://`；面板「适配器 / 外部通道」。协议仍是 loft/1.0。
