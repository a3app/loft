# Ссылки и файлы для импорта

[English](share.md) · **Русский** · [中文](share_zh.md)

Клиент обрабатывает ссылки для импорта локально. При импорте он не устанавливает сеанс и не передаёт URL узлу. Формат ссылки не влияет на версию протокола loft/1.0.

Ссылка `loft://` описывает одно подключение. Параметры запроса `get`, `ws`, `h2`, `h3` и `quic` задают доступные транспорты. Если этих параметров нет, клиент определяет единственный транспорт по полю `type` и пути в URI. В одном файле YAML с расширением `.loft` можно хранить несколько подключений разных типов (`loft`, `sstp`, `vless` и `trojan`). Формат файла описан в [§8](#8-файл-loft).

Протокол: [protocol_ru.md](protocol_ru.md). UX iOS: [clients/iOS/design/DESIGN_ru.md](../clients/iOS/design/DESIGN_ru.md). UX Android: [clients/Android/design/DESIGN_ru.md](../clients/Android/design/DESIGN_ru.md). UX macOS: [clients/macOS/design/DESIGN_ru.md](../clients/macOS/design/DESIGN_ru.md). UX Sailfish: [clients/Sailfish/design/DESIGN_ru.md](../clients/Sailfish/design/DESIGN_ru.md).

---

## 1. Определение формата

При импорте из QR-кода, буфера обмена, изображения или файла клиент проверяет данные в следующем порядке.

1. Удаляет пробельные символы в начале и конце строки и метку порядка байтов (BOM) в начале текста UTF-8.
2. Ссылку `loft://routes/` клиент импортирует как профиль маршрутов через раздел «Списки» ([§9](#9-профили-маршрутов)).
3. `loft://` → [§2](#2-loft).
4. `vless://` → ссылка VLESS ([§5](#5-vless)).
5. `trojan://` → ссылка Trojan ([§6](#6-trojan)).
6. `sstp://` → ссылка SSTP ([§7](#7-sstp)).
7. YAML с `token:` / `password:` / `outbounds:` / `connections:` → импорт как `.loft` ([§8](#8-файл-loft)). YAML `kind: routes` — [§9](#9-профили-маршрутов), не подключение.
8. Если формат не распознан, отклоняет импорт.

Эти правила действуют для QR-кодов, отсканированных камерой, изображений из «Фото» и «Файлов», файлов `.txt`, `.loft` и YAML, а также для текста из буфера обмена.

Запишите URI или YAML в QR-код в кодировке UTF-8. Достаточно уровня коррекции ошибок **M**. Обычная ссылка `loft://` помещается в QR-код версии 10. Если несколько профилей не помещаются в один код, передайте их файлом.

---

## 2. loft://

Формат адреса loft

```
loft://<token>@<host>[:port][/path][?query][#name]
```

Клиенты создают и распознают ссылки со схемой `loft://`.

Для `token` и `name` используйте процентное кодирование по RFC 3986. Формат `application/x-www-form-urlencoded` не подходит для фрагмента URI. Порт по умолчанию — 443. IPv6-адрес указывайте в квадратных скобках.

Схема URI задаёт тип подключения (`loft`). Имя хоста и порт входят в компонент authority (например, `example.com:443`). Пути для каждого транспорта задаются параметрами запроса. Для выбора транспорта в старом формате служит параметр `type`. В списке такое подключение может выглядеть как `loft · get · cdn.example.com`.

| Компонент URI | Поле в `client.yaml` |
|-------|----------------------|
| схема `loft` | `kind: loft` |
| `token` (userinfo) | `token` (`lt_…`) |
| `host`[:`port`] | Адрес узла. Для GET можно дополнительно указать CDN в `edge`. |
| `/path` | В старом формате задаёт путь транспорта (`path`). Игнорируется, если есть `get=` / `ws=` / `h2=` |
| `#name` | Имя подключения. Если оно не указано, используется `host` |

### Параметры запроса

| Ключ | Значения | По умолчанию | YAML |
|------|----------|--------------|------|
| `get` | HTTP-путь | `/static/v3/build`, если значение пустое | транспорт GET |
| `ws` | HTTP-путь | `/api/v1/sync`, если значение пустое | транспорт WebSocket |
| `h2` | HTTP-путь | `/api/v1/tunnel`, если значение пустое | транспорт HTTP/2 |
| `h3` | HTTP-путь | `/api/v1/tunnel`, если значение пустое | транспорт HTTP/3 |
| `quic` | флаг без значения | — | транспорт QUIC (без пути) |
| `type` | `get` `ws` `h2` `quic` `h3` `l3` | `get` | один транспорт при отсутствии параметров `get`/`ws`/`h2`/`h3`/`quic` |
| `cdn` | имя профиля (`yandex`, …) | нет | поле `cdn` транспорта |
| `edge` | URL с HTTP или HTTPS либо имя хоста (по умолчанию HTTPS) | не задан | `edge` клиента, только GET |
| `fp` | отпечаток TLS (`chrome`, …) | `chrome` | поле `fingerprint` транспорта |
| `scheme` | `https` `http` `wss` `ws` | по транспорту | схема `url` |
| `pbk` | открытый ключ X25519 узла, base64url или hex, 32 байта | нет | поле `mask_pub` транспорта |

Каждый параметр (`get`, `ws`, `h2`, `h3` или `quic`) включает соответствующий транспорт. Пустое значение `get=` задаёт путь GET по умолчанию. Если указано несколько параметров, клиент автоматически выбирает транспорт для этого подключения (`select: auto`). После получения Status приоритет имеет список транспортов узла.

`scheme` по умолчанию: для `ws` — `wss`, для остальных — `https`.

Для WebSocket включите путь в `url`. Для GET, H2 и H3 укажите адрес сервера в `url`, а путь отдельно в `path`. QUIC игнорирует путь. При импорте HTTPS и WSS порт 443 опускается.

Параметр `edge` задаёт приоритетный адрес для GET. Исходный адрес узла остаётся запасным. Если в URL нет пути или он равен `/`, клиент берёт путь GET из исходного подключения. Адреса других транспортов сохраняются. Если среди исходящих подключений нет GET, `edge` не используется.

Параметр `cdn` задаёт имя профиля в старом формате. Отдельная настройка узла `edge: plain|tight` определяет профиль GET, который узел передаёт в Status. Клиенты, не поддерживающие `edge`, игнорируют параметр и подключаются к `host`.

Не добавляйте в URI параметры `insecure_skip_verify`, `header_budget` и `inflight`. Клиент использует значения по умолчанию. Не передавайте ключ участника в параметрах запроса.

Для совместимости с будущими версиями клиент должен игнорировать неизвестные параметры запроса. Неизвестное значение `type` считается ошибкой.

### Примеры

Одно подключение, несколько транспортов:

```
loft://lt_REPLACE_WITH_MEMBER_KEY@example.com:443/?get=/static/v3/build&ws=/api/v1/sync&h2=/api/v1/tunnel&quic&fp=chrome#bob
```

Для GET сначала использовать CDN, а при сбое подключаться к узлу напрямую.

```
loft://lt_REPLACE_WITH_MEMBER_KEY@loft.example.com:444/?get=/static/v3/build&ws=/api/v1/sync&h2=/api/v1/tunnel&quic&edge=https://cdn.example.com#Home
```

Сначала клиент пробует `https://cdn.example.com` с путём `/static/v3/build`. Запасной адрес GET — `https://loft.example.com:444`. Транспорты `ws`, `h2` и `quic` всегда используют `loft.example.com:444`.

GET через CDN (старая форма, по-прежнему принимается):

```
loft://lt_REPLACE_WITH_MEMBER_KEY@cdn.example.com/static/v3/build?type=get&cdn=yandex&fp=chrome#Home
```

превращается в:

```yaml
name: Home
kind: loft
token: "lt_REPLACE_WITH_MEMBER_KEY"
select: auto
outbounds:
  - name: Home
    type: get
    cdn: yandex
    url: https://cdn.example.com
    path: /static/v3/build
    fingerprint: chrome
```

WebSocket:

```
loft://lt_REPLACE_WITH_MEMBER_KEY@app.example.com/api/v1/sync?type=ws&fp=chrome#Office
```

→ `url: wss://app.example.com/api/v1/sync`.

QUIC без пути:

```
loft://lt_REPLACE_WITH_MEMBER_KEY@app.example.com:443?type=quic#Fast
```

→ `url: https://app.example.com:443`.

### Экспорт

Команда «Поделиться» создаёт ссылку `loft://` для выбранного подключения. Каждому транспорту loft соответствует отдельный параметр запроса. Чтобы передать несколько подключений, в том числе разных типов, экспортируйте их в файл `.loft` ([§8](#8-файл-loft)). Ссылка содержит ключ участника. Показывайте её только на устройстве и не записывайте в журнал.

iOS регистрирует схему URL `loft`, Android — такой же intent-фильтр, Sailfish (и Аврора) — `x-scheme-handler/loft`. При нажатии на ссылку `loft://…` в «Сообщениях» откроется приложение и предложит импортировать подключение.

---

## 3. Камера и файл

| Источник | API |
|----------|-----|
| Сканирование QR-кода камерой (iOS) | `AVCaptureMetadataOutput`, тип QR. `NSCameraUsageDescription`. |
| Фото | Клиент распознаёт QR-код на изображении, выбранном через `PHPicker` в iOS, Photo Picker в Android или диалог открытия файла в macOS. |
| Файл | На изображениях клиент распознаёт QR-коды. Содержимое остальных файлов (`public.plain-text`, YAML, `.loft`, `.vpn`) он проверяет по правилам из §1. |

Перед сохранением клиент показывает **имя**, **тип подключения**, **транспорт** и **хост**. Ключ скрыт. Клиент сохраняет учётные данные в Связке ключей (Keychain), а конфигурацию YAML — в App Group. Чтобы начать сеанс, нажмите кнопку подключения.

---

## 4. Как работает импорт

Ссылки дополняют формат `.loft`. Для импорта не нужны дополнительные флаги Hello и Status или команды mux. Клиент читает ссылку один раз и не запрашивает по ней обновления подписки.

---

## 5. VLESS

Используется стандартный формат ссылок VLESS. Тип подключения — `vless`. Транспорт задают VLESS-параметры `type` / `security`. Поддерживаются TCP+TLS, REALITY, Vision (`xtls-rprx-vision`), XHTTP. Подпись в списке: `vless · reality · host.example.com`.

```
vless://<uuid>@<host>[:port]?security=…&sni=…&type=…&flow=…&pbk=…&sid=…&fp=…#Name
```

Ссылки разбираются по правилам `internal/vless` (`ParseURL`): `security` `tls` / `xtls` / `reality`, `type` (`tcp`, `xhttp`), `flow` с `vision`; `pbk` / `sid` включают Reality. Порт по умолчанию 443.

Редактор показывает одну и ту же строку импорта в двух видах, как v2rayN / NekoBox / Hiddify / 3x-ui:

- **Ссылка** — одна строка `vless://` (вставка из панели или Telegram).
- **Вручную** — адрес, порт, UUID, TLS/REALITY, TCP/XHTTP, затем поля режима (SNI, отпечаток, `pbk` / `sid`, Vision, путь/Host для XHTTP).

В ручном режиме редактор формирует ссылку `vless://`. Вставленная ссылка с транспортом, которого нет в этой сборке (`ws`, `grpc`, `kcp`), сохраняется без изменений до перехода в режим «Вручную».

На iOS и Android VLESS использует ту же системную конфигурацию VPN, что и loft. Общий модуль запускает клиент VLESS в `clients/mobile/engine.go`.

---

## 6. Trojan

Используется стандартный формат ссылок Trojan (trojan-gfw и Xray). Тип подключения — `trojan`. Пароль передаётся в userinfo URI. Поддерживаются TCP+TLS, REALITY, XHTTP stream-one, UDP ASSOCIATE. WS / gRPC / kcp не поддерживаются. Подпись в списке: `trojan · reality · host.example.com`.

```
trojan://<password>@<host>[:port]?security=…&sni=…&type=…&pbk=…&sid=…&fp=…#Name
```

Клиент на Go (`internal/trojan.ParseURL`) по умолчанию использует TLS и порт 443. Допустимы `security=tls`, `security=xtls` (синоним TLS) и `security=reality`. Параметры `pbk` или `sid` включают REALITY. Клиент отклоняет `http://`, `security=none`, пустые и неизвестные значения `security`, а также ссылки с повторяющимся параметром `security`. Поддерживаются транспорты `type=tcp` и `type=xhttp`. Параметр `allowInsecure=1` отключает проверку сертификата, но шифрование остаётся обязательным. Vision доступен только в VLESS.

В iOS и Android Trojan использует ту же системную конфигурацию VPN, что и loft. Реализация находится в `internal/trojan`.

---

## 7. SSTP

SSTP использует ту же системную конфигурацию VPN, что и loft. Тип подключения — `sstp`. Транспорт — TLS + PPP. Подпись в списке: `sstp · tls · vpn.example.com`. Код: `internal/sstp`. Поддержка SSTP не зависит от набора возможностей loft/1.0.

```
sstp://<user>:<password>@<host>[:port][/path]?sni=…&pap=1#Name
```

Порт по умолчанию **443**. Путь по умолчанию пустой (клиент использует стандартный URI SSTP Connect). `user` и `password` кодируются процентным кодированием. Параметр запроса `sni` задаёт TLS ServerName; `pap=1` разрешает PAP/CHAP-MD5 (по умолчанию только MSCHAPv2).

YAML (как при экспорте в macOS):

```yaml
name: Office
kind: sstp
username: alice
password: "secret"
outbounds:
  - name: Office
    type: sstp
    url: https://vpn.example.com
```

Клиент также импортирует SSTP из файла `.vpn` в формате JSON с полями host, user и password. При смене сети клиент подключается заново. По IPCP ему может быть назначен новый IP-адрес.

---

## 8. Файл `.loft`

Приложения для iOS, Android, macOS и Sailfish используют один формат YAML. **Храните файл в защищённом месте. В нём есть данные для подключения.**

Клиент поддерживает два варианта структуры файла.

### Одно подключение

Структура файла соответствует `client.yaml` с дополнительным полем `kind`. Если `kind` не указан, клиент определяет тип подключения по `outbounds[].type` (`get`/`ws`/`h2`/`quic`/`h3`/`l3` → `loft`, `sstp` → `sstp`, `vless` → `vless`, `trojan` → `trojan`).

```yaml
name: Home
kind: loft
token: "lt_REPLACE_WITH_MEMBER_KEY"
select: auto
outbounds:
  - name: cdn
    type: get
    url: https://cdn.example.com
    path: /static/v3/build
```

### Несколько подключений

На верхнем уровне — список `connections:`. Каждый элемент — одно подключение любого типа. Один файл **может** смешивать loft, SSTP, VLESS и Trojan.

```yaml
connections:
  - name: Home
    kind: loft
    token: "lt_REPLACE_WITH_MEMBER_KEY"
    select: auto
    outbounds:
      - name: cdn
        type: get
        url: https://cdn.example.com
        path: /static/v3/build
  - name: Office
    kind: sstp
    username: alice
    password: "secret"
    outbounds:
      - name: Office
        type: sstp
        url: https://vpn.example.com
  - name: Travel
    kind: vless
    outbounds:
      - name: Travel
        type: vless
        url: vless://11111111-2222-4333-8444-555555555555@de1.example.com:443?security=tls&sni=de1.example.com
  - name: Edge
    kind: trojan
    password: secret
    outbounds:
      - name: Edge
        type: trojan
        url: trojan://secret@de1.example.com:443?security=tls&sni=de1.example.com
```

Документ **не должен** содержать одновременно `token:` / `outbounds:` верхнего уровня и непустой `connections:`.

Клиент сохраняет каждое подключение из списка в отдельном профиле. На телефоне одновременно может работать только один туннель. В macOS можно поддерживать несколько сеансов.

### Экспорт

| Что выбрано | Файл |
|-------------|------|
| Одно подключение, один транспорт | QR / вставка `loft://` (или `sstp://` / `vless://` / `trojan://`) |
| Одно подключение, несколько транспортов | `Name.loft` (один документ) |
| Выбранное подключение | `Name.loft` (один документ) |
| Несколько / все подключения | `Family.loft` (`connections:`) |

Чтобы экспортировать подключение в iOS или Android, нажмите кнопку рядом с индикатором состояния или удерживайте строку подключения в списке. В macOS выберите команду экспорта в контекстном меню строки. Из настроек можно экспортировать все подключения.

Для каждого подключения интерфейс показывает **тип · транспорт · хост**.

---

## 9. Профили маршрутов

Клиент сохраняет подписанные списки адресов (§10.3) в формате JSON для SplitStore (`src=op`). Такой документ содержит **профиль маршрутов**. При импорте подключений клиент **должен** его отклонить. Иначе ссылка `loft://routes` с пустым токеном могла бы создать подключение с именем `routes`.

```
loft://routes/<base64url(SplitJSON)>
```

`ParseRoutes` принимает и сам объект SplitJSON, и YAML:

```yaml
kind: routes
name: RU напрямую
dns: 77.88.8.8
src: op
zones:
  - id: local
    name: Local
    builtin: true
services:
  - id: ru
    name: Russia
    zone: local
    src: op
    cidrs: ["5.255.255.0/24"]
    domains: ["yandex.ru"]
```

В другом варианте YAML укажите `kind: routes` и поместите те же данные в кодировке base64url в поле `profile:`. В разделе «Списки» команда **+ Импорт профиля** добавляет профиль в каталог, сохраняя активным текущий профиль. Полученный во время сеанса профиль оператора (`lists_inline`) заменяет запись `op`. Эта запись доступна только для чтения.
