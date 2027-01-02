# loft · RouterOS

[English](README.md) · **Русский** · [中文](README_zh.md)

Клиент для MikroTik **RouterOS 7** распространяется как образ контейнера. В `/container` запускается тот же файл `loft`, что и в Linux. Пакет MikroTik `.npk` не требуется.

Протокол: [docs/protocol_ru.md](../../docs/protocol_ru.md). Как устроено: [docs/mikrotik_ru.md](../../docs/mikrotik_ru.md). UX: [design/DESIGN_ru.md](design/DESIGN_ru.md). Макет: [design/index.html](design/index.html).

## Возможности клиента

| | |
|--|--|
| SOCKS5 `172.31.20.2:1080` | Когда контейнер переходит в состояние `running` и в журнале появляется запись `socks5`, прокси доступен независимо от состояния TUN. Пароль не требуется. Чтобы отключить прокси, задайте `listen.socks5: off` или откройте локальную веб-панель. Там же можно изменить порт. |
| Страница `http://172.31.20.2:8090/` | Статус, ключ, URL узла, **исходящий интерфейс RouterOS** (`ether1`, `lte1`, …). Сохраняет YAML и `uplink.rsc`. |
| Шлюз для LAN | Когда в журнале появится `tun up`, выполните `policy.rsc`. Для трафика с указанных в списке адресов локальной сети будет использоваться таблица маршрутизации `loft`. |
| Транспорты | Клиент привязывает соединения GET, WS, H2, QUIC и H3 к `veth-loft` (`loft -if 172.31.20.1`), чтобы трафик самого туннеля не попадал обратно в оверлейную сеть. |

RouterOS направляет пакеты по правилам mangle, таблицам маршрутизации и спискам адресов. Клиент loft отвечает за передачу данных по туннелю.

## Совместимость

| | |
|--|--|
| Работает | arm, arm64, x86 / CHR — RB5009, hAP ax²/ax³, CCR2004+, CHR |
| Не работает | mipsbe / mmips / smips — hEX, hAP lite и большинство бюджетных моделей |

Нужны RouterOS 7.12 или новее, дополнительный пакет `container` и диск. Включите `device-mode container=yes` и один раз подтвердите изменение кнопкой Reset. Проверьте имя диска командой `/disk/print`. Обычно это `disk1`.

## Структура проекта

```
clients/MikroTik/
  README.md          этот файл
  design/            описание интерфейса и интерактивный макет
  pack/              Dockerfile, client.yaml, *.rsc
  Makefile           linux loft + docker save
```

## Установка

Скачайте из раздела Releases на GitHub образ `loft-mikrotik-<ver>-<arch>.tar` для своего устройства. Для CHR и x86 выберите amd64, для ARM — arm64 или armv7. Также образ можно собрать на компьютере с Docker.

```bash
make -C clients/MikroTik image GOARCH=arm64   # или arm | amd64
```

Загрузите архив выпуска или локальный файл `pack/loft-linux-<arch>.tar` под именем `<disk>/loft/loft.tar`. В `pack/client.yaml` укажите ключ участника в `token` и адрес узла в `url`. Загрузите файл в `<disk>/loft/data/client.yaml`.

Откройте New Terminal на маршрутизаторе и выполните следующие действия.

1. `pack/check.rsc`
2. `pack/install.rsc` (укажите значение `:local disk`)
3. Дождитесь, когда `/container/print` покажет `status=stopped`, и выполните `/container/start loft`.
4. На странице `http://172.31.20.2:8090/` укажите ключ участника, URL узла и интерфейс WAN. Если интерфейс изменился, выполните `/import disk1/loft/data/uplink.rsc`.
5. Укажите адрес прокси SOCKS `172.31.20.2:1080`. Для работы в режиме шлюза дождитесь записи `tun up` в журнале и только затем выполните `pack/policy.rsc`.

Для удаления контейнера выполните `pack/uninstall.rsc`. Файл YAML останется на диске.

## Ограничения

Проект не выпускает фирменный пакет `.npk`, не добавляет в Winbox пункт «Добавить loft» и не предусматривает запуск loft-node на самом маршрутизаторе в качестве исходного HTTPS-сервера. Для SSTP, WireGuard и IPsec используются штатные клиенты RouterOS.
