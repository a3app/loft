# Проверка SSTP в отдельной Linux-VM

Тест запускает Accel-PPP и два SSTP-клиента Loft, подключает обычный клиент Loft и проверяет трафик через их сетевые стеки. Нужна одноразовая виртуальная машина с поддержкой PPP, сетевых пространств имён и nftables. Тест использует временные учётные записи, сертификат и локальные файлы. Системные службы в тесте установки имитируются.

В каталоге проекта в виртуальной машине с Go и установленными зависимостями модуля выполните следующие команды.

```sh
sudo apt-get install cmake make gcc libc6-dev libssl-dev libpcre2-dev zlib1g-dev nftables iproute2 kmod curl
sudo modprobe ppp_async
work=$(mktemp -d)
curl -fL https://codeload.github.com/accel-ppp/accel-ppp/tar.gz/refs/tags/1.15.0 -o "$work/accel.tar.gz"
go test -c -o "$work/sstp.test" ./server/panel/adm
sudo unshare -n sh -ec '
  ip link set lo up
  ip addr add 192.0.2.9/32 dev lo
  export LOFT_TEST_ACCEL_SOURCE="$1/accel.tar.gz"
  export LOFT_TEST_SSTP_BIND=192.0.2.9
  exec "$1/sstp.test" -test.run "^TestRealSSTP$" -test.v -test.timeout 10m
' sh "$work"
```

Установщик проверяет SHA-256 исходного архива перед распаковкой и собирает демон с модулем Loft в отдельном каталоге. При наличии готовой сборки с этим модулем можно задать путь к `accel-pppd` через `LOFT_TEST_ACCEL` и оставить `LOFT_TEST_ACCEL_SOURCE` пустой. Внутреннее сетевое пространство принадлежит только Accel-PPP. Внешнее содержит только loopback и тестовый адрес.

Проверки охватывают следующие сценарии.

- Действительный сертификат, отказ при неверном пароле, выдача IP и DNS своего сегмента по IPCP.
- TCP в обе стороны между Loft и SSTP, передача UDP и ICMP.
- Межсегментные правила для TCP и UDP с разрешённым портом 8081 и запрещённым 8080, запрет ICMP и пакетов с подменённым IP.
- Выбор устройства на свиче, счётчики трафика, подключение через опубликованный TCP/UDP-порт 34219 к порту 8080 этого устройства.
- Отзыв учётной записи, отказ при повторном входе и закрытие сессий при изменении ACL.

Тест панели находится в [panel.e2e.cjs](../devstand/panel.e2e.cjs). Он проверяет назначение SSTP, вкладку с QR-кодом и реквизитами, скачивание файла и отзыв доступа.
