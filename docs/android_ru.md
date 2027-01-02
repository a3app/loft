# loft на Android

[English](android.md) · **Русский** · [中文](android_zh.md)

Клиент loft для телефонов Android, Android TV и Google TV. Каталог: [clients/Android/](../clients/Android/). Ядро: [clients/mobile/](../clients/mobile/). Протокол: [protocol_ru.md](protocol_ru.md). Ссылки для импорта: [share_ru.md](share_ru.md). UX: [clients/Android/design/DESIGN_ru.md](../clients/Android/design/DESIGN_ru.md). Макет телефона: [clients/Android/design/index.html](../clients/Android/design/index.html). Макет TV: [clients/Android/design/tv/](../clients/Android/design/tv/).

Интерфейс приложения написан на Java 17 с использованием Android Views. За сеанс отвечает ядро на Go. В настройках Android loft отображается как одно VPN-подключение. Клиент вызывает `protect(fd)` для сокетов туннеля, передаёт события `NetworkCallback` в `NotifyPathChange` и получает параметры IPv4 и IPv6 из Snapshot.

---

## 1. Один процесс

```
приложения
  → tun0 у VpnService
      → LoftVpnService  (app.loft.android)
          → clients/mobile  (gomobile AAR)
              → loft / SSTP / VLESS / Trojan
              → protect(fd) на транспортных сокетах
```

Служба управляет сеансом напрямую, без отдельного процесса `loft-front`. Она работает как служба переднего плана типа `systemExempted` (VpnService на API 34 и новее).

## 2. Интерфейс для Java

`make -C clients/mobile android` собирает `clients/mobile/build/engine.aar` (`-androidapi 24`, страницы 16 КиБ). Приложение зависит от этого файла. Для создания Java-интерфейса нужен NDK. Gradle не собирает приложение, если AAR нет или он старше Go-исходников, которые в него входят (`clients/mobile`, `internal/vless`, `internal/xtls`, `internal/protect`, `clients/go/inbound`).

Java-пакет `app.loft.engine`: `Engine`, `Snapshot`, `PacketSink`, `SocketProtector`, `Mobile.parseShare`, `Mobile.parseShareAll`. Snapshot содержит `IP` / `IP6`, `Prefix` / `Prefix6`, `Routes`, `FrontIPs`.

## 3. Предотвращение петель маршрутизации и смена сети

Служба регистрирует `VpnService.protect(fd)` через `Engine.SetProtector`, чтобы трафик сокетов туннеля не попадал обратно в VPN. Клиент исключает IP-адреса транспортных узлов из маршрутов TUN. Начиная с API 33 он также вызывает `excludeRoute`.

При смене сети по умолчанию служба получает уведомление через `ConnectivityManager.NetworkCallback` и последовательно вызывает `setUnderlyingNetworks` и `NotifyPathChange`. Для GET клиент заново привязывает пул соединений HTTP/2 к сети, сохраняя sid. Остальные транспорты Loft переходят в состояние Park и возобновляют сеанс с новым блоком `0x02` и прежним `instance_id`. IP-адрес в оверлейной сети сохраняется. Дополнительные транспорты присоединяются к сеансу GET через `0x04`. При использовании SSTP, VLESS или Trojan клиент устанавливает соединение заново. Если IPCP назначает другой адрес, служба заново создаёт интерфейс TUN.

## 4. Системные требования

| | |
|--|--|
| Библиотека AAR | API **24** |
| Приложение для телефона | API **26**, target **36** |
| Язык | Java 17 |
| Android TV / Google TV | тот же AAR; flavor `tv` (`app.loft.android.tv`); интерфейс для управления с пульта [`design/tv/`](../clients/Android/design/tv/) |
| Канал | `github` (Dist / sideload, обновление из приложения) или `store` (Play; модуль обновления исключён из сборки) |

## 5. Эмулятор

`make android` собирает `loft.app`, `loft-tv.app` и `loft-gtv.app` рядом с `app-debug.apk` и `app-tv-debug.apk` в [`dist/clients/Android/`](../dist/clients/Android/). Промежуточные файлы Gradle лежат там же, в `gradle/`, а не в `clients/Android/`. Содержимое лежит в [`clients/Android/emulator/`](../clients/Android/emulator/). SDK: `ANDROID_HOME` или `/usr/local/share/android-commandlinetools`. На Intel Mac с AMD GPU окно остаётся чёрным при `-gpu auto` (gfxstream/host GLES); программы запуска открывают каждый эмулятор с `-gpu swiftshader_indirect`. Серийный номер определяется по имени AVD, поэтому все три эмулятора можно запускать одновременно. Стрелки на TV работают как D-pad. AVD для TV создаются командой `make -C clients/Android avds`.

| App | AVD | Образ | Запуск |
|--|--|--|--|
| `loft.app` | `loft-phone` | AOSP телефон API 34 | `app.loft.android/.MainActivity`; loft, Browser (WebView Shell), Apps, Settings на домашнем экране |
| `loft-tv.app` | `loft-tv` | AOSP Android TV API 36 x86_64 | `app.loft.android.tv/app.loft.android.TvActivity` |
| `loft-gtv.app` | `loft-gtv` | Google TV API 36 x86_64 | `app.loft.android.tv/app.loft.android.TvActivity` |

Журналы: `~/Library/Logs/loft-emulator.log`, `loft-tv-emulator.log`, `loft-gtv-emulator.log`.

## 6. Каналы поставки

В Gradle для группы `channel` определены два варианта сборки. У них общий `applicationId` и разные ключи подписи.

| | `github` (по умолчанию, Dist) | `store` |
|--|--|--|
| Обновление из приложения | В разделе «Настройки → О программе» нажмите «Проверить». Клиент загружает выпуск из GitHub Releases, проверяет SHA-256 и запускает `PackageInstaller`. Разрешение на установку из неизвестных источников требуется один раз. Последующие обновления возможны без подтверждения (`USER_ACTION_NOT_REQUIRED`, update ownership). В сетях без ограничений трафика проверка выполняется каждые 6 часов. | Модуль обновления не входит в сборку |
| Отчёты о сбоях | Клиент сохраняет на диске сведения о необработанных исключениях Java, сбоях нативного кода и зависаниях (ANR). Он удаляет из отчёта ключи и при следующем запуске создаёт задачу на GitHub. Отправка включена по умолчанию, её можно отключить в настройках. Токен `LOFT_ANDROID_CRASH_TOKEN` входит в APK, поэтому ему предоставляют только право `issues:write` в a3app/loft. Без токена отчёты остаются в очереди. | Только Play Vitals |
| Право | `REQUEST_INSTALL_PACKAGES` | нет |
| Ключ | `secrets/android-github.p12` (`make -C clients/Android github-key`) | Play App Signing |

`make -C clients/Android release` собирает `loft-android-{ver}.apk`, `loft-androidtv-{ver}.apk` и `loft-android-{ver}-SHA256SUMS.txt`. Dist выкладывает файлы с теми же именами по тегу `v*`, если заданы секреты `LOFT_ANDROID_KEYSTORE` (base64 от p12) и `LOFT_ANDROID_KEYSTORE_PASSWORD`. Отладочная сборка проверяет обновления, но не устанавливает APK выпуска, поскольку он подписан другим сертификатом.
