# loft · brand

**English** · [Русский](README_ru.md) · [中文](README_zh.md)

Build and run: [docs/guide.md](../guide.md). Protocol: [docs/protocol.md](../protocol.md).

The logo combines the letter L with a roof and a window. The window lights up when the tunnel connects.

Use solid fills for the static mark and tray icons. A soft window glow is reserved for the app icon and animated marks.

## Palette

| Token | Hex | Use |
|-------|-----|-----|
| Ink | `#1A1714` | app icon background and logo on light backgrounds |
| Stone | `#B7A99A` | L body on dark app icon |
| Copper | `#C67B3A` | Windows installer box |
| Lamp | `#E8B84A` | window, connected |
| Lamp hi | `#F3D27A` | window highlight on app icon |
| Snow | `#F3EDE4` | mark on dark, tray on dark |
| Paper | `#E8DFD2` | fields, previews |
| Mute | `#8A7E72` | captions |

## Type

Avenir Next is a humanist sans serif designed by Adrian Frutiger and Akira Kobayashi (Linotype, 2004). The round lowercase “o” echoes the window in the logo.

| Role | Cut | Rule |
|------|-----|------|
| Wordmark / lockup | Demi 600 | lowercase `loft`, tracking −0.04em |
| Tagline | Regular 400 | *Loft Overlay For TLS*, title case, tracking −0.02em |
| UI headings | Demi 600 | sentence case, tracking −0.02em |
| Buttons, tabs | Medium 500 | no all-caps except short statuses |
| Body, docs | Regular 400 | line-height 1.45 |
| Code, keys `lt_…` | SF Mono / Menlo / Consolas | never Avenir |

Do not use Ultra Light, Heavy, or italic in the lockup.

Stack: `"Avenir Next", Avenir, "Helvetica Neue", "Segoe UI", ui-sans-serif, system-ui, sans-serif`.

macOS includes Avenir Next with Cyrillic support. For an exact match on Windows, install the font or convert the wordmark to SVG outlines.

## Motion

[Open the motion gallery](https://a3app.github.io/loft/brand/animations/?lang=en) or open [animations/index.html](animations/index.html) locally. Each SVG runs on its own and shows the finished mark when reduced motion is enabled.

- **[Short lines](animations/short-lines.svg)** is the panel startup animation. A cycle lasts 2.58 seconds. The panel opens immediately when ready, even mid-cycle.
- The four studies are [One stroke](animations/one-stroke.svg), [Blueprint](animations/blueprint.svg), [Contact](animations/contact.svg) and [One byte](animations/one-byte.svg).

## Files

| File | Use |
|------|-----|
| `svg/loft-mark.svg` | protocol, site |
| `svg/loft-lockup.svg` | mark + word *loft* |
| `svg/loft-lockup-readme.svg` / `png/loft-lockup-readme.png` | README: social-preview lockup (crop) + *Loft Overlay For TLS* |
| `png/type-specimen.png` | type table |
| `svg/loft-og.svg` / `png/github-social-preview.png` | GitHub social preview 1280×640. Settings → General → Social preview |
| `png/a3-github-avatar.png` | GitHub profile avatar for a3app (A³, 2048×2048). Settings → Profile picture |
| `svg/a3-mark.svg` | A³ maker mark, live Avenir Next |
| `svg/a3-heart.svg` | Pixel heart 7×6, loft lamp |
| `svg/a3-colophon.svg` | `Made with love` + heart + `by A³` |
| `png/a3-colophon.png` | Colophon concept (About line) |
| `svg/loft-icon.svg` | app icon (dark) |
| `svg/loft-icon-light.svg` | icon on light |
| `svg/loft-favicon.svg` | 32px |
| `svg/loft-menubar-template.svg` | macOS `NSStatusItem` template |
| `app/loft.icns` | macOS bundle |
| `windows/loft.ico` | Windows app: `loft.exe`, setup, shortcuts. 16–256 px, 16 from the pixel grid |
| `windows/loft-setup.ico` | installer `loft-windows-*-setup.exe`: copper box, the lit mark on the front |
| `windows/loft-service.ico` | service `loft-service.exe`: app icon + lamp gear on an ink badge |
| `windows/loft-core.ico` | `loft-core.exe`: app icon + lamp ⇄ arrows on an ink badge |
| `windows/loft-file.ico` | `.loft` files in Explorer: paper sheet with the lit mark |
| `windows/loft-tray{,-off,-err}.ico` | Windows tray as resources: connected, disconnected, error (`#E24B4B` window) |
| `windows/loft-tray-light{,-off,-err}.ico` | the same with an ink body for a light taskbar |
| `windows/store/` | MSIX assets: `Square44x44Logo` (targetsize + unplated), `Square71x71`, `Square150x150`, `Wide310x150`, `Square310x310`, `StoreLogo`, `SplashScreen`, scale 100–400 |
| `tray/loft-tray-16.png` | Windows notification area, connected |
| `tray/loft-tray-off-16.png` | Windows notification area, disconnected |
| `tray/loft-tray{,-light}{,-off,-err}-{16,20,24,32}.png` | all tray states for 100 / 125 / 150 / 200 %, what `tray.c` loads |
| `menubar/loftTemplate.png` (`@2x` `@3x`) | macOS menu bar, connected |
| `menubar/loftTemplate-off-*.png` | macOS menu bar, disconnected |

## Rules

1. The roof covers only the vertical stroke of the L. The horizontal stroke extends to the right.
2. At ≤16px use the `PIX16` grid in `generate.py`. Do not downscale from 1024.
3. The macOS menu bar icon is a black template image with an alpha channel. The system sets the color.
4. In the Windows tray, use **snow + lamp** on a dark taskbar and **ink + lamp** on a light one (`loft-tray-light*`). Windows 7 and taskbars without a theme preference use a copper outline with a status light.
5. Connected: the lamp is on. Disconnected: the same L, window off (macOS: no cut-out).
6. The word *loft* is lowercase, Avenir Next Demi, tracking −0.04em.
7. The tagline is the recursive acronym *Loft Overlay For TLS* (LOFT). Title case. The wordmark stays lowercase `loft`.
8. Keep the signature in English. Place the 7 × 6 pixel heart in Lamp between “Made with love” and “by A³”. A³ identifies the author.

From `docs/brand`, run `python3 generate.py` to rebuild the images. For the Windows set alone, run `python3 generate.py windows`. The Windows build does not require Chrome.
