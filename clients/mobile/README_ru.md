# loft · ядро мобильных клиентов

[English](README.md) · **Русский** · [中文](README_zh.md)

Пакет реализует общее ядро на Go для **iOS Packet Tunnel** и **Android VpnService**. Сборки для телефонов и телевизоров Android используют один и тот же AAR. Поддержка tvOS для Apple TV предусмотрена на шестом этапе плана разработки iOS. Пакет использует протокол 1.0, работает без графического интерфейса и не требует отдельного процесса `loft-front`.

Каталог iOS: [../iOS/](../iOS/). Каталог Android: [../Android/](../Android/). Ссылки для импорта: [docs/share_ru.md](../../docs/share_ru.md).

## Исходящие подключения

Один процесс обслуживает одно системное VPN-подключение. Поле `outbounds[].type` в YAML определяет способ передачи данных.

| type | Протокол | Внутренний IP | Пакеты |
|------|--------|---------------|--------|
| `get` `ws` `h2` `quic` `h3` | loft mux | адрес оверлейной сети из Status | gVisor → `Holder.Open` |
| `l3` | loft IP | адрес оверлейной сети из Status | IP поверх H2 CONNECT |
| `sstp` | TLS + PPP (`internal/sstp`) | IPCP | Передача IP-пакетов в `sstp.Session` |
| `vless` | VLESS TCP+TLS / REALITY / XHTTP (`internal/vless`) | назначается сетевым стеком | gVisor → подключение VLESS |
| `trojan` | Trojan TCP+TLS / REALITY / XHTTP (`internal/trojan`) | назначается сетевым стеком | gVisor → подключение Trojan |

Для IKEv2 используется системный клиент. Поддержка WireGuard в пакет не входит.

## API

```
NewEngine() *Engine
Start(yaml string) error
Stop()
InjectPacket([]byte) error  // IP от OS
PullPacket() []byte         // IP в OS; nil если пусто
SetSink(PacketSink)         // вместо PullPacket
NotifyPathChange()          // Wi-Fi ↔ LTE от OS
Snapshot() *Snapshot        // также Status(); IP/IP6, Prefix/Prefix6, Routes, FrontIPs
ParseShare(s) (yaml, error) // loft://, sstp://, vless://, trojan://, YAML, .loft, .vpn
ParseShareAll(s) (yaml, error) // то же, каждое подключение через ---
```

В режиме полного туннеля `WatchPath` определил бы оверлейную сеть как исходящую. Поэтому об изменениях сети сообщает адаптер ОС через `NotifyPathChange`. Клиент GET обновляет пул соединений HTTP/2 и сохраняет идентификатор сеанса. Другие самостоятельные транспорты loft переходят в Park и возобновляют сеанс с новым сообщением `0x02` и прежним `instance_id`. Дополнительные транспорты присоединяются к сеансу GET через `0x04` по путям из Status. SSTP, VLESS и Trojan подключаются заново. Если IPCP назначает новый IP-адрес, адаптер повторно применяет настройки туннеля. Как и в loft-front, по умолчанию одновременно выполняется до 8 запросов GET (`inflight`).

В `Snapshot.FrontIPs` через запятую перечислены адреса пограничного сервера и всех серверов исходящих подключений, включая SSTP, VLESS и Trojan. Явно заданные IP-адреса попадают в список напрямую. Для доменных имён берутся только IPv4-адреса. Адаптер исключает эти адреса из маршрутов туннеля, чтобы избежать петель маршрутизации.

## Привязки для Swift и Java

```bash
make ios        # build/Mobile.xcframework   (Xcode, iOS 15)
make android    # build/engine.aar           (NDK, API 24, страницы 16 КиБ)
make ios HIAE=1     # то же, с внутренним шифром HiAE (`-tags hiae`)
```

Из корня репозитория: `make mobile-ios` / `make mobile-android`.

Swift `PacketTunnelProvider` и Java `VpnService` передают пакеты и применяют маршруты и настройки DNS из `Snapshot()`. Android вызывает `SetProtector` (`VpnService.protect`). iOS исключает IP-адреса транспортных узлов в `NEPacketTunnelNetworkSettings`.

## Минимальные версии ОС

| | Ядро (этот пакет) | GUI | Загрузка в магазин |
|--|--|--|--|
| iOS | **15+** | **16+** | Xcode 26, iOS 26 SDK |
| Android | **API 24** (7.0) | **API 26** (8.0) | `targetSdk` **36** (Android 16) |

Приложение задаёт `minSdk` и `targetSdk` отдельно. Режим постоянного VPN доступен с API 24, каналы уведомлений для службы `VpnService` на переднем плане — с API 26. С 31 августа 2026 года [Google Play](https://support.google.com/googleplay/android-developer/answer/11926878?hl=ru) требует, чтобы новые приложения для телефонов и планшетов указывали в `targetSdk` уровень API 36 или выше. При целевом уровне API 35 и выше нативные библиотеки `.so` для arm64 должны поддерживать [страницы памяти размером 16 КиБ](https://developer.android.com/guide/practices/page-sizes).

Исходники: `engine.go` (сеанс), `packets.go` (IP-очередь), `share.go` (QR / вставка), `yaml.go`, `split.go` (исключение адресов из маршрутов туннеля). На основе этого пакета создаются привязки для Swift и Java. Графический интерфейс собирается отдельно.
