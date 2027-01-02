# Loft · macOS client

**English** · [Русский](DESIGN_ru.md) · [中文](DESIGN_zh.md)

The primary controls are in the macOS menu bar. Open the main window to manage profiles and settings. Logo, color palette and typography: [`brand/`](../../../docs/brand/). Interactive prototype: [`index.html`](index.html). Protocol: [docs/protocol.md](../../../docs/protocol.md).

The Swift 5 and AppKit source code is in [`../Sources/`](../Sources/). Sessions run in the Go process `loft-front` copied into `Loft.app/Contents/MacOS/`. The app uses `loft-front` to send Hello (GET, WS, H2, QUIC, H3, protocol 1.0). SSTP is a separate PPP-over-HTTPS VPN in the same GUI. VLESS is a third type (TCP+TLS, REALITY, Vision, XHTTP). The VLESS editor is Link (`vless://`) or Manual (fields); both store the DuckSoft URI. The same editor is planned for Trojan and Shadowsocks.

---

## 1. App features

The client speaks protocol 1.0. Locally it exposes SOCKS5 and TUN (already present in the Go CLI). Credentials are a member key `lt_…`. There is no password.

Version 1 supports key authentication and the outbound transports `get` / `ws` / `h2` / `quic` / `h3` / `l3` via `loft-front`, several **connections** (profiles), import/export `.loft`, profile editing, connection controls, TUN and hold. `select: auto` inside a profile remains in the Go CLI.

Each connection has a named `client.yaml` profile and its own session. The `multi` capability lets several instances share a key by assigning each a separate `instance_id`.

Shared file (all loft apps): a `.loft` file holds **one or more connections**, mixed kinds `loft` / `sstp` / `vless` / `trojan`. The list subtitle is **kind · transport · host**. The loft address is `loft://`. Spec: [docs/share.md](../../../docs/share.md).

---

## 2. Protocol support (1.0)

Software `1.0.76`. Protocol `1.0` (`0x0100` in Hello). SOCKS and TUN stay local. Spec: roster, decoy, mask, **named address lists**, and overlay forwarding are required of a client on a filtered path.

| In the application | On the wire |
|--------------------|-------------|
| Connection (profile, `.loft`) | One `client.yaml` **or** one entry under `connections:`: `kind`, `token` / creds, `outbounds`, `select`, optional `bootstrap` / `controller_pub` / `fronts` / `lists_url` / `use` / `default` / `p2p` |
| Key `lt_` + 48 hex | Auth blob `0x02` + HMAC; the node stores SHA-256 |
| URL + GET path + extra mux fronts | One connection: GET outbound and Hello `fronts` (`ws` / `h2` / `quic` / `h3`). `l3` is its own connection. |
| FRONT card in the status pane | The active outbound connection, selected from the capabilities (`caps`) that Hello and Status have in common |
| Overlay IP | Status `ip` (and `mtu`, overlay `gateway`) |
| `select: auto` | Remaining fronts → next outbound → Status `replicas` → roster |
| Mux fronts of one connection | All transports share one session. Hello lists the transports, Status supplies their paths, and 0x04 attaches another connection. Each profile still has its own session, independently of `multi`. |
| Cap `multi` | One key, several `instance_id`. Node: `auth_already_online` / `auth_limit` |
| — | The client saves `instance_id` for each profile. If it is empty, the node assigns an ID and the client stores it. |
| — | Fresh `0x02` on reconnect inside `lease_hold` |
| About: fronts / mask | Capabilities the client advertises in Hello |
| SNI decoy | The name comes from Status, the roster or a probe. CDN connections retain the CDN hostname. |
| Roster | GET `{roster_path}` before auth (`bootstrap`); after, Status `roster`. No key in the file |
| Split routing | Services inherit their zone’s routing policy. The client derives two sets of CIDR ranges (`via` and `direct`) from `zone.def`. The interface does not yet expose named controller lists (`use:`). |
| Keenetic `.bat` / local add | Extra local services in a zone, not on the wire. Catalog files in loft-routes are lists, not zones. `source: me` / `repo`. |
| TUN UDP | Cap `dgram`, mux `CmdDgram` |
| Overlay to another member | Status `peers` hub\|mesh\|vlan. Cap `p2p` optional; `p2p: false` = hub splice only |

As a member, `loft-front` advertises the multiplexed transports enabled in the profile (`get` / `ws` / `h2` / `quic` / `h3`), plus `status timers hello_caps reset dgram clockless ticket decoy mask roster resume lists`. `l3` is a separate session. The client advertises `p2p` only when the profile permits listening on a port. Cap `relay` is off. `hub:*` and `ctl:1` are never opened. Start the process with `-type get` plus `-fronts` for Hello; a comma-separated list in `-type` cycles through separate outbound connections.

After the first Status, the client uses only transports supported by both sides, in the client’s preferred order. If Status is not OK, multiplexing is disabled. A 404 response to the authentication GET request means `auth_bad_key`.

Lists: Status `lists_serial` / `lists_hash` → `GET {lists_path}` (default `/static/v3/lists.json`), same Ed25519 key as the roster. SOCKS matches hostname; TUN matches CIDR. Several hits: **drop, then direct, then via**.

Hold, failover, the choice of Packet Tunnel or a privileged helper, and Reset routes are local to the device. Hello does not advertise them as protocol capabilities.

**Split routing in AppKit** uses zones, as in the prototype. The interface does not yet support `bootstrap`, `controller_pub`, named lists from the controller or `drop`. Manual configuration supports GET and additional multiplexed paths (`ws` / `h2` / `h3` / `quic`). The active transport comes from STATUS `front=`. Additional routes go into the system table as `viaSets` / `bypassSets` through loft-priv (`--apply-split`). A complete `.loft` already carries the YAML fields.

---

## 3. Profiles

A connection is a named profile: kind (`loft` / `sstp` / `vless` / `trojan`) plus credentials plus outbounds. The row subtitle is kind · transport · host (`loft · get · cdn.example.com`). Context menu on a row: Edit / Export `.loft` (the selected connection) / Delete. Export all connections as `Family.loft`.

Two modes (Settings → “Several outbounds”, the same toggle on the list):

| Mode | Behaviour |
|------|-----------|
| Single connection (default) | Switching profiles closes the current session and starts a new handshake. The list identifies the active profile. The popover has a single Connect/Disconnect button. |
| Multiple connections | Each profile has its own status and controls. Connecting one profile does not affect the others. The menu bar indicator lights up when any session is active. Profiles can share SOCKS port `:1080` or use separate ports. |
| Simple view | The main screens show the name and a Connect or Disconnect button. Turn off Simple view to see the IP address, transport, SOCKS, TUN and traffic graph. All settings remain available. |

`select: auto` chooses an outbound **inside** the YAML profile.

| Where | File |
|-------|------|
| Profiles | `~/Library/Application Support/loft/profiles/<id>.yaml` |
| Pointer | `~/Library/Application Support/loft/active` (one-active mode only) |
| Sessions | `~/Library/Application Support/loft/sessions/<id>` (which are up in multi) |
| Prefs | `~/Library/Application Support/loft/prefs.yaml` (`multi: true`, `split: true`) |
| Split lists | `~/Library/Application Support/loft/routes.txt` (zones, then services) |
| Key | Keychain. The UI never shows the key as a standing plaintext field after save. |

Import accepts `.loft` and `client.yaml` files. A `.loft` file MAY contain a single profile or a `connections:` list with one or more entries using different protocols. Loft creates a profile for each entry. Export a selected connection as `Office.loft` or a group as `Family.loft`. Loft warns that these files contain access keys.

The loft address field is `loft://<token>@host…`. Query keys `get=` / `ws=` / `h2=` / `h3=` / `quic` are extra fronts of this connection. YAML `fronts:` is the same. `l3` is a separate connection.

Edit: name, QR, kind, then the type-specific block. Tabs **Connection / Advanced**. loft and VLESS share a segmented control labeled **Link / Manual**. loft: paste `loft://`, or key / host / port / GET·WS·H2·QUIC·H3·L3 / path. Both write the same profile. VLESS: paste `vless://`, or address / port / UUID / TLS·REALITY / TCP·XHTTP and the fields that mode needs. Both write `vless://`. SOCKS5, TUN, DNS sit on Advanced. This screen has no session status and no Connect/Disconnect.

Import and export of connections use the system `NSOpenPanel` / `NSSavePanel`. The mock keeps a drop zone and a YAML preview so the file shape is visible.

---

## 4. Route / TUN

The device has one default route. Each profile MAY use a separate SOCKS port. Only one tunnel can take over the default route at a time.

| What | Where | Why |
|------|-------|-----|
| All traffic | **connection** | Allow the tunnel to carry the default route. Only one active TUN interface can carry it at a time. SOCKS-only connections do not change the default route. |
| Failover | **client** | If the tunnel carrying the default route disconnects, move the route to another active TUN interface. |
| Block direct internet access | **client** | When the last TUN interface disconnects, keep the original default route disabled to prevent connections over the device’s public IP address. |
| Split routing | **client** | When enabled, install routes from the configured lists in the system routing table. |
| Shared SOCKS | **client** | Active profiles share port `:1080`. Split routing uses the same rules as the configured zones. Disable this option to assign a separate port to each profile. |
| Simple view | client | Show only the profile name and connection controls in the popover, status window, list and editor. Settings, split routing and import remain available. |
| Reset routes | action | The user restores direct Internet. Shown in the popover and on the status window when hold is armed. |

Hold and failover apply to the entire device so that individual profiles cannot set conflicting routing policies.

Behaviour:

1. The most recently connected TUN session determines the route, SOCKS endpoint and menu bar details. The connection list shows the most recent session first.
2. If that session disconnects and failover is enabled, the client switches all three to the most recent remaining session.
3. If all tunnels disconnect and Hold is enabled, the client blocks direct access. The status indicator turns red and shows “route closed”. The popover and status window offer “Reset routes”.
4. With Hold disabled, the client restores the original default route when the last tunnel disconnects. Traffic can then use the device’s public IP address.

Copy uses *route*, *direct Internet*, *reset*. It does not use “kill switch” or “shield”.

### 4.1 Backends

The macOS version determines how the client configures the tunnel. There is no user setting for this choice.

| macOS | Engine | Why |
|-------|--------|-----|
| 10.13–10.14 | privileged helper (`SMJobBless`) | Packet Tunnel with Developer ID is unavailable: appex is App Store only. |
| 10.15+ | Packet Tunnel, **system extension** | From Catalina, Apple allows Network Extension outside the store only as a system extension. |

SOCKS requires no helper. Loft starts the routing component the first time you enable “All traffic”.

On macOS 10.15 and later, Loft uses only the system extension to change routes. If the user declines activation, TUN remains disabled and SOCKS continues to work. Loft does not install a second routing helper.

Both implementations use the same `RouteEngine` object to manage routing policy.

**Helper (10.13–10.14).** The application opens `utun` and runs the stack. The helper, over XPC: `ifconfig`, `route add/delete`, snapshot of the gateway, hold, reset. It does not read traffic. One admin dialog on first install.

**Packet Tunnel (10.15+).** System extension, entitlement `packet-tunnel-provider-systemextension`. First TUN: activate sysex and save the configuration. In System Settings this is a network profile; in loft UI it is “route”, profile name `loft`.

How policy maps onto `NEPacketTunnelNetworkSettings`:

| State | includedRoutes | excludedRoutes | provider |
|-------|----------------|----------------|----------|
| loft live, all traffic | default | bypass (+ front host) | started |
| loft live, split | routes through Loft (zones with `def` true) | direct routes (`def` false) + front host | started |
| Hold, loft disconnected | default (packets into utun are **dropped**) | bypass | **keep running** |
| Reset / hold off on break | — | — | stop |

With Network Extension, Hold and direct routes after disconnection work only while the provider runs. Stopping it restores the original default route.

App Store, if it appears: the same Packet Tunnel (appex or sysex per store rules). The helper is omitted from MAS.

---

## 5. Split routing

All connections on the device use the same split routing rules. This prevents concurrent TUN sessions from installing conflicting routes for the same prefix.

**Block zone and the Block direction.** A zone’s direction is one of three: Through Loft / Around Loft / **Block**. The built-in Block zone has no list. Custom zones can also block traffic. While the tunnel is active, routes for blocked networks point to utun. Loft immediately rejects TCP connections with RST and other packets with ICMP “unreachable”, so applications do not wait for a timeout. Excluded networks remain accessible. The policy line and the zone editor say “Blocked”, with “While Loft is on, connections to this zone’s networks are refused at once and its domains don’t resolve.”

**Domains and local DNS.** A service can list networks, domains or both. Separate domains with spaces. Each domain includes its subdomains. While the tunnel is active, the system sends DNS queries to Loft’s resolver on utun. It sends queries for direct zones to the **local DNS** server outside the tunnel, returns NXDOMAIN immediately for blocked domains and forwards all other queries to the node’s DNS server. Under Settings → Route → **Local DNS**, choose System (the DNS server in use before connection, by default), Own address or DoH. A service row shows counts such as “2 nets · 3 domains”.

**Route profiles.** A profile groups routing zones, services, exclusions and local DNS settings. Only one profile is active at a time. In **Lists**, select **Profile · RU direct ›** to open **Route profiles**. Each row shows the source (“mine”, “from the operator · Office · updated today” or “from a link”). A check mark identifies the active profile. Select a row to activate it.

The **operator** label identifies a profile supplied by the node during a session (protocol §10.3, `lists_inline`). The client updates this profile automatically. It is **read-only**. In **Lists**, the editing fields are locked and the controls for adding, removing, clearing, importing and editing zones are hidden. The notice above the zones reads “The operator’s profile is read-only: it updates from the node”.

Choose **Make a copy** to create and activate a personal profile named “RU direct (copy)”. Its services are marked “mine”. **+ Import profile** adds a profile from a `loft://routes/…` link or a `.loft` file and preserves your existing rules.

**Zones and services.** A **zone** is a policy: through Loft or around Loft, plus an optional list URL. A **service** (name + CIDRs) only belongs to a zone. Direction is not a field on the row. Built-in zones are Local (around Loft, no repository, LAN included by default) and Global (through Loft, `global.bat`). Extra zones come from the zone editor. Files `global.bat`, `ru.bat`, `cn.bat` from [a3app/loft-routes](https://github.com/a3app/loft-routes) are catalogs, not zones: the user attaches a file to a zone’s repository.

**System routes.** The client derives two sets of CIDR ranges from `zone.def`. Traffic for `viaSets` goes through utun. Traffic for `bypassSets` uses the original gateway. loft-priv applies only the changes (`--apply-split` / `--clear-split`). The client installs routes through Loft even when 0/1 covers the default route. Otherwise, a more specific bypass prefix (such as LAN `10/8` or a regional list) could take precedence over a Global route. For identical prefixes, the route through Loft takes priority. Exclusions override the other set without removing its broader prefix. While TUN is active, loft-priv rejects `2000::/3` so Happy Eyeballs uses IPv4 through Loft.

**Protocol lists** (named sets from the controller, `use:` → via / direct / drop) are planned for a later version. They do not appear as tabs. A later revision MAY import a controller list into a zone without wiping `source: me`.

**Split routing switch.** Enabling split routing adds the zone routes to the system routing table. Disabling it removes those routes but preserves the zone settings.

**Direct gateway.** Before TUN takes over `0.0.0.0/0`, the client saves the original gateway so it can restore the default route later. Split routing reuses that gateway for more specific direct routes.

Direct routes remain available after the tunnel disconnects. Even when Hold blocks the default route, LAN traffic and regional sites still use the saved gateway. Routes through Loft are removed when no TUN interface is active.

| Routes | Split routing on, tunnel connected | Split routing on, tunnel disconnected | Split routing off |
|-----|---------------------|-----------------------|-----------|
| **Through Loft** (`zone.def` true) | into utun | removed | removed |
| **Around Loft** (`zone.def` false) | remembered native | remembered native | removed |
| Default | TUN / hold | hold or native | as before |

When split routing starts, Loft saves the current system gateway if it still handles the default route. If Loft already manages that route, it uses the gateway saved on the last connection. If none was saved, Loft records it the next time it takes over the default route.

**Shared SOCKS.** Connections share port `:1080`. With split routing enabled, SOCKS traffic follows the zone rules. Otherwise it uses the session that manages the default route or the first active session. When sharing is disabled, each profile has its own port and the application chooses which one to use.

### 5.1 File format

Keenetic loads Windows `.bat` `route ADD`. From KeeneticOS 5.0 a comment at end of line: `:: rem` or `& rem`. loft reads both, writes `:: rem`.

**Keenetic (standard)** — loft imports as-is:

```
route ADD 142.250.0.0 MASK 255.255.0.0 0.0.0.0
route ADD 1.1.1.0 MASK 255.255.255.0 0.0.0.0 :: rem Cloudflare
```

The gateway is ignored (as Keenetic does when binding to an interface). `route add` is case-insensitive. Without a comment the service name is empty. The whole file goes into one zone: import asks which zone.

**loft** — the same `.bat`. Keenetic accepts it (REM is text to it):

```
@echo off
REM loft-routes 1.0
REM zone: global
route ADD 142.250.0.0 MASK 255.255.0.0 0.0.0.0 :: rem YouTube
REM zone: local
route ADD 10.0.0.0 MASK 255.0.0.0 0.0.0.0 :: rem LAN
```

`REM zone:` names the zone for the following `route ADD` lines until the next `REM zone:`. The service name is `:: rem` only. Direction is not written on the service line.

Legacy import still accepts `| via` / `| bypass` (`loft` / `direct` are synonyms) after the name and maps them to Global / Local. New files do not write that.

Export:

| Target | File | Contents |
|--------|------|----------|
| Keenetic | `YouTube.bat` | one zone, `:: rem YouTube`, no `REM zone:` |
| loft | `loft-routes.bat` | all zones, `REM zone: local` / `global` |

Import: `.bat`, `.txt`, `.loft-routes`. A legacy mixed file splits `| via` into Global and `| bypass` into Local. A plain Keenetic file asks which zone. A file with `REM zone:` fills that zone.

These files are local route tables. They differ from controller address lists (`use:` in `client.yaml`), which the protocol publishes. A later revision MAY import a controller list into the same table.

### 5.2 Repository

Each zone has its own repository: a URL of a direct link to a `.bat` file (GitHub and similar). Optional. Auto-update once a day for that zone. Lines from the repo are marked `source: repo` on that zone. An update leaves `source: me` rows in place. A zone with an empty URL has no list.

The URL field is short, with a **Lists** button on the right. That opens the catalog in [a3app/loft-routes](https://github.com/a3app/loft-routes): `catalog.json`. Picking a row fills the URL. You can also paste a custom URL.

```
https://raw.githubusercontent.com/a3app/loft-routes/main/catalog.json
https://raw.githubusercontent.com/a3app/loft-routes/main/global.bat
https://raw.githubusercontent.com/a3app/loft-routes/main/ru.bat
https://raw.githubusercontent.com/a3app/loft-routes/main/cn.bat
https://raw.githubusercontent.com/a3app/loft-routes/main/ir.bat
https://raw.githubusercontent.com/a3app/loft-routes/main/kz.bat
https://raw.githubusercontent.com/a3app/loft-routes/main/by.bat
```

### 5.3 Catalog

The lists window is one catalog of named services, grouped by **zone**, not by direction. Built-in zones are Local, Global and Block. Extra zones come only from the zone editor. Regional files do not create zones.

| Code | Meaning | Direction |
|------|---------|-----------|
| **Local** | LAN and regional lists (ru, cn, ir, kz, by) | around Loft |
| **Global** | world services (YouTube, ChatGPT, …) | through Loft |

Each service inherits its zone’s direction. Changing the direction affects the entire list. To make an exception, move a service to another zone or create a new zone for it.

Each zone has its own repository URL. Local ships with one service, LAN (`10.0.0.0/8` `172.16.0.0/12` `192.168.0.0/16`). Users in Russia can select `ru.bat` for Local. Users in China can select `cn.bat`. Built-in zones cannot be renamed or deleted; direction and repository can change. Deleting a user zone moves its services to Global.

A loft-routes catalog file is one list. The zone it fills is the zone whose repository URL points at it.

### 5.4 Windows

Open the catalog from Settings → Route → **Lists**, the **Lists** button at the bottom of the status window, or Tools → **Routes**. The **Split routing** command in Tools controls the same setting as the switch in Settings.

In Route settings, the switch applies the lists. Click the gold **Lists** button to open the catalog. Clicking elsewhere on the row has no effect.

Catalog window, 440 × ~600:

1. The header shows the split routing switch and the saved gateway for direct connections.
2. Zone tabs (Local, Global, then any added), each with a service count. **Zones** opens the zone editor.
3. A read-only line shows the zone and direction, for example `Local · around Loft`.
4. Search field, filters the open zone by service name.
5. Rows: name, first CIDRs, count, source (repository / mine). Ignore entries are not in this list (item 10). A click selects a row, ⌘-click adds or removes one, ⇧-click selects a range, ⌘A selects all. Double-click edits name, networks, zone. Right-click opens **Edit… / Delete** (“Delete (N)” with several selected). No through/around on the row.
6. Under the table: **+ −**, the link **Ignore · N ›** and a **⋯** button (Select All / Clear Zone…). Plus: add a service or an ignore (network, name, zone, kind Route / Ignore). An ignore CIDR stays out of the kernel table and is subtracted from imported rows of the same zone on pull. Saving a repo row after deleting CIDRs adds those networks to the zone’s exclusions.
7. Footer: Import / Export / Repository. Repository edits the **open zone’s** list URL (field + Lists picker), auto-update, and pull.
8. **Deleting.** Minus, the ⌫ key, Delete in the menu or **Delete service** in the editor remove the selection at once, without asking. A banner above the bar shows “Deleted: YouTube · ⌘Z · **Undo**” for 5 s; ⌘Z works while it is up. A repo service leaves its CIDRs in the zone ignore set, or the next pull would bring it back; the banner adds “list networks moved to ignore”. Own services are gone for good.
9. **Clear Zone…** (in ⋯) opens a sheet: “Clear Global?”, buttons **Only Mine (N)**, **Everything, Including the List (M)**, Cancel. “Everything” unlinks the zone’s list: URL and auto-update are turned off. Ignore entries stay. With no repo services the sheet has one button, **Delete All (N)**. Afterwards, the same Undo banner.
10. **Ignore** is its own screen in the same window: “Global · Ignore”, the line “These networks are never routed and don’t come back when the list updates”, CIDR rows (monospace) with the service name on the right. Selection and menu work the same; minus and ⌫ **restore** the selected networks (the ignore entry goes, the network returns with the next pull). Plus adds an ignore entry, ⋯ has Select All / Clear Ignore… (a sheet asks first). Back at the bottom.

Zone editor: rows are name, direction, service count, built-in mark, list file if a repo is set. The name serves as the row label. Plus adds a zone (name, direction, optional URL). Click a row to edit. Built-in: name locked, direction and repository editable. User zone: rename, direction, repository, delete (services → Global). Direction (Through Loft / Around Loft) lives only here and on add-zone.

Import of a legacy mixed loft-routes file puts `| via` in Global and `| bypass` in Local. A repo URL fills its zone; `| via` / `| bypass` in that file are ignored. A file with `REM zone:` fills that zone. `REM ignore 104.16.0.0/12` (and a service named `ignore`) lands in the zone ignore set, not as a route.

An empty zone shows a short message in place of service rows.

### 5.5 Store

`~/Library/Application Support/loft/routes.txt`. Zone blocks first, then services. No `via:` on a set.

```
zone: local
name: Local
builtin: true
def: false
repo:
auto: true

zone: global
name: Global
builtin: true
def: true
repo: https://raw.githubusercontent.com/a3app/loft-routes/main/global.bat
auto: true

set: lan
name: LAN
zone: local
src: me
cidr: 10.0.0.0/8

set: ignore-local
name: ignore
zone: local
src: ignore
cidr: 104.16.0.0/12
```

`def: true` is through Loft. `src: ignore` is a CIDR that is never installed; a repo pull of the same zone does not put it back. A legacy file with `via:` on sets maps false→Local, true→Global. Top-level `repo_url` lands on Global if `repo_via`, else Local, only when that zone’s repo is empty.

---

## 6. Information architecture

```
NSStatusItem (L + lamp window)
  └ popover 300 × auto  (one primary session)
       ├ title: Connected  0:12  |  No active connections
       ├ subtitle: lamp-dot + profile name
       ├ Connect / Disconnect / Cancel  |  Retry on error
       ├ Reset routes  (when hold is armed)
       ├ Connection ›  (NSMenu of profiles)
       ├ External IP  (pref on by default)
       ├ Overlay IP + TUN badge, Route, SOCKS5
       ├ footer: Open Loft  |  Settings  |  Quit

Main / Status        — always mark + pill + action + OVERLAY / FRONT / SOCKS5
                       cards; footer Journal / Reset / Lists / Settings
Main / Connections   — list, action pill on the left, Several toggle, “+”;
                       footer Import / Export / Settings
At Loft startup      — per connection on the Connection tab and in the context menu.
                       Show a bolt for always and a bolt with A for remember state. Manual (default) has no badge beside the name.
Journal              — 520×480 log, Copy / Export above, Clear / Back below.
                       Vertically centered 16×16 icons on the left. A check appears for 1.5 s after copying.
                       loft-front writes English; the window shows the UI language.
Edit                 — name, QR, kind, Connection / Advanced; no session chrome
Onboarding           — key → address, or import a file
Settings             — General: login, Dock, simple, rate, language, updates, diag
                       Route: default route, failover, hold, split + Lists
                       Client: reconnect, several, shared SOCKS, port,
                       external IP, echo URL
                       footer Defaults / Journal / About
Split                — catalog tabs Local / Global (+ extras), mute `Local · around Loft`,
                       search, service rows without via/bypass, ignore entries, zone editor, Keenetic+loft import
About                — client version, caption **protocols**, three spec rows
                       (loft/1.0, SSTP, VLESS), a short description, colophon A³. Idle pill **Check for
                       updates** until the user taps it; then checking / current
                       / Update to N / download / install / relaunch. Launch
                       check (Settings) is a separate offer: Update / Later /
                       don’t ask again (turns the launch pref off).
```

The application is an `LSUIElement`.

When a Loft window is key, the menu bar is **Loft** | **Connections** | **Tools** | **Edit**. The Loft menu: About Loft, Open Loft, Language, Hide, Quit. Open Loft has a window icon. Language has a globe icon. English is **Language**; every other pack is `{native} (Language)` so the item stays findable. The submenu lists native names with a checkmark on the current pack. Tools: Settings, Split routing, Routes, Journal — gear, check (in the icon column, no extra indent), branch, and document icons. Connections is a top-level sibling: each profile by name → Connect / Disconnect, Tunnel, Default route, Edit — the same actions as the popover switcher. Simple view hides Tunnel and Default route. The application is **Loft**; the protocol is **loft** / **LOFT**.

---

## 7. Menu bar

The icon is an L as a template (the system tints the body). The window is a separate layer, not a template: it is the lamp.

| State | Body | Window |
|-------|------|--------|
| disconnected | template | dark, unlit |
| connecting | template | lamp, pulse |
| connected | template | lamp `#E8B84A`, slight glow |
| error | template | red `#E24B4B`, glow |

In multiple-connection mode, the window lights up yellow when any session is active. An error in any session takes priority and turns the window red. The light goes out when all sessions close.

Implementation: `NSStatusItem` with a custom view or a composite image (template body + coloured rect of the window). The whole glyph is never filled copper.

### 7.1 Popover

One main session. Title is **Connected** plus uptime, or **No active connections**. Subtitle is a lamp-dot and the profile name. The action is Connect / Disconnect / Cancel / Retry. Rows: Connection, optional External IP, Overlay (TUN badge when the tunnel is active), Route, SOCKS5. Footer: Open Loft | Settings | Quit. Reset routes appears when hold is armed.

With **Several** enabled, the panel shows other active, connecting and failed sessions in collapsed rows below the main session. Each row has a status light, name, uptime or error, and a Disconnect, Cancel or Retry button. Click a row or select a profile from Connection to make it the main session. Shared SOCKS and the default route follow the selection, and the previous row collapses. Disconnected profiles appear only in Connections. Simple view hides the extra rows.

Connection opens an `NSMenu` of profiles. A checkmark identifies the selected profile, and each row shows whether it is connected, disconnected or failed.

The popover uses the system appearance. Only the status indicator uses the yellow and red brand colors.

---

## 8. First run

Two steps. Without a key and an address, Connect is unavailable.

1. **Access key.** “Enter the access key you were given.” Field `lt_…`. Validation: prefix `lt_` + 48 hex. Hint: it starts with `lt_`; it is shown once.
2. **Address.** “Enter the address you were given with the key.” URL, type GET | WS | H2 | QUIC | H3, optional path. “Connect” → handshake, then the popover.
3. **Or import a file** from the key screen.

This screen does not mention peer, SHA-256, or revocation.

---

## 9. Main window

Dark ink `#1A1714`, white text, lamp only on connected. System Settings is not copied.

The main window shows one session in detail. With Several enabled, it uses the same expandable rows as the popover.

- Header: mark + `loft` + pill `Connected: name 0:12` / `Not connected` (the status indicator opens Connections)
- Large Connect / Disconnect (lamp fill when on)
- Three cards: OVERLAY · FRONT · SOCKS5
- Sparkline up/down, no gallery of countries
- Several on: the other live sessions as collapsed rows (see 7.1)
- Footer: Journal / Reset routes / Lists / Settings

**Simple view** is available in Settings. The popover, status window, list and editor show the profile name and connection button. The menu still lets you switch profiles. The overlay IP, transport, SOCKS, traffic graph, TUN badge, GET/WS, path and Several switch are hidden. Settings, split routing, import and export remain available.

---

## 10. Copy

Canonical locale is English. Copy lives in [`lang/`](../lang/) — one `{code}.lang` pack per language, same files for the app and this mock (`?lang=zh`, `en`, `fr`, `ka`, `de`, `it`, `ja`, `ko`, `pt`, `ru`, `vi`, `fa`). Screenshots under `shots/` include Russian and English. The picker lists English first, then Latin, Mkhedruli and Cyrillic by English name, then Persian (Arabic script), then ideographic languages (Chinese, Japanese, Korean). The app ships English, French, Georgian, German, Italian, Portuguese, Russian, Vietnamese, Chinese, Japanese, and Korean. The Loft menu Language item is **Language** in English and `{native} (Language)` in every other pack. Persian (`fa`) is in the mock only, not yet in the app. It is right-to-left: windows and the popover mirror, while the macOS menu bar and the window buttons stay as on a left-to-right system (macOS has no Persian system language). Keys, addresses, ports, CIDRs, paths, versions and logs stay left-to-right and use 0–9; counters in text use Persian digits (۱۲۳). Terms follow current Iranian apps: «اتصال» / «قطع اتصال», «تنظیمات», «مسیریابی تفکیکی» for split routing, «از طریق Loft» / «خارج از Loft», «ناحیه» for a zone, «فرانت» for the front.

| id | English |
|----|---------|
| pop_connect | Connect |
| connect | Connect |
| disconnect | Disconnect |
| connecting | Connecting… |
| key.title | Access key |
| key.body | Enter the access key you were given. |
| key.hint | Starts with lt_. It is shown once — keep it. |
| url.title | Address |
| url.body | Enter the address you were given with the key. |
| url.get / url.ws / url.h2 / url.quic / url.h3 / url.l3 | GET / WS / H2 / QUIC / H3 / L3 |
| front | Front |
| socks | SOCKS5 |
| launch | Open at login |
| startup | When Loft starts |
| startup.off | Don’t connect |
| startup.always | Always connect |
| startup.remember | Remember state |
| quit | Quit |
| menu_quit | Quit Loft |
| open | Open Loft |
| menu_about | About Loft |
| menu_tools | Tools |
| menu_lang | Language |
| conns.sub | Each has its own key and address. One is active. |
| conns.sub.multi | Each opens on its own. |
| several | Several |
| conn.up / conn.down | open / closed |
| conn.err / conn.fail | error / failed |
| conn.retry | Retry |
| edit | Edit |
| edit.tun | All traffic |
| multi | Several outbounds |
| simple | Simple view |
| socks_share | Shared SOCKS |
| socks_port | SOCKS5 port (Settings; a connection may set its own) |
| failover | Hand to a live one |
| hold | No internet without the VPN |
| split | Split routing |
| split.d | A zone goes through Loft or around Loft. A service only belongs to a zone. |
| split.via | Through Loft |
| split.bypass | Around Loft |
| split.zone | Zone |
| split.zones | Zones (editor) |
| split.rdef | Direction of the zone (editor only) |
| split.repo.pick | Lists (button next to the URL) |
| split.lists | List catalog |
| split.lists.body | From the loft-routes repository. You can still paste any URL. |
| route.reset | Reset routes (Settings footer) |
| route.held | route closed |
| pop_connect / disconnect | Connect / Disconnect |
| about.ver | 1.0.76 |
| about.proto | protocols (caption; spec rows sit tight under it) |
| about.loft | loft/1.0 · get · ws · h2 · quic · h3 · l3 · mask |
| about.sstp | SSTP · ppp · mschapv2 · pap |
| about.vless | VLESS · tcp · tls |
| about.blurb | From the street, ordinary HTTPS. Inside, a private network. |
| about.sig | A3 |
| about.upd | The update button sits between the description and the signature. It reads “Check for updates” until clicked. The button then shows the result, the available version or the download and installation progress. Opening About does not contact GitHub. There is no separate status line. |
| pref.upd | Check for updates at launch |
| upd.offer.title | loft update |
| upd.later | Later |
| upd.quiet | Don’t ask again (turns the launch check off) |

Vocabulary on these surfaces: overlay, loft, front, key. About is two lines and the signature A3. It does not discuss the construction of the mark. It does not say “VPN”, “protected”, or “shield”.

---

## 11. Window layout

| Surface | Size | Notes |
|---------|------|-------|
| Popover | 300 × auto | `NSPopover.behavior = .transient` |
| Main | 400 × 560 | Hidden title bar with standard window controls. Height adjusts to the content in Simple view. |
| Onboarding | 440 × 520 | centered, not resizable |
| Edit | 440 × auto | name, type, tabs; Scroll through fields if they exceed the screen height. Save stays pinned. VLESS TLS/REALITY and TCP/XHTTP share one row. |
| Settings | 480 × auto | sheet on main |
| About | 360 × 448 | version, protocols caption + spec rows tight under it, a short description, GitHub update, A³ |
| Offer | 360 × auto | launch found a newer DMG: Update / Later / don’t ask again |

Windows and the popover adjust to their content. If a list exceeds the available height, the system scroll bar (`NSScrollView`) appears during scrolling.

UI type: Avenir Next Medium 13 / Demi 15 for headings / Regular 13 for secondary. Mono for key and IP: SF Mono 12.

---

## 12. Outside the scope of version 1

Version 1 omits the network map, country picker and account-based sign-in. The Windows notification area belongs to the separate client in `clients/Windows`. Section 5 describes the feature called “Split routing” in the interface.
