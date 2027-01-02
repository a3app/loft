# loft · Android TV / Google TV

**English** · [Русский](DESIGN_ru.md) · [中文](DESIGN_zh.md)

The TV app uses the same session engine as the phone app, `LoftVpnService` + `clients/mobile` AAR. The prototype shows how to navigate the TV interface with a remote control. Logo, color palette and typography: [`brand/`](../../../../docs/brand/). Interactive prototype: [`index.html`](index.html); every state has its own link, e.g. `#home-on`, `#pair`, `#settings-route`. Phone prototype: [`../index.html`](../index.html). Protocol: [docs/protocol.md](../../../../docs/protocol.md). Import URI: [docs/share.md](../../../../docs/share.md). Catalog: [README](../../README.md).

The TV app uses Android Views (Java 17) and supports D-pad navigation. It launches from the Leanback home screen.

---

## 1. App features

Android TV apps, including YouTube and Google Play, share the system VPN. A typical setup uses Ethernet as the primary connection and Wi-Fi as a fallback. When the network changes (`NetworkCallback` → `NotifyPathChange`), the client keeps its overlay IP address.

The app runs one loft, SSTP, VLESS or Trojan profile at a time. Users can save named profiles, import and export `.loft` files, and connect or disconnect with the remote. Android’s Always-on VPN settings control persistent connections. The tunnel handles the default route, while LAN traffic goes directly to the local network. Edit CIDR lists on the phone.

The `tv` build uses `LEANBACK_LAUNCHER` and a 320 × 180 banner. It requires Leanback and works without a touchscreen. Its separate application ID, `app.loft.android.tv`, lets a phone and TV share a Google account.

No TV camera is needed. Scan the TV’s QR code with a phone, open a `.loft` file from USB or Downloads, or enter a link using the remote.

This design covers Android TV and Google TV only. It excludes VIDAA, Tizen, webOS and Roku.

---

## 2. Screens

The left navigation panel contains Home, Connections and Settings. Content appears on the right, with initial focus on the primary action. Back returns to the previous screen. The TV interface omits bottom navigation, floating action buttons and swipe gestures.

| Screen | Contents and behaviour |
|--------|------|
| Home | The header shows the `loft` logo, connection indicator, profile name and elapsed time. The main button switches between **Connect** and **Disconnect**. When disconnected, the profile card shows the name, `kind · front` and host. When connected, the screen shows the overlay and public IP addresses, Ethernet or Wi-Fi, and large download and upload rates in place of a chart. During setup, the indicator shows progress and **Cancel** is available. If no profiles exist, three import options replace **Connect**. |
| Connections | A horizontal Leanback row shows each profile’s name, `loft · get` and host. A gold border marks the active profile. The last card is **+**. Press OK to select a profile and return Home. Press Down to edit, share a QR code or delete the profile. |
| Add | Three tiles, equal size: **Show QR on this TV** · **From USB or Downloads** · **Type the link**. |
| Pair | The TV displays a QR code and a six-character code (`K7M2P4`). On the phone, open loft, choose **Send to TV** and scan the QR code or enter the code. The phone sends YAML by HTTP POST to a temporary service on the TV over the LAN. Back stops this service. |
| Share QR | The pairing screen displays a QR code containing the selected profile’s `loft://` link. Scan it with the phone to import the key. |
| File | Choose a `.loft` file, a `loft://` link or YAML from USB OTG or Downloads. The confirmation shows the name, type, transport and host. The key stays hidden. |
| Paste | Enter a `loft://` link or YAML with the Leanback keyboard and choose **Add**. |
| Edit | Edit the name, select **Auto · GET · WS · H2 · QUIC · H3 · L3** and save. Full loft, SSTP, VLESS and Trojan settings are available on the phone. |
| Settings | Groups **General / Route / Connection**. General: language, extended log, crash reports (GitHub channel). Route: default route, LAN bypass, **No Internet without VPN** as a link **Open VPN settings** (Always-on and Block connections without VPN are system switches). Connection: Connect at launch, Reconnect on disconnect. Footer: Log · About. No CIDR Lists editor. |
| Log | The log shows recent entries and only part of the key. Clearing the log requires confirmation. |
| About | Mark, version, loft/1.0 · SSTP · VLESS · Trojan, a short description, Made with love by A³. |
| Consent | Android TV asks for permission on the first connection. Subsequent connections use that permission. |
| System VPN | The system lists loft under Settings → Network & internet → VPN. |
| Banner | The 320 × 180 banner for Google TV and Play shows the L symbol and `loft` on a dark background. The indicator lights up when connected. |

---

## 3. Remote

| Key | Action |
|-----|--------|
| ← → | Move between the navigation panel and the page, or between adjacent cards. |
| ↑ ↓ | Move between menu items, settings or the actions below the connection cards. |
| OK | Activate the selected control. On Home, connect or disconnect. |
| Back | Close the current screen. On Home, exit the app. |

Focus: 3 px lamp ring, 4 px offset, card scale 1.06. Minimum hit 48 dp. Overscan inset 48 dp. Title ~34 sp, body ~20 sp, hint ~16 sp at 1080p.

The mock on a laptop maps arrow keys, Enter, and Escape to that table.

---

## 4. Import without a camera

| Path | When |
|------|------|
| QR on the TV | Phone and TV on the same LAN. Preferred. |
| Six-character code | Pair without using a phone camera. |
| USB / Downloads | Use a USB drive or a file already saved on the TV. |
| Type `loft://` | Enter a link manually or paste it with a Bluetooth keyboard. |

The phone’s Scan screen reads the QR code displayed on the TV.

The TV app shares the phone’s implementation of hairpin routing, dual-stack networking, `protect(fd)` and `excludeRoute` for FrontIP. These features have no separate controls in the prototype.

---

## 5. Visual design

The TV app uses the phone palette (Ink #1A1714, Lamp #E8B84A, Paper #E8DFD2) and Avenir Next. A dark background fills the screen. The VPN permission and settings screens retain the device manufacturer’s styling.

The indicator lights up when connected. When disconnected, the light goes out and the L turns grey. The TV design omits the Material You purple accent, the phone’s tab bar, the floating action button and the Quick Settings tile.

---

## 6. Copy

Shared button labels come from `clients/macOS/lang/*.lang`. TV-specific text covers the three import options, pairing, USB and remote controls. Use the Android VPN terminology for each language.

| id | EN | RU |
|----|----|----|
| connect | Connect | Подключить |
| disconnect | Disconnect | Отключить |
| add_qr | Show QR on this TV | QR на телевизоре |
| add_usb | From USB or Downloads | С флешки или из Загрузок |
| add_type | Type the link | Набрать ссылку |
| pair_hint | Open loft on the phone → Send to TV | На телефоне: loft → На телевизор |
| remote_ok | OK — connect | OK — подключить |
| underlying_eth | Ethernet | Ethernet |

---

## 7. Implementation and testing

The `tv` build variant, Java Leanback interface and banner are in `app/src/tv/`. The prototype excludes the TV listing on Google Play and leaves Dist and VERSION unchanged. To measure memory use on a 2 GiB streaming stick, check VmRSS in About.
