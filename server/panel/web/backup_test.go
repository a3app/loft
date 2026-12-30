package web

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/a3app/loft/server/panel/admproto"
	"github.com/a3app/loft/server/panel/backup"
)

// fakeS3 keeps objects in memory and insists on a signature with the region
// it names in its first refusal, as real ones do.
type fakeS3 struct {
	mu   sync.Mutex
	objs map[string][]byte
	auth []string
}

func (f *fakeS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	a := r.Header.Get("Authorization")
	f.auth = append(f.auth, a)
	if !strings.Contains(a, "/eu-west-9/s3/aws4_request") {
		w.WriteHeader(400)
		io.WriteString(w, `<Error><Code>AuthorizationHeaderMalformed</Code><Message>the region 'us-east-1' is wrong; expecting 'eu-west-9'</Message></Error>`)
		return
	}
	key := strings.TrimPrefix(r.URL.Path, "/bkt/")
	switch {
	case r.Method == "PUT":
		b, _ := io.ReadAll(r.Body)
		f.objs[key] = b
	case r.Method == "DELETE":
		delete(f.objs, key)
	case r.Method == "GET" && r.URL.Query().Get("list-type") == "2":
		var keys []string
		for k := range f.objs {
			if strings.HasPrefix(k, r.URL.Query().Get("prefix")) {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		io.WriteString(w, "<ListBucketResult>")
		for _, k := range keys {
			io.WriteString(w, "<Contents><Key>"+k+"</Key><Size>"+strconv.Itoa(len(f.objs[k]))+"</Size><LastModified>2026-10-20T10:00:00Z</LastModified></Contents>")
		}
		io.WriteString(w, "<IsTruncated>false</IsTruncated></ListBucketResult>")
	case r.Method == "GET":
		b, okk := f.objs[key]
		if !okk {
			w.WriteHeader(404)
			return
		}
		w.Write(b)
	}
}

func TestS3Store(t *testing.T) {
	f := &fakeS3{objs: map[string][]byte{}}
	ts := httptest.NewServer(f)
	defer ts.Close()
	st, err := cleanStore(backupStore{Kind: "s3", Endpoint: ts.URL, Bucket: "bkt/loft", AccessKey: "AK", SecretKey: "SK"})
	if err != nil || st.Bucket != "bkt" || st.Prefix != "loft" {
		t.Fatalf("%+v %v", st, err)
	}
	d, err := newS3(st)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := d.Check(ctx); err != nil {
		t.Fatal(err)
	}
	if d.region != "eu-west-9" {
		t.Fatalf("region not learnt: %s", d.region)
	}
	if _, left := f.objs["loft/.loft-probe"]; left {
		t.Fatal("the probe stays behind")
	}
	s := &Server{}
	s.SetBackupDir(t.TempDir())
	os.MkdirAll(s.backupPath("backup"), 0o700)
	for _, n := range []string{"loft-h-20261018-040000.lpbak", "loft-h-20261019-040000.lpbak", "loft-h-20261020-040000.lpbak"} {
		os.WriteFile(filepath.Join(s.backupPath("backup"), n), []byte("LOFTBAK1 "+n), 0o600)
		if err := s.carry(ctx, st, n, 2); err != nil {
			t.Fatal(err)
		}
	}
	l, _ := d.List(ctx)
	if len(l) != 2 || l[0].Name != "loft-h-20261020-040000.lpbak" {
		t.Fatalf("keep 2, newest first: %+v", l)
	}
	rc, err := d.Get(ctx, l[0].Name)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(rc)
	if string(b) != "LOFTBAK1 loft-h-20261020-040000.lpbak" {
		t.Fatalf("got %q", b)
	}
	for _, a := range f.auth {
		if strings.Contains(a, "SK") {
			t.Fatal("the secret key on the wire")
		}
	}
}

func TestStoreChecks(t *testing.T) {
	for _, bad := range []backupStore{
		{Kind: "s3", Endpoint: "https://s3.example.net", Bucket: "", AccessKey: "a"},
		{Kind: "s3", Endpoint: "http://169.254.169.254", Bucket: "bkt", AccessKey: "a", SecretKey: "s"},
		{Kind: "s3", Endpoint: "https://x@s3.example.net", Bucket: "bkt", AccessKey: "a", SecretKey: "s"},
		{Kind: "s3", Endpoint: "ftp://s3.example.net", Bucket: "bkt", AccessKey: "a", SecretKey: "s"},
		{Kind: "s3", Endpoint: "https://s3.example.net", Bucket: "bk", AccessKey: "a", SecretKey: "s"},
		{Kind: "sftp", Host: "h"},
		{Kind: "dir", Dir: "relative"},
		{Kind: "ftp"},
	} {
		if _, err := cleanStore(bad); err == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
	if !covers("203.0.113.0/24", "203.0.113.9") || covers("203.0.113.0/24", "198.51.100.1") || !covers("198.51.100.1", "198.51.100.1") {
		t.Fatal("covers")
	}
	if s3DialIP(net.ParseIP("169.254.169.254")) || s3DialIP(net.ParseIP("::ffff:169.254.169.254")) || s3DialIP(net.IPv4zero) {
		t.Fatal("link-local and unspecified")
	}
	if !s3DialIP(net.IPv4(127, 0, 0, 1)) || !s3DialIP(net.IPv4(10, 0, 0, 5)) || !s3DialIP(net.IPv4(203, 0, 113, 10)) {
		t.Fatal("loopback, LAN and public")
	}
}

func TestCopyIn(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "backup")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(root, "secret")
	if err := os.WriteFile(secret, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	good := "loft-h-20261021-040000.lpbak"
	want, err := filepath.Abs(filepath.Join(dir, good))
	if err != nil {
		t.Fatal(err)
	}
	want = filepath.Clean(want)
	got, err := copyIn(dir, good)
	if err != nil || got != want {
		t.Fatalf("copyIn(%q) = %q %v, want %q", good, got, err, want)
	}
	before := "loft-h-20261021-040000-before-restore.lpbak"
	if _, err := copyIn(dir, before); err != nil {
		t.Fatalf("before-restore: %v", err)
	}
	part, err := fileIn(dir, "."+good+".part")
	if err != nil || filepath.Base(part) != "."+good+".part" {
		t.Fatalf("part: %q %v", part, err)
	}
	for _, name := range []string{
		"",
		"..",
		"../evil",
		"/etc/passwd",
		"foo/../../outside",
		"upload.lpbak",
		"loft-h-20261021-040000.lpbak/../x",
		"loft-..-20261021-040000.lpbak",
		"loft-h-20261021-040000.lpbak\x00",
	} {
		if _, err := copyIn(dir, name); err == nil {
			t.Fatalf("copyIn(%q) accepted", name)
		}
	}
	if _, err := fileIn(dir, "../."+good+".part"); err == nil {
		t.Fatal("fileIn accepted a parent path")
	}
	if b, err := os.ReadFile(secret); err != nil || string(b) != "keep" {
		t.Fatalf("secret mutated: %s %v", b, err)
	}
	filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			t.Fatal(err)
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			t.Fatal(err)
		}
		switch rel {
		case ".", "backup", "secret":
			return nil
		}
		t.Fatalf("extra path %q", rel)
		return nil
	})
}

type scheduleAdm struct {
	key            *admproto.BackupKey
	job            *admproto.Job
	checks, starts int
}

func (a *scheduleAdm) Call(_ context.Context, op string, _, out any) error {
	switch op {
	case admproto.OpBackupState:
		a.checks++
		out.(*admproto.BackupState).Key = a.key
	case admproto.OpMail:
	case admproto.OpBackupRun:
		a.starts++
		out.(*admproto.Job).ID = "scheduled"
	case admproto.OpJobGet:
		if a.job != nil {
			*out.(*admproto.Job) = *a.job
			return nil
		}
		*out.(*admproto.Job) = admproto.Job{ID: "scheduled", State: "done", Backup: &admproto.BackupJob{Name: "scheduled.lpbak", Size: 1}}
	default:
		return errors.New("unexpected operation " + op)
	}
	return nil
}

func TestRestoreHistoryAfterRestart(t *testing.T) {
	for _, tt := range []struct{ id, state, failure, want string }{
		{"restore", "done", "", ""},
		{"restore", "failed", "could not start service", "could not start service"},
		{"another", "done", "", "the job was replaced by another one"},
	} {
		t.Run(tt.id+"-"+tt.state, func(t *testing.T) {
			dir := t.TempDir()
			run := backup.RestoreRun("restore", "user", time.Now(), "copy.lpbak", []string{"panel"})
			before := &Server{}
			before.SetBackupDir(dir)
			if err := before.recordBackup(run, true); err != nil {
				t.Fatal(err)
			}
			a := &scheduleAdm{job: &admproto.Job{ID: tt.id, State: tt.state, Error: tt.failure}}
			s := &Server{Adm: func(string) Adm { return a }}
			s.SetBackupDir(dir)
			s.followBackups(context.Background())
			s.followBackups(context.Background())
			got := s.loadBackup().Runs
			if len(got) != 1 || got[0].ID != run.ID || got[0].Pending() || got[0].OK != (tt.want == "") || got[0].Error != tt.want {
				t.Fatalf("finished restore: %+v", got)
			}
		})
	}
}

func TestScheduleWaitsForRecoveryKey(t *testing.T) {
	a := &scheduleAdm{}
	s := &Server{Adm: func(string) Adm { return a }}
	s.SetBackupDir(t.TempDir())
	due := time.Date(2026, 1, 4, 4, 0, 0, 0, time.UTC)
	tick := func(offset time.Duration) { s.watchBackupsAt(context.Background(), due.Add(offset)) }
	tick(-time.Minute)
	if a.checks != 0 {
		t.Fatal("checked before the scheduled hour")
	}
	tick(0)
	if c := s.loadBackup(); a.checks != 1 || a.starts != 0 || !c.LastAuto.IsZero() || len(c.Runs) != 0 {
		t.Fatal("an incomplete setup must leave the schedule pending")
	}
	a.key = &admproto.BackupKey{Set: due}
	tick(time.Minute)
	for deadline := time.Now().Add(3 * time.Second); ; {
		s.bk.mu.Lock()
		c := s.loadBackup()
		done := !s.bk.busy && len(c.Runs) == 1 && c.Runs[0].OK
		s.bk.mu.Unlock()
		if done {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("scheduled copy did not finish")
		}
		time.Sleep(10 * time.Millisecond)
	}
	tick(2 * time.Minute)
	if a.starts != 1 {
		t.Fatalf("started %d jobs", a.starts)
	}
}

type mailLookupFailure struct{ t *testing.T }

func (a mailLookupFailure) Call(_ context.Context, op string, _, _ any) error {
	if op != admproto.OpMail {
		a.t.Fatalf("unexpected operation %s", op)
	}
	return errors.New("temporary mail error")
}

func TestBackupMailLookupFailure(t *testing.T) {
	s := &Server{Adm: func(string) Adm { return mailLookupFailure{t} }}
	s.SetBackupDir(t.TempDir())
	if _, err := s.startBackup(context.Background(), "schedule", false); err == nil {
		t.Fatal("missing error")
	}
	c := s.loadBackup()
	if len(c.Runs) != 1 || c.Runs[0].OK || !strings.Contains(c.Runs[0].Error, "temporary mail error") {
		t.Fatalf("%+v", c.Runs)
	}
}

func TestResumeUpload(t *testing.T) {
	for _, mode := range []string{"local", "delivered", "partial", "missing"} {
		t.Run(mode, func(t *testing.T) {
			const name = "loft-h-20261020-040000.lpbak"
			f := &fakeS3{objs: map[string][]byte{}}
			ts := httptest.NewServer(f)
			defer ts.Close()
			st := backupStore{ID: "archive", Kind: "s3", Endpoint: ts.URL, Bucket: "bkt", Region: "eu-west-9", AccessKey: "test", SecretKey: "test"}
			s := &Server{}
			dir := t.TempDir()
			s.SetBackupDir(dir)
			if mode == "local" || mode == "partial" {
				os.MkdirAll(s.backupPath("backup"), 0700)
				os.WriteFile(filepath.Join(s.backupPath("backup"), name), []byte("x"), 0600)
			}
			if mode == "partial" {
				f.objs[name] = []byte{}
			}
			if mode == "delivered" {
				f.objs[name] = []byte("x")
			}
			c := backupConf{Schedule: "off", Keep: 2, Stores: []backupStore{st}, Runs: []backupRun{{ID: "run", Name: name, Size: 1, Kind: "backup", Store: st.ID, Upload: true, OK: true}}}
			if err := s.saveBackup(c); err != nil {
				t.Fatal(err)
			}
			s = &Server{}
			s.SetBackupDir(dir)
			s.followBackups(context.Background())
			r := s.loadBackup().Runs[0]
			if r.Pending() || r.OK != (mode != "missing") || (!r.OK && r.Error == "") {
				t.Fatalf("%+v", r)
			}
			if mode == "missing" {
				if err := os.MkdirAll(s.backupPath("backup"), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(s.backupPath("backup"), name), []byte("x"), 0600); err != nil {
					t.Fatal(err)
				}
				if retry, err := s.requeueBackup(r.ID); err != nil || !retry.Upload || retry.OK || retry.Error != "" {
					t.Fatalf("retry: %+v %v", retry, err)
				}
				if _, err := s.requeueBackup(r.ID); err == nil {
					t.Fatal("duplicate retry")
				}
				s.followBackups(context.Background())
				r = s.loadBackup().Runs[0]
				if !r.OK || r.Pending() {
					t.Fatalf("delivery after retry: %+v", r)
				}
			}
			if _, err := s.requeueBackup(r.ID); err == nil {
				t.Fatal("retried a completed run")
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			if r.OK && string(f.objs[name]) != "x" {
				t.Fatal("file not delivered")
			}
		})
	}
}
