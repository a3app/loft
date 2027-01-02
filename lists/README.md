# loft lists

**English** · [Русский](README_ru.md) · [中文](README_zh.md)

The macOS client can assign a Keenetic or loft-routes file to a routing zone. The files here are placeholders bundled with the app. Find the current lists and catalog in [a3app/loft-routes](https://github.com/a3app/loft-routes).

```
https://raw.githubusercontent.com/a3app/loft-routes/main/catalog.json
https://raw.githubusercontent.com/a3app/loft-routes/main/global.bat
https://raw.githubusercontent.com/a3app/loft-routes/main/ru.bat
https://raw.githubusercontent.com/a3app/loft-routes/main/cn.bat
https://raw.githubusercontent.com/a3app/loft-routes/main/ir.bat
https://raw.githubusercontent.com/a3app/loft-routes/main/kz.bat
https://raw.githubusercontent.com/a3app/loft-routes/main/by.bat
```

Each zone has one list URL. The zone determines whether to route traffic through loft, send it directly or block it. The built-in Block zone has no default list. The importer treats `REM zone:` as a hint.

List each service’s domains on a separate line and put the service name in the comment, as in `REM domain: youtube.com googlevideo.com :: rem YouTube`. Each entry also matches subdomains. Clients that do not support domain rules skip these lines.

| File | Typical zone |
|------|----------------|
| `global.bat` | Global (through loft) |
| `ru.bat` | Local (direct) |
| `cn.bat` | Local (direct) |
| `ir.bat` | Local (direct) |
| `kz.bat` | Local (direct) |
| `by.bat` | Local (direct) |
