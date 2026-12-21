// Setup is a private child of the AppKit wizard. One JSON event per line.
// Credentials only travel over the inherited pipe, never in arguments or logs.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

type reply struct {
	Host, Version, User, Password, Choice string
	Port                                  int
}
type event struct {
	Step                        int
	Kind, Title, Detail, Button string
	Choices                     []string
}

var input = json.NewDecoder(os.Stdin)
var output = json.NewEncoder(os.Stdout)

func show(step int, kind, title, detail, button string, choices ...string) reply {
	if output.Encode(event{step, kind, title, detail, button, choices}) != nil {
		os.Exit(1)
	}
	var r reply
	if button != "" && input.Decode(&r) != nil {
		os.Exit(1)
	}
	return r
}
func progress(step int, title, detail string) { show(step, "busy", title, detail, "") }
func fail(text string) error                  { return errors.New(text) }
func main() {
	var req reply
	if input.Decode(&req) != nil {
		return
	}
	ip := net.ParseIP(req.Host)
	if ip.To4() == nil || !ip.IsPrivate() || req.Port < 1 || req.Port > 65535 || !regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`).MatchString(req.Version) {
		show(1, "error", "Проверьте адрес и порт", "Нужен адрес роутера в домашней сети.", "")
		return
	}
	if err := run(req); err != nil {
		show(0, "error", "Установка не завершена", err.Error(), "")
		return
	}
	show(4, "done", "Loft запущен", "На роутере "+req.Host+" установлен Loft "+req.Version+". Чтобы добавить подключение, откройте панель Loft и войдите как администратор Keenetic.", "")
}
func run(req reply) error {
	addr := net.JoinHostPort(req.Host, strconv.Itoa(req.Port))
	progress(2, "Проверяем роутер", "Подключаемся к "+req.Host+" и проверяем, готова ли система установки приложений Entware.")
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		if err = prepare(req.Host, addr, false); err != nil {
			return err
		}
		conn, err = waitEntware(addr)
		if err != nil {
			return err
		}
	}
	defer conn.Close()
	client, err := connect(conn, addr)
	if err != nil {
		return err
	}
	defer client.Close()
	progress(2, "Проверяем совместимость", "Проверяем версию KeeneticOS, поддержку туннелей и тип процессора.")
	info, err := check(client)
	if errors.Is(err, errTun) {
		client.Close()
		if err = prepare(req.Host, addr, true); err != nil {
			return err
		}
		second, err := waitEntware(addr)
		if err != nil {
			return err
		}
		defer second.Close()
		client, err = connect(second, addr)
		if err != nil {
			return err
		}
		defer client.Close()
		info, err = check(client)
	}
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return fail("Не удалось найти пакет Loft в приложении.")
	}
	path := filepath.Join(filepath.Dir(exe), "../Resources", "loft-ndms-"+req.Version+"-"+info.arch+".ipk")
	pkg, err := os.ReadFile(path)
	side, _ := os.ReadFile(path + ".sha256")
	sum := fmt.Sprintf("%x", sha256.Sum256(pkg))
	if err != nil || len(pkg) == 0 || !strings.HasPrefix(string(side), sum+" ") {
		return fail("Пакет Loft повреждён. Соберите мастер заново.")
	}
	detail := fmt.Sprintf("%s  ·  KeeneticOS %s  ·  %s\n\nМастер установит Loft %s и настроит автозапуск. Настройки подключений сохранятся.", req.Host, info.os, info.arch, req.Version)
	if info.current != "" {
		detail += "\nСейчас установлен Loft " + info.current + ". При обновлении подключения могут прерваться."
	}
	show(3, "confirm", "Роутер готов", detail, "Установить Loft")
	progress(3, "Передаём Loft на роутер", "Проверим целостность пакета и установим его. Не выключайте роутер и не закрывайте мастер.")

	// Apply the deadline to the active connection even after a firmware restart.
	timeout := time.AfterFunc(4*time.Minute, func() { client.Close() })
	defer timeout.Stop()
	s, err := client.NewSession()
	if err != nil {
		return fail("Соединение прервано. Подключитесь к роутеру ещё раз.")
	}
	defer s.Close()
	s.Stdin = bytes.NewReader(pkg)
	if err = s.Run("expected=" + sum + "; version=" + req.Version + "; " + install); err != nil {
		var exit *ssh.ExitError
		if errors.As(err, &exit) {
			switch exit.ExitStatus() {
			case 31:
				return fail("Файл передан с ошибкой. Повторите установку.")
			case 32:
				return fail("Entware не установил пакет. Проверьте свободное место на накопителе и версию установленного Loft.")
			case 33:
				return fail("Loft установлен, но не запустился. Проверьте журнал /opt/var/log/loft.log на роутере.")
			}
		}
		return fail("Не удалось подтвердить установку. Проверьте связь с роутером и состояние Entware.")
	}
	return nil
}
func connect(conn net.Conn, addr string) (*ssh.Client, error) {
	conn.SetDeadline(time.Now().Add(20 * time.Second))
	var password, accepted string
	var rejected bool
	cfg := &ssh.ClientConfig{User: "root", HostKeyCallback: func(host string, _ net.Addr, key ssh.PublicKey) error {
		fp := ssh.FingerprintSHA256(key)
		if accepted != "" {
			if fp != accepted {
				return fail("Ключ роутера изменился.")
			}
			return nil
		}
		accepted = fp
		dir, err := os.UserConfigDir()
		if err != nil {
			return err
		}
		file := filepath.Join(dir, "Loft Keenetic", "hosts", addr)
		saved, err := os.ReadFile(file)
		if err == nil && string(saved) != fp {
			rejected = true
			return fail("Ключ изменился")
		}
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		msg := "Введите пароль Entware для пользователя root. Он может отличаться от пароля админки Keenetic."
		if saved == nil {
			msg += "\n\nПервое подключение. Сверьте ключ роутера перед входом.\n" + fp
		}
		conn.SetDeadline(time.Time{})
		password = show(2, "password", "Вход в Entware", msg, "Войти").Password
		conn.SetDeadline(time.Now().Add(20 * time.Second))
		if saved == nil {
			if err = os.MkdirAll(filepath.Dir(file), 0700); err != nil {
				return err
			}
			if err = os.WriteFile(file, []byte(fp), 0600); err != nil {
				return err
			}
		}
		return nil
	}, Auth: []ssh.AuthMethod{ssh.PasswordCallback(func() (string, error) { return password, nil })}}
	c, ch, r, err := ssh.NewClientConn(conn, addr, cfg)
	password = ""
	if rejected {
		return nil, fail("Ключ роутера изменился. Проверьте адрес и убедитесь, что подключаетесь к нужному устройству.")
	}
	if err != nil {
		return nil, fail("Не удалось войти в Entware. Проверьте пароль root и порт Entware. Обычно это 222.")
	}
	conn.SetDeadline(time.Time{})
	return ssh.NewClient(c, ch, r), nil
}

type systemInfo struct{ os, arch, current string }

var errTun = fail("Для Loft нужен компонент TUN/TAP. Включите его в настройках KeeneticOS.")

func parseInfo(text string) (systemInfo, error) {
	var info systemInfo
	for _, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		switch f[0] {
		case "release:":
			if validOS(f[1]) {
				info.os = f[1]
			}
		case "arch":
			if a := map[string]string{"aarch64-3.10": "aarch64", "armv7-3.2": "armv7", "mipsel-3.4": "mipsel"}[f[1]]; a != "" {
				info.arch = a
			}
		case "loft":
			if len(f) == 3 {
				info.current = f[2]
			}
		}
	}
	if info.os == "" {
		return info, fail("Для Loft нужна KeeneticOS версии 5.0 или новее. Проверьте обновления роутера.")
	}
	if info.arch == "" {
		return info, fail("Не удалось подобрать пакет для этого процессора. Проверьте установку Entware.")
	}
	return info, nil
}
func validOS(v string) bool {
	major, _, ok := strings.Cut(v, ".")
	n, err := strconv.Atoi(major)
	return ok && err == nil && n >= 5
}
func check(client *ssh.Client) (systemInfo, error) {
	timer := time.AfterFunc(25*time.Second, func() { client.Close() })
	defer timer.Stop()
	s, err := client.NewSession()
	if err != nil {
		return systemInfo{}, fail("Соединение прервано.")
	}
	defer s.Close()
	data, err := s.Output(`PATH=/opt/bin:/opt/sbin:/bin:/sbin:/usr/bin:/usr/sbin
test -x /opt/bin/opkg || exit 20
ndmc -c "show version" || exit 21
opkg print-architecture
opkg list-installed loft
test -c /dev/net/tun || exit 22`)
	if err != nil {
		var exit *ssh.ExitError
		if errors.As(err, &exit) && exit.ExitStatus() == 22 {
			return systemInfo{}, errTun
		}
		return systemInfo{}, fail("Проверьте, что выбран порт Entware и на роутере установлен OPKG.")
	}
	return parseInfo(string(data))
}

const install = `set -eu
PATH=/opt/bin:/opt/sbin:/bin:/sbin:/usr/bin:/usr/sbin
mkdir -p /opt/tmp
dir=$(mktemp -d /opt/tmp/loft.XXXXXX)
trap 'rm -f "$dir/loft.ipk"; rmdir "$dir"' EXIT
cat > "$dir/loft.ipk"
actual=$(sha256sum "$dir/loft.ipk")
test "${actual%% *}" = "$expected" || exit 31
opkg install "$dir/loft.ipk" || exit 32
opkg list-installed loft | grep -Fx "loft - $version" || exit 32
/opt/etc/init.d/S99loft start || exit 33
sleep 2
kill -0 "$(cat /opt/var/run/loft-ndms.pid)" || exit 33`
