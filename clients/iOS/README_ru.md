# loft · iOS

[English](README.md) · **Русский** · [中文](README_zh.md)

Приложение для iOS управляет профилями и показывает состояние подключения. Одно расширение Packet Tunnel запускает модуль на Go для loft, SSTP, VLESS и Trojan.

Протокол: [docs/protocol_ru.md](../../docs/protocol_ru.md). Интеграция: [docs/ios_ru.md](../../docs/ios_ru.md). Ссылки для импорта: [docs/share_ru.md](../../docs/share_ru.md). План: [PLAN.md](PLAN.md). UX: [design/DESIGN_ru.md](design/DESIGN_ru.md). Макет: [design/index.html](design/index.html).

В этом каталоге находятся экраны SwiftUI (`HomeView` и `SettingsView` с `#Preview` для Xcode Canvas) и расширение Packet Tunnel. Сначала соберите библиотеку для вызова кода Go командой `make -C ../mobile ios`. За загрузку конфигурации YAML отвечает `ContentView`.

## Поддерживаемые протоколы

| На телефоне | Роль |
|-------------|------|
| loft (get / ws / h2 / quic / h3 / l3) | Оверлейная сеть loft использует один экземпляр `NEPacketTunnelProvider`. |
| SSTP | Тот же туннель. TLS + PPP, IP из IPCP. Go `internal/sstp`. Импорт YAML `type: sstp` или `sstp://`. |
| VLESS | Если loft недоступен, тот же туннель поддерживает VLESS. Для импорта ссылки `vless://` отсканируйте QR-код камерой или откройте изображение из файла. |
| Trojan | Импортируйте ссылку `trojan://` для подключения через то же расширение Packet Tunnel. |
| Локальный прокси SOCKS5 | Приложения передают трафик через системное VPN-подключение. Локальный прокси не предусмотрен. |
| IKEv2 и WireGuard | Приложение не поддерживает эти протоколы. IKEv2 можно настроить в разделе «Настройки» → VPN. |

В iOS одновременно может быть активно одно подключение Personal VPN. Вы можете сохранить несколько профилей loft и переключаться между ними.

Чтобы избежать петли маршрутизации, клиент направляет трафик к адресам транспортных узлов в обход туннеля.

## Структура

```
clients/iOS/
  README.md          этот файл
  PLAN.md            этапы разработки (Apple TV = фаза 6)
  design/            спецификация UX и HTML-макет
  App/               хост SwiftUI: HomeView + SettingsView (Canvas Preview) + YAML ContentView
  PacketTunnel/      Network Extension → clients/mobile
  Loft.xcodeproj
  ../mobile/         общее ядро на Go (iOS + Android)
```

Сеансом управляет [`clients/mobile`](../mobile/) (`internal/` и обработка входящего трафика)в составе расширения Packet Tunnel. Процесса `loft-front` нет. На macOS `loft-front` остаётся отдельным процессом, а на iOS сеансом управляет само расширение.

## Требования

| | Версия |
|--|--|
| Ядро на Go (`clients/mobile`) | **iOS 15+** (минимум Xcode 26 для загрузки в App Store) |
| Контейнер SwiftUI | **iOS 16+** (`NavigationStack`, макет) |
| Загрузка в Store | Xcode 26+, iOS 26 SDK. Минимальная целевая версия iOS для этого набора инструментов — 15. |

Для получения разрешения на использование Packet Tunnel требуется участие в Apple Developer Program. Приложение и расширение используют общие профили через группу приложений `group.app.loft`. Обе сборки, для устройства и симулятора, рассчитаны на arm64.

## Сборка

Из корня репозитория (Xcode, SDK симулятора):

```bash
make ios                 # dist/clients/iOS/loft.app + iphonesimulator/loft.app
make -C clients/iOS sim  # один раз создать Simulator loft-ios
make -C clients/iOS run  # открыть macOS-обёртку
```

Сборка создаёт приложение запуска для macOS (`loft.app`) и неподписанное приложение для симулятора (`iphonesimulator/loft.app`). Дважды нажмите значок приложения запуска, чтобы запустить `loft-ios`, установить и открыть клиент. Промежуточные файлы сохраняются в `dist/clients/iOS/` за пределами каталога исходного кода `clients/iOS/`. Сборки IPA для устройств и публикация через TestFlight запланированы на более поздний этап. Журнал записывается в `~/Library/Logs/loft-ios-simulator.log`.
