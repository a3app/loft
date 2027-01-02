<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/brand/svg/loft-mark-on-dark.svg">
  <img src="docs/brand/svg/loft-mark.svg" alt="loft" width="96">
</picture>

# loft

**Частная сеть поверх TLS для macOS, Windows, Android и Linux**

[![CI](https://img.shields.io/github/actions/workflow/status/a3app/loft/test.yml?label=ci)](https://github.com/a3app/loft/actions/workflows/test.yml)
[![Release](https://img.shields.io/github/v/release/a3app/loft)](https://github.com/a3app/loft/releases)
[![Downloads](https://img.shields.io/github/downloads/a3app/loft/total)](https://github.com/a3app/loft/releases)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)
![Platform](https://img.shields.io/badge/platform-macOS%20%7C%20Windows%20%7C%20Android%20%7C%20Linux-blue)

[English](README.md) · **Русский** · [中文](README_zh.md)

<p align="center">
<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/brand/platforms/macos-on-dark.svg">
  <img src="docs/brand/platforms/macos.svg" width="24" height="24" align="absmiddle" alt="macOS">
</picture>
<strong>macOS</strong>
<a href="https://github.com/a3app/loft/releases/download/v1.0.73/loft-macos-1.0.73-arm64.dmg">arm</a>
·
<a href="https://github.com/a3app/loft/releases/download/v1.0.73/loft-macos-1.0.73-amd64.dmg">Intel</a>
&emsp;&emsp;
<img src="docs/brand/platforms/windows.svg" width="24" height="24" align="absmiddle" alt="Windows">
<strong>Windows</strong>
<a href="https://github.com/a3app/loft/releases/download/v1.0.73/loft-windows-1.0.73-amd64-portable.zip">x86-64</a>
·
<a href="https://github.com/a3app/loft/releases/download/v1.0.73/loft-windows-1.0.73-386-portable.zip">x86</a>
·
<a href="https://github.com/a3app/loft/releases/download/v1.0.73/loft-windows-1.0.73-arm64-portable.zip">arm64</a>
</p>
<p align="center">
<img src="docs/brand/platforms/android.svg" width="24" height="24" align="absmiddle" alt="Android">
<strong>Android</strong>
<a href="https://github.com/a3app/loft/releases/download/v1.0.73/loft-android-1.0.73.apk">Android</a>
·
<a href="https://github.com/a3app/loft/releases/download/v1.0.73/loft-androidtv-1.0.73.apk">Google TV</a>
&emsp;&emsp;
<img src="docs/brand/platforms/linux.svg" width="24" height="24" align="absmiddle" alt="Linux">
<strong>Linux</strong>
<a href="https://github.com/a3app/loft/releases/download/v1.0.73/loft-clients-1.0.73-linux-arm64.tar.gz">arm64</a>
·
<a href="https://github.com/a3app/loft/releases/download/v1.0.73/loft-clients-1.0.73-linux-amd64.tar.gz">amd64</a>
</p>

</div>

---

**loft** объединяет устройства и локальные сети через TLS. Клиенты поддерживают VLESS, Trojan, SSTP и собственный протокол loft.

loft рассчитан на нестабильные соединения и сети, где разрешён только исходящий HTTPS или применяется глубокий анализ пакетов (DPI). Клиент может возобновить сеанс после кратковременного обрыва связи или смены сети.

Протокол loft передаёт несколько потоков по одному соединению через GET, WebSocket, HTTP/2, QUIC или HTTP/3. В зависимости от выбранного транспорта перед узлом можно разместить CDN, обратный прокси или TLS-терминатор.

Версия протокола — **loft/1.0**. Чтобы передать настройки подключения, используйте ссылку **`loft://`**. В конфигурации YAML укажите `kind: loft`.

В репозитории есть [спецификация протокола](docs/protocol_ru.md), эталонная реализация узла, веб-панель, приложения для macOS, Windows и Android, а также утилиты командной строки для Linux и macOS. Версия ПО — `1.0.73`.

## Содержание

- [Для операторов](#для-операторов)
- [Скачать](#скачать)
- [Приложение](#приложение)
- [Панель](#панель)
- [Как это устроено](#как-это-устроено)
- [Репозиторий](#репозиторий)
- [Сборка](#сборка)
- [Поддержка](#поддержка)
- [Лицензия](#лицензия)

## Для операторов

С помощью loft можно удалённо подключаться к лабораторной сети, управлять группой серверов или связывать сети двух площадок. Клиент отправляет сообщение TLS ClientHello, похожее на сообщение браузера. Если посредник изменит параметры рукопожатия, соединение установить не удастся. На запрос без действительного ключа участника отвечает настроенный веб-сайт.

## Скачать

Скачайте нужную сборку со [страницы последнего выпуска](https://github.com/a3app/loft/releases/latest). Номер версии входит в имя файла, например `loft-macos-1.0.73-arm64.dmg`.

### Клиенты

| | Apple Silicon / arm64 | Intel / amd64 |
|--|--|--|
| <picture><source media="(prefers-color-scheme: dark)" srcset="docs/brand/platforms/macos-on-dark.svg"><img src="docs/brand/platforms/macos.svg" width="20" height="20" align="absmiddle" alt=""></picture> macOS, приложение | [DMG](https://github.com/a3app/loft/releases/download/v1.0.73/loft-macos-1.0.73-arm64.dmg) | [DMG](https://github.com/a3app/loft/releases/download/v1.0.73/loft-macos-1.0.73-amd64.dmg) |
| <picture><source media="(prefers-color-scheme: dark)" srcset="docs/brand/platforms/macos-on-dark.svg"><img src="docs/brand/platforms/macos.svg" width="20" height="20" align="absmiddle" alt=""></picture> macOS, CLI | [tar.gz](https://github.com/a3app/loft/releases/download/v1.0.73/loft-clients-1.0.73-darwin-arm64.tar.gz) | [tar.gz](https://github.com/a3app/loft/releases/download/v1.0.73/loft-clients-1.0.73-darwin-amd64.tar.gz) |
| <img src="docs/brand/platforms/linux.svg" width="20" height="20" align="absmiddle" alt=""> Linux, CLI | [tar.gz](https://github.com/a3app/loft/releases/download/v1.0.73/loft-clients-1.0.73-linux-arm64.tar.gz) | [tar.gz](https://github.com/a3app/loft/releases/download/v1.0.73/loft-clients-1.0.73-linux-amd64.tar.gz) |
| <img src="docs/brand/platforms/android.svg" width="20" height="20" align="absmiddle" alt=""> Android | [APK для телефона](https://github.com/a3app/loft/releases/download/v1.0.73/loft-android-1.0.73.apk) · [APK для ТВ](https://github.com/a3app/loft/releases/download/v1.0.73/loft-androidtv-1.0.73.apk) | Те же универсальные APK |
| <img src="docs/brand/platforms/windows.svg" width="20" height="20" align="absmiddle" alt=""> Windows | [arm64 zip](https://github.com/a3app/loft/releases/download/v1.0.73/loft-windows-1.0.73-arm64-portable.zip) | [x86-64 zip](https://github.com/a3app/loft/releases/download/v1.0.73/loft-windows-1.0.73-amd64-portable.zip) · [x86 zip](https://github.com/a3app/loft/releases/download/v1.0.73/loft-windows-1.0.73-386-portable.zip) |
| <img src="docs/brand/platforms/windows.svg" width="20" height="20" align="absmiddle" alt=""> Установщик для Windows | — | [x64](https://github.com/a3app/loft/releases/download/v1.0.73/loft-windows-1.0.73-x64-setup.exe) · [x86](https://github.com/a3app/loft/releases/download/v1.0.73/loft-windows-1.0.73-x86-setup.exe) |
| iOS | [Исходный код](clients/iOS/) (в разработке) | Готовой сборки нет |

### Роутеры

| | ARM | x86 / MIPS |
|--|--|--|
| <picture><source media="(prefers-color-scheme: dark)" srcset="docs/brand/platforms/mikrotik-on-dark.svg"><img src="docs/brand/platforms/mikrotik.svg" width="20" height="20" align="absmiddle" alt=""></picture> MikroTik | [arm64 tar](https://github.com/a3app/loft/releases/download/v1.0.73/loft-mikrotik-1.0.73-arm64.tar) · [armv7 tar](https://github.com/a3app/loft/releases/download/v1.0.73/loft-mikrotik-1.0.73-armv7.tar) | [amd64 tar](https://github.com/a3app/loft/releases/download/v1.0.73/loft-mikrotik-1.0.73-amd64.tar) |
| <img src="docs/brand/platforms/keenetic.svg" width="20" height="20" align="absmiddle" alt=""> Keenetic | [aarch64 ipk](https://github.com/a3app/loft/releases/download/v1.0.73/loft-ndms-1.0.73-aarch64.ipk) · [armv7 ipk](https://github.com/a3app/loft/releases/download/v1.0.73/loft-ndms-1.0.73-armv7.ipk) | [mipsel ipk](https://github.com/a3app/loft/releases/download/v1.0.73/loft-ndms-1.0.73-mipsel.ipk) |

### Серверный узел

| | Apple Silicon / arm64 | Intel / amd64 |
|--|--|--|
| <img src="docs/brand/platforms/linux.svg" width="20" height="20" align="absmiddle" alt=""> Linux | [tar.gz](https://github.com/a3app/loft/releases/download/v1.0.73/loft-node-1.0.73-linux-arm64.tar.gz) · [deb](https://github.com/a3app/loft/releases/download/v1.0.73/loft-node_1.0.73_arm64.deb) | [tar.gz](https://github.com/a3app/loft/releases/download/v1.0.73/loft-node-1.0.73-linux-amd64.tar.gz) · [deb](https://github.com/a3app/loft/releases/download/v1.0.73/loft-node_1.0.73_amd64.deb) |

### Панель

| | Apple Silicon / arm64 | Intel / amd64 |
|--|--|--|
| <img src="docs/brand/platforms/linux.svg" width="20" height="20" align="absmiddle" alt=""> Linux | [tar.gz](https://github.com/a3app/loft/releases/download/v1.0.73/loft-panel-1.0.73-linux-arm64.tar.gz) · [deb](https://github.com/a3app/loft/releases/download/v1.0.73/loft-panel_1.0.73_arm64.deb) | [tar.gz](https://github.com/a3app/loft/releases/download/v1.0.73/loft-panel-1.0.73-linux-amd64.tar.gz) · [deb](https://github.com/a3app/loft/releases/download/v1.0.73/loft-panel_1.0.73_amd64.deb) |

## Приложение

В macOS нажмите значок loft в строке меню, чтобы подключиться к сети, выбрать сохранённый профиль или импортировать настройки из ссылки `loft://` или файла `.loft`. Прокси SOCKS5 и интерфейс TUN работают на вашем компьютере.

| Статус | Подключения |
|:--:|:--:|
| <img src="docs/img/macos/ru-status.png" alt="Окно статуса loft" width="400"> | <img src="docs/img/macos/ru-connections.png" alt="Список подключений" width="400"> |

На Android loft использует `VpnService` и отображается в системных настройках как одно VPN-подключение. В приложении можно сохранить несколько профилей и импортировать настройки из ссылок `loft://` и файлов `.loft`. В сборках с GitHub есть встроенное обновление. Версии из Google Play обновляются через магазин. В приложении для Android TV используется то же ядро и интерфейс Leanback.

| Главная | Подключения |
|:--:|:--:|
| <img src="docs/img/android/ru-home.png" alt="Главная loft на Android" width="240"> | <img src="docs/img/android/ru-conns.png" alt="Подключения loft на Android" width="240"> |

<img src="docs/img/android/ru-tv.png" alt="loft на Android TV" width="640">

Клиент для Windows работает в трее на Windows 7 SP1 и новее (x86 и x64) и на Windows 10/11 для ARM. Для запуска без установщика распакуйте архив `-portable.zip` и откройте `loft-portable/loft.exe`. Если служба туннеля не установлена, при подключении через TUN клиент предложит её установить. Обновляйте клиент, ядро и службу вместе.

## Панель

[Веб-панель](server/panel/) позволяет настроить один сервер loft без ручного редактирования файлов. В ней можно управлять узлом, сетями, участниками, IP-адресами и внешними подключениями, настраивать домены, DNS, сертификаты и почту, устанавливать пакеты и создавать учётные записи.

<img src="docs/img/panel/ru-overview.png" alt="Обзор loft-panel" width="800">

## Как это устроено

```mermaid
flowchart LR
    subgraph Client["клиент loft"]
        App["SSH · браузер · curl"] --> In["SOCKS5 / TUN"]
        In --> Mux["mux Open / Data / Close / Dgram"]
        Mux --> Seal["AEAD (по выбору)"]
        Seal --> Front["get · ws · h2 · quic · h3"]
    end
    Front -->|"TLS 1.3 HTTPS"| Edge["CDN / обратный прокси"]
    Edge --> Node["loft-node"]
    Node --> Dest["локальная сеть · серверы · площадки"]
```

1. Приложения передают трафик через локальный прокси SOCKS5 или интерфейс TUN. При смене транспорта `Holder` сохраняет работу локального прокси и интерфейса TUN.
2. Мультиплексор объединяет потоки в один сеанс. Помимо TLS, для шифрования кадров можно использовать ChaCha20-Poly1305, AES-256-GCM или AEGIS-128L. Транспорт `get` всегда использует ChaCha20-Poly1305.
3. Если транспорт использует HTTPS, запросы к узлу можно передавать через CDN или обратный прокси.
4. Если обе стороны согласовали `hold`, после обрыва связи узел хранит состояние сеанса в течение `gap_hold_ms` (по умолчанию 8 секунд). Если за это время клиент отправит новое сообщение `0x02` с прежним `instance_id`, он сможет возобновить передачу данных по уже открытым TCP-соединениям.

| Документ | Содержание |
|--|--|
| [docs/protocol_ru.md](docs/protocol_ru.md) | Спецификация протокола для разработчиков клиентов и серверов. |
| [docs/architecture_ru.md](docs/architecture_ru.md) | Структура репозитория и назначение компонентов. |
| [docs/code-tour_ru.md](docs/code-tour_ru.md) | Путь соединения от приложения до сервера, ссылки на код и словарь терминов. |
| [docs/guide_ru.md](docs/guide_ru.md) | Сборка, настройка, запуск и установка в Debian. |
| [docs/panel-api.yaml](docs/panel-api.yaml) | HTTP API панели loft-panel (`/api/`, OpenAPI 3.1). Для авторизации используется токен Bearer с префиксом `lpt_`. |
| [docs/panel-names_ru.md](docs/panel-names_ru.md) | Получение бесплатного поддомена, продление аренды и развёртывание реестра. |
| [docs/yandex-cdn_ru.md](docs/yandex-cdn_ru.md) | Настройка Yandex Cloud CDN. |
| [docs/ndms_ru.md](docs/ndms_ru.md) | Клиент KeeneticOS (Entware, OpkgTun). [clients/NDMS/](clients/NDMS/). |
| [docs/mikrotik_ru.md](docs/mikrotik_ru.md) | Клиент RouterOS 7 (контейнер). Исходный код: [clients/MikroTik/](clients/MikroTik/). |
| [docs/ios_ru.md](docs/ios_ru.md) | Клиент iOS (Packet Tunnel). Исходный код: [clients/iOS/](clients/iOS/). |
| [docs/android_ru.md](docs/android_ru.md) | Клиент Android (VpnService). Исходный код: [clients/Android/](clients/Android/). |
| [docs/sailfish_ru.md](docs/sailfish_ru.md) | Клиент Sailfish OS (ConnMan). Исходный код: [clients/Sailfish/](clients/Sailfish/). Для ОС «Аврора» предусмотрен пакет OMP. |
| [docs/aurora_ru.md](docs/aurora_ru.md) | Сборка пакета клиента Sailfish OS для ОС «Аврора». |
| [docs/share_ru.md](docs/share_ru.md) | Ссылка импорта `loft://` и файлы `.loft` (одно или несколько подключений). |
| [docs/codeql_ru.md](docs/codeql_ru.md) | Почему разработчики закрыли предупреждения CodeQL для SSTP, Trojan, mask и probe. |

## Репозиторий

```
docs/             спецификация, архитектура, руководство
docs/brand        логотип и иконки
internal/         протокол, мультиплексирование, шифрование, транспорты, оверлейная сеть
server/           loft-node (controller или relay)
server/panel      веб-панель loft-panel
clients/go        loft, loft-front, loft-probe, loft-bench
lab/              тестовые среды (panel-dev)
clients/macOS     приложение в строке меню (запускает loft-front)
clients/NDMS      Entware / OpkgTun (loft-ndms)
clients/MikroTik  контейнер RouterOS 7 (образ + .rsc)
clients/iOS       Packet Tunnel (приложение и расширение)
clients/Android   VpnService (приложение на Java)
clients/Windows   клиент в трее (Win7 SP1+, Win32 + loft-service)
clients/Sailfish  оверлейная сеть под управлением ConnMan (Silica; Аврора — RPM OMP)
clients/mobile    общий движок на Go (gomobile bind)
```

## Сборка

Для сборки нужен Go 1.26.0 или новее. Выполняйте команды из корневого каталога репозитория.

```bash
make test
make node       # ./loft-node
make client     # dist/clients/go/loft
make macos BUMP=0  # dist/clients/macOS/Loft.app
make macos-dmg BUMP=0  # dist/clients/macOS/loft-macos-<ver>-{arm64,amd64}.dmg
make macos-dmgs BUMP=0  # оба DMG, arm и intel (CI)
make android    # dist/clients/Android/loft.app + loft-tv.app + loft-gtv.app + APKs
make ios        # dist/clients/iOS/loft.app (macOS) + iphonesimulator/loft.app
make windows    # dist/clients/Windows/x64 и x86
make dist       # архив и пакет .deb для сервера + архивы CLI
```

При отправке тега `vX.Y.Z`, совпадающего с `VERSION`, запускается процесс Dist. Он выполняет тесты и публикует в GitHub Releases пакеты узла и панели для Linux, архивы консольных утилит, образы DMG с подписью ad hoc для macOS, установщики и ZIP-архивы для Windows, образы MikroTik и пакеты Entware для Keenetic. Для выпуска APK для Android и Android TV нужны оба секрета подписи. Dist также запрашивает обновление документации на pkg.go.dev. При ручном запуске без тега выпуска файлы сохраняются только как артефакты сборки.

Файлы в `server/configs/` и `clients/go/configs/` служат шаблонами. Сначала [настройте сеть, ключи участников и TLS](docs/guide_ru.md). Для запуска контроллера задайте секрет узла в `LOFT_TOKEN` и подготовьте каталог данных.

```bash
./loft-node -c server/configs/server.yaml -dir /var/lib/loft
```

На клиенте укажите в `token` ключ участника, задайте URL и путь исходящего подключения и выберите транспорт, включённый на узле. Для проверки только SOCKS5 уберите `listen.tun`. Команду curl выполните во втором терминале.

```bash
./dist/clients/go/loft -c clients/go/configs/client.yaml
curl --proxy socks5h://127.0.0.1:1080 https://example.com
```

Пакет Debian и установщик: [server/debian/README_ru.md](server/debian/README_ru.md).

## Поддержка

Пожертвования помогают нам независимо развивать протокол loft, сервер и клиентские приложения.

| | Сеть | Адрес |
|--|--|--|
| Bitcoin | Bitcoin | `bc1q3q8vzxta0yegvwkgth44a0n2ee8d9kjtjs738t` |
| Ethereum | Ethereum | `0xEfBF2e1C8B76B6033ab00199Bdf36671ed0Dba3A` |
| Tether | Ethereum (USDT ERC-20) | `0xEfBF2e1C8B76B6033ab00199Bdf36671ed0Dba3A` |
| TRON | TRON | `TQq2CGEZ7rTE7RqA6rhh2H8j24qdUqd5Jx` |
| Tether | TRON (USDT TRC20) | `TQq2CGEZ7rTE7RqA6rhh2H8j24qdUqd5Jx` |
| Litecoin | Litecoin | `ltc1qq93zr9pjst9fy732qjuy0pltze4x4llcv30w79` |
| Zcash | Zcash (прозрачный адрес) | `t1RCtApkwLxjuG2dmR7SdnHSVR1Xrx2c6Bk` |

У ETH и USDT ERC-20 общий адрес в сети Ethereum, у TRX и USDT TRC20 — в сети TRON. Перед отправкой USDT сверьте сеть с таблицей. Подробнее о переводах читайте в [SUPPORT_ru.md](SUPPORT_ru.md).

## Лицензия

[Apache License 2.0](LICENSE). По [спецификации](docs/protocol_ru.md) можно разработать собственную реализацию loft/1.0.

macOS, iOS, App Store, Android, Google TV, Windows, Linux, MikroTik, Keenetic и Sailfish — товарные знаки их владельцев. Linux® — зарегистрированный товарный знак Линуса Торвальдса в США и других странах. loft с ними не связан.
