<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/brand/svg/loft-mark-on-dark.svg">
  <img src="docs/brand/svg/loft-mark.svg" alt="loft" width="96">
</picture>

# loft

**Оверлей внутри TLS. VLESS, Trojan, SSTP и loft поверх обычного HTTPS — для macOS, Windows, Android и Linux.**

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
<a href="https://github.com/a3app/loft/releases/download/v1.0.51/loft-macos-1.0.51-arm64.dmg">arm</a>
·
<a href="https://github.com/a3app/loft/releases/download/v1.0.51/loft-macos-1.0.51-amd64.dmg">Intel</a>
&emsp;&emsp;
<img src="docs/brand/platforms/windows.svg" width="24" height="24" align="absmiddle" alt="Windows">
<strong>Windows</strong>
<a href="https://github.com/a3app/loft/releases/download/v1.0.51/loft-windows-1.0.51-amd64-portable.zip">x86-64</a>
·
<a href="https://github.com/a3app/loft/releases/download/v1.0.51/loft-windows-1.0.51-386-portable.zip">x86</a>
·
<a href="https://github.com/a3app/loft/releases/download/v1.0.51/loft-windows-1.0.51-arm64-portable.zip">arm64</a>
</p>
<p align="center">
<img src="docs/brand/platforms/android.svg" width="24" height="24" align="absmiddle" alt="Android">
<strong>Android</strong>
<a href="https://github.com/a3app/loft/releases/download/v1.0.51/loft-android-1.0.51.apk">Android</a>
·
<a href="https://github.com/a3app/loft/releases/download/v1.0.51/loft-androidtv-1.0.51.apk">Google TV</a>
&emsp;&emsp;
<img src="docs/brand/platforms/linux.svg" width="24" height="24" align="absmiddle" alt="Linux">
<strong>Linux</strong>
<a href="https://github.com/a3app/loft/releases/download/v1.0.51/loft-clients-1.0.51-linux-arm64.tar.gz">arm64</a>
·
<a href="https://github.com/a3app/loft/releases/download/v1.0.51/loft-clients-1.0.51-linux-amd64.tar.gz">amd64</a>
</p>

</div>

---

**loft** — оверлей внутри TLS. Приложение подключается по популярным протоколам поверх обычного HTTPS — VLESS, Trojan и SSTP — и по собственному протоколу loft.

loft рассчитан на сети, где обычные VPN-протоколы работают плохо или не работают вовсе: связь нестабильна, наружу открыт только HTTPS, а трафик проходит через прокси, CDN и системы инспекции (DPI). Снаружи рукопожатие выглядит как у браузера, сканер без ключа получает сайт, за которым стоит нода, а подключение переживает обрывы и смену сети.

В протоколе loft потоки мультиплексируются поверх GET, WebSocket, HTTP/2, QUIC или HTTP/3, поэтому сессию пропускают CDN, обратные прокси и TLS-терминаторы.

Протокол **loft/1.0**. Ссылка **`loft://`**. В YAML `kind: loft`.

В этом репозитории лежат открытая спецификация, эталонная нода, веб-панель и клиенты (приложение для macOS, клиент в трее Windows, Android — телефон и TV, CLI для Linux и macOS). Версия ПО `1.0.51`. Свою реализацию можно писать по [docs/protocol_ru.md](docs/protocol_ru.md).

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

Типичные задачи: доступ в сеть лаборатории снаружи, парк серверов, связь двух площадок. Участники предъявляют ClientHello такой же формы, как у браузера. Если промежуточный узел переписывает рукопожатие, сессия не поднимается.

## Скачать

Сборки опубликованы в [последнем релизе](https://github.com/a3app/loft/releases/latest). В имени файла указана версия (`loft-macos-1.0.51-arm64.dmg`).

### Клиенты

| | Apple Silicon / arm64 | Intel / amd64 |
|--|--|--|
| <picture><source media="(prefers-color-scheme: dark)" srcset="docs/brand/platforms/macos-on-dark.svg"><img src="docs/brand/platforms/macos.svg" width="20" height="20" align="absmiddle" alt=""></picture> macOS, приложение | [DMG](https://github.com/a3app/loft/releases/download/v1.0.51/loft-macos-1.0.51-arm64.dmg) | [DMG](https://github.com/a3app/loft/releases/download/v1.0.51/loft-macos-1.0.51-amd64.dmg) |
| <picture><source media="(prefers-color-scheme: dark)" srcset="docs/brand/platforms/macos-on-dark.svg"><img src="docs/brand/platforms/macos.svg" width="20" height="20" align="absmiddle" alt=""></picture> macOS, CLI | [tar.gz](https://github.com/a3app/loft/releases/download/v1.0.51/loft-clients-1.0.51-darwin-arm64.tar.gz) | [tar.gz](https://github.com/a3app/loft/releases/download/v1.0.51/loft-clients-1.0.51-darwin-amd64.tar.gz) |
| <img src="docs/brand/platforms/linux.svg" width="20" height="20" align="absmiddle" alt=""> Linux, CLI | [tar.gz](https://github.com/a3app/loft/releases/download/v1.0.51/loft-clients-1.0.51-linux-arm64.tar.gz) | [tar.gz](https://github.com/a3app/loft/releases/download/v1.0.51/loft-clients-1.0.51-linux-amd64.tar.gz) |
| <img src="docs/brand/platforms/android.svg" width="20" height="20" align="absmiddle" alt=""> Android | [APK телефона](https://github.com/a3app/loft/releases/download/v1.0.51/loft-android-1.0.51.apk) · [APK TV](https://github.com/a3app/loft/releases/download/v1.0.51/loft-androidtv-1.0.51.apk) | те же fat APK |
| <img src="docs/brand/platforms/windows.svg" width="20" height="20" align="absmiddle" alt=""> Windows | [arm64 zip](https://github.com/a3app/loft/releases/download/v1.0.51/loft-windows-1.0.51-arm64-portable.zip) | [x86-64 zip](https://github.com/a3app/loft/releases/download/v1.0.51/loft-windows-1.0.51-amd64-portable.zip) · [x86 zip](https://github.com/a3app/loft/releases/download/v1.0.51/loft-windows-1.0.51-386-portable.zip) |
| <img src="docs/brand/platforms/windows.svg" width="20" height="20" align="absmiddle" alt=""> Установка Windows | — | [x64](https://github.com/a3app/loft/releases/download/v1.0.51/loft-windows-1.0.51-x64-setup.exe) · [x86](https://github.com/a3app/loft/releases/download/v1.0.51/loft-windows-1.0.51-x86-setup.exe) |
| iOS | только исходники ([clients/iOS/](clients/iOS/)); in .dev | в Dist нет |

### Роутеры

| | ARM | x86 / MIPS |
|--|--|--|
| <picture><source media="(prefers-color-scheme: dark)" srcset="docs/brand/platforms/mikrotik-on-dark.svg"><img src="docs/brand/platforms/mikrotik.svg" width="20" height="20" align="absmiddle" alt=""></picture> MikroTik | [arm64 tar](https://github.com/a3app/loft/releases/download/v1.0.51/loft-mikrotik-1.0.51-arm64.tar) · [armv7 tar](https://github.com/a3app/loft/releases/download/v1.0.51/loft-mikrotik-1.0.51-armv7.tar) | [amd64 tar](https://github.com/a3app/loft/releases/download/v1.0.51/loft-mikrotik-1.0.51-amd64.tar) |
| <img src="docs/brand/platforms/keenetic.svg" width="20" height="20" align="absmiddle" alt=""> Keenetic | [aarch64 ipk](https://github.com/a3app/loft/releases/download/v1.0.51/loft-ndms-1.0.51-aarch64.ipk) · [armv7 ipk](https://github.com/a3app/loft/releases/download/v1.0.51/loft-ndms-1.0.51-armv7.ipk) | [mipsel ipk](https://github.com/a3app/loft/releases/download/v1.0.51/loft-ndms-1.0.51-mipsel.ipk) |

### Нода

| | Apple Silicon / arm64 | Intel / amd64 |
|--|--|--|
| <img src="docs/brand/platforms/linux.svg" width="20" height="20" align="absmiddle" alt=""> Linux | [tar.gz](https://github.com/a3app/loft/releases/download/v1.0.51/loft-node-1.0.51-linux-arm64.tar.gz) · [deb](https://github.com/a3app/loft/releases/download/v1.0.51/loft-node_1.0.51_arm64.deb) | [tar.gz](https://github.com/a3app/loft/releases/download/v1.0.51/loft-node-1.0.51-linux-amd64.tar.gz) · [deb](https://github.com/a3app/loft/releases/download/v1.0.51/loft-node_1.0.51_amd64.deb) |

### Панель

| | Apple Silicon / arm64 | Intel / amd64 |
|--|--|--|
| <img src="docs/brand/platforms/linux.svg" width="20" height="20" align="absmiddle" alt=""> Linux | [tar.gz](https://github.com/a3app/loft/releases/download/v1.0.51/loft-panel-1.0.51-linux-arm64.tar.gz) · [deb](https://github.com/a3app/loft/releases/download/v1.0.51/loft-panel_1.0.51_arm64.deb) | [tar.gz](https://github.com/a3app/loft/releases/download/v1.0.51/loft-panel-1.0.51-linux-amd64.tar.gz) · [deb](https://github.com/a3app/loft/releases/download/v1.0.51/loft-panel_1.0.51_amd64.deb) |

## Приложение

Клиент для macOS работает из строки меню. В нём поднимают оверлей, хранят несколько именованных подключений, импортируют ссылку `loft://` или файл `.loft`. SOCKS5 и TUN остаются локальными.

| Статус | Подключения |
|:--:|:--:|
| <img src="docs/img/macos/ru-status.png" alt="Окно статуса loft" width="400"> | <img src="docs/img/macos/ru-connections.png" alt="Список подключений" width="400"> |

На телефоне Android клиент работает как системный VPN (`VpnService`). Поддерживаются именованные подключения, ссылка `loft://` и файл `.loft`; оверлей занимает одну строку VPN. APK с GitHub обновляются сами из Dist; в сборках для Play встроенного обновления нет. На Android TV — интерфейс Leanback и тот же движок.

| Главная | Подключения |
|:--:|:--:|
| <img src="docs/img/android/ru-home.png" alt="Главная loft на Android" width="240"> | <img src="docs/img/android/ru-conns.png" alt="Подключения loft на Android" width="240"> |

<img src="docs/img/android/ru-tv.png" alt="loft на Android TV" width="640">

Клиент для Windows работает в трее на Windows 7 SP1 и новее (x86 и x64) и на Windows 10/11 для ARM. Для запуска без установщика распакуйте архив `-portable.zip` и откройте `loft-portable/loft.exe`. При первом подключении туннеля клиент предложит установить службу. Обновляйте клиент, ядро и службу вместе.

## Панель

Веб-панель одного сервера loft: нода, её сети и участники, IP-адреса и внешние каналы, домены с DNS-записями и сертификатами, почта, пакеты, пользователи панели. Цель — поставить и настроить сервер loft без ручной правки файлов. Спецификация: [server/panel](server/panel/).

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
    Node --> Dest["лаборатория · парк · площадки"]
```

1. Приложения ходят в локальный SOCKS5 или TUN. `Holder` держит этот слушатель, пока фронт меняется.
2. Все потоки идут через один mux. Внутри TLS их можно дополнительно шифровать (ChaCha20-Poly1305, AES-256-GCM или AEGIS-128L); на `get` шифрование включено всегда.
3. Снаружи это обычный HTTPS, поэтому перед нодой может стоять CDN или обратный прокси.
4. При коротком обрыве mux паркуется на `gap_hold_ms` (по умолчанию 8 с). Для возобновления отправляется новый `0x02` с тем же `instance_id`; внутренний TCP при этом не рвётся.

| | |
|--|--|
| [docs/protocol_ru.md](docs/protocol_ru.md) | Спецификация. По ней можно написать свою реализацию. |
| [docs/architecture_ru.md](docs/architecture_ru.md) | Как устроен репозиторий. |
| [docs/code-tour_ru.md](docs/code-tour_ru.md) | Путеводитель по коду: с чего начать читать, путь соединения, словарь. |
| [docs/guide_ru.md](docs/guide_ru.md) | Сборка, настройка, запуск, Debian. |
| [docs/yandex-cdn_ru.md](docs/yandex-cdn_ru.md) | Yandex Cloud CDN: как подключить. |
| [docs/ndms_ru.md](docs/ndms_ru.md) | Клиент KeeneticOS (Entware, OpkgTun). [clients/NDMS/](clients/NDMS/). |
| [docs/mikrotik_ru.md](docs/mikrotik_ru.md) | Клиент RouterOS 7 (контейнер). Каталог: [clients/MikroTik/](clients/MikroTik/). |
| [docs/ios_ru.md](docs/ios_ru.md) | Клиент iOS (Packet Tunnel). Каталог: [clients/iOS/](clients/iOS/). |
| [docs/android_ru.md](docs/android_ru.md) | Клиент Android (VpnService). Каталог: [clients/Android/](clients/Android/). |
| [docs/sailfish_ru.md](docs/sailfish_ru.md) | Клиент Sailfish OS (ConnMan). Каталог: [clients/Sailfish/](clients/Sailfish/). ОС Аврора — пакет OMP. |
| [docs/share_ru.md](docs/share_ru.md) | Ссылка импорта `loft://` и файлы `.loft` (одно или несколько подключений). |
| [docs/codeql_ru.md](docs/codeql_ru.md) | Почему закрыты срабатывания CodeQL на SSTP/Trojan/mask/probe. |

## Репозиторий

```
docs/             спецификация, архитектура, гайд
docs/brand        логотип и иконки
internal/         протокол, mux, crypto, транспорт, оверлей
server/           loft-node (controller или relay)
server/panel      веб-панель loft-panel
clients/go        loft, loft-front, loft-probe, loft-bench
lab/              публичные отладочные стенды (panel-dev)
clients/macOS     приложение в строке меню (запускает loft-front)
clients/NDMS      Entware / OpkgTun (loft-ndms)
clients/MikroTik  контейнер RouterOS 7 (образ + .rsc)
clients/iOS       Packet Tunnel (хост + appex)
clients/Android   VpnService (хост на Java)
clients/Windows   клиент в трее (Win7 SP1+, Win32 + loft-service)
clients/Sailfish  оверлей ConnMan (Silica; Аврора — RPM OMP)
clients/mobile    общий движок на Go (gomobile bind)
```

## Сборка

Go 1.24+. Из корня репозитория:

```bash
make test
make node       # ./loft-node
make client     # dist/clients/go/loft
make macos      # dist/clients/macOS/Loft.app
make macos-dmg  # dist/clients/macOS/loft-macos-<ver>-{arm64,amd64}.dmg
make macos-dmgs # оба DMG, arm и intel (CI)
make android    # dist/clients/Android/loft.app + loft-tv.app + loft-gtv.app + APKs
make ios        # dist/clients/iOS/loft.app (macOS) + iphonesimulator/loft.app
make windows    # dist/clients/Windows/x64 и x86
make dist       # tarball/.deb ноды + архивы CLI
```

Тег `vX.Y.Z` (как в `VERSION`) запускает GitHub Actions: тесты, `make dist`, DMG arm и intel (подпись ad-hoc), Windows portable zip (x86-64 и x86 на Win7 SP1+, arm64 на Windows 10/11 ARM), пакет Entware Keenetic (aarch64, armv7, mipsel), Release и пинг pkg.go.dev. Вручную: Actions → Dist.

```bash
export LOFT_TOKEN='change-me-long-random'
./loft-node -c server/configs/server.yaml -dir /var/lib/loft
./dist/clients/go/loft -c clients/go/configs/client.yaml
ALL_PROXY=socks5://127.0.0.1:1080 curl https://example.com
```

Пакет Debian и установщик: [server/debian/README_ru.md](server/debian/README_ru.md).

## Поддержка

Работа над свободным интернетом не бесплатна. Ваше спонсорство помогает сохранять протокол, ноду и клиенты независимыми.

| | Сеть | Адрес |
|--|--|--|
| Bitcoin | Bitcoin | `bc1q3q8vzxta0yegvwkgth44a0n2ee8d9kjtjs738t` |
| Ethereum | Ethereum | `0xEfBF2e1C8B76B6033ab00199Bdf36671ed0Dba3A` |
| Tether | Ethereum (USDT ERC-20) | `0xEfBF2e1C8B76B6033ab00199Bdf36671ed0Dba3A` |
| TRON | TRON | `TQq2CGEZ7rTE7RqA6rhh2H8j24qdUqd5Jx` |
| Tether | TRON (USDT TRC20) | `TQq2CGEZ7rTE7RqA6rhh2H8j24qdUqd5Jx` |
| Litecoin | Litecoin | `ltc1qq93zr9pjst9fy732qjuy0pltze4x4llcv30w79` |
| Zcash | Zcash (прозрачный) | `t1RCtApkwLxjuG2dmR7SdnHSVR1Xrx2c6Bk` |

ETH и USDT ERC-20 — один адрес Ethereum. TRX и USDT TRC20 — один адрес TRON. USDT отправляйте в сети, указанной в той же строке. Подробности: [SUPPORT_ru.md](SUPPORT_ru.md).

## Лицензия

[Apache License 2.0](LICENSE). Сторонние реализации протокола loft/1.0 допускаются по спецификации [docs/protocol_ru.md](docs/protocol_ru.md).

macOS, iOS, App Store, Android, Google TV, Windows, Linux, MikroTik, Keenetic и Sailfish — товарные знаки их владельцев. Linux® — зарегистрированный товарный знак Линуса Торвальдса в США и других странах. loft с ними не связан.
