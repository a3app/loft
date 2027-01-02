# Клиенты

[English](README.md) · **Русский** · [中文](README_zh.md)

| Компонент | Назначение |
|--|--|
| [`go/cmd/loft`](go/cmd/loft/) | CLI: SOCKS5, TUN. Эталонная реализация протокола 1.0 |
| [`go/cmd/loft-core`](go/cmd/loft-core/) | Управляет сеансом. В Windows собирается как `loft-core.exe`, на остальных платформах — как `loft-front`. |
| [`go/cmd/loft-probe`](go/cmd/loft-probe/) | Проверяет работу ICMP, TCP, UDP, DNS и HTTP через установленное соединение. |
| [`go/cmd/loft-bench`](go/cmd/loft-bench/) | Сравнивает пропускную способность GET и WebSocket с результатами подключения через приложение для macOS. |
| [`macOS/`](macOS/) | Приложение в строке меню. UX: [`macOS/design/DESIGN_ru.md`](macOS/design/DESIGN_ru.md) |
| [`NDMS/`](NDMS/) | Entware / OpkgTun. `make -C clients/NDMS ipk`. Страница `http://<lan>:8090/`. |
| [`MikroTik/`](MikroTik/) | Контейнер RouterOS 7. Макет: [`MikroTik/design/index.html`](MikroTik/design/index.html) |
| [`iOS/`](iOS/) | Packet Tunnel. Основное приложение и расширение туннеля. Макет: [`iOS/design/index.html`](iOS/design/index.html). Apple TV: [`iOS/PLAN.md`](iOS/PLAN.md), фаза 6 |
| [`Android/`](Android/) | VpnService. Приложение на Java. Отдельные сборки для телефонов и телевизоров. Макет: [`Android/design/index.html`](Android/design/index.html) |
| [`Windows/`](Windows/) | Клиент в трее. x86/x64 Win7 SP1+; arm64 Win10/11 ARM. Оболочка Win32 + loft-service. UX: [`Windows/design/DESIGN_ru.md`](Windows/design/DESIGN_ru.md) |
| [`Sailfish/`](Sailfish/) | Оверлей ConnMan. Интерфейс на QML и процесс loft-front. Для ОС Аврора — RPM-пакет OMP. Макет: [`Sailfish/design/index.html`](Sailfish/design/index.html) |
| [`mobile/`](mobile/) | Общее ядро на Go (`gomobile bind`). Без графического интерфейса. |

Общий код находится в `internal/`. После сборки исполняемые файлы и пакеты появятся в `dist/clients/`.

```bash
make client        # dist/clients/go/loft
make front         # dist/clients/go/loft-front
make probe         # dist/clients/go/loft-probe
make bench         # dist/clients/go/loft-bench
make macos BUMP=0  # dist/clients/macOS/Loft.app
make macos-dmg BUMP=0  # dist/clients/macOS/loft-macos-<ver>-{arm64,amd64}.dmg
make macos-dmgs BUMP=0  # оба DMG, arm64 и x86_64 (CI)
make android       # dist/clients/Android/loft.app + loft-tv.app + loft-gtv.app + APKs
make ios           # dist/clients/iOS/loft.app (macOS) + iphonesimulator/loft.app
make windows       # dist/clients/Windows/x64 и x86
make dist-clients  # dist/clients/go/loft-clients-<ver>-<os>-<arch>.tar.gz
```

Протокол: [docs/protocol_ru.md](../docs/protocol_ru.md). Запуск: [docs/guide_ru.md](../docs/guide_ru.md).
