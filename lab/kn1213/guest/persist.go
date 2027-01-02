//go:build linux && mipsle && kn1213_lab

package main

import (
	"syscall"

	checkpoint "github.com/a3app/loft/lab/kn1213"
)

const config = "/opt/etc/loft/client.yaml"

func writeAll(fd int, data []byte) error {
	for len(data) > 0 {
		n, err := syscall.Write(fd, data)
		if err == syscall.EINTR {
			continue
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return syscall.EIO
		}
		data = data[n:]
	}
	return nil
}

// Store.write replaces the whole file by rename. Reading a single open fd
// gives a consistent snapshot even when another rename arrives during I/O.
func snapshot() (string, error) {
	fd, err := syscall.Open(config, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return "", err
	}
	defer syscall.Close(fd)
	var st syscall.Stat_t
	if err = syscall.Fstat(fd, &st); err != nil {
		return "", err
	}
	if st.Mode&syscall.S_IFMT != syscall.S_IFREG || st.Size < 1 || st.Size > checkpoint.Capacity {
		return "", syscall.EINVAL
	}
	buf := make([]byte, st.Size)
	for left := buf; len(left) > 0; {
		n, err := syscall.Read(fd, left)
		if err == syscall.EINTR {
			continue
		}
		if err != nil {
			return "", err
		}
		if n <= 0 {
			return "", syscall.EIO
		}
		left = left[n:]
	}
	return string(buf), nil
}

func restore(data string) {
	const temp = config + ".restore"
	fd, err := syscall.Open(temp, syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL|syscall.O_NOFOLLOW, 0600)
	must(err, "prepare restore")
	must(writeAll(fd, []byte(data)), "restore content")
	must(syscall.Close(fd), "restore close")
	must(syscall.Rename(temp, config), "restore rename")
	restored, err := snapshot()
	must(err, "read restored content")
	guard(restored == data, "restore mismatch")
}

func watch(p *checkpoint.Pair, saved chan<- uint32) {
	for {
		delay()
		data, err := snapshot()
		if err != nil {
			log("snapshot refused " + err.Error())
			continue
		}
		if data == p.Config() {
			continue
		}
		if err = p.Save(data); err != nil {
			log("checkpoint failed " + err.Error())
			continue
		}
		log("USB synced and verified generation " + number(int(p.Generation())))
		select {
		case saved <- p.Generation():
		default:
		}
	}
}

func startLoft(mode string) {
	p, err := checkpoint.Open(slots[0], slots[1])
	must(err, "open checkpoints")
	if p.Degraded() {
		log("one invalid checkpoint, using intact copy")
	}
	restore(p.Config())
	seq := p.Generation()
	log("restored client.yaml generation " + number(int(seq)) + " before S99loft")
	launchLoft()
	if mode == "LOFT-WATCH" {
		watch(p, nil)
		return
	}
	saved := make(chan uint32, 2)
	go watch(p, saved)
	exercise(mode, seq, saved)
}

func launchLoft() {
	launchService(false)
}

func launchService(useFixture bool) {
	entry := "/opt/etc/init.d/S99loft"
	if useFixture {
		entry = "/opt/etc/loft-restore"
	}
	script := `
set -e
cd /opt/lab
/opt/bin/opkg -f /opt/lab/offline.conf list-installed
/opt/bin/sha256sum /opt/bin/loft-ndms
/opt/bin/sh ` + entry + ` start
sleep 5
kill -0 "$(cat /opt/var/run/loft-ndms.pid)"
echo "LAB Loft PID alive"
`
	env := []string{"PATH=/opt/bin:/opt/sbin:/bin:/sbin:/usr/bin:/usr/sbin", "HOME=/opt/root", "TMPDIR=/opt/tmp", "TERM=dumb", "LANG=C", "GOMAXPROCS=1"}
	pid, err := syscall.ForkExec("/opt/bin/busybox", []string{"busybox", "sh", "-c", script}, &syscall.ProcAttr{Env: env, Files: []uintptr{0, 1, 2}})
	must(err, "Loft launch")
	var status syscall.WaitStatus
	for {
		_, err = syscall.Wait4(pid, &status, 0, nil)
		if err != syscall.EINTR {
			break
		}
	}
	must(err, "wait for startup")
	guard(status.Exited() && status.ExitStatus() == 0, "Loft startup failed")
}
