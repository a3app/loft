package ndms

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a3app/loft/internal/config"
	"github.com/a3app/loft/internal/version"
)

// TestUpLinesOrder locks the ndmc order: host pins before "up", no default
// route, a quoted description, down before "no ip route", and "no interface"
// immediately before the final save.
func TestUpLinesOrder(t *testing.T) {
	lines, err := UpLines(Up{
		Index: 0, Desc: "Work", IP: "10.7.0.2", MTU: 1280,
		ISP: "GigabitEthernet0/0", Hosts: []string{"1.2.3.4"},
	})
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(lines, "\n")
	if strings.Contains(strings.ToLower(joined), "default") {
		t.Fatalf("default route in %q", joined)
	}
	pin := strings.Index(joined, "ip route 1.2.3.4/32 GigabitEthernet0/0")
	up := strings.Index(joined, "interface OpkgTun0 up")
	if pin < 0 || up < 0 || pin > up {
		t.Fatalf("pin before up:\n%s", joined)
	}
	if !strings.Contains(joined, `description "Work"`) {
		t.Fatalf("quote: %s", joined)
	}
	if _, err := UpLines(Up{Index: 0, Desc: `bad"name`, IP: "10.7.0.2"}); err == nil {
		t.Fatal("quote accepted")
	}
	down, err := DownLines(Up{Index: 0, ISP: "GigabitEthernet0/0", Hosts: []string{"1.2.3.4"}})
	if err != nil {
		t.Fatal(err)
	}
	if down[0] != "interface OpkgTun0 down" || !strings.HasPrefix(down[1], "no ip route ") {
		t.Fatalf("down %v", down)
	}
	del, err := DeleteLines(Up{Index: 0, ISP: "GigabitEthernet0/0", Hosts: []string{"1.2.3.4"}})
	if err != nil {
		t.Fatal(err)
	}
	if del[len(del)-2] != "no interface OpkgTun0" || del[len(del)-1] != "system configuration save" {
		t.Fatalf("delete %v", del)
	}
	routed, err := UpLines(Up{
		Index: 0, Desc: "Work", IP: "10.7.0.2", MTU: 1280,
		ISP: "GigabitEthernet1", Via: "10.0.2.2", Hosts: []string{"198.46.252.46"},
	})
	if err != nil {
		t.Fatal(err)
	}
	joined = strings.Join(routed, "\n")
	drop := strings.Index(joined, "no ip route 198.46.252.46/32 GigabitEthernet1")
	withGW := strings.Index(joined, "ip route 198.46.252.46/32 10.0.2.2 GigabitEthernet1")
	up = strings.Index(joined, "interface OpkgTun0 up")
	if drop < 0 || withGW < 0 || up < 0 || !(drop < withGW && withGW < up) {
		t.Fatalf("via pin:\n%s", joined)
	}
	for _, ln := range routed {
		if ln == "ip route 198.46.252.46/32 GigabitEthernet1" {
			t.Fatalf("on-link pin kept:\n%s", joined)
		}
	}
	down, err = DownLines(Up{Index: 0, ISP: "GigabitEthernet1", Via: "0.0.0.0", Hosts: []string{"198.46.252.46"}})
	if err != nil || len(down) != 3 || down[1] != "no ip route 198.46.252.46/32 GigabitEthernet1" {
		t.Fatalf("zero via %v %v", down, err)
	}
	down, err = DownLines(Up{Index: 0, ISP: "GigabitEthernet1", Via: "10.0.2.2", Hosts: []string{"198.46.252.46"}})
	if err != nil || len(down) != 4 || down[1] != "no ip route 198.46.252.46/32 10.0.2.2 GigabitEthernet1" || down[2] != "no ip route 198.46.252.46/32 GigabitEthernet1" {
		t.Fatalf("via down %v %v", down, err)
	}
}

// TestApplySkipsPin checks that a failed "ip route" does not stop "interface up",
// and that a failed "up" does stop the script.
func TestApplySkipsPin(t *testing.T) {
	r := &script{fail: "ip route "}
	lines, err := UpLines(Up{Index: 1, Desc: "A", IP: "10.1.0.2", ISP: "ISP", Hosts: []string{"9.9.9.9"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := Apply(context.Background(), r, lines); err != nil {
		t.Fatal(err)
	}
	if !containsLine(r.lines, "interface OpkgTun1 up") {
		t.Fatalf("up skipped: %v", r.lines)
	}
	r2 := &script{fail: "interface OpkgTun1 up"}
	if err := Apply(context.Background(), r2, lines); err == nil {
		t.Fatal("up failure ignored")
	}
}

// script is a Runner that records lines and fails those with a given prefix.
type script struct {
	lines []string
	fail  string
}

// Run appends line and returns an error when it has the fail prefix.
func (s *script) Run(_ context.Context, line string) error {
	s.lines = append(s.lines, line)
	if s.fail != "" && strings.HasPrefix(line, s.fail) {
		return os.ErrInvalid
	}
	return nil
}

// containsLine reports an exact line match.
func containsLine(lines []string, want string) bool {
	for _, l := range lines {
		if l == want {
			return true
		}
	}
	return false
}

// TestTooOld refuses a parsed major below 5 and accepts 5.x and unparsed text.
func TestTooOld(t *testing.T) {
	if !TooOld("NDMS release: 4.3") || !TooOld("version: 3") {
		t.Fatal("old firmware accepted")
	}
	if TooOld("release: 5.1") || TooOld("KeeneticOS") || TooOld("") {
		t.Fatal("unparsed or 5.x refused")
	}
}

// TestOSAuth locks the session-check host to the KeeneticOS major.
// 5.x uses the private-interface address. Below 5, and unparsed text,
// keep the loopback URL. A public or non-local host is refused.
func TestOSAuth(t *testing.T) {
	live := ParseOS("{\n  \"release\": \"5.01.C.8.0-2\",\n  \"title\": \"5.1.8\"\n}\n")
	if !live.Known || live.Major != 5 || live.Minor != 1 || live.Release != "5.01.C.8.0-2" || live.Title != "5.1.8" {
		t.Fatalf("%+v", live)
	}
	if !LANAuth(live) || LANAuth(ParseOS("NDMS release: 4.3")) || LANAuth(ParseOS("KeeneticOS")) {
		t.Fatal("lan auth branch")
	}
	u, err := SessionURL(live, "http://127.0.0.1/auth", "192.168.1.1")
	if err != nil || u != "http://192.168.1.1/auth" {
		t.Fatalf("os5 %q %v", u, err)
	}
	shown := "          release: 5.01.C.8.0-2\n            title: 5.1.8\n              version: 5.1.17.1\n              version: 5.1.C.8.0\n       hw_version: 10278000\n"
	got := ParseOS(shown)
	if got.Release != "5.01.C.8.0-2" || got.Title != "5.1.8" || got.Major != 5 || got.Minor != 1 {
		t.Fatalf("show version %+v", got)
	}
	u, err = SessionURL(got, "http://127.0.0.1/auth", "192.168.1.1")
	if err != nil || u != "http://192.168.1.1/auth" {
		t.Fatalf("text %q %v", u, err)
	}
	u, err = SessionURL(ParseOS("NDMS release: 4.3"), "http://127.0.0.1/auth", "192.168.1.1")
	if err != nil || u != "http://127.0.0.1/auth" {
		t.Fatalf("os4 %q %v", u, err)
	}
	if _, err := SessionURL(ParseOS("KeeneticOS"), "http://evil.example/auth", "192.168.1.1"); err == nil {
		t.Fatal("unparsed yaml host")
	}
	if _, err := SessionURL(live, "http://127.0.0.1/auth", "8.8.8.8"); err == nil {
		t.Fatal("public auth address")
	}
	if _, err := SessionURL(live, "http://127.0.0.1/auth", ""); err == nil {
		t.Fatal("missing auth address")
	}
	body := []byte(`{
		"GigabitEthernet1": {"id":"GigabitEthernet1","address":"10.0.2.15","security-level":"public","ipv6":{"address":"fe80::1"}},
		"Bridge0": {"id":"Bridge0","address":"192.168.1.1","security-level":"private","ipv6":{"address":"fe80::2"}},
		"Guest": {"id":"Guest","address":"10.1.30.1","security-level":"protected"},
		"Home2": {"security-level":"private","ip":{"address":"192.168.88.1"}}
	}`)
	ips := PrivateAuthIPs(body)
	if len(ips) != 2 || ips[0] != "192.168.1.1" || ips[1] != "192.168.88.1" {
		t.Fatalf("%v", ips)
	}
	text := "address: 10.0.2.15\nsecurity-level: public\naddress: 192.168.1.1\nsecurity-level: private\naddress: fe80::1\n"
	ips = PrivateAuthText(text)
	if len(ips) != 1 || ips[0] != "192.168.1.1" {
		t.Fatalf("text %v", ips)
	}
	if got := preferLAN([]string{"10.0.2.15", "192.168.1.1", "172.16.0.1"}); got != "192.168.1.1" {
		t.Fatal(got)
	}
	if err := LocalAuth("http://192.168.1.1/auth", []string{"192.168.1.1"}); err != nil {
		t.Fatal(err)
	}
	if err := LocalAuth("http://192.168.1.1/auth", nil); err == nil {
		t.Fatal("non-local private")
	}
	if err := LocalAuth("http://example.com/auth", []string{"192.168.1.1"}); err == nil {
		t.Fatal("name")
	}
	if _, err := Check(context.Background(), "http://203.0.113.1/auth", "", ""); err == nil {
		t.Fatal("public check")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rci/show/version" {
			http.NotFound(w, r)
			return
		}
		if r.Method == http.MethodGet {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"release":"5.00.C.12.0-0","title":"5.0.12"}`))
	}))
	defer srv.Close()
	o := ReadOS(context.Background(), srv.URL+"/rci/show/ip/route")
	if !o.Known || o.Major != 5 || o.Minor != 0 || o.Release != "5.00.C.12.0-0" {
		t.Fatalf("rci %+v", o)
	}
}

// TestStoreRoundTrip checks kind rejection, the next free OpkgTun, secret
// retention on an empty update, auth defaulting, and a missing enabled
// flag staying false.
func TestStoreRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "client.yaml")
	if err := os.WriteFile(path, []byte("listen:\n  http: \":8090\"\nconnections: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	st := OpenStore(path)
	if _, err := st.Put(Conn{Name: "bad", Kind: "sstp"}, true); err == nil {
		t.Fatal("sstp kind")
	}
	a, err := st.Put(Conn{Name: "Work", Kind: "loft", Enabled: true, Opkg: -1, Token: "lt_secret"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if a.Opkg != 0 || a.ID == "" {
		t.Fatalf("%+v", a)
	}
	b, err := st.Put(Conn{Name: "NL", Kind: "vless", Enabled: true, Opkg: -1}, true)
	if err != nil {
		t.Fatal(err)
	}
	if b.Opkg != 1 {
		t.Fatalf("opkg %d", b.Opkg)
	}
	kept, err := st.Put(Conn{ID: a.ID, Name: "Work", Kind: "loft", Enabled: true, Opkg: a.Opkg}, true)
	if err != nil {
		t.Fatal(err)
	}
	if kept.Token != "lt_secret" {
		t.Fatalf("secret dropped: %+v", kept)
	}
	f, err := st.Load()
	if err != nil || len(f.Connections) != 2 || !f.Keenetic.CheckUpdates && f.Keenetic.Auth == "" {
		t.Fatal(err, f.Keenetic)
	}
	if f.Keenetic.Auth != "http://127.0.0.1/auth" {
		t.Fatal(f.Keenetic.Auth)
	}
	raw := "connections:\n  - id: ab\n    name: Off\n    kind: loft\n    opkg: 3\n"
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err = st.Load()
	if err != nil || len(f.Connections) != 1 || f.Connections[0].Enabled {
		t.Fatalf("missing enabled must be false: %+v %v", f.Connections, err)
	}
}

// TestAuth accepts an admin role and an empty body, rejects guest and a
// user named guest, forwards the ndw4 token, and refuses a non-loopback URL.
func TestAuth(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("x-ndw4-authenticate")
		switch r.URL.Path {
		case "/admin":
			w.Write([]byte(`{"role":"admin","user":"bob"}`))
		case "/guest":
			w.Write([]byte(`{"role":"guest"}`))
		case "/named":
			w.Write([]byte(`{"user":"guest"}`))
		case "/empty":
			w.Write(nil)
		default:
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	defer srv.Close()
	ok, err := Check(context.Background(), srv.URL+"/admin", "session=1", "tok")
	if err != nil || !ok || got != "tok" {
		t.Fatalf("admin ok=%v err=%v ndw4=%q", ok, err, got)
	}
	ok, err = Check(context.Background(), srv.URL+"/guest", "session=1", "")
	if err != nil || ok {
		t.Fatalf("guest ok=%v err=%v", ok, err)
	}
	ok, err = Check(context.Background(), srv.URL+"/named", "", "")
	if err != nil || ok {
		t.Fatalf("user guest ok=%v", ok)
	}
	ok, err = Check(context.Background(), srv.URL+"/empty", "", "")
	if err != nil || !ok {
		t.Fatalf("empty body ok=%v err=%v", ok, err)
	}
	ok, err = Check(context.Background(), srv.URL+"/no", "", "")
	if err != nil || ok {
		t.Fatalf("401 ok=%v err=%v", ok, err)
	}
	if err := Loopback("http://example.com/auth"); err == nil {
		t.Fatal("remote auth accepted")
	}
	if err := Loopback("http://127.0.0.1/auth"); err != nil {
		t.Fatal(err)
	}
}

// TestISP reads the default-route interface and next hop from RCI JSON
// and from both ndmc text shapes. 0.0.0.0 is not a next hop.
func TestISP(t *testing.T) {
	body := []byte(`{"show":{"ip":{"route":[{"destination":"0.0.0.0/0","gateway":"10.0.2.2","interface":"GigabitEthernet1"},{"destination":"10.0.2.0/24","gateway":"0.0.0.0","interface":"GigabitEthernet1"}]}}}`)
	s, via, ok := ParseRoutes(body)
	if !ok || s != "GigabitEthernet1" || via != "10.0.2.2" {
		t.Fatalf("%q %q %v", s, via, ok)
	}
	body = []byte(`{"show":{"ip":{"route":[{"destination":"0.0.0.0/0","interface":"GigabitEthernet0/0"}]}}}`)
	s, via, ok = ParseRoutes(body)
	if !ok || s != "GigabitEthernet0/0" || via != "" {
		t.Fatalf("no hop %q %q %v", s, via, ok)
	}
	s, via, ok = ParseRouteText("S>* 0.0.0.0/0 [0/0] via 1.2.3.4 GigabitEthernet0/0\n")
	if !ok || s != "GigabitEthernet0/0" || via != "1.2.3.4" {
		t.Fatalf("text %q %q %v", s, via, ok)
	}
	s, via, ok = ParseRouteText("0.0.0.0/0           10.0.2.2         ISP                              U  1000\n")
	if !ok || s != "ISP" || via != "10.0.2.2" {
		t.Fatalf("table %q %q %v", s, via, ok)
	}
	s, via, ok = ParseRouteText("0.0.0.0/0           0.0.0.0          ppp0                             U  0\n")
	if !ok || s != "ppp0" || via != "" {
		t.Fatalf("ppp %q %q %v", s, via, ok)
	}
}

// TestUpdatePick selects the versioned ipk that has a sha256 sidecar,
// checks a "hex  name" digest line, and compares dotted versions.
func TestUpdatePick(t *testing.T) {
	assets := []ghAsset{
		{Name: "loft-ndms-1.0.32-aarch64.ipk", URL: "http://example/b"},
		{Name: "loft-ndms-1.0.32-aarch64.ipk.sha256", URL: "http://example/c"},
		{Name: "loft-ndms-armv7.ipk", URL: "http://example/a"},
	}
	ipk, sum, err := PickAssets(assets, "aarch64")
	if err != nil {
		t.Fatal(err)
	}
	if ipk.Name != "loft-ndms-1.0.32-aarch64.ipk" || sum.Name != ipk.Name+".sha256" {
		t.Fatalf("%s %s", ipk.Name, sum.Name)
	}
	body := []byte("pkg")
	sum256 := sha256.Sum256(body)
	line := hex.EncodeToString(sum256[:]) + "  loft.ipk\n"
	if err := VerifySHA256(body, line); err != nil {
		t.Fatal(err)
	}
	if err := VerifySHA256(body, "00"); err == nil {
		t.Fatal("bad sum accepted")
	}
	if !Newer("1.0.33", "1.0.32") || Newer("1.0.32", "1.0.32") || Newer("dev", "1.0.32") {
		t.Fatal("Newer")
	}
	if !Newer("1.0.32", "") || !Newer("1.0.32", "dev") {
		t.Fatal("empty current")
	}
}

// roundTripper stubs the update client.
type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// TestUpdateChannel locks the build-time source: github skips drafts,
// pre-releases, and releases without this arch; web ignores next and
// prefers an asset list over base; oem reads UpdateBase; store does not dial.
// The six-hour path installs only when the check is Ready.
func TestUpdateChannel(t *testing.T) {
	oldCh, oldBase := version.Channel, version.UpdateBase
	oldAPI, oldWeb, oldHTTP, oldVer := githubAPI, webIndex, updateHTTP, version.Version
	oldArch := packageArch
	t.Cleanup(func() {
		version.Channel, version.UpdateBase = oldCh, oldBase
		githubAPI, webIndex, updateHTTP, version.Version = oldAPI, oldWeb, oldHTTP, oldVer
		packageArch = oldArch
	})
	packageArch = func() string { return "aarch64" }
	version.Version = "1.0.32"

	ghBody := `[
	  {"tag_name":"v1.0.50","draft":true,"assets":[
	    {"name":"loft-ndms-1.0.50-aarch64.ipk","browser_download_url":"http://ex/draft"},
	    {"name":"loft-ndms-1.0.50-aarch64.ipk.sha256","browser_download_url":"http://ex/draft.sha"}]},
	  {"tag_name":"v1.0.49","prerelease":true,"assets":[
	    {"name":"loft-ndms-1.0.49-aarch64.ipk","browser_download_url":"http://ex/pre"},
	    {"name":"loft-ndms-1.0.49-aarch64.ipk.sha256","browser_download_url":"http://ex/pre.sha"}]},
	  {"tag_name":"v1.0.48","assets":[
	    {"name":"loft-ndms-armv7.ipk","browser_download_url":"http://ex/arm"},
	    {"name":"loft-ndms-armv7.ipk.sha256","browser_download_url":"http://ex/arm.sha"}]},
	  {"tag_name":"v1.0.40-rc1","assets":[
	    {"name":"loft-ndms-aarch64.ipk","browser_download_url":"http://ex/rc"},
	    {"name":"loft-ndms-aarch64.ipk.sha256","browser_download_url":"http://ex/rc.sha"}]},
	  {"tag_name":"v1.0.33","assets":[
	    {"name":"loft-ndms-1.0.33-aarch64.ipk","browser_download_url":"http://ex/ipk"},
	    {"name":"loft-ndms-1.0.33-aarch64.ipk.sha256","browser_download_url":"http://ex/sum"}]}
	]`
	var webBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/releases":
			io.WriteString(w, ghBody)
		case strings.HasSuffix(r.URL.Path, "/latest.json"):
			io.WriteString(w, webBody)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	githubAPI = srv.URL + "/releases"
	webIndex = srv.URL + "/latest.json"
	updateHTTP = srv.Client()

	version.Channel = "github"
	up, err := LatestRelease(context.Background(), "aarch64")
	if err != nil {
		t.Fatal(err)
	}
	if up.Latest != "1.0.33" || up.IPK != "http://ex/ipk" || up.SHA != "http://ex/sum" || !up.Ready {
		t.Fatalf("github %+v", up)
	}
	arm, err := LatestRelease(context.Background(), "armv7")
	if err != nil || arm.Latest != "1.0.48" || arm.IPK != "http://ex/arm" {
		t.Fatalf("arm %+v %v", arm, err)
	}
	version.Version = "1.0.33"
	same, err := LatestRelease(context.Background(), "aarch64")
	if err != nil || same.Ready || same.IPK == "" {
		t.Fatalf("current %+v %v", same, err)
	}
	version.Version = "1.0.32"

	webBody = `{"version":"1.0.40","base":"` + srv.URL + `/files/","next":{"channel":"github","base":"https://evil.example/"}}`
	version.Channel = "web"
	up, err = LatestRelease(context.Background(), "aarch64")
	if err != nil {
		t.Fatal(err)
	}
	wantIPK := srv.URL + "/files/loft-ndms-1.0.40-aarch64.ipk"
	if up.Latest != "1.0.40" || up.IPK != wantIPK || up.SHA != wantIPK+".sha256" || !up.Ready {
		t.Fatalf("web %+v", up)
	}
	webBody = `{"version":"dev","base":"` + srv.URL + `/files/"}`
	if _, err := LatestRelease(context.Background(), "aarch64"); err == nil {
		t.Fatal("dev catalog")
	}
	webBody = `{"version":"1.0.41","base":"https://evil.example/","assets":[
	  {"name":"loft-ndms-1.0.41-aarch64.ipk","url":"http://pkg.example/a.ipk"},
	  {"name":"loft-ndms-1.0.41-aarch64.ipk.sha256","url":"http://pkg.example/a.ipk.sha256"}]}`
	up, err = LatestRelease(context.Background(), "aarch64")
	if err != nil || up.Latest != "1.0.41" || up.IPK != "http://pkg.example/a.ipk" {
		t.Fatalf("assets %+v %v", up, err)
	}

	webBody = `{"version":"1.0.42","base":"` + srv.URL + `/oem/"}`
	version.Channel = "oem"
	version.UpdateBase = srv.URL + "/oem/"
	up, err = LatestRelease(context.Background(), "mipsel")
	if err != nil || up.Latest != "1.0.42" || !strings.Contains(up.IPK, "/oem/loft-ndms-1.0.42-mipsel.ipk") {
		t.Fatalf("oem %+v %v", up, err)
	}
	version.UpdateBase = ""
	if _, err := LatestRelease(context.Background(), "aarch64"); err == nil {
		t.Fatal("oem without base")
	}
	version.UpdateBase = "file:///tmp/latest.json"
	if _, err := LatestRelease(context.Background(), "aarch64"); err == nil {
		t.Fatal("oem file url")
	}

	updateHTTP = &http.Client{Transport: roundTripper(func(r *http.Request) (*http.Response, error) {
		t.Errorf("dial %s", r.URL)
		return nil, fmt.Errorf("dial")
	})}
	for _, ch := range []string{"", "store", "play"} {
		version.Channel = ch
		up, err = LatestRelease(context.Background(), "aarch64")
		if err != nil || up.Ready || up.IPK != "" {
			t.Fatalf("quiet %q %+v %v", ch, up, err)
		}
	}

	updateHTTP = srv.Client()
	version.Channel = "github"
	version.Version = "1.0.32"
	var installed Update
	s := &Sup{Install: func(ctx context.Context, u Update) error {
		installed = u
		return nil
	}}
	s.checkOnce(context.Background())
	if installed.Latest != "1.0.33" || !installed.Ready {
		t.Fatalf("auto %+v", installed)
	}
	installed = Update{}
	version.Version = "1.0.33"
	s.checkOnce(context.Background())
	if installed.IPK != "" {
		t.Fatal("installed current")
	}
	installed = Update{}
	version.Channel = "store"
	version.Version = "1.0.1"
	s.checkOnce(context.Background())
	if installed.IPK != "" {
		t.Fatal("store installed")
	}
}

// TestListenAddrs binds loopback plus private LAN for an empty host,
// adds loopback beside a specific host, and does not duplicate loopback.
func TestListenAddrs(t *testing.T) {
	got := ListenAddrs("", []string{"192.168.1.1"})
	if strings.Join(got, ",") != "127.0.0.1:8090,192.168.1.1:8090" {
		t.Fatal(got)
	}
	got = ListenAddrs("10.0.0.1:8090", nil)
	if strings.Join(got, ",") != "10.0.0.1:8090,127.0.0.1:8090" {
		t.Fatal(got)
	}
	got = ListenAddrs("127.0.0.1:8090", []string{"192.168.1.1"})
	if strings.Join(got, ",") != "127.0.0.1:8090" {
		t.Fatal(got)
	}
}

// TestImportAndRuntime covers a loft:// link, an SSTP skip, manual front
// order (get before ws, wss for ws), VLESS vision flow, and distinct
// 198.18.<index>.1 addresses for two proxy tuns.
func TestImportAndRuntime(t *testing.T) {
	res, err := ImportText("loft://lt_abc@edge.example.com:443/static/js?type=get&cdn=cloudflare&fp=chrome#Work")
	if err != nil || len(res.Added) != 1 {
		t.Fatal(err, res)
	}
	c := res.Added[0]
	c.Opkg = 0
	rt, err := c.Runtime()
	if err != nil {
		t.Fatal(err)
	}
	if rt.Kind != "loft" || rt.Loft == nil || rt.Tun != "opkgtun0" || rt.NDM != "OpkgTun0" {
		t.Fatalf("%+v", rt)
	}
	if rt.Loft.Listen.KillSwitch || rt.Loft.ListsURL != "" || rt.Loft.P2P == nil || *rt.Loft.P2P {
		t.Fatalf("loft prepared %+v", rt.Loft.Listen)
	}
	if _, err := ImportText("sstp://alice:secret@vpn.example.com:8443#Office"); err == nil || !strings.Contains(err.Error(), "SSTP") {
		t.Fatal(err)
	}
	manual := Conn{
		Name: "Home", Kind: "loft", Mode: "manual", Opkg: 2, Enabled: true,
		Token: "lt_abc", Host: "edge.example.com", Port: 443, Fronts: []string{"ws", "get"},
		CC: "bbr",
	}
	rt, err = manual.Runtime()
	if err != nil {
		t.Fatal(err)
	}
	if len(rt.Loft.Outbounds) != 2 || rt.Loft.Outbounds[0].Type != "get" || rt.Loft.Outbounds[1].Type != "ws" {
		t.Fatalf("front order %+v", rt.Loft.Outbounds)
	}
	if rt.Loft.Outbounds[1].URL != "wss://edge.example.com" {
		t.Fatal(rt.Loft.Outbounds[1].URL)
	}
	vx := Conn{
		Name: "NL", Kind: "vless", Mode: "manual", Opkg: 1,
		UUID: "550e8400-e29b-41d4-a716-446655440000", Host: "de1.example.com", Port: 443,
		Security: "tls", Network: "tcp", SNI: "de1.example.com", Vision: true,
	}
	rt, err = vx.Runtime()
	if err != nil {
		t.Fatal(err)
	}
	if rt.IP != "198.18.1.1" || !strings.Contains(rt.Proxy, "flow=xtls-rprx-vision") {
		t.Fatalf("%s %s", rt.IP, rt.Proxy)
	}
	tr := Conn{
		Name: "T", Kind: "trojan", Mode: "manual", Opkg: 4,
		Password: "secret", Host: "de1.example.com", Port: 443, Security: "tls", Network: "tcp",
	}
	rt, err = tr.Runtime()
	if err != nil {
		t.Fatal(err)
	}
	if rt.IP != "198.18.4.1" || !strings.HasPrefix(rt.Proxy, "trojan://") {
		t.Fatalf("%s %s", rt.IP, rt.Proxy)
	}
	_ = config.DefaultGETPath
}

func TestLoginURLPrefix(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Host = "192.168.1.1"
	r.Header.Set("X-Forwarded-Prefix", AppPrefix)
	got := LoginURL(r)
	if !strings.Contains(got, "http://192.168.1.1/?return=") || !strings.Contains(got, "apps%2Floft") {
		t.Fatal(got)
	}
	r.Header.Set("X-Forwarded-Prefix", "https://evil.example")
	got = LoginURL(r)
	if strings.Contains(got, "evil") || strings.Contains(got, "apps%2Floft") {
		t.Fatal(got)
	}
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("X-Forwarded-Prefix", AppPrefix)
	if !Proxied(r) {
		t.Fatal("loopback proxy")
	}
	r.RemoteAddr = "192.168.1.50:1234"
	if Proxied(r) {
		t.Fatal("lan prefix")
	}
}

// TestPanel checks the embedded page, the login redirect, the X-Loft
// requirement, and an import that shows up as OpkgTun0. Sup.Exe is
// /usr/bin/true so a reconcile cannot re-exec the test binary.
func TestPanel(t *testing.T) {
	b, err := page.ReadFile("web/index.html")
	if err != nil || !strings.Contains(string(b), "OpkgTun") || !strings.Contains(string(b), "/apps/loft/") {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "client.yaml")
	if err := os.WriteFile(path, []byte("connections: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	st := OpenStore(path)
	p := &Panel{Store: st, Sup: &Sup{Store: st, Ring: NewRing(8), State: dir, Exe: "/usr/bin/true"}, Allow: func(r *http.Request) (bool, string, error) {
		if r.Header.Get("Cookie") == "" && r.URL.Query().Get("ok") == "" {
			return false, "http://192.168.1.1/?return=http%3A%2F%2F192.168.1.1%3A8090%2F", nil
		}
		return true, "", nil
	}}
	h := p.Handler()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Host = "192.168.1.1:8090"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound || !strings.Contains(rec.Header().Get("Location"), "return=") {
		t.Fatalf("redirect %d %s", rec.Code, rec.Header().Get("Location"))
	}
	req = httptest.NewRequest(http.MethodPost, "/api/conn/toggle", strings.NewReader(`{"id":"x","enabled":true}`))
	req.Host = "192.168.1.1:8090"
	req.Header.Set("Cookie", "a=b")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("csrf %d", rec.Code)
	}
	req = httptest.NewRequest(http.MethodPost, "/api/import", strings.NewReader(`{"text":"loft://lt_abc@edge.example.com:443/static/js?type=get&fp=chrome#Work"}`))
	req.Host = "192.168.1.1:8090"
	req.Header.Set("Cookie", "a=b")
	req.Header.Set("X-Loft", "1")
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Work") {
		t.Fatalf("import %d %s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodGet, "/api/status", nil)
	req.Header.Set("Cookie", "a=b")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "OpkgTun0") {
		t.Fatalf("status %d %s", rec.Code, rec.Body.String())
	}
}

func TestTabTitle(t *testing.T) {
	if got := TabTitle("Keenetic Viva", false, false); got != "Keenetic Viva"+tabSep+"Loft" {
		t.Fatal(got)
	}
	if got := TabTitle("Keenetic Viva", false, true); got != "Loft"+tabSep+"Keenetic Viva" {
		t.Fatal(got)
	}
	if got := TabTitle("Keenetic Viva", true, false); got != "Loft" {
		t.Fatal(got)
	}
	if got := TabTitle("  \n", false, false); got != "Loft" {
		t.Fatal(got)
	}
	v := captionValue([]byte(`{"template":"default","value":"Keenetic Viva"}`))
	if v != "Keenetic Viva" {
		t.Fatal(v)
	}
	text := "              template: default\n                 value: Keenetic Peak\n"
	if captionValue([]byte(text)) != "Keenetic Peak" {
		t.Fatal(captionValue([]byte(text)))
	}
	env := []byte(`{"NDW_HIDE_TITLE_PREFIX":"0","NDW_TITLE_REVERSE_PREFIX_SUFFIX":"1","OTHER":"1"}`)
	if envOn(env, "NDW_HIDE_TITLE_PREFIX") || !envOn(env, "NDW_TITLE_REVERSE_PREFIX_SUFFIX") {
		t.Fatal("flags")
	}
	rows := []byte(`[{"name":"NDW_HIDE_TITLE_PREFIX","value":"1"}]`)
	if !envOn(rows, "NDW_HIDE_TITLE_PREFIX") {
		t.Fatal("rows")
	}
	if !envOn([]byte("NDW_HIDE_TITLE_PREFIX: 1\n"), "NDW_HIDE_TITLE_PREFIX") {
		t.Fatal("text")
	}
	if envOn([]byte("NDW_HIDE_TITLE_PREFIX: 0\n"), "NDW_HIDE_TITLE_PREFIX") {
		t.Fatal("off")
	}
}

// TestIPK checks the outer Entware shape: a gzip tar whose members are
// ./debian-binary, ./data.tar.gz, ./control.tar.gz, in that order.
func TestIPK(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "t.ipk")
	err := WriteIPK(path, IPKMeta{
		Version: "1.0.32", Arch: "aarch64-3.10",
		Bin: []byte("abc"), Init: []byte("#!/bin/sh\n"), Sample: []byte("connections: []\n"),
		Prerm: []byte("#!/bin/sh\n"), Postinst: []byte("#!/bin/sh\n"),
	})
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) < 2 || b[0] != 0x1f || b[1] != 0x8b {
		t.Fatal("gzip magic")
	}
	names := outerNames(t, b)
	if strings.Join(names, ",") != "./debian-binary,./data.tar.gz,./control.tar.gz" {
		t.Fatal(names)
	}
	if string(outerMember(t, b, "./debian-binary")) != "2.0\n" {
		t.Fatal("debian-binary")
	}
}

// TestIPKConffiles checks that the package marks client.yaml as a conffile
// (so opkg preserves operator edits on upgrade) and actually ships that
// file, seeded from the sample.
func TestIPKConffiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "t.ipk")
	sample := []byte("connections: []\n")
	if err := WriteIPK(path, IPKMeta{
		Version: "1.0.35", Arch: "aarch64-3.10",
		Bin: []byte("abc"), Init: []byte("#!/bin/sh\n"), Sample: sample,
		Prerm: []byte("#!/bin/sh\n"), Postinst: []byte("#!/bin/sh\n"),
	}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// control.tar.gz lists /opt/etc/loft/client.yaml in conffiles.
	ctrl := tarMembers(t, outerMember(t, b, "./control.tar.gz"))
	if got := strings.TrimSpace(string(ctrl["conffiles"])); got != "/opt/etc/loft/client.yaml" {
		t.Fatalf("conffiles = %q", got)
	}
	// data.tar.gz ships the tracked config, with the sample's content.
	data := tarMembers(t, outerMember(t, b, "./data.tar.gz"))
	if _, ok := data["opt/etc/loft/client.yaml"]; !ok {
		t.Fatal("client.yaml not shipped")
	}
	if !bytes.Equal(data["opt/etc/loft/client.yaml"], sample) {
		t.Fatal("client.yaml not seeded from sample")
	}
}

// outerNames is the member order of an Entware gzip-tar package.
func outerNames(t *testing.T, ipk []byte) []string {
	t.Helper()
	tr := outerTar(t, ipk)
	var names []string
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return names
		}
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, h.Name)
	}
}

// outerMember returns one outer gzip-tar member by the name opkg sees.
func outerMember(t *testing.T, ipk []byte, want string) []byte {
	t.Helper()
	tr := outerTar(t, ipk)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			t.Fatalf("member %s not found", want)
		}
		if err != nil {
			t.Fatal(err)
		}
		if h.Name == want {
			b, err := io.ReadAll(tr)
			if err != nil {
				t.Fatal(err)
			}
			return b
		}
	}
}

func outerTar(t *testing.T, ipk []byte) *tar.Reader {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(ipk))
	if err != nil {
		t.Fatal(err)
	}
	return tar.NewReader(gz)
}

// tarMembers gunzips a .tar.gz and returns every regular file's body by name.
func tarMembers(t *testing.T, gzBody []byte) map[string][]byte {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(gzBody))
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	out := map[string][]byte{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			b, _ := io.ReadAll(tr)
			out[h.Name] = b
		}
	}
	return out
}

// TestRedact hides a member key, a UUID, a trojan userinfo secret, and user:password.
func TestRedact(t *testing.T) {
	s := Redact("loft://lt_abcdefgh@edge.example.com 550e8400-e29b-41d4-a716-446655440000")
	if strings.Contains(s, "lt_abcdefgh") || strings.Contains(s, "550e8400") {
		t.Fatal(s)
	}
	s = Redact("trojan://s3cret@edge.example.com sstp://u:p@h")
	if strings.Contains(s, "s3cret") || strings.Contains(s, "u:p") {
		t.Fatal(s)
	}
}

// TestSnapPath rejects a path that leaves the state directory and round-trips a snap.
func TestSnapPath(t *testing.T) {
	dir := t.TempDir()
	if snapPath(dir, "../etc/passwd") != "" || snapPath(dir, "ab/cd") != "" {
		t.Fatal("traversal")
	}
	p := snapPath(dir, "ab")
	if p == "" || filepath.Dir(p) != dir {
		t.Fatal(p)
	}
	if err := writeSnap("", Snap{State: "error"}); err == nil {
		t.Fatal("empty path")
	}
	if err := writeSnap(p, Snap{State: "up"}); err != nil {
		t.Fatal(err)
	}
	if readSnap(p).State != "up" || readSnap("").State != "" {
		t.Fatal(readSnap(p))
	}
}

func TestSessionErrorSnapshot(t *testing.T) {
	file := snapPath(t.TempDir(), "example")
	lv := &live{path: file}
	lv.fail(fmt.Errorf("private command: token=private-text %w", context.DeadlineExceeded))
	if got := readSnap(file); got.State != "error" || got.Err != "timeout" {
		t.Fatalf("unexpected status: %+v", got)
	}
	if err := writeSnap(file, Snap{State: "error", Err: "sstp://admin:secret@router/ lt_abcdefgh"}); err != nil {
		t.Fatal(err)
	}
	got := readSnap(file)
	if strings.Contains(got.Err, "secret") || strings.Contains(got.Err, "lt_abcdefgh") {
		t.Fatal("unredacted error in snapshot")
	}
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0077 != 0 {
		t.Fatal("other users can read the snapshot")
	}
}
