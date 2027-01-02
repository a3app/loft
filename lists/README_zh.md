# loft 列表

[English](README.md) · [Русский](README_ru.md) · **中文**

macOS 客户端可以为路由区域指定 Keenetic 或 loft-routes 格式的文件。本目录包含随应用分发的占位文件。最新列表和目录见 [a3app/loft-routes](https://github.com/a3app/loft-routes)。

```
https://raw.githubusercontent.com/a3app/loft-routes/main/catalog.json
https://raw.githubusercontent.com/a3app/loft-routes/main/global.bat
https://raw.githubusercontent.com/a3app/loft-routes/main/ru.bat
https://raw.githubusercontent.com/a3app/loft-routes/main/cn.bat
https://raw.githubusercontent.com/a3app/loft-routes/main/ir.bat
https://raw.githubusercontent.com/a3app/loft-routes/main/kz.bat
https://raw.githubusercontent.com/a3app/loft-routes/main/by.bat
```

每个区域对应一个列表 URL。区域设置决定流量经过 loft、直接连接还是被阻止。内置的 Block 区域默认没有列表。导入时，客户端会参考 `REM zone:` 中的区域信息。

每个服务的域名写在同一行，并在注释中注明服务名称，例如 `REM domain: youtube.com googlevideo.com :: rem YouTube`。规则也适用于所列域名的子域名。不支持域名规则的客户端会跳过这些行。

| 文件 | 常用区域 |
|------|----------------|
| `global.bat` | Global（经 loft） |
| `ru.bat` | Local（直连） |
| `cn.bat` | Local（直连） |
| `ir.bat` | Local（直连） |
| `kz.bat` | Local（直连） |
| `by.bat` | Local（直连） |
