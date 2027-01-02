# loft на Sailfish OS

[English](sailfish.md) · **Русский** · [中文](sailfish_zh.md)

Интеграция loft с ConnMan в Sailfish OS. Каталог: [clients/Sailfish/](../clients/Sailfish/). План: [clients/Sailfish/PLAN.md](../clients/Sailfish/PLAN.md). Макет: [clients/Sailfish/design/index.html](../clients/Sailfish/design/index.html). Протокол: [protocol_ru.md](protocol_ru.md). Ссылки для импорта: [share_ru.md](share_ru.md).

Для ОС Аврора предусмотрена сборка пакета OMP: [aurora_ru.md](aurora_ru.md), [`clients/Sailfish/aurora/`](../clients/Sailfish/aurora/).

В репозитории есть приложение на QML и плагин ConnMan. Процесс Dist не собирает графический клиент.

---

## 1. Компоненты клиента

Sailfish OS управляет интерфейсом TUN через ConnMan. Одновременно может работать одно VPN-подключение. Приложение на QML сохраняет настройки в YAML и запрашивает подключение у ConnMan. За сетевой обмен отвечает `loft-front`.

```
приложения
  → интерфейс TUN под управлением connman-vpnd
      → плагин ConnMan loft  (harbour-loft или app.loft.aurora)
          → loft-front
              → loft  (get|ws|h2|quic|h3|l3)
              → SSTP  TLS + PPP, IP из IPCP
              → VLESS / Trojan
                  → IP-адрес сервера вне TUN
```

Приложение на QML сохраняет введённые данные в `client.yaml` и запрашивает подключение через D-Bus (`net.connman.vpn`). Оно поддерживает loft, SSTP, VLESS и Trojan. OpenVPN настраивается в системных параметрах VPN.

Вспомогательный процесс `loft-connman` выполняет команду `loft-front -tun NAME -tun-noexec` через exec. ConnMan применяет IP-адрес, параметры DNS и маршруты, полученные от сценария notify.

Sailfish OS работает на базе GNU/Linux и использует ту же программу `loft-front`, что и клиент для macOS. Библиотека `clients/mobile` здесь не требуется.

## 2. TUN

После установления сеанса плагин передаёт ConnMan параметры из сообщения Status для loft или результаты согласования IPCP для SSTP.

| Status | ConnMan |
|--------|---------|
| `ip` | Адрес IPv4 с фиксированной маской `255.255.255.0` |
| `gateway` | Адрес удалённой стороны (`ifconfig_remote`) |
| `mtu` | `tun_mtu` (по умолчанию 1280) |
| `dns` | серверы имён |
| `trusted_ip` | Адрес сервера из `--host` или URL подключения |

Плагин передаёт ConnMan адрес сервера, чтобы транспортное соединение шло вне TUN. Сценарий уведомления передаёт настройки IPv4 и DNS. Он не настраивает IPv6 и не преобразует зоны приложения в маршруты ConnMan.

Системными маршрутами управляет ConnMan. При переходе на SOCKS5 через прокси идёт трафик только тех приложений, в которых он настроен.

## 3. Смена сети

При смене сети `loft-front` заново открывает сокеты GET с тем же идентификатором сеанса. Остальные самостоятельные mux-транспорты могут возобновить сеанс через `0x02` с прежним `instance_id`. SSTP заново подключается и согласует параметры PPP.

На macOS и в клиенте командной строки смена сети обрабатывается так же. Расширять протокол для этого не нужно.

## 4. Идентификаторы

| | Sailfish | Аврора |
|--|----------|--------|
| Приложение | `harbour-loft` | `app.loft.aurora` |
| Вспомогательный процесс | `loft-front` в RPM | тот же |
| VPN-клиент | `loft-connman` (задача ConnMan) | тот же |
| Тип ConnMan | `loft` | `loft` |
| Имя VPN-подключения | **Loft** | **Loft** |
| Схема URL | `loft` | `loft` |
| SDK | Sailfish SDK (`sfdk`) | Аврора SDK (`mb2`) |
| CMake | `-DLOFT_OS=sailfish` | `-DLOFT_OS=aurora` |

Программа `loft-front` собирается для **linux/arm64**. Интерфейс разработан на Qt 5 и QML с компонентами Silica. Если статически скомпонованный файл несовместим с glibc, пересоберите его в Build Engine целевой ОС.

## 5. Состав пакета и работа без плагина

Если установить подключение через ConnMan не удалось, приложение пробует запустить `loft-front` с прокси SOCKS5 на `127.0.0.1:1080`.

`loft-priv` из macOS в RPM не входит. TUN создаёт ConnMan.
