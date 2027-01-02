package adm

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/a3app/loft/server/sstpin"
)

//go:embed accel/loft.c
var accelModule []byte

// The IPDB module uses Accel-PPP's internal ABI. Always build the daemon
// and the module from precisely the same pinned source tree.
const accelVersion = "1.15.0"
const accelSum = "408a7c02d25633ee2370887b67338c722858548d5431a7490c2af7774856e279"
const accelURL = "https://codeload.github.com/accel-ppp/accel-ppp/tar.gz/refs/tags/" + accelVersion

func (r *runner) installAccel(ctx context.Context) error {
	o := r.o
	rules, _, err := o.readForwards()
	if err != nil {
		return err
	}
	for _, rule := range rules.Rules {
		if usesSSTPPort(rule) {
			return fmt.Errorf("TCP port %d is forwarded by %s", sstpPort, rule.ID)
		}
	}
	if o.vlessInstalled() {
		if v, e := o.readVLESS(); e == nil && v.Port == sstpPort {
			return fmt.Errorf("TCP port %d is used by VLESS", sstpPort)
		}
	}
	if err := r.apt(ctx, "install", "--no-install-recommends", "cmake", "make", "gcc", "libc6-dev", "libssl-dev", "libpcre2-dev", "zlib1g-dev", "kmod", "nftables"); err != nil {
		return err
	}
	if err := r.cmd(ctx, "modprobe", "ppp_async"); err != nil {
		return err
	}
	if _, err := os.Stat(o.sys("/dev/ppp")); err != nil {
		return fmt.Errorf("SSTP needs kernel PPP support: %w", err)
	}
	work, err := os.MkdirTemp(o.stateDir(), "accel-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	archive := filepath.Join(work, "accel.tar.gz")
	if err = r.download(ctx, accelURL, archive); err != nil {
		return err
	}
	if err = r.buildAccel(ctx, archive, work); err != nil {
		return err
	}
	// systemd opens StandardError before it sets up LogsDirectory.
	if err = os.MkdirAll(r.path("/var/log/loft-sstp"), 0700); err != nil {
		return fmt.Errorf("SSTP log directory: %w", err)
	}
	o.vlessMu.Lock()
	defer o.vlessMu.Unlock()
	clients, err := o.inboundClients("sstp")
	if err != nil {
		return err
	}
	return o.applyInbound(ctx, "sstp", vlessFile{}, clients, false)
}

func (r *runner) buildAccel(ctx context.Context, archive, work string) error {
	sum, err := fileSum(archive)
	if err != nil {
		return err
	}
	if sum != accelSum {
		return errors.New("Accel-PPP: SHA-256 mismatch")
	}
	if err = r.cmd(ctx, "tar", "-xzf", archive, "--no-same-owner", "-C", work); err != nil {
		return err
	}
	src := filepath.Join(work, "accel-ppp-"+accelVersion)
	extra := filepath.Join(src, "accel-pppd", "extra")
	if err = os.WriteFile(filepath.Join(extra, "loft.c"), accelModule, 0600); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(extra, "CMakeLists.txt"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	_, err = f.WriteString(`
ADD_LIBRARY(loft SHARED loft.c)
INSTALL(TARGETS loft LIBRARY DESTINATION lib${LIB_SUFFIX}/accel-ppp)
`)
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	out := filepath.Join(work, "build")
	for _, args := range [][]string{
		{"-S", src, "-B", out, "-DCMAKE_INSTALL_PREFIX=" + r.path(accelDir), "-DCMAKE_POLICY_VERSION_MINIMUM=3.10", "-DCMAKE_BUILD_TYPE=Release", "-DBUILD_IPOE_DRIVER=FALSE", "-DBUILD_VLAN_MON_DRIVER=FALSE", "-DRADIUS=FALSE"},
		{"--build", out, "-j2"}, {"--install", out},
	} {
		if err = r.cmd(ctx, "cmake", args...); err != nil {
			return err
		}
	}
	return nil
}

func (r *runner) removeAccel(ctx context.Context, purge bool) error {
	if info, e := os.Stat(r.path(sstpin.Front)); e == nil && info.Mode()&os.ModeSocket != 0 {
		return errors.New("stop SSTP before removal")
	}
	files := []string{r.o.accountFile("sstp"), r.o.inboundFile("sstp", ".conf"), r.o.inboundFile("sstp", ".secrets")}
	if purge {
		files = append(files, r.o.inboundFile("sstp", "-bindings.json"), r.o.inboundFile("sstp", "-clients.json"))
	}
	for _, f := range files {
		if err := os.Remove(f); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return os.RemoveAll(r.path(accelDir))
}
