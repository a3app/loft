package adm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/a3app/loft/server/panel/admproto"
	"github.com/a3app/loft/server/panel/backup"
)

func TestBackupRotationAfterHostChange(t *testing.T) {
	dir := t.TempDir()
	const current = "loft-a-20261227-040000.lpbak"
	for _, name := range []string{current, "loft-z-20261226-040000.lpbak", "loft-z-20261225-040000.lpbak", "loft-z-20261227-040001-before-restore.lpbak"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("archive"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	prune(dir, 2, current)
	files := listCopies(dir)
	if len(files) != 3 || files[1].Name != current || files[2].Name != "loft-z-20261226-040000.lpbak" {
		t.Fatalf("rotation: %+v", files)
	}
}

func TestStageHistory(t *testing.T) {
	stage := t.TempDir()
	dir := filepath.Join(stage, "panel/var/lib/loft-panel")
	path := filepath.Join(dir, "backup.json")
	current := backup.RestoreRun("live", "admin", time.Now(), "copy.lpbak", []string{"panel"})
	if err := stageHistory(stage, current); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("created a panel directory absent from the archive")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, want := range []int{1, backup.HistoryLimit} {
		if want > 1 {
			rows := strings.Repeat(`{"id":"done","ok":true},`, backup.HistoryLimit)
			if err := os.WriteFile(path, []byte(`{"runs":[`+rows+`{"id":"oldest"}]}`), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		for range 2 {
			if err := stageHistory(stage, current); err != nil {
				t.Fatal(err)
			}
		}
		var c struct{ Runs []backup.Run }
		b, err := os.ReadFile(path)
		if err != nil || json.Unmarshal(b, &c) != nil || len(c.Runs) != want || c.Runs[0].Job != "live" {
			t.Fatalf("unexpected staged history: %d rows, %v", len(c.Runs), err)
		}
	}
	for _, bad := range []string{"null", "{", `{"runs":"invalid"}`} {
		if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := stageHistory(stage, current); err == nil {
			t.Fatalf("accepted malformed history %q", bad)
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".target", []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("backup.json.target", path); err != nil {
		t.Fatal(err)
	}
	if err := stageHistory(stage, current); err == nil {
		t.Fatal("accepted a symlink for backup.json")
	}
}

func TestBackupRestore(t *testing.T) {
	o, host := pkgOps(t)
	o.Etc = filepath.Join(o.Root, "etc/loft")
	o.NginxSite = filepath.Join(o.Root, "etc/nginx/site")
	o.PanelEnv = filepath.Join(o.Root, "etc/loft-panel/panel.env")
	o.NginxTest = func() error { return nil }
	for _, u := range []string{"loft-node", "postfix", "dovecot", "opendkim", "loft-panel-adm", "loft-panel"} {
		host.active[u] = "active"
	}
	const config = "role controller\nadvertise https://example.net\n"
	ctx := context.Background()
	o.PanelEtc = filepath.Join(o.Root, "etc/loft-panel")
	put := func(p, s string) {
		os.MkdirAll(filepath.Dir(filepath.Join(o.Root, p)), 0o755)
		os.WriteFile(filepath.Join(o.Root, p), []byte(s), 0o640)
	}
	get := func(p string) string { b, _ := os.ReadFile(filepath.Join(o.Root, p)); return string(b) }
	put("/var/lib/loft/network.conf", "network main\n")
	put("/etc/loft/node.conf", config)
	put("/var/lib/loft-panel/users.json", `{"v":1}`)
	const history = "/var/lib/loft-panel/backup.json"
	put(history, `{"schedule":"weekly","keep":9,"last_auto":"2026-03-01T04:00:00Z","runs":[
		{"id":"scheduled","kind":"backup","by":"schedule","job":"origin"},
		{"id":"remote","kind":"backup","upload":true},
		{"id":"success","kind":"backup","ok":true},
		{"id":"failure","kind":"restore","error":"real failure"}]}`)
	put("/var/vmail/example.net/a/Maildir/new/1", "letter")

	if _, err := o.BackupRun(ctx, "t", admproto.BackupJob{Parts: []string{"node", "panel"}}); err == nil {
		t.Fatal("a backup without a recovery key")
	}
	phrase := backup.NewPhrase()
	k, _ := backup.NewKey(phrase)
	if _, err := o.BackupKeySet(ctx, admproto.BackupKey{Public: k.Public, Salt: k.Salt}); err != nil {
		t.Fatal(err)
	}
	if _, err := o.BackupRun(ctx, "t", admproto.BackupJob{Parts: []string{"mail"}}); err == nil {
		t.Fatal("a copy without the node and the panel")
	}
	if _, err := o.BackupRun(ctx, "t", admproto.BackupJob{Parts: []string{"node", "panel"}, Dir: "/etc/x", Keep: 3}); err == nil {
		t.Fatal("a store in /etc")
	}

	var log bytes.Buffer
	j := admproto.Job{Kind: "backup", Backup: &admproto.BackupJob{Parts: []string{"node", "panel", "mail"}, Dir: "/srv/copies", Keep: 2}}
	r := &runner{o: o, j: &j, w: &log}
	if err := r.backup(ctx, j.Backup); err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}
	name := j.Backup.Name
	if !backupNameRe.MatchString(name) || get("/srv/copies/"+name) == "" {
		t.Fatalf("copy %q not in the store", name)
	}
	if b := get("/var/lib/loft-panel/backup/" + name); strings.Contains(b, "role controller") || !strings.HasPrefix(b, backup.Magic) {
		t.Fatal("the copy is not encrypted")
	}
	st, _ := o.BackupState(ctx)
	if len(st.Local) != 1 || st.Key == nil {
		t.Fatalf("state: %+v", st)
	}

	// Things change, then the copy comes back.
	put(history, `{"schedule":"off"}`)
	put("/etc/loft/node.conf", "broken\n")
	put("/var/lib/loft/extra", "x")
	os.Remove(filepath.Join(o.Root, "/var/vmail/example.net/a/Maildir/new/1"))
	if _, err := o.BackupRestore(ctx, "t", admproto.BackupJob{Parts: []string{"node"}, File: "../../etc/passwd", Phrase: phrase}); err == nil {
		t.Fatal("a path outside the copies")
	}
	jr := admproto.Job{ID: "current", By: "admin", Started: time.Now().UTC(), Kind: "restore", Backup: &admproto.BackupJob{Parts: []string{"node", "mail"}, File: name}}
	r = &runner{o: o, j: &jr, w: &log}
	if err := r.restore(ctx, jr.Backup, backup.NewPhrase()); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("another phrase: %v", err)
	}
	if get("/etc/loft/node.conf") != "broken\n" {
		t.Fatal("a failed restore changed the server")
	}
	if err := r.restore(ctx, jr.Backup, phrase); err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}
	if get("/etc/loft/node.conf") != config || get("/var/vmail/example.net/a/Maildir/new/1") != "letter" {
		t.Fatal("not restored")
	}
	if get("/var/lib/loft/extra") != "" {
		t.Fatal("a restored part keeps files the copy did not have")
	}
	if get("/var/lib/loft-panel/users.json") != `{"v":1}` {
		t.Fatal("a part not asked for was touched")
	}
	if !strings.HasSuffix(jr.Backup.Pre, "-before-restore.lpbak") || get("/var/lib/loft-panel/backup/"+jr.Backup.Pre) == "" {
		t.Fatalf("no copy of the state before: %q", jr.Backup.Pre)
	}
	if _, err := os.Stat(filepath.Join(o.Root, "/etc/loft.before-restore")); err == nil {
		t.Fatal("the old state is left beside")
	}
	if get(history) != `{"schedule":"off"}` {
		t.Fatal("restoring only node and mail changed panel history")
	}
	t.Run("panel keeps archives", func(t *testing.T) {
		var starts []string
		original := o.Systemctl
		defer func() { o.Systemctl = original }()
		o.Systemctl = func(ctx context.Context, args ...string) (string, error) {
			if (args[0] == "start" || args[0] == "restart") && (args[1] == "loft-panel" || args[1] == "loft-panel-adm") {
				starts = append(starts, args[1])
			}
			return original(ctx, args...)
		}
		put("/var/lib/loft-panel/users.json", `{"v":2}`)
		b := &admproto.BackupJob{Parts: []string{"panel"}, File: name}
		if err := r.restore(ctx, b, phrase); err != nil {
			t.Fatal(err)
		}
		if strings.Join(starts, ",") != "loft-panel-adm,loft-panel" {
			t.Fatalf("unexpected panel start sequence: %v", starts)
		}
		var c struct {
			Schedule string
			Keep     int
			LastAuto string `json:"last_auto"`
			Runs     []backup.Run
		}
		if err := json.Unmarshal([]byte(get(history)), &c); err != nil {
			t.Fatal(err)
		}
		if c.Schedule != "weekly" || c.Keep != 9 || c.LastAuto != "2026-03-01T04:00:00Z" || len(c.Runs) != 3 {
			t.Fatalf("restored settings and history: %+v", c)
		}
		first := c.Runs[0]
		if first.Kind != "restore" || first.Job != jr.ID || first.OK || first.By != jr.By || !first.At.Equal(jr.Started) || first.Name != name || strings.Join(first.Parts, ",") != "panel" {
			t.Fatalf("current restore: %+v", first)
		}
		if c.Runs[1].ID != "success" || !c.Runs[1].OK || c.Runs[2].ID != "failure" || c.Runs[2].Error != "real failure" {
			t.Fatalf("lost completed history: %+v", c.Runs)
		}
		if get("/var/lib/loft-panel/users.json") != `{"v":1}` || get("/var/lib/loft-panel/backup/"+name) == "" || get("/var/lib/loft-panel/backup/"+b.Pre) == "" {
			t.Fatalf("panel data: %q, original bytes: %d, before-restore bytes: %d, %s", get("/var/lib/loft-panel/users.json"), len(get("/var/lib/loft-panel/backup/"+name)), len(get("/var/lib/loft-panel/backup/"+b.Pre)), b.Pre)
		}
	})
	for _, action := range []string{"stop", "start", "restart", "is-active"} {
		t.Run(action, func(t *testing.T) {
			resumed := false
			o.Systemctl = func(ctx context.Context, args ...string) (string, error) {
				if args[0] == "start" && args[1] == "loft-node" {
					resumed = true
				}
				if args[0] == action && (action != "stop" || args[1] == "postfix") {
					if action == "is-active" {
						return "inactive", nil
					}
					return "", errors.New("simulated failure")
				}
				return host.systemctl(ctx, args...)
			}
			err := r.restore(ctx, jr.Backup, phrase)
			if err == nil {
				t.Fatalf("reported success on %s failure", action)
			}
			if action == "stop" && !resumed {
				t.Fatal("did not resume services after partial stop")
			}
			if action == "start" && (!strings.Contains(err.Error(), "postfix") || !strings.Contains(err.Error(), "loft-node")) {
				t.Fatal(err)
			}
		})
	}
}
