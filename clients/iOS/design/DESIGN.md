# loft · iOS client

**English** · [Русский](DESIGN_ru.md) · [中文](DESIGN_zh.md)

The iPhone app uses a Packet Tunnel extension. Logo, color palette and typography: [`brand/`](../../../docs/brand/). Interactive prototype: [`index.html`](index.html); every state has its own link, e.g. `index.html#edit-sstp`, `#settings-route`, `#home-off` (the address changes as you click). Protocol: [docs/protocol.md](../../../docs/protocol.md). Import URI: [docs/share.md](../../../docs/share.md).

The SwiftUI app is in [`../App/`](../App/). Home is `HomeView` with Xcode Canvas `#Preview` (`Home · off` / `on` / `simple`; also connecting, ru, zh). Settings is `SettingsView` (`Settings` / `Settings · ru` / `About`): General / Route / Connection, language chips apply at once via `LoftPrefs`. The Go client runs inside the Network Extension and manages the session without a separate `loft-front` process. Until profile management is available, `ContentView` loads the YAML configuration.

The prototype adapts the **macOS interface** (`clients/macOS`, `L10n.swift`, status / list / edit / settings / onboard / journal / about) on a phone. The screens use the same labels, fields and navigation structure as the macOS app. iOS keeps one Packet Tunnel, camera scan, swipe/long-press on the list, and the system VPN row. The mobile app omits the SOCKS listener, Dock integration and login item. Only one tunnel can be active at a time.

---

## 1. App features

The inbound is the system VPN (Packet Tunnel). One profile at a time: loft (`lt_…`, no password), SSTP (user + password), or VLESS (`vless://`).

The first version saves named profiles locally, imports and exports `.loft` files, supports split routing with address lists and can block direct access if the tunnel disconnects. Users can connect and disconnect one tunnel at a time. The loft YAML configuration uses `select: auto`.

A `.loft` file holds **one or more connections**. A single file can contain different connection types, including `loft`, `sstp`, `vless`. The loft address string in the UI is `loft://`. Spec: [docs/share.md](../../../docs/share.md).

Share: scan a QR or load an image/file with `loft://`, `sstp://`, `vless://`, or a `.loft`.

The VPN connection created by the app appears in iOS settings.

The [development plan](../PLAN.md) schedules Apple TV support (tvOS 17 and later) for phase 6, after the iPhone interface. Both versions use the same Packet Tunnel extension. This prototype shows the iPhone interface.

---

## 2. Screens

The phone uses the same screens as the macOS app, arranged in one column for one-handed use.

| Screen | Contents and actions |
|--------|------|
| Home | Status window. Mark, `loft`, status indicator (tap → list), large Connect / Disconnect. Off: the indicator reads “Not connected · Home ›”, so it is clear what will open. Connecting: the indicator reads “Connecting: Home…”, a **Cancel** button and a graph labeled “handshake”. Cards follow the protocol — loft: **PROTOCOL** loft/1.0 · **FRONT** GET (“Auto” while off) · **OPTIONS** mux · mask; SSTP: **PROTOCOL** · **TRANSPORT** PPP · **AUTH** CHAP; VLESS: **PROTOCOL** · **TRANSPORT** TCP · **SECURITY** REALITY; Trojan: **PROTOCOL** · **TRANSPORT** TCP · **SECURITY** TLS. The speed chart for the last minute sits left, the current ↓ (lamp) and ↑ (stone) speeds are right-aligned to the window edge. Settings → **Speed chart**: **Lines** (default; smooth ↓ curve with a soft lamp fill, thin ↑ line, a dot on the latest value) or **Bars** (two rows of thin rounded bars, older ones fade to the left). The simplified interface hides the cards and speed chart. In the full interface, tapping a card opens a **Details** sheet (loft network address, front, MTU, server). Below, while connected, rows **External IP**, **Overlay IP** and **Route** (the gateway), as in the macOS popover (not in simplified interface). Tab bar below. |
| Connections | Each connection has its own key and address. The list shows a Connect or Disconnect button, name, host and type (`loft · get`, `sstp`, `vless`). The current connection is marked **active**. Tap a row to edit it or **Connect** to switch tunnels. Swipe right to edit or left to delete with confirmation. Press and hold for Edit, Export `.loft` (selected row only) and Delete. The `+` button opens the scanner, clipboard, file and manual entry options. The tab bar remains visible. Only one connection can be active. |
| Edit | Tap **Cancel** at the top of the modal editor to return to the previous screen. **New connection** offers a **VPN type** selector (loft, SSTP, VLESS or Trojan) and **Scan**. For saved connections the type is fixed. Use **Share** in the header to share a QR code. **Delete** at the bottom asks for confirmation.<br><br>For loft and VLESS, choose **Link** or **Manual**. The link shows the server and masks the key (`loft://lt_••••@cdn…`). Tap **Show** to reveal the full link. Both modes save the same profile. Manual loft settings include the access key, host, port, transport (**Auto**, GET, WS, H2, QUIC, H3 or L3) and path. For VLESS, enter the UUID, host, port, TLS or REALITY settings, TCP or XHTTP transport, TLS hostname, fingerprint and mode-specific fields. SSTP uses a username, password, server and PAP or CHAP. Trojan uses a password and a `trojan://` server. Check certificate settings for the selected protocol. There is no SOCKS field or interface selector. The tunnel uses Packet Tunnel. Expand **More options** to configure loft multiplexing, DNS servers and system DNS. SSTP and Trojan also have a TLS hostname setting. SSTP supports limiting the tunnel to selected addresses. |
| First launch | Choose **Scan QR Code** or **Paste link** to import a connection. For manual setup, enter the access key (`lt_…`), tap **Continue** and enter the server URL. **More options** lets you choose a transport (**Auto** by default, or GET, WS, H2, QUIC, H3 or L3) and specify a path. The path example is a placeholder. Tap **Connect**. The first connection prompts you to allow VPN access in iOS. Tap **Allow**. |
| Settings | One list with groups **General / Route / Connection**. Header Reset routes. Links **Defaults \| Log \| About**; Defaults asks first. General: simplified interface, speed units (bits or bytes; the display automatically switches to Mbit/s), language, extended log. Route: default route, **No Internet without VPN**, split routing with a **Lists** button (no failover). Connection: **Connect at Launch**, **Reconnect on Disconnect**, **Connect On Demand** (cellular and untrusted Wi‑Fi) with a **Trusted Wi‑Fi** field, public IP. Dock integration, login items, simultaneous outbound connections and SOCKS are unavailable. |
| Log | Open this screen from Settings. **‹ Settings** appears at the top, tab bar stays. Transport and session events. Only part of the key is visible. Copy / Share / Clear (with a confirmation sheet). |
| About | Open this screen from Settings. **‹ Settings** appears at the top. Mark, loft, `1.0.72`, protocols loft/1.0 · SSTP · VLESS · Trojan, a short description, “Made with love by A³”. |
| Scan | Modal: **Cancel** on top. Camera QR. From file / From Photos. Field “Or paste a link” (`loft://…, sstp://…, vless://…`), buttons **Paste** and **Add**. |
| Share QR | Modal: **Close** on top. The page displays the QR code and `loft://` link with a warning that the link contains the access key. Available actions include **Share** and **Copy link**. Export a `.loft` file to share multiple transports or connections. |
| iOS Settings → VPN | Stock list. loft Connected, type loft. Toggle is the system tunnel. |

**Simplified interface** (Settings → General): Home shows the logo, connection status and Connect / Disconnect button, tab bar. The cards and speed chart are hidden. List still has Connect/Disconnect and name. Settings stay complete.

The following features are exclusive to macOS — menu-bar popover, SOCKS5 card and port, Dock icon, login item, several simultaneous outbounds, drag-and-drop plate.

### Split routing

As in the macOS design (section 5), each **service** groups named CIDR ranges in a **zone**. The zone determines how traffic is routed. An **exclusion** removes a network from the zone and survives list updates. Local sends LAN traffic directly. Global routes the networks in `global.bat` through loft. Users can create additional zones. On iOS, Packet Tunnel uses `includedRoutes` for tunnel traffic and `excludedRoutes` for direct traffic. When the tunnel is off, all traffic goes directly to its destination. The app does not cache a separate gateway for direct traffic.

**Block zone.** A third built-in zone next to Local and Global, with no list by default. A zone’s direction is one of three: **Through loft / Bypass loft / Block**; any custom zone can block too. The zone’s networks are routed into the tunnel and the client refuses them itself at once: TCP with a reset, the rest with ICMP “unreachable”. Apps don’t wait for a timeout. Blocking works only while the tunnel is active, like all split routing. A zone’s exclusions are not blocked. The policy line and the zone list say “Blocked”, with the line “While loft is on, connections to this zone’s networks are refused at once and its domains don’t resolve.”

**Domains and local DNS.** A service can list networks, domains or both. Each domain includes its subdomains. While the tunnel is active, the system uses the client’s DNS resolver. It sends queries for bypass zones directly to the local DNS server, returns NXDOMAIN for blocked domains and forwards other queries to the node. Under Settings → Route → **Local DNS**, choose **System** (the network DNS server in use before connection, by default), **Own address** (for example `77.88.8.8`) or **DoH** (a URL). The service row shows counts such as “2 nets · 3 domains”. If a service has only domains, the first few appear in place of CIDR ranges. The Network editor shows **Domains** below the networks, except when editing an exclusion.

**Route profiles.** A profile groups routing zones, services, exclusions and local DNS settings. Only one profile is active at a time. In **Lists**, select **Profile · RU direct ›** to open **Route profiles**. Each row shows the source (“mine”, “from the operator · Home · updated today” or “from a link”). A check mark identifies the active profile. Select a row to activate it.

The **operator** label identifies a profile supplied by the node during a session (protocol §10.3, `lists_inline`). The client updates this profile automatically. It is **read-only**. In **Lists**, the editing fields are locked and the controls for adding, removing, clearing, importing and editing zones are hidden. The notice above the zones reads “The operator’s profile is read-only: it updates from the node”.

Choose **Make a copy** to create and activate a personal profile named “RU direct (copy)”. Its services are marked “mine”. **+ Import profile** adds a profile from a `loft://routes/…` link or a `.loft` file and preserves your existing rules.

Open Settings → Route to find the split routing switch and the gold **Lists** button. The screens open inside the Settings tab, with **‹ Settings** / **‹ Back** on top.

| Screen | Contents and actions |
|--------|------|
| Lists | The switch controls split routing. The zone tabs show service counts. Select **Zones** to edit a zone. Below the current direction (`Global · Through loft`) you can search by service. Each row shows the name, first CIDR ranges, network count and source. Tap to edit. Below the list are **Exclusions · N ›**, **+ Add**, **Import**, **Export** and **Repository**. |
| Network | Select **Route** or **Exclusion**, enter an address or one CIDR range per line, then choose the service and zone. Tap **Add** or **Save**. |
| Zones | Each row shows the zone name, network count, list file and routing action. Built-in zones are marked. Choose **+ Add zone** to create a zone. |
| Zone | Choose how to handle traffic (through loft, direct or blocked). Enter a list URL or select **Lists**, set automatic updates and save. Built-in zone names are fixed. Deleting a custom zone moves its services to Global. |
| Repository | View the current zone’s list URL and last update time. Choose **Lists** to change the source, enable automatic updates or select **Update now**. |
| Catalog | The catalog lists World, Russia, China, Iran, Kazakhstan and Belarus. Selecting a list fills in its URL and returns to the previous screen. The current list is highlighted. |
| Import | Select a file in Files, review the detected format and line count, choose the zone and tap **Add**. |
| Export | Preview all zones in a single loft-routes file. Each `REM zone:` line identifies a zone. Comments identify services. Choose **Save** to open the system share menu. |

**Deleting entries.** Deletions take effect immediately. A message such as “Deleted: YouTube · **Undo**” stays on screen for five seconds. Tap **Undo** to restore the entry. Only clearing a zone or its exclusions requires confirmation.

- **Swipe left** on a service row reveals a red **Delete**.
- **Touch and hold** a row to start selection. A bar replaces the header: **✕**, “N selected”, **All** (every service in the open zone; tap again to clear), **Delete**. Rows get a check circle; a tap toggles the row.
- On the **Network** screen an existing entry has **Delete Service** at the bottom (**Delete Exclusion** for an exclusion). The screen closes and the snackbar appears.
- **⋯** in the Lists nav bar: **Select** (the same selection mode) and **Clear Zone**. The dialog “Clear Global?” offers **Only Mine (N)** and **Everything, Including the List (M)**. “Everything” unlinks the zone’s list: its address and auto-update are turned off, or the services would come back on the next update. Exclusions stay. A zone with no list services shows one row, **Delete All**.

When you remove a service imported from a list, its networks move to the zone’s exclusions. This prevents the next list update from adding them again (macOS design, section 5). The notification confirms the move. Removing a manually added service deletes it permanently.

**Exclusions.** Select **Exclusions · N ›** below the services to open “Global · Exclusions”. Each row shows a CIDR range and the service name. Tap a row to edit it or swipe left and select **Restore** to remove the exclusion. The next list update restores the network. **+ Add** opens the Network editor with “Exclusion” selected. **Clear Exclusions** asks for confirmation. Use **‹ Back** to return.

---

## 3. iOS system interface

The prototype shows loft in the standard iOS VPN settings with the status **Connected** and type loft. The system switch controls the same tunnel as the app.

Tapping **Connect** starts the tunnel through `NETunnelProviderManager`. Turning loft off in Settings also updates the connection status in the app.

iOS asks for VPN permission on the first connection only.

The first scan triggers the system camera permission dialog (`NSCameraUsageDescription`). `PHPicker` lets users choose photos without granting full library access. The file picker accepts images, text, YAML and `.loft` files.

The app registers the `loft` URL scheme. Opening a `loft://…` link prompts you to import the connection.

### List gestures

The list follows the conventions of Mail and Files. On iOS, users swipe or press and hold a row to access actions that appear on pointer hover in macOS.

| Gesture | Action |
|---------|--------|
| Tap | Tap a row to edit the connection. Use **Connect** to switch tunnels. The app disconnects the active tunnel first. |
| Connection button | The button shows `Connect` or `Disconnect`, as it does in the macOS list. |
| Swipe trailing (left) | Delete, with a confirmation sheet. |
| Swipe leading (right) | Edit. |
| Long-press | Context menu: Edit; Export `.loft` when this row is selected; Delete. |
| Export on the selected row | Export the selected connection as `Name.loft`, show a `loft://` QR code for its active transport or export all connections as `Family.loft`. The export screen warns that the file contains the access key. |

---

## 4. Visual design

The palette and typeface match macOS: Ink `#1A1714`, Lamp `#E8B84A`, Paper `#E8DFD2`, Avenir Next. The prototype uses loft’s dark background.

Type: headings Demi, body Regular, keys SF Mono. The indicator lights up when connected. When disconnected, the light goes out and the L turns grey.

The single-column layout respects the status bar and home indicator. The main **Connect** or **Disconnect** button sits within thumb reach. The tab bar (**Home · Connections · Settings**) appears above the home indicator on these screens and on Log and About. The editor, scanner and QR sharing screen open as modal views without the tab bar. Onboarding fills the screen.

The scanner uses a dark viewfinder with gold corner marks. **From file** and **From Photos** appear below it.

The VPN type selector highlights the selected option in gold. The Main and Advanced tabs and the Settings tabs use the same segmented controls as macOS.

---

## 5. Copy

Button labels, settings and routing terms come from `clients/macOS/lang/*.lang`. iOS adds text for Home cards, Details, **Connect On Demand**, **Trusted Wi‑Fi**, onboarding and the **+** menu. The prototype opens in Russian. Choose English with `?lang=en` or the RU/EN selector. The main button reads **Connect**, then **Connecting…** while the connection is in progress. Use **Access Key** and the terminology of the iOS VPN settings.

| id | EN | RU |
|----|----|----|
| connect | Connect | Подключить |
| pop_connect | Connect | Подключить |
| disconnect | Disconnect | Отключить |
| connecting | Connecting… | Подключение… |
| pill_on | Connected | Подключено |
| pill_off | Not connected · Home › | Не подключено · Home › |
| journal | Log | Журнал |
| reset | Reset routes | Сбросить маршруты |
| settings | Settings | Настройки |
| conns | Connections | Подключения |
| conns_sub | Each has its own key and address. Only one is active at a time. | У каждого свой ключ и адрес. Одновременно активно одно. |
| active | active | активно |
| edit | Edit | Править |
| delete | Delete | Удалить |
| import / export | Import / Export | Импорт / Экспорт |
| warn_export | The file contains the access key. Do not share it. | В файле есть ключ доступа. Никому не передавайте. |
| vpn_type | VPN type | Тип VPN |
| loft_uri | loft:// address | Адрес loft:// |
| edit_main / edit_adv | Main / Advanced | Основные / Дополнительно |
| key_title | Access key | Ключ доступа |
| url_title | Address | Адрес |
| url_go | Connect | Подключить |
| simple | Simplified interface | Упрощённый интерфейс |
| hold | No Internet without VPN | Без VPN — без интернета |
| auto | Connect at Launch | Подключаться при запуске |
| reconnect | Reconnect on Disconnect | Переподключаться при обрыве |
| demand | Connect On Demand | Подключаться по требованию |
| trusted | Trusted Wi‑Fi | Доверенные сети Wi‑Fi |
| split | Split Routing | Раздельная маршрутизация |
| default_route | Default Route | Маршрут по умолчанию |
| blurb | On the outside, ordinary HTTPS. Inside, a network of its own. | Снаружи — обычный HTTPS. Внутри — своя сеть. |

Status cards follow the protocol (see Home); speeds are next to the speed chart bars in the chosen units. The loft network address and MTU are in the Details sheet on tap.

---

## 6. Mapping from the macOS GUI

| macOS | iOS mock |
|-------|----------|
| Status window | Home |
| Pill tap → Connections | same |
| OVERLAY / FRONT / SOCKS5 | PROTOCOL / FRONT / OPTIONS (per protocol); Overlay IP and Route below; MTU in Details |
| Connections + Several toggle | Connections, exclusive only |
| Drop `client.yaml` / `.loft` / QR | Import / Scan / Files / Photos |
| Edit SOCKS5 + tunnel | Tunnel only (Packet Tunnel) |
| Settings login, Dock, SOCKS, several | omitted |
| Settings failover | omitted (one tunnel) |
| About / Journal | same copy and layout, phone column |
