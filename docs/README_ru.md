---
title: loft
lang: ru
description: Протокол loft/1.0, эталонная реализация и развёртывание частных сетей поверх TLS.
image: https://a3app.github.io/loft/brand/png/github-social-preview.png
---

# loft

[English](index.md) · **Русский** · [中文](README_zh.md)

loft — частная оверлейная сеть поверх TLS 1.3. С её помощью можно удалённо подключаться к лабораторной сети, управлять серверами и связывать сети разных площадок. Для передачи потоков loft использует GET, WebSocket, HTTP/2, QUIC или HTTP/3 и поддерживает восстановление сеанса после кратковременных сбоев связи и потери пакетов.

Текущая версия протокола — **loft/1.0**. Настройки подключения можно передать в ссылке **`loft://`**.

На этом сайте опубликована спецификация протокола. Исходный код узла и клиентов доступен в [репозитории](https://github.com/a3app/loft) по лицензии Apache License 2.0. Версия программы указана в файле `VERSION` в корне репозитория.

## Как это устроено

```mermaid
flowchart LR
    subgraph Client["клиент loft"]
        App["SSH · браузер · curl"] --> In["SOCKS5 / TUN"]
        In --> Mux["mux Open / Data / Close / Dgram"]
        Mux --> Seal["ChaCha20-Poly1305"]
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

## Документация

| Документ | Содержание |
|--|--|
| [protocol_ru.md](protocol_ru.md) | Спецификация протокола для разработчиков клиентов и серверов. |
| [architecture_ru.md](architecture_ru.md) | Структура репозитория и назначение компонентов. |
| [code-tour_ru.md](code-tour_ru.md) | Путь соединения от приложения до сервера, ссылки на код и словарь терминов. |
| [guide_ru.md](guide_ru.md) | Сборка, настройка, запуск и установка в Debian. |
| [panel-api.yaml](panel-api.yaml) | HTTP API панели loft-panel (`/api/`, OpenAPI 3.1). Для авторизации используется токен Bearer с префиксом `lpt_`. |
| [panel-names_ru.md](panel-names_ru.md) | Получение бесплатного поддомена, продление аренды и развёртывание реестра. |
| [yandex-cdn_ru.md](yandex-cdn_ru.md) | Yandex Cloud CDN: пошаговая настройка. |
| [ndms_ru.md](ndms_ru.md) | KeeneticOS: OpkgTun, приоритеты, вход в панель. |
| [mikrotik_ru.md](mikrotik_ru.md) | RouterOS 7: контейнер, SOCKS, маршрутизация по правилам. |
| [ios_ru.md](ios_ru.md) | iOS: Packet Tunnel, Personal VPN. |
| [android_ru.md](android_ru.md) | Android: VpnService. |
| [sailfish_ru.md](sailfish_ru.md) | Sailfish OS: оверлейная сеть под управлением ConnMan, loft-front. ОС Аврора — пакет OMP. |
| [share_ru.md](share_ru.md) | Импорт подключений по ссылке `loft://`, из файла `.loft` или по QR-коду. В файле может быть несколько подключений. |
| [aurora_ru.md](aurora_ru.md) | Сборка пакета клиента Sailfish OS для ОС «Аврора». |
| [codeql_ru.md](codeql_ru.md) | Почему разработчики закрыли предупреждения CodeQL для SSTP, Trojan, mask и probe. |

| Ещё | |
|--|--|
| [../README_ru.md](../README_ru.md) | Обзор |
| [../server/README_ru.md](../server/README_ru.md) | loft-node |
| [../server/debian/README_ru.md](../server/debian/README_ru.md) | Установщик и `.deb` |
| [../clients/README_ru.md](../clients/README_ru.md) | Клиент командной строки, Windows, macOS, Keenetic, MikroTik, iOS, Android и Sailfish OS |
| [brand/README_ru.md](brand/README_ru.md) | Фирменный стиль |

[Скачать](https://github.com/a3app/loft/releases/latest) · [Исходный код](https://github.com/a3app/loft)
