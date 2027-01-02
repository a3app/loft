# loft · Sailfish OS

[English](README.md) · **Русский** · [中文](README_zh.md)

Клиент Sailfish OS использует **ConnMan** для управления одним VPN-подключением. Приложение на QML управляет профилями и показывает состояние подключения. За сеанс отвечает `loft-front`, а за интерфейс TUN — `connman-vpnd`.

Для ОС Аврора из тех же исходных файлов собирается пакет OMP: [`aurora/`](aurora/) (`app.loft.aurora`). RPM Sailfish: [`sailfish/`](sailfish/) (`harbour-loft`).

Протокол: [docs/protocol_ru.md](../../docs/protocol_ru.md). Интеграция: [docs/sailfish_ru.md](../../docs/sailfish_ru.md). Вариант Авроры: [docs/aurora_ru.md](../../docs/aurora_ru.md). Ссылки для импорта: [docs/share_ru.md](../../docs/share_ru.md). План: [PLAN.md](PLAN.md). UX: [design/DESIGN_ru.md](design/DESIGN_ru.md). Макет: [design/index.html](design/index.html). [Модуль ConnMan](connman/README_ru.md).

В этом каталоге находится приложение на QML. Для кросс-компиляции вспомогательной программы выполните `make front`.

## Поддерживаемые протоколы

| На телефоне | Роль |
|-------------|------|
| loft (get / ws / h2 / quic / h3 / l3) | Одно подключение ConnMan к оверлейной сети loft. |
| SSTP | SSTP передаёт PPP через TLS и получает IP-адрес по IPCP. См. `internal/sstp`. |
| VLESS | Вставьте ссылку `vless://`. |
| Trojan | Вставьте ссылку `trojan://`. См. `internal/trojan`. |
| Локальный прокси SOCKS5 | При подключении через ConnMan SOCKS5 отключён. Если запустить сеанс ConnMan не удалось, приложение пробует запустить `loft-front` с SOCKS5 на `127.0.0.1:1080`. |
| OpenVPN, IPsec, WireGuard | Эти протоколы настраиваются в системном разделе «Настройки» → VPN. |

В ConnMan одновременно может быть активно одно VPN-подключение. Вы можете сохранить несколько профилей loft и переключаться между ними.

Чтобы избежать петли маршрутизации, клиент направляет трафик к адресам транспортных узлов в обход туннеля.

## Структура проекта

```
clients/Sailfish/
  README.md          этот файл
  PLAN.md            этапы разработки
  design/            спецификация UX и HTML-макет
  qml/               GUI Silica (ввод конфигурации из буфера обмена)
  src/               C++ QProcess → loft-front
  connman/           плагин VPN, loft-connman, скрипт notify
  settings/          тип Loft в Настройках → Сеть
  sailfish/          desktop и spec harbour-loft
  aurora/            desktop и spec app.loft.aurora (OMP)
  CMakeLists.txt     -DLOFT_OS=sailfish|aurora
  ../go/cmd/loft-core
```

Сеансом управляет [`loft-front`](../go/cmd/loft-core/) — тот же вспомогательный процесс, который запускает приложение macOS. gomobile bind не используется. iOS/Android по-прежнему работают через `clients/mobile`.

## Требования

| | Sailfish | Аврора |
|--|----------|--------|
| ОС | Sailfish OS 4.x / 5.x | ОС Аврора 5.x |
| GUI | Qt 5 / QML Silica, Sailfish SDK | Qt 5 / QML Silica, Аврора SDK |
| Id | `harbour-loft` | `app.loft.aurora` |
| Вспомогательный процесс | `loft-front` `linux/arm64` (`make front`) | тот же исполняемый файл; при другой версии glibc требуется повторная сборка |
| CMake | `-DLOFT_OS=sailfish` | `-DLOFT_OS=aurora` (автоматически, если найден `auroraapp`) |

`make front` собирает вспомогательный процесс только для Linux arm64. Для других архитектур нужна отдельная сборка. Эмулятор i486/x86_64 предназначен только для проверки QML.

## Сборка

```bash
make front          # кросс Go: bin/loft-front (linux/arm64, без CGO)
# Sailfish SDK → open clients/Sailfish, -DLOFT_OS=sailfish
# Aurora IDE  → open clients/Sailfish, -DLOFT_OS=aurora
# или, если SDK в PATH:
#   sfdk build          # Sailfish
#   mb2 build           # Аврора (есть auroraapp)
```

Имя типа в системе: **Loft**. Протокол: **loft** / **LOFT**.
