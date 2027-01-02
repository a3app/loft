# Подключаемый модуль loft для ConnMan

[English](README.md) · **Русский** · [中文](README_zh.md)

Здесь описаны взаимодействие модуля loft с ConnMan и пути установки его компонентов.

За интерфейс TUN отвечает `connman-vpnd`. Модуль регистрирует тип подключения **loft**, запускает `loft-connman` и через сценарий уведомлений передаёт ConnMan IP-адрес в оверлейной сети, настройки DNS и MTU. Процесс `loft-front` подключается к указанному интерфейсу TUN (`-tun NAME -tun-noexec`). Адреса и маршруты он не настраивает.

## Компоненты

| Файл | Назначение | Путь установки |
|------|------|---------|
| `loft-plugin.c` | Драйвер VPN для ConnMan. Тип подключения — `loft`. | `%{_libdir}/connman/plugins-vpn/loft.so` |
| `loft-connman.c` | Клиент VPN. Запускает loft-front и передаёт поля STATUS сценарию через переменные окружения. | `%{_libexecdir}/harbour-loft/loft-connman` (в Авроре — `app.loft.aurora`) |
| `loft-script.c` | Уведомление D-Bus с сигнатурой `ss a{ss}` по образцу OpenVPN. | `%{_libdir}/connman/scripts/loft-script` |
| `loft.conf` | Пользователь и группа в секции `[VPNBinary]`. | `/etc/connman/vpn-plugin/loft.conf` |
| `../settings/*.qml` | Тип подключения **Loft** в разделе сетевых настроек. | `%{_datadir}/sailfish-vpn/loft/` |

Плагин передаёт вспомогательному процессу `Host`, `Loft.Token`, `Loft.URL`, `Loft.Type`, `Loft.Path`, `Loft.CDN`, `Loft.User` и `Loft.SNI`. Процесс принимает `Loft.Config` в параметре `--config`, но не читает файл.

Чтобы избежать петли маршрутизации, ConnMan использует значение `Host` или `--host` как `trusted_ip`. Перед сменой маршрута по умолчанию ConnMan добавляет прямой маршрут к этому адресу в обход туннеля.

Приложение с графическим интерфейсом не открывает `/dev/net/tun` напрямую. Для сборки `.so` нужен SDK Sailfish или Авроры с пакетом `connman-devel`. В macOS сборка Dist этот модуль не собирает.

См. [план разработки](../PLAN.md) и [описание интеграции](../../../docs/sailfish_ru.md).
