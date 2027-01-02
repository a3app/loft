# loft · Android

[English](README.md) · **Русский** · [中文](README_zh.md)

Приложение для Android использует `VpnService`. Сеансом управляет ядро на Go из [`clients/mobile`](../mobile/). Приложение написано на **Java 17** и напрямую использует Java-интерфейсы, которые генерирует gomobile.

Протокол: [docs/protocol_ru.md](../../docs/protocol_ru.md). Интеграция: [docs/android_ru.md](../../docs/android_ru.md). Ссылки для импорта: [docs/share_ru.md](../../docs/share_ru.md). UX: [design/DESIGN_ru.md](design/DESIGN_ru.md). Макет телефона: [design/index.html](design/index.html). Макет для телевизора: [design/tv/](design/tv/).

Android использует одно системное VPN-подключение через `VpnService`. Клиент вызывает `protect(fd)` для транспортных сокетов и получает настройки IPv4 и IPv6 из `Snapshot`. При смене сети `NetworkCallback` вызывает `NotifyPathChange`. Для GET клиент заново открывает соединения с прежним идентификатором сеанса. Самостоятельные mux-транспорты возобновляют сеанс через `0x02` с прежним `instance_id`. Поддерживаются GET, WS, H2, QUIC, H3 и L3.

## Структура проекта

```
clients/Android/
  design/                  спецификация UX и HTML-макет телефона
  design/tv/               спецификация интерфейса и HTML-макет для телевизора
  emulator/                содержимое macOS loft.app / loft-tv.app / loft-gtv.app
  app/src/main/java/app/loft/android/
    LoftVpnService.java    tun ↔ Engine, смена сети, IPv4 и IPv6, protect
    MainActivity.java      Главная / Подключения / Настройки
    EditActivity.java      loft / SSTP / VLESS / Trojan
    ScanActivity.java      QR с камеры, вставка, файл
  ../mobile/               общее ядро на Go
```

Для интерфейса и каналов уведомлений нужен Android с уровнем API не ниже **26** (minSdk). Целевой уровень API — **36** (targetSdk). Библиотека ядра в формате AAR рассчитана на API **24**. Библиотеки `.so` для arm64 поддерживают страницы памяти размером 16 КиБ.

## Сборка

```bash
make android                 # из корня репозитория; нужен Android NDK
# или: make -C clients/Android
```

Сборка создаёт файлы `dist/clients/Android/app-debug.apk`, `app-tv-debug.apk`, `loft.app`, `loft-tv.app` и `loft-gtv.app`. Промежуточные файлы сохраняются в `dist/clients/Android/gradle/` за пределами каталога исходного кода `clients/Android/`. Каждое из трёх приложений для macOS выбирает своё виртуальное устройство Android (AVD) по серийному номеру, поэтому все три эмулятора можно запустить одновременно. В эмуляторе телевизора клавиши со стрелками заменяют кнопки пульта.

| App | AVD | Образ | APK | Activity |
|--|--|--|--|--|
| `loft.app` | `loft-phone` | AOSP телефон API 34 | телефон | `MainActivity`; на домашнем экране закреплены loft, Browser, Apps, Settings |
| `loft-tv.app` | `loft-tv` | AOSP Android TV API 36 x86_64, `tv_1080p` | TV | `TvActivity` |
| `loft-gtv.app` | `loft-gtv` | Google TV API 36 x86_64, `tv_1080p` | TV | `TvActivity` |

Чтобы создать виртуальные телевизоры, один раз выполните `make -C clients/Android avds` (`emulator/setup-avds`). В AOSP нет Chrome, поэтому в эмуляторе телефона кнопка Browser открывает WebView Shell. На компьютерах Mac с процессором Intel и видеокартой AMD используется SwiftShader (`-gpu swiftshader_indirect`), поскольку с системным GLES экран остаётся чёрным. Журналы эмуляторов записываются в `~/Library/Logs/loft-emulator.log`, `loft-tv-emulator.log` и `loft-gtv-emulator.log`.

Идентификатор приложения для телефонов — `app.loft.android`, для телевизоров — `app.loft.android.tv`. Через `VpnService` приложение регистрирует одно VPN-подключение на каждом устройстве. Вариант `tv` использует Leanback (`LEANBACK_LAUNCHER`). Сборка `github` (по умолчанию) рассчитана на установку из APK и поддерживает обновление из приложения. В сборку `store` для Google Play модуль обновления не входит. Чтобы создать ключ подписи, один раз выполните `make -C clients/Android github-key`. Команда `make -C clients/Android release` собирает файлы `loft-android-{ver}.apk` и `loft-androidtv-{ver}.apk` и подписывает их ключом из `secrets/android-github.p12`.
