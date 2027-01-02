# loft · Sailfish OS client

**English** · [Русский](DESIGN_ru.md) · [中文](DESIGN_zh.md)

The mobile app registers a VPN connection with ConnMan. Logo, color palette and typography: [`brand/`](../../../docs/brand/). Interactive prototypes: [`index.html`](index.html) (Sailfish OS, classic Silica) and [`aurora.html`](aurora.html) (ОС Аврора 5, §7); a segmented control **Sailfish OS | ОС Аврора** in the prototype sidebar, like the language switch, goes between them and keeps the screen. Every state has its own link, e.g. `index.html#edit-sstp`, `#settings-route`, `#home-off`, `#home-pulley` (the address changes as you click). Protocol: [docs/protocol.md](../../../docs/protocol.md). Import URI: [docs/share.md](../../../docs/share.md).

The QML app is in [`../qml/`](../qml/). The `loft-front` process manages sessions without gomobile. The adapter is **Qt 5 / QML Silica**; the prototype uses HTML, the GUI is Silica pages. ОС Аврора (Aurora OS) is the OMP package of the same tree: `aurora/` (`app.loft.aurora`); the Sailfish RPM is `sailfish/` (`harbour-loft`).

The prototype adapts the **macOS interface** (`clients/macOS`, `L10n.swift`, status / list / edit / settings / onboard / journal / about) on a phone, through the iOS mock it was made from. The screens use the same labels, fields and navigation structure as the macOS app. Sailfish keeps one ConnMan tunnel, camera scan, press-and-hold on the list, the cover, and the system VPN row. The mobile app omits the SOCKS listener, Dock integration and login item. Only one tunnel can be active at a time.

---

## 1. App features

ConnMan provides the system VPN connection. One profile at a time: loft (`lt_…`, no password), SSTP (user + password), VLESS (`vless://`), or Trojan (`trojan://`).

The first version saves named profiles locally, imports and exports `.loft` files, supports split routing with address lists and can block direct access if the tunnel disconnects. Users can connect and disconnect one tunnel at a time. The loft YAML configuration uses `select: auto`.

A `.loft` file holds **one or more connections**. A single file can contain different connection types, including `loft`, `sstp`, `vless`, `trojan`. The loft address string in the UI is `loft://`. Spec: [docs/share.md](../../../docs/share.md).

Share: scan a QR or load an image/file with `loft://`, `sstp://`, `vless://`, `trojan://`, or a `.loft`.

Settings → VPN displays the Loft connection registered by the ConnMan plugin.

---

## 2. Screens

The phone uses the macOS screens in a single column for one-handed use. Silica provides a navigation stack, pulley menus, dialogs and delayed actions with undo (remorse). There is no tab bar.

**Navigation.** Pull down on Home to open Settings, Connections or Scan QR code. A highlighted line at the top indicates a pull-down menu. Tap **‹** or swipe back to return to the previous page. Settings and Connections lead back to Home. Silica `PageHeader` titles are right-aligned in the accent color. Connections, Edit, Settings, Log and Lists place actions in the pull-down menu.

| Screen | Contents and actions |
|--------|------|
| Home | Status window and root page. Mark, `loft`, status indicator (tap → list), large Connect / Disconnect. Off: the indicator reads “Not connected · Home ›”, so it is clear what will open. Connecting: the indicator reads “Connecting: Home…”, a **Cancel** button and a graph labeled “handshake”. Cards follow the protocol — loft: **PROTOCOL** loft/1.0 · **FRONT** GET (“Auto” while off) · **OPTIONS** mux · mask; SSTP: **PROTOCOL** · **TRANSPORT** PPP · **AUTH** CHAP; VLESS: **PROTOCOL** · **TRANSPORT** TCP · **SECURITY** REALITY; Trojan: **PROTOCOL** · **TRANSPORT** TCP · **SECURITY** TLS. The speed chart for the last minute sits left, the current ↓ (lamp) and ↑ (stone) speeds are right-aligned to the window edge. Settings → **Speed chart**: **Lines** (default; smooth ↓ curve with a soft lamp fill, thin ↑ line, a dot on the latest value) or **Bars** (two rows of thin rounded bars, older ones fade to the left). The simplified interface hides the cards and speed chart. In the full interface, tapping a card opens a **Details** sheet (loft network address, front, MTU, server). Below, while connected, rows **External IP**, **Overlay IP** and **Route** (the gateway), as in the macOS popover (not in simplified interface). When **No Internet without VPN** has closed the Internet, a banner reads **The internet is closed until Loft is back**, with a line that the setting did it and **Reset routes** (remorse) (`#home-hold`). Pulley menu: **Settings · Connections · Scan QR code** (`#home-pulley`). |
| Connections | Each connection has its own key and address. The list shows a Connect or Disconnect button, name, host and type (`loft · get`, `sstp`, `vless`). The current connection is marked **active**. Tap a row to edit it or **Connect** to switch tunnels. Open the list from the Home pull-down menu. Tap **‹** to return. Press and hold to expand the Silica context menu below the row (`#list-ctx`). The centered actions are Edit, Export (selected row only) and Delete. The list has no swipe actions, floating preview or multi-connection switch. Pull down to scan a QR code, paste a link, import a file or enter settings manually (`#list-pulley`). |
| Edit | The Silica dialog has **Cancel** at the top left and **Save** at the top right. Both return to the previous screen. **Save** is disabled on an empty or invalid form. The pull-down menu (`#edit-pulley`) offers **Scan QR Code** for a new connection and delayed deletion, export and QR sharing for an existing one. Choose a **VPN type** (loft, SSTP, VLESS or Trojan) when creating a connection. You cannot change the type later.<br><br>For loft and VLESS, choose **Link** or **Manual**. The link shows the server and masks the key (`loft://lt_••••@cdn…`). Tap **Show** to reveal the full link. Both modes save the same profile. Manual loft settings include the access key, host, port, transport (**Auto**, GET, WS, H2, QUIC, H3 or L3) and path. For VLESS, enter the UUID, host, port, TLS or REALITY settings, TCP or XHTTP transport, TLS hostname, fingerprint and mode-specific fields. SSTP uses a username, password, server and PAP or CHAP. Trojan uses a password and a `trojan://` server. Check certificate settings for the selected protocol. There is no SOCKS field or interface selector. The tunnel uses ConnMan. Expand **More options** to configure loft multiplexing, DNS servers and system DNS. SSTP and Trojan also have a TLS hostname setting. SSTP supports limiting the tunnel to selected addresses. |
| First launch | Choose **Scan QR Code** or **Paste link** to import a connection. For manual setup, enter the access key (`lt_…`), tap **Continue** and enter the server URL. **More options** lets you choose a transport (**Auto** by default, or GET, WS, H2, QUIC, H3 or L3) and specify a path. The path example is a placeholder. Tap **Connect**. If ConnMan asks for permission, tap **Allow**. The system asks only once. |
| Settings | Pushed from the Home pulley, **‹** backs out to Home. One list with groups **General / Route / Connection**. Pulley: **About · Log · Defaults** (remorse) **· Reset routes** (remorse) (`#settings-pulley`); no button by the title, no row of links at the bottom. General: simplified interface, speed units (bits or bytes; the display automatically switches to Mbit/s), speed chart, language, extended log. Route: default route, **No Internet without VPN**, split routing with a **Lists** button (no failover). Connection: **Connect at Launch**, **Reconnect on Disconnect**, public IP. No Connect On Demand and no Trusted Wi‑Fi. Dock integration, login items, simultaneous outbound connections and SOCKS are unavailable. |
| Log | Open this screen from Settings. Tap **‹** to go back. Transport and session events (`tun connman-loft up`). Only part of the key is visible. Pulley: **Clear** (remorse) **· Share · Copy** (`#journal-pulley`); no buttons at the bottom, the log takes the page. |
| About | Open this screen from Settings. Tap **‹** to go back. Mark, loft, `1.0.74`, protocols loft/1.0 · SSTP · VLESS · Trojan, a short description, “Made with love by A³”. |
| Scan | Use **‹** at the top to go back. Camera QR. From file / From gallery. Field “Or paste a link” (`loft://…, sstp://…, vless://…`), buttons **Paste** and **Add**. |
| Share QR | Use **‹** at the top to go back. The page displays the QR code and `loft://` link with a warning that the link contains the access key. Available actions include **Share** and **Copy link**. Export a `.loft` file to share multiple transports or connections. |
| Export | Its own page **Export Home**, pushed from the context menu on Connections or from the Edit pulley; **‹** backs out to Connections. The warning that the file holds the access key, then rows **Home.loft** (this connection), **QR loft://** (one front; opens Share QR), **Family.loft** (all three) (`#export`). |
| Cover | The Silica cover shows the logo, connection name (**Home**), status (**Connected**) and overlay IP address (`10.8.0.14`). Use the power icon at the bottom to connect or disconnect. |
| Settings → VPN | The system list shows the Loft connection alongside OpenVPN and IPsec. The Loft entry shows **Connected** and type loft. Its switch controls the ConnMan connection. |

**Delayed actions (Remorse).** When you delete a connection, restore defaults, reset routes or clear the log, a banner shows the pending action and a countdown. Tap the banner to cancel. The app performs the action when the countdown ends.

**Simplified interface** (Settings → General): Home shows the logo, connection status and Connect / Disconnect button; the pulley stays. The cards and speed chart are hidden. List still has Connect/Disconnect and name. Settings stay complete.

The prototype’s navigation also has **Home · held**, **Export**, **Edit · menu**, **Settings · menu** and **Log · menu**. The prototype’s navigation has a platform section **Sailfish**: **Cover** and **Settings → VPN**.

The following features are exclusive to macOS — menu-bar popover, SOCKS5 card and port, Dock icon, login item, several simultaneous outbounds, drag-and-drop plate.

### Split routing

As in the macOS design (section 5), each **service** groups named CIDR ranges in a **zone**. The zone determines how traffic is routed. An **exclusion** removes a network from the zone and survives list updates. Local sends LAN traffic directly. Global routes the networks in `global.bat` through loft. Users can create additional zones. On Sailfish, ConnMan assigns tunnel routes to Loft. Direct traffic follows the system default route. When the tunnel is off, all traffic goes directly to its destination. The app does not cache a separate gateway for direct traffic.

**Block zone.** A third built-in zone next to Local and Global, with no list by default. A zone’s direction is one of three: **Through loft / Bypass loft / Block**; any custom zone can block too. The zone’s networks are routed into the tunnel and the client refuses them itself at once: TCP with a reset, the rest with ICMP “unreachable”. Apps don’t wait for a timeout. Blocking works only while the tunnel is active, like all split routing. A zone’s exclusions are not blocked. The policy line and the zone list say “Blocked”, with the line “While loft is on, connections to this zone’s networks are refused at once and its domains don’t resolve.”

**Domains and local DNS.** A service can list networks, domains or both. Each domain includes its subdomains. While the tunnel is active, the system uses the client’s DNS resolver. It sends queries for bypass zones directly to the local DNS server, returns NXDOMAIN for blocked domains and forwards other queries to the node. Under Settings → Route → **Local DNS**, choose **System** (the network DNS server in use before connection, by default), **Own address** (for example `77.88.8.8`) or **DoH** (a URL). The service row shows counts such as “2 nets · 3 domains”. If a service has only domains, the first few appear in place of CIDR ranges. The Network editor shows **Domains** below the networks, except when editing an exclusion.

**Route profiles.** A profile groups routing zones, services, exclusions and local DNS settings. Only one profile is active at a time. In **Lists**, select **Profile · RU direct ›** to open **Route profiles**. Each row shows the source (“mine”, “from the operator · Home · updated today” or “from a link”). A check mark identifies the active profile. Select a row to activate it.

The **operator** label identifies a profile supplied by the node during a session (protocol §10.3, `lists_inline`). The client updates this profile automatically. It is **read-only**. In **Lists**, the editing fields are locked and the controls for adding, removing, clearing, importing and editing zones are hidden. The notice above the zones reads “The operator’s profile is read-only: it updates from the node”.

Choose **Make a copy** to create and activate a personal profile named “RU direct (copy)”. Its services are marked “mine”. **+ Import profile** adds a profile from a `loft://routes/…` link or a `.loft` file and preserves your existing rules.

Open Settings → Route to find the split routing switch and the gold **Lists** button. The screens are pushed on the Settings stack, with **‹** on top.

| Screen | Contents and actions |
|--------|------|
| Lists | The title stands alone; under it a switch row **On** / **Off** with its line (through goes into the tunnel, bypass stays direct). Pulley: **Clear zone · Repository · Export · Import · Zones · Select**. **Zone** + **Zones** → editor. Zone capsules with the service count. Caption `Global · Through loft`. Search. Rows: name, first CIDRs, network count, source (list / own); tap edits, **touch and hold** opens a context menu under the row, **Edit / Delete** (the rows below move down). A row **Exclusions · N ›**. **+ Add**. **Select** puts checks on the rows; at the bottom **Select all**, **Cancel** and **Delete (N)** (`#split-select`). |
| Network | Entry Route / Exclusion, network or address (one CIDR per line when editing), service, zone. Add / Save. An existing entry has **Delete** in the pulley (`#splitsvc-pulley-cf`). |
| Exclusions | “Global · Exclusions”: CIDR rows (monospace) with the service name on the right. Tap edits; touch and hold gives **Edit / Restore** (the exclusion goes, the network returns with the next list update). **+ Add** opens Network with “Exclusion” selected. Pulley: **Clear exclusions**. |
| Clear zone | Page “Clear Global”, line “Exclusions stay.” Two rows: **Only mine** (own services go, list ones stay) and **Everything, including the list** (all go, the zone’s list is unlinked: address and auto-update are turned off); the service count on the right. A tap goes back to Lists and starts the remorse (`#splitclr`). |
| Zones | Each row shows the zone name, network count, list file and routing action. Built-in zones are marked. Choose **+ Add zone** to create a zone. |
| Zone | Choose how to handle traffic (through loft, direct or blocked). Enter a list URL or select **Lists**, set automatic updates and save. Built-in zone names are fixed. Deleting a custom zone moves its services to Global. |
| Repository | View the current zone’s list URL and last update time. Choose **Lists** to change the source, enable automatic updates or select **Update now**. |
| Catalog | The catalog lists World, Russia, China, Iran, Kazakhstan and Belarus. Selecting a list fills in its URL and returns to the previous screen. The current list is highlighted. |
| Import | From file (Documents), detected format and line count, zone, Add. |
| Export | Preview all zones in a single loft-routes file. Each `REM zone:` line identifies a zone. Comments identify services. Choose **Save** to open the system share menu. |

**Deleting routes.** The row disappears immediately. A banner describes the change (“Deleting YouTube”, “Deleting: 3”, “Clearing Global” or “Restoring 162.159.0.0/16”). Tap it within five seconds to undo the change (`#split-remorse`). When you delete an imported service, its networks move to the zone’s exclusions so the next update does not add them back. Manually added services are removed permanently.

---

## 3. Sailfish system interface

The prototype shows Loft in the standard ConnMan list under Settings → VPN. Its status is **Connected** and its type is loft. The switch controls the Loft connection in ConnMan.

When you tap **Connect**, the app saves the YAML configuration and asks ConnMan to activate the loft connection. If the plugin is missing, the app starts `loft-front` with a SOCKS listener on the loopback interface. Turning Loft off under Settings → VPN also updates the app’s status.

If the system requires VPN permission, ConnMan asks for it on the first connection.

The first scan triggers the camera permission dialog. Importing files requires access to Documents. The picker accepts images, text, YAML and `.loft` files. The gallery opens in the system picker.

The app registers the `loft` URL scheme. Opening a `loft://…` link prompts you to import the connection.

When traffic blocking is enabled, ConnMan retains the default route after disconnection. Use *route* and *direct Internet access* in the interface.

The cover on the home screen shows the lamp mark, name, state, overlay IP, one cover action (power icon) that connects / disconnects.

### List gestures

Press and hold a row to edit it. The list has no swipe actions. Pull down to add a connection.

| Gesture | Action |
|---------|--------|
| Tap | Tap a row to edit the connection. Use **Connect** to switch tunnels. The app disconnects the active tunnel first. |
| Connection button | The button shows `Connect` or `Disconnect`, as it does in the macOS list. |
| Press and hold | Context menu under the row (Silica ContextMenu), the rows below move down: Edit; Export when this row is selected; Delete (remorse). |
| Pull down | Pulley: Scan QR code · Paste link · From file · Manually. |
| Export on the selected row | Export the selected connection as `Name.loft`, show a `loft://` QR code for its active transport or export all connections as `Family.loft`. The export screen warns that the file contains the access key. |

---

## 4. Visual design

The palette and typeface match iOS, Android, and macOS: Ink `#1A1714`, Lamp `#E8B84A`, Paper `#E8DFD2`, Avenir Next. The prototype uses loft’s dark background. Pulley, page stack, dialog header, remorse and cover are Silica; we do not copy Material or iOS nav.

Type: headings Demi, body Regular, keys SF Mono. The indicator lights up when connected. When disconnected, the light goes out and the L turns grey.

The single-column layout leaves room for the status bar and pull-down menu. The main button on Home connects or disconnects the tunnel. Open Connections and Settings from the pull-down menu. Other pages have a back button (**‹**) at the top left. Page titles are right-aligned in the accent color. The editor has Cancel and Save at the top. Onboarding fills the screen.

The scanner uses a dark viewfinder with gold corner marks. **From file** and **From gallery** appear below it.

The VPN type selector highlights the selected option in gold. The Main and Advanced tabs and the Settings tabs use the same segmented controls as macOS.

The cover and the VPN settings screen keep the system appearance.

---

## 5. Copy

The app shares button labels, settings and routing terms with macOS and iOS via `clients/macOS/lang/*.lang`. Sailfish adds text for Home cards, traffic blocking, Details, onboarding, pull-down menus, delayed actions, the cover and ConnMan permission requests. The prototype opens in Russian. Use `?lang=en` or the RU/EN/中文 selector to switch languages. Use **Connect**, **Connecting…** and **Access Key** consistently across screens.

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
| del_remorse | Deleting %s | Удаление %s |
| remorse_cancel | Tap to cancel | Нажмите, чтобы отменить |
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
| held_title | The internet is closed until Loft is back | Интернет закрыт, пока Loft не вернётся |
| held_body | That is what “No Internet without VPN” does. | Так задано «Без VPN — без интернета». |
| exp_title | Export %s | Экспорт %s |
| auto | Connect at Launch | Подключаться при запуске |
| reconnect | Reconnect on Disconnect | Переподключаться при обрыве |
| split | Split Routing | Раздельная маршрутизация |
| default_route | Default Route | Маршрут по умолчанию |
| from_gallery | From gallery | Из галереи |
| onb_vpn | If the system asks to allow the VPN, tap Allow. Only once. | Если система спросит разрешение на VPN — нажмите «Разрешить». Это один раз. |
| blurb | On the outside, ordinary HTTPS. Inside, a network of its own. | Снаружи — обычный HTTPS. Внутри — своя сеть. |

Status cards follow the protocol (see Home); speeds are next to the speed chart bars in the chosen units. The loft network address and MTU are in the Details sheet on tap.

---

## 6. Mapping from the macOS GUI

| macOS | Sailfish mock |
|-------|---------------|
| Status window | Home (root page) |
| Pill tap → Connections | same |
| OVERLAY / FRONT / SOCKS5 | PROTOCOL / FRONT / OPTIONS (per protocol); Overlay IP and Route below; MTU in Details |
| Connections + Several toggle | Connections, exclusive only |
| Add (`+`) | Pulley on Connections (Aurora 5: `+` in the AppBar) |
| Drop `client.yaml` / `.loft` / QR | Import / Scan / Documents / gallery |
| Edit SOCKS5 + tunnel | Tunnel only (ConnMan row) |
| Confirm dialogs | Remorse |
| Export sheet | Export page |
| Page buttons (Delete, Share, Defaults, Log, Copy, Clear, list Import / Export) | Pulley on that page (Aurora 5: **⋮** in the AppBar → PopupMenu) |
| Settings login, Dock, SOCKS, several | omitted |
| Settings failover | omitted (one tunnel) |
| About / Journal | same copy and layout, phone column |

---

## 7. ОС Аврора 5

Prototype: [`aurora.html`](aurora.html). Same package tree as Sailfish (`aurora/`, `app.loft.aurora`). Per the [Aurora OS 5.0 release notes](https://developer.auroraos.ru/release_notes/os_5.0.0.60), system apps moved from pulley and action menus to an **AppBar** with a **PopupMenu**. The mock follows that; the rest is the Sailfish mock.

| Screen | Aurora 5 |
|--------|----------|
| Home | AppBar on top with icon buttons **Connections**, **Settings** and **Scan QR code**; Home has just this one action, so it sits on the bar, no PopupMenu. No pulley, no lit line. |
| Connections | AppBar: **‹**, title “Connections”, **+** → PopupMenu with **Scan QR code · Paste link · From file · Manually** (`#list-menu`). |
| Press and hold | As on Sailfish: the context menu (Edit / Export / Delete) opens under its row and pushes the rows below down. |
| Edit, Settings, Log, Lists | The Sailfish pulleys are a **⋮** AppBar button with a PopupMenu over a dimmed page. Edit: the ⋮ is on the left of the title row, because the title is right-aligned; Settings, Log, Lists: the ⋮ is at the top right of the back row. Links use `-menu` instead of `-pulley` (`#edit-menu`, `#settings-menu`, `#journal-menu`, `#list-menu`). Lists: ⋮ → **Select · Repository · Export · Import · Zones · Clear zone**; Network: ⋮ → **Delete**; Exclusions: ⋮ → **Clear exclusions**. |
| First launch | The consent hint reads “If Aurora asks to allow the VPN, tap Allow. Only once.” |
| Everything else | As in the Sailfish mock: Edit dialog header (Cancel / Save), remorse, page headers, the Export page, the hold banner, cover, Settings → VPN. The prototype’s navigation section is **Аврора**. |

Aurora 5 also has **SplitView** for tablets and redrawn covers; the mock does not show them.
