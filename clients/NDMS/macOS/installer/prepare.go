package main

import (
	"encoding/json"
	"errors"
	"net"
	"regexp"
	"strings"
	"time"
)

// Follow Pulu's two paths. Never change the OPKG disk just because a
// configured Entware service was temporarily unavailable.
func prepare(host, addr string, tunOnly bool) error {
	reason := "Entware не отвечает. Проверьте адрес и порт или войдите в настройки Keenetic, чтобы подготовить роутер."
	if tunOnly {
		reason = "Для Loft нужен компонент TUN/TAP. Войдите в настройки Keenetic, чтобы проверить компоненты."
	}
	auth := show(2, "admin", "Вход в Keenetic", reason+" Используйте данные администратора роутера. Пароль Wi-Fi здесь не подходит.", "Проверить")
	progress(2, "Проверяем KeeneticOS", "Читаем сведения о роутере и доступных компонентах.")
	r := NewRCI(host)
	if err := r.Login(auth.User, auth.Password); errors.Is(err, errRouterHTTPS) {
		return fail("Не удалось установить защищённое соединение с Keenetic. Проверьте HTTPS и сертификат роутера или подготовьте Entware и TUN/TAP вручную.")
	} else if err != nil {
		return fail("Не удалось войти в Keenetic. Проверьте адрес и данные администратора роутера.")
	}
	data, err := r.get("/rci/show/version")
	var version struct{ Release, Title, Arch, Architecture, Model, Device string }
	if err != nil || json.Unmarshal(data, &version) != nil {
		return fail("Не удалось прочитать версию KeeneticOS. Проверьте права администратора.")
	}
	if !validOS(version.Release) && !validOS(version.Title) {
		return fail("Для Loft требуется KeeneticOS 5.0 или новее. Обновите роутер и повторите проверку.")
	}
	have := r.Components()
	if len(have) == 0 {
		return fail("Список компонентов недоступен. Проверьте в KeeneticOS поддержку OPKG и TUN/TAP.")
	}
	missing := components(have, tunOnly)
	if len(missing) > 0 {
		show(2, "confirm", "Подготовка KeeneticOS", "Компоненты для установки: "+strings.Join(missing, ", ")+".\n\nРоутер может перезагрузиться. Интернет временно отключится для всех устройств. Мастер дождётся восстановления связи.", "Установить")
		progress(2, "Добавляем компоненты", "Не выключайте питание роутера. Загрузка может занять несколько минут.")
		if _, err = r.refreshComponentCatalog(); err != nil {
			return fail("Не удалось загрузить список компонентов KeeneticOS. Проверьте доступ роутера в интернет.")
		}
		for _, name := range missing {
			if _, err = r.Parse("components install " + name); err != nil {
				return fail("Keenetic не смог добавить компонент " + name + ". Проверьте выбор компонентов в настройках роутера.")
			}
		}
		if _, err = r.parseContinued("components commit", 3*time.Minute); err != nil {
			return fail("Не удалось подтвердить обновление KeeneticOS. Дождитесь восстановления сети и запустите проверку ещё раз.")
		}
		progress(2, "Ждём перезагрузки", "Подключитесь к той же сети Wi-Fi, если Mac переключился на другую. Ожидание до пяти минут.")
		deadline := time.Now().Add(5 * time.Minute)
		down := false
		for {
			if time.Now().After(deadline) {
				return fail("Не удалось подтвердить перезагрузку. Подключитесь к сети роутера и повторите проверку.")
			}
			time.Sleep(3 * time.Second)
			res, e := r.Client.Get(r.Base + "/auth")
			if e != nil {
				down = true
				continue
			}
			res.Body.Close()
			if down {
				break
			}
		}
		if tunOnly {
			return nil
		}
		r = NewRCI(host)
		if r.Login(auth.User, auth.Password) != nil {
			return fail("Роутер снова в сети. Повторите вход для продолжения установки.")
		}
	} else if tunOnly {
		return errTun
	}
	if _, port, _ := net.SplitHostPort(addr); port != "222" {
		return fail("Для новой установки Entware вернитесь к выбору роутера и укажите порт 222.")
	}
	if c, e := net.DialTimeout("tcp", addr, 3*time.Second); e == nil {
		c.Close()
		return nil
	}
	disks, err := r.ListUSB()
	if err != nil {
		return fail("Подключите к роутеру USB-накопитель с файловой системой EXT4 и повторите проверку. Мастер не форматирует диски.")
	}
	labels := eligible(disks)
	if len(labels) == 0 {
		return fail("Не найден доступный диск EXT4. Проверьте накопитель и настройки OPKG в KeeneticOS.")
	}
	arch := strings.ToLower(version.Arch + " " + version.Architecture)
	var target string
	switch {
	case strings.Contains(arch, "aarch64"), strings.Contains(arch, "arm64"):
		target = "ARM64"
	case strings.Contains(arch, "mipsel"), strings.Contains(arch, "mipsle"):
		target = "MIPSEL"
	case strings.TrimSpace(arch) != "":
		return fail("Для этой платформы установите Entware в KeeneticOS и повторите проверку.")
	default:
		target = show(2, "choice", "Платформа роутера", "KeeneticOS не указала тип процессора. Уточните платформу "+version.Model+" "+version.Device+" в характеристиках устройства. Если платформа неизвестна, вернитесь назад.", "Продолжить", "ARM64", "MIPSEL").Choice
	}
	url := map[string]string{"ARM64": "https://bin.entware.net/aarch64-k3.10/installer/aarch64-installer.tar.gz", "MIPSEL": "https://bin.entware.net/mipselsf-k3.4/installer/mipsel-installer.tar.gz"}[target]
	if url == "" {
		return fail("Не удалось определить платформу.")
	}
	disk := show(2, "choice", "Куда установить Entware?", "Выберите диск EXT4 для приложений. Keenetic назначит его для OPKG и загрузит Entware ("+target+"). Если Entware уже установлен, вернитесь назад и проверьте его порт. Диск не будет отформатирован.", "Установить", labels...).Choice
	for _, label := range labels {
		if disk == label {
			progress(2, "Устанавливаем Entware", "Не извлекайте накопитель. Дождитесь запуска службы установки.")
			if _, e := r.parseContinued("opkg disk "+OpkgDiskSpec(label)+" "+url, 3*time.Minute); e != nil {
				return fail("Keenetic не смог установить Entware. Проверьте выбранный диск и доступ к интернету.")
			}
			return nil
		}
	}
	return fail("Накопитель не выбран.")
}
func eligible(disks []USB) []string {
	var labels []string
	safe := regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]*$`)
	count := map[string]int{}
	for _, d := range disks {
		count[d.Label]++
		if d.Path == "/opt" || d.IsOpt {
			return nil
		}
	}
	for _, d := range disks {
		if count[d.Label] == 1 && safe.MatchString(d.Label) && strings.EqualFold(d.FSType, "ext4") {
			labels = append(labels, d.Label)
		}
	}
	return labels
}
func components(have map[string]bool, tunOnly bool) []string {
	var names []string
	if !tunOnly {
		for _, n := range []string{"opkg", "ext", "ext-utils", "ssh"} {
			if on, listed := have[n]; !on && (listed || n == "opkg") {
				names = append(names, n)
			}
		}
	}
	if !have["tun"] && !have["tuntap"] {
		if _, ok := have["tuntap"]; ok {
			names = append(names, "tuntap")
		} else if _, ok := have["tun"]; ok {
			names = append(names, "tun")
		}
	}
	return names
}
func waitEntware(addr string) (net.Conn, error) {
	progress(2, "Ждём запуска Entware", "Это может занять до трёх минут.")
	deadline := time.Now().Add(3 * time.Minute)
	for time.Now().Before(deadline) {
		if c, e := net.DialTimeout("tcp", addr, 3*time.Second); e == nil {
			return c, nil
		}
		time.Sleep(3 * time.Second)
	}
	return nil, fail("Entware не запустился. Проверьте накопитель и службу SSH в настройках OPKG.")
}
