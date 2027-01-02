# Списки loft

[English](README.md) · **Русский** · [中文](README_zh.md)

В клиенте для macOS к зоне маршрутизации можно привязать файл в формате Keenetic или loft-routes. В этом каталоге хранятся заготовки, которые входят в сборку. Актуальные списки и каталог опубликованы в [a3app/loft-routes](https://github.com/a3app/loft-routes).

```
https://raw.githubusercontent.com/a3app/loft-routes/main/catalog.json
https://raw.githubusercontent.com/a3app/loft-routes/main/global.bat
https://raw.githubusercontent.com/a3app/loft-routes/main/ru.bat
https://raw.githubusercontent.com/a3app/loft-routes/main/cn.bat
https://raw.githubusercontent.com/a3app/loft-routes/main/ir.bat
https://raw.githubusercontent.com/a3app/loft-routes/main/kz.bat
https://raw.githubusercontent.com/a3app/loft-routes/main/by.bat
```

Для каждой зоны укажите один URL списка. В настройках зоны выберите действие — направить трафик через loft, передать напрямую или заблокировать. У встроенной зоны Block по умолчанию нет списка. При импорте клиент использует `REM zone:` как подсказку.

Перечислите домены каждого сервиса на отдельной строке и укажите название сервиса в комментарии. Например, `REM domain: youtube.com googlevideo.com :: rem YouTube`. Правило распространяется и на поддомены. Клиенты без поддержки доменных правил пропускают такие строки.

| Файл | Типичная зона |
|------|----------------|
| `global.bat` | Global (через loft) |
| `ru.bat` | Local (напрямую) |
| `cn.bat` | Local (напрямую) |
| `ir.bat` | Local (напрямую) |
| `kz.bat` | Local (напрямую) |
| `by.bat` | Local (напрямую) |
