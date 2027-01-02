//go:build unix

package debian

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/a3app/loft/internal/config"
)

// Run the installer's argument parser, TLS, configuration and client sections
// in a temporary directory. Skip all host checks, packages and system services.
func install(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()
	src, err := os.ReadFile("install.sh")
	if err != nil {
		t.Fatal(err)
	}
	s := string(src)
	section := func(start, end string) string {
		t.Helper()
		i, j := strings.Index(s, start), len(s)
		if end != "" {
			j = strings.Index(s, end)
		}
		if i < 0 || j <= i {
			t.Fatalf("missing installer section %q to %q", start, end)
		}
		return s[i:j]
	}
	// Stand in for privileged operations and certificate/key generation.
	script := section("#!/bin/sh", "# ── 0. root") + `
id() { echo 0; }
` + section("# ── 0. root", "# ── 1. operating system") + `
mkdir -p "$LOFT_TLS" "$LOFT_HOME"
PORT=${LISTEN##*:}
curl() { echo 192.0.2.10; }
chown() { :; }
runuser() { printf '%064d\n' 1; }
openssl() {
	case "$1" in
		req)
			while [ "$#" -gt 0 ]; do
				case "$1" in
					-keyout) echo key >"$2" ;;
					-out) chain=$2 ;;
					-addext) echo "$2" >"$chain" ;;
				esac
				shift
			done ;;
		rand) printf '%048d\n' 1 ;;
		dgst) cat >/dev/null; printf '%064d\n' 2 ;;
		*) exit 1 ;;
	esac
}
` + section("# ── 7. token", "# ── 11. sysctl") + section("# ── 14. client", "")
	script = strings.NewReplacer(
		"/etc/loft", "etc", "/var/lib/loft", "data",
		"/var/log/loft-install.log", "install.log", "/root/loft-client.yaml", "client.yaml",
	).Replace(script)
	cmd := exec.Command("sh", append([]string{"-c", script, "install.sh", "--advertise=https://node.example"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestInstallNode(t *testing.T) {
	t.Setenv("LOFT_VIA_PANEL", "0")
	for _, role := range []string{"controller", "relay", "replica"} {
		for _, tc := range []struct {
			name  string
			args  []string
			decoy []string
			mask  bool
		}{
			{"plain", nil, nil, false},
			{"mask-without-decoy", []string{"--mask"}, nil, false},
			{"decoy", []string{"--decoy=site.example:443"}, []string{"site.example:443"}, false},
			{"masked", []string{"--decoy", "site.example:443", "--mask"}, []string{"site.example:443"}, true},
		} {
			t.Run(role+"/"+tc.name, func(t *testing.T) {
				dir := t.TempDir()
				args := []string{"--role", role}
				if role != "controller" {
					args = append(args, "--id=ru1", "--controller=wss://node.example/api/v1/sync",
						"--relay-key=lt_test", "--controller-pub="+strings.Repeat("a", 64))
				}
				if out, err := install(t, dir, append(args, tc.args...)...); err != nil {
					t.Fatalf("%v\n%s", err, out)
				}
				body, err := os.ReadFile(filepath.Join(dir, "etc/node.conf"))
				if err != nil {
					t.Fatal(err)
				}
				node, err := config.ParseServer(body)
				if err != nil {
					t.Fatal(err)
				}
				if node.Role != role || !slices.Equal(node.Decoy, tc.decoy) || node.Mask != tc.mask {
					t.Errorf("role=%s decoy=%q mask=%v", node.Role, node.Decoy, node.Mask)
				}
				// The parser also returns false when the directive is missing.
				if !tc.mask && !strings.Contains(string(body), "\nmask disable\n") {
					t.Error("missing standalone mask disable directive")
				}
				if role != "controller" {
					log, err := os.ReadFile(filepath.Join(dir, "install.log"))
					if err != nil || strings.Contains(string(log), "lt_test") {
						t.Errorf("missing install log or leaked relay key (read error %v)", err)
					}
					if _, err := os.Stat(filepath.Join(dir, "client.yaml")); !os.IsNotExist(err) {
						t.Error("unexpected client profile on", role)
					}
				}
			})
		}
	}
}

func TestInstallProfile(t *testing.T) {
	t.Setenv("LOFT_VIA_PANEL", "0")
	for _, tc := range []struct {
		name string
		args []string
		skip bool
	}{
		{"self-signed", nil, true},
		{"supplied", []string{"--cert=cert.pem", "--key", "key.pem"}, false},
		{"existing", nil, false},
		{"legacy-yaml", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			write := func(name, contents string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if tc.name == "supplied" {
				write("cert.pem", "certificate")
				write("key.pem", "key")
			}
			nodeFile, wantPath := "etc/node.conf", config.DefaultGETPath
			if tc.name == "existing" || tc.name == "legacy-yaml" {
				if err := os.MkdirAll(filepath.Join(dir, "etc/tls"), 0700); err != nil {
					t.Fatal(err)
				}
				write("etc/tls/fullchain.pem", "certificate")
				write("etc/tls/privkey.pem", "key")
				if tc.name == "legacy-yaml" {
					nodeFile, wantPath = "etc/node.yaml", "/static/js"
					write(nodeFile, "role: controller\nget_path: '/static/js'\n")
				} else {
					wantPath = "/custom/get"
					write(nodeFile, "role controller\nget_path "+wantPath+" # preserved\n")
				}
			}
			out, err := install(t, dir, tc.args...)
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			node, err := config.LoadServer(filepath.Join(dir, nodeFile))
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "client.yaml")
			client, err := config.LoadClient(path)
			if err != nil {
				t.Fatal(err)
			}
			get := client.Outbounds[0]
			if get.Type != "get" || get.Path != node.GetPath || get.Path != wantPath {
				t.Errorf("outbound %s path %q, node %q, want %q", get.Type, get.Path, node.GetPath, wantPath)
			}
			if get.Insecure != tc.skip {
				t.Errorf("insecure_skip_verify = %v, want %v", get.Insecure, tc.skip)
			}
			if strings.Contains(out, "insecure_skip_verify") != tc.skip {
				t.Errorf("unexpected TLS advice in installer output:\n%s", out)
			}
			if st, err := os.Stat(path); err != nil || st.Mode().Perm() != 0600 {
				t.Errorf("expected a private profile, got %v, %v", st, err)
			}
		})
	}
}

func TestInstallUpgrade(t *testing.T) {
	t.Setenv("LOFT_VIA_PANEL", "0")
	dir := t.TempDir()
	if out, err := install(t, dir, "--decoy=old.example:443", "--mask"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	node, profile := read("etc/node.conf"), read("client.yaml")
	// A second run would enable verification in a newly generated profile.
	if out, err := install(t, dir); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if read("etc/node.conf") != node || read("client.yaml") != profile {
		t.Fatal("upgrade rewrote the node configuration or client profile")
	}
}

func TestInstallRequiresCertificatePair(t *testing.T) {
	for _, arg := range []string{"--cert=cert.pem", "--key=key.pem"} {
		out, err := install(t, t.TempDir(), arg)
		if err == nil || !strings.Contains(out, "--cert and --key") {
			t.Errorf("%s alone: expected a usage error, got %v\n%s", arg, err, out)
		}
	}
}

func TestLegacyProfileUpgrade(t *testing.T) {
	t.Setenv("LOFT_VIA_PANEL", "0")
	for _, name := range []string{"stock", "edited", "custom-path"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			run := func(args ...string) {
				t.Helper()
				if out, err := install(t, dir, args...); err != nil {
					t.Fatalf("%v\n%s", err, out)
				}
			}
			run("--token=lt_private")
			read := func(file string) string {
				t.Helper()
				b, err := os.ReadFile(filepath.Join(dir, file))
				if err != nil {
					t.Fatal(err)
				}
				return string(b)
			}
			if strings.Contains(read("install.log"), "lt_private") {
				t.Fatal("node secret in install log")
			}
			write := func(file, data string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, file), []byte(data), 0600); err != nil {
					t.Fatal(err)
				}
			}
			legacy := strings.Replace(read("client.yaml"), "path: "+config.DefaultGETPath, "path: /static/js", 1)
			if name == "edited" {
				legacy += "# operator settings\n"
			}
			if name == "custom-path" {
				write("etc/node.conf", "role controller\nget_path /assets/node\n")
			}
			write("client.yaml", legacy)
			write("chain.pem", "new certificate")
			write("key.pem", "new key")
			run("--cert=chain.pem", "--key=key.pem")
			if name == "edited" {
				if read("client.yaml") != legacy {
					t.Fatal("edited profile was overwritten")
				}
				return
			}
			node, err := config.LoadServer(filepath.Join(dir, "etc/node.conf"))
			if err != nil {
				t.Fatal(err)
			}
			client, err := config.LoadClient(filepath.Join(dir, "client.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			if get := client.Outbounds[0]; get.Path != node.GetPath || get.Insecure {
				t.Fatalf("migrated path %q, want %q, skip verification %v", get.Path, node.GetPath, get.Insecure)
			}
		})
	}
}

func TestInstallViaPanel(t *testing.T) {
	t.Setenv("LOFT_VIA_PANEL", "1")
	dir := t.TempDir()
	if out, err := install(t, dir); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "client.yaml")); !os.IsNotExist(err) {
		t.Error("panel installation should not generate a client profile")
	}
}

func TestUpgradePreservesEdgeRole(t *testing.T) {
	t.Setenv("LOFT_VIA_PANEL", "0")
	for _, role := range []string{"relay", "replica"} {
		t.Run(role, func(t *testing.T) {
			dir := t.TempDir()
			if out, err := install(t, dir, "--role="+role, "--id=edge", "--controller=https://ctl.example",
				"--relay-key=lt_existing", "--controller-pub="+strings.Repeat("b", 64)); err != nil {
				t.Fatalf("initial install: %v\n%s", err, out)
			}
			for _, args := range [][]string{{"--unattended"}, {"--role=" + role}} {
				out, err := install(t, dir, args...)
				if err != nil || !strings.Contains(out, "role        "+role) {
					t.Errorf("upgrade %v: %v\n%s", args, err, out)
				}
				if _, err := os.Stat(filepath.Join(dir, "client.yaml")); !os.IsNotExist(err) {
					t.Fatal("upgrade created a controller profile on an edge node")
				}
			}
			if _, err := install(t, dir, "--role=controller"); err == nil {
				t.Fatal("installer accepted a role that conflicts with node.conf")
			}
		})
	}
}

func TestInstallEdgePreflight(t *testing.T) {
	t.Setenv("LOFT_VIA_PANEL", "0")
	pub := strings.Repeat("a", 64)
	for _, role := range []string{"relay", "replica"} {
		for _, tc := range []struct {
			name, controller, key, pub, want string
		}{
			{"no-controller", "", "lt_test", pub, "--controller="},
			{"blank-controller", "  ", "lt_test", pub, "--controller="},
			{"no-key", "https://ctl.example", "", pub, "--relay-key"},
			{"blank-key", "https://ctl.example", "   ", pub, "--relay-key"},
			{"no-pub", "https://ctl.example", "lt_test", "", "--controller-pub"},
			{"bad-pub", "https://ctl.example", "lt_test", "not-a-public-key", "--controller-pub"},
		} {
			t.Run(role+"/"+tc.name, func(t *testing.T) {
				dir := t.TempDir()
				out, err := install(t, dir, "--role="+role, "--id=edge", "--controller="+tc.controller,
					"--relay-key="+tc.key, "--controller-pub="+tc.pub)
				if err == nil || !strings.Contains(out, tc.want) {
					t.Errorf("expected an error mentioning %s, got %v\n%s", tc.want, err, out)
				}
				for _, name := range []string{"etc/loft.env", "etc/node.conf", "data/relay.key"} {
					if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
						t.Errorf("invalid arguments created %s", name)
					}
				}
			})
		}
	}
}

func TestInstallEdgeSavedKey(t *testing.T) {
	t.Setenv("LOFT_VIA_PANEL", "0")
	for _, pub := range []string{strings.Repeat("f", 64), strings.Repeat("A", 43) + "=", strings.Repeat("_", 43)} {
		dir := t.TempDir()
		if out, err := install(t, dir, "--role=relay", "--id=edge", "--controller=https://ctl.example",
			"--relay-key=lt_existing", "--controller-pub="+pub); err != nil {
			t.Fatalf("initial install: %v\n%s", err, out)
		}
		key := filepath.Join(dir, "data/relay.key")
		if err := os.WriteFile(key, []byte(" \n"), 0600); err != nil {
			t.Fatal(err)
		}
		if out, err := install(t, dir, "--unattended"); err == nil || !strings.Contains(out, "--relay-key") {
			t.Fatalf("accepted a blank relay.key: %v\n%s", err, out)
		}
		if out, err := install(t, dir, "--unattended", "--relay-key=lt_new"); err != nil {
			t.Fatalf("replacement key: %v\n%s", err, out)
		}
		if b, err := os.ReadFile(key); err != nil || string(b) != "lt_new\n" {
			t.Fatalf("replacement key not saved (%v)", err)
		}
	}
}

func TestRepairLegacyDecoy(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the Debian installer uses GNU sed for in-place configuration repairs")
	}
	t.Setenv("LOFT_VIA_PANEL", "0")
	for _, mode := range []string{"enable", "disable"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			if out, err := install(t, dir); err != nil {
				t.Fatalf("initial install: %v\n%s", err, out)
			}
			path := filepath.Join(dir, "etc/node.conf")
			const start = "role controller\n# keep this comment\ndecoy site.example:443"
			const end = "\nfronts get\n"
			if err := os.WriteFile(path, []byte(start+"mask "+mode+end), 0640); err != nil {
				t.Fatal(err)
			}
			for i := 0; i < 2; i++ {
				if out, err := install(t, dir, "--unattended"); err != nil {
					t.Fatalf("upgrade: %v\n%s", err, out)
				}
				got, err := os.ReadFile(path)
				if err != nil || string(got) != start+"\nmask "+mode+end {
					t.Fatalf("unexpected repair on pass %d: %s (%v)", i+1, got, err)
				}
			}
		})
	}
}

func TestInstallDryRun(t *testing.T) {
	t.Setenv("LOFT_VIA_PANEL", "0")
	dir := t.TempDir()
	if out, err := install(t, dir, "--dry-run", "--decoy=site.example:443", "--mask"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, name := range []string{"etc/node.conf", "client.yaml", "install.log"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Errorf("dry run should not write %s", name)
		}
	}
}

func TestInstallPublicAddress(t *testing.T) {
	t.Setenv("LOFT_VIA_PANEL", "0")
	for _, tc := range []struct{ advertise, url, san string }{
		{"", "https://192.0.2.10:8443", "IP:192.0.2.10"},
		{"https://node.example:8443", "https://node.example:8443", "DNS:node.example"},
		{"https://[2001:db8::1]:8443", "https://[2001:db8::1]:8443", "IP:2001:db8::1"},
	} {
		dir := t.TempDir()
		if out, err := install(t, dir, "--listen=:8443", "--advertise="+tc.advertise); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		cert, err := os.ReadFile(filepath.Join(dir, "etc/tls/fullchain.pem"))
		if err != nil || strings.TrimSpace(string(cert)) != "subjectAltName="+tc.san {
			t.Errorf("want %q in certificate, got %q (%v)", tc.san, cert, err)
		}
		profile, err := os.ReadFile(filepath.Join(dir, "client.yaml"))
		if err != nil || !strings.Contains(string(profile), "url: "+tc.url+"\n") {
			t.Errorf("missing %s in client profile (%v)", tc.url, err)
		}
	}
}

// Exercise the shell checks without writing to system directories.
func preflight(t *testing.T, dir, check string, args ...string) (string, error) {
	t.Helper()
	src, err := os.ReadFile("install.sh")
	if err != nil {
		t.Fatal(err)
	}
	script, _, ok := strings.Cut(string(src), "# ── 0. root")
	if !ok {
		t.Fatal("missing installer preamble")
	}
	script = strings.ReplaceAll(script, "/etc/loft", "etc")
	script = strings.ReplaceAll(script, "/var/log/loft-install.log", "install.log")
	cmd := exec.Command("sh", append([]string{"-c", script + check, "install.sh"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestInstallArchitecture(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		arch    string
		machine byte
		wantErr bool
	}{
		{"arm64", 183, false}, {"amd64", 62, false},
		{"arm64", 62, true}, {"amd64", 183, true},
	} {
		header := make([]byte, 20)
		copy(header, "\x7fELF\x02\x01")
		header[18] = tc.machine
		if err := os.WriteFile(filepath.Join(dir, "loft-node"), header, 0755); err != nil {
			t.Fatal(err)
		}
		out, err := preflight(t, dir, "ARCH="+tc.arch+"; check_binary", "--dry-run")
		if (err != nil) != tc.wantErr || tc.wantErr && !strings.Contains(out, "linux-"+tc.arch) {
			t.Errorf("%s / %d: %v\n%s", tc.arch, tc.machine, err, out)
		}
	}
}

func TestDistStopsOnBuildError(t *testing.T) {
	if _, err := exec.LookPath("make"); err != nil {
		t.Skip("requires make")
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "Makefile")); os.IsNotExist(err) {
		t.Skip("requires the source tree")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go"), []byte("#!/bin/sh\necho 'simulated compiler failure' >&2\nexit 42\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	cmd := exec.Command("make", "dist-one", "GOOS=linux", "GOARCH=amd64", "DIST="+dir)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "simulated compiler failure") {
		t.Fatalf("expected a failed build, got %v\n%s", err, out)
	}
	if archives, err := filepath.Glob(filepath.Join(dir, "node/linux-amd64/*.tar.gz")); err != nil || len(archives) != 0 {
		t.Fatalf("unexpected archive after failed build: %v (%v)", archives, err)
	}
}

func TestInstallServiceReadiness(t *testing.T) {
	const mocks = `
PORT=8443
sleep() { :; }
systemctl() {
	case "$1" in
		is-active) [ "$state" != failed ] ;;
		show) echo 42 ;;
	esac
}
ss() {
	[ "$3" = "( sport = :8443 )" ] || return 1
	case "$state" in
		delayed) [ "$attempt" -ge 2 ] && echo 'users:(("loft-node",pid=42,fd=6))' ;;
		other) echo 'users:(("other",pid=420,fd=5))' ;;
	esac
}
`
	for _, state := range []string{"delayed", "failed", "other", "no-listener"} {
		t.Run(state, func(t *testing.T) {
			out, err := preflight(t, t.TempDir(), mocks+"state="+state+"; wait_for_node")
			if state == "delayed" {
				if err != nil {
					t.Fatalf("missed late listener: %v\n%s", err, out)
				}
			} else if err == nil || !strings.Contains(out, "journalctl -u loft-node") {
				t.Fatalf("expected a startup error, got %v\n%s", err, out)
			}
		})
	}
}

func TestInstallTLSPair(t *testing.T) {
	if _, err := exec.LookPath("openssl"); err != nil {
		t.Skip("requires openssl")
	}
	dir := t.TempDir()
	tls := filepath.Join(dir, "etc/tls")
	if err := os.MkdirAll(tls, 0700); err != nil {
		t.Fatal(err)
	}
	check := func(want string, args ...string) {
		t.Helper()
		out, err := preflight(t, dir, "check_tls_pair", args...)
		if (err != nil) != (want != "") || !strings.Contains(out, want) {
			t.Fatalf("want %q, got %v\n%s", want, err, out)
		}
	}
	check("")
	for _, key := range []string{"other.pem", "privkey.pem"} {
		cmd := exec.Command("openssl", "req", "-x509", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:prime256v1",
			"-nodes", "-subj", "/CN=node.example", "-keyout", key, "-out", "fullchain.pem")
		cmd.Dir = tls
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
	check("")
	check("do not match", "--cert=etc/tls/fullchain.pem", "--key=etc/tls/other.pem")
	if err := os.Remove(filepath.Join(tls, "fullchain.pem")); err != nil {
		t.Fatal(err)
	}
	check("missing or empty TLS certificate")
}
