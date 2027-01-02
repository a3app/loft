# Пакеты loft-node

[English](DIST.md) · **Русский** · [中文](DIST_zh.md)

Команда `make dist-node` собирает пакеты узла с поддержкой протокола 1.0. Версия программы берётся из файла `VERSION`.

```
dist/node/
  linux-amd64/
    loft-node-<ver>-linux-amd64.tar.gz   исполняемый файл и скрипт установки install.sh для POSIX
    loft-node-<ver>-linux-amd64/         распакованный каталог (для make deb)
    loft-node_<ver>_amd64.deb            пакет Debian
  linux-arm64/
    … те же имена с arm64 …
  SHA256SUMS
```

## Установка из архива

```bash
arch=$(dpkg --print-architecture)
workdir=$(mktemp -d)
tar -C "$workdir" -xzf loft-node-*-linux-"$arch".tar.gz
cd "$workdir"/loft-node-*-linux-"$arch"
sudo ./install.sh
```

При новой установке контроллера без панели `install.sh` задаёт путь GET `/static/v3/build` и на узле, и в `/root/loft-client.yaml`. Если сертификат уже установлен или вы указали `--cert` и `--key`, в новом профиле включена проверка сертификата. Скрипт задаёт `insecure_skip_verify: true`, только если при этом запуске он создал самоподписанный сертификат.

При установке с `--decoy` скрипт записывает `decoy` и `mask` на отдельных строках. Для обновления узла любой роли выполните `sudo ./install.sh --unattended` из каталога нового архива. Автоматические исправления и проверка существующих профилей описаны в разделе 4 [инструкции для Debian](README_ru.md).

## Установка пакета Debian

```bash
arch=$(dpkg --print-architecture)
sudo apt install ./loft-node_*_"$arch".deb
```

После первой установки настройте роль и запустите службу вручную. Чтобы сохранить состояние службы при обновлении с `1.0.69`, следуйте указаниям в разделе 3 инструкции для Debian.

Параметры установщика и настройки службы systemd описаны в [README_ru.md](README_ru.md) (`server/debian/README_ru.md`).

Когда вы отправляете в репозиторий тег `v*`, GitHub Actions добавляет эти файлы к соответствующему выпуску на GitHub. Номер версии в теге должен совпадать со значением в `VERSION`.
