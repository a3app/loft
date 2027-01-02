//go:build unix

package debian

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Run the actual maintainer scripts in a temporary tree. Stub system
// commands so the tests never touch the host's packages, users or services.
func debFixture(t *testing.T) (string, func(string, ...string) (string, error)) {
	t.Helper()
	dir := t.TempDir()
	for _, sub := range []string{"systemd", "sysctl.d", "etc/tls", "data"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0755); err != nil {
			t.Fatal(err)
		}
	}
	const stubs = `
id() { return 0; }
adduser() { return 1; }
chown() { :; }
getent() { :; }
sysctl() { :; }
hostname() { echo node.example; }
openssl() {
	case "$1" in
		rand) echo token ;;
		req) return 1 ;;
	esac
}
systemctl() {
	case "$1" in
		is-enabled) echo "$ENABLED" ;;
		is-active) test "$ACTIVE" = yes ;;
		*) echo "systemctl $*" ;;
	esac
}
invoke() { echo "invoke $*"; }
dpkg_deb() {
	case "$3" in
		Package) echo loft-node ;;
		Architecture) echo arm64 ;;
	esac
}
dpkg() { echo arm64; }
apt_get() { echo apt; return "$APT_EXIT"; }
`
	configs, err := filepath.Abs("configs")
	if err != nil {
		t.Fatal(err)
	}
	return dir, func(name string, args ...string) (string, error) {
		t.Helper()
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		script := strings.NewReplacer(
			"/etc/loft", "etc", "/var/lib/loft", "data",
			"/usr/share/loft-node", "$TEST_SHARE", "/etc/sysctl.d", "sysctl.d",
			"/run/systemd/system", "systemd",
			"deb-systemd-invoke", "invoke", "dpkg-deb", "dpkg_deb", "apt-get", "apt_get",
		).Replace(string(src))
		cmd := exec.Command("sh", append([]string{"-c", stubs + script, name}, args...)...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "TEST_SHARE="+configs)
		out, err := cmd.CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
}

func TestDebServiceLifecycle(t *testing.T) {
	dir, run := debFixture(t)
	for _, name := range []string{"etc/tls/fullchain.pem", "etc/tls/privkey.pem", "etc/node.yaml"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("preserve"), 0640); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := run("deb/prerm", "upgrade", "2"); err != nil || out != "" {
		t.Fatalf("old service must keep running during unpack: %v %s", err, out)
	}
	for _, tc := range []struct{ old, active, want string }{
		{"", "no", "systemctl daemon-reload"},
		{"1", "yes", "systemctl daemon-reload\ninvoke restart loft-node.service"},
		{"1", "no", "systemctl daemon-reload"},
	} {
		t.Setenv("ACTIVE", tc.active)
		out, err := run("deb/postinst", "configure", tc.old)
		actions, _, _ := strings.Cut(out, "\nloft-node:")
		if err != nil || actions != tc.want {
			t.Fatalf("configure old=%q active=%q: %v %s", tc.old, tc.active, err, out)
		}
	}
	if dst, err := os.Readlink(filepath.Join(dir, "etc/node.conf")); err != nil || dst != "node.yaml" {
		t.Errorf("legacy config not used by packaged unit: %s %v", dst, err)
	}
}

func TestDebCertificateErrors(t *testing.T) {
	dir, run := debFixture(t)
	if out, err := run("deb/postinst", "configure"); err == nil || !strings.Contains(out, "could not generate") {
		t.Fatalf("certificate generation failure lost: %v %s", err, out)
	}
	key := filepath.Join(dir, "etc/tls/privkey.pem")
	if err := os.WriteFile(key, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := run("deb/postinst", "configure"); err == nil || !strings.Contains(out, "incomplete TLS pair") {
		t.Fatalf("missing certificate: %v %s", err, out)
	}
	if b, err := os.ReadFile(key); err != nil || string(b) != "keep" {
		t.Error("overwrote the existing private key")
	}
}

func TestDebLegacyUpgrade(t *testing.T) {
	dir, run := debFixture(t)
	if err := os.WriteFile(filepath.Join(dir, "node.deb"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ enabled, active, status, want string }{
		{"enabled", "yes", "0", "apt\nsystemctl enable loft-node.service\nsystemctl start loft-node.service"},
		{"enabled", "no", "0", "apt\nsystemctl enable loft-node.service"},
		{"disabled", "yes", "0", "apt\nsystemctl start loft-node.service"},
		{"disabled", "no", "0", "apt"},
		{"enabled", "yes", "1", "apt"},
	} {
		t.Setenv("ACTIVE", tc.active)
		t.Setenv("ENABLED", tc.enabled)
		t.Setenv("APT_EXIT", tc.status)
		if out, err := run("upgrade-deb.sh", "node.deb"); (err == nil) != (tc.status == "0") || out != tc.want {
			t.Errorf("%+v: %v %s", tc, err, out)
		}
	}
}
