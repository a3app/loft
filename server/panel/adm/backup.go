package adm

// This file handles encrypted backups ("copies", .lpbak files) of the node,
// the panel and optionally the mail server. The first half is the request
// side (set the recovery key, list copies, start a backup or restore job);
// the second half, after "the job", runs inside the job unit (runjob.go).
// Encryption and the archive format live in server/panel/backup.

import (
	"archive/tar"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/a3app/loft/server/panel/admproto"
	"github.com/a3app/loft/server/panel/backup"
)

// Backups. The helper only checks requests and starts the job; the job
// (root, outside the sandbox) makes the copy into the panel's backup
// directory, which the panel reads to carry it to S3 or SFTP, or restores
// one. The recovery key's public half is all the server keeps.

const (
	backupLocal = "/var/lib/loft-panel/backup"
	panelUser   = "loft-panel"
)

var (
	backupNameRe = regexp.MustCompile(`^loft-[a-z0-9.-]{1,100}-\d{8}-\d{6}(-before-restore)?\.lpbak$`)
	backupDirRe  = regexp.MustCompile(`^/[A-Za-z0-9._/-]{1,200}$`)
)

// backupKeyFile holds the public half of the recovery key (never the
// phrase itself), so the server can encrypt copies it cannot decrypt.
func (o *Ops) backupKeyFile() string {
	return filepath.Join(firstNonEmpty(o.PanelEtc, "/etc/loft-panel"), "backup-key.json")
}

// readBackupKey loads the stored recovery key; nil with no error means no
// recovery phrase has been set yet.
func (o *Ops) readBackupKey() (*admproto.BackupKey, error) {
	b, err := os.ReadFile(o.backupKeyFile())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var k admproto.BackupKey
	return &k, json.Unmarshal(b, &k)
}

// BackupKeySet keeps the public half of a new recovery key. Copies made
// before stay readable with the old phrase only.
func (o *Ops) BackupKeySet(ctx context.Context, k admproto.BackupKey) (admproto.BackupState, error) {
	pub, err := base64.StdEncoding.DecodeString(k.Public)
	salt, err2 := base64.StdEncoding.DecodeString(k.Salt)
	if err != nil || err2 != nil || len(pub) != 32 || len(salt) != 16 {
		return admproto.BackupState{}, errors.New("bad backup key")
	}
	k.Set = time.Now().UTC()
	b, _ := json.MarshalIndent(k, "", "  ")
	if err := os.MkdirAll(filepath.Dir(o.backupKeyFile()), 0o755); err != nil {
		return admproto.BackupState{}, err
	}
	if err := storeWrite(o.backupKeyFile(), append(b, '\n'), 0o600); err != nil {
		return admproto.BackupState{}, err
	}
	return o.BackupState(ctx)
}

// BackupState is the key and the copies in the local directory.
func (o *Ops) BackupState(ctx context.Context) (admproto.BackupState, error) {
	st := admproto.BackupState{Local: listCopies(o.sys(backupLocal))}
	k, err := o.readBackupKey()
	st.Key = k
	return st, err
}

// listCopies lists the copies in dir, newest first. Only files named like a
// copy count; anything else in the directory is ignored.
func listCopies(dir string) []admproto.BackupFile {
	out := []admproto.BackupFile{}
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if !backupNameRe.MatchString(e.Name()) {
			continue
		}
		if fi, err := e.Info(); err == nil && fi.Mode().IsRegular() {
			out = append(out, admproto.BackupFile{Name: e.Name(), Size: fi.Size(), At: fi.ModTime().UTC()})
		}
	}
	admproto.SortBackupFiles(out)
	return out
}

// checkParts checks the part names (node, panel, mail, ...) a job asks for.
// For a backup (backupSide) the node and panel parts are required, because
// every copy must be able to bring the server back on its own.
func checkParts(parts []string, backupSide bool) error {
	if len(parts) == 0 {
		return errors.New("choose what to restore")
	}
	for _, p := range parts {
		if _, ok := backup.PartByName(p); !ok {
			return fmt.Errorf("unknown part %q", p)
		}
	}
	if backupSide && (!slices.Contains(parts, "node") || !slices.Contains(parts, "panel")) {
		return errors.New("a copy always holds the node and the panel")
	}
	return nil
}

// checkStoreDir refuses system directories as a store: a copy written into
// /etc or the node's own directory would be restored into itself.
func checkStoreDir(d string) error {
	d = filepath.Clean(d)
	if !backupDirRe.MatchString(d) || strings.Contains(d, "..") {
		return fmt.Errorf("%q is not a directory path", d)
	}
	for _, bad := range []string{"/", "/etc", "/usr", "/bin", "/sbin", "/lib", "/boot", "/proc", "/sys", "/dev", "/run", "/var/lib/loft", "/var/lib/loft-panel", "/var/vmail", "/tmp"} {
		if d == bad || (bad != "/" && strings.HasPrefix(d, bad+"/")) {
			return fmt.Errorf("%s cannot hold copies", d)
		}
	}
	return nil
}

// BackupRun starts a backup.
func (o *Ops) BackupRun(ctx context.Context, by string, b admproto.BackupJob) (admproto.Job, error) {
	if err := checkParts(b.Parts, true); err != nil {
		return admproto.Job{}, err
	}
	if b.Dir != "" {
		if err := checkStoreDir(b.Dir); err != nil {
			return admproto.Job{}, err
		}
		if b.Keep < 1 || b.Keep > 1000 {
			return admproto.Job{}, errors.New("keep 1 to 1000 copies")
		}
	}
	if k, err := o.readBackupKey(); err != nil || k == nil {
		return admproto.Job{}, errors.New("set a recovery phrase first")
	}
	b.File, b.Phrase, b.Name, b.Size, b.Pre = "", "", "", 0, ""
	return o.startJob(ctx, admproto.Job{Kind: "backup", By: by, Backup: &b})
}

// BackupRestore starts a restore.
func (o *Ops) BackupRestore(ctx context.Context, by string, b admproto.BackupJob) (admproto.Job, error) {
	if err := checkParts(b.Parts, false); err != nil {
		return admproto.Job{}, err
	}
	if _, err := o.copyPath(b.File); err != nil {
		return admproto.Job{}, err
	}
	if len(backup.NormPhrase(b.Phrase)) < 20 {
		return admproto.Job{}, errors.New("the recovery phrase is too short")
	}
	b.Dir, b.Keep, b.Name, b.Size, b.Pre = "", 0, "", 0, ""
	return o.startJob(ctx, admproto.Job{Kind: "restore", By: by, Backup: &b})
}

// copyPath is a copy's file: a name in the local directory, or a path in a
// directory store.
func (o *Ops) copyPath(f string) (string, error) {
	if backupNameRe.MatchString(f) || f == "upload.lpbak" {
		return o.sys(filepath.Join(backupLocal, f)), nil
	}
	if filepath.IsAbs(f) && backupNameRe.MatchString(filepath.Base(f)) && checkStoreDir(filepath.Dir(f)) == nil {
		return o.sys(f), nil
	}
	return "", fmt.Errorf("%q is not a copy", f)
}

// BackupDir lists the copies in a directory store, creating it.
func (o *Ops) BackupDir(ctx context.Context, d admproto.BackupDir) ([]admproto.BackupFile, error) {
	if err := checkStoreDir(d.Dir); err != nil {
		return nil, err
	}
	dir := filepath.Clean(d.Dir)
	out, err := o.host(ctx, "sh", "-c", "install -d -m 0700 "+shq(dir)+" && test -w "+shq(dir)+" && find "+shq(dir)+
		" -maxdepth 1 -name 'loft-*.lpbak' -printf '%f\\t%s\\t%T@\\n'")
	if err != nil {
		return nil, fmt.Errorf("%s: %v", dir, err)
	}
	list := []admproto.BackupFile{}
	for _, ln := range strings.Split(out, "\n") {
		f := strings.Split(strings.TrimSpace(ln), "\t")
		if len(f) != 3 || !backupNameRe.MatchString(f[0]) {
			continue
		}
		size, _ := strconv.ParseInt(f[1], 10, 64)
		sec, _ := strconv.ParseFloat(f[2], 64)
		list = append(list, admproto.BackupFile{Name: f[0], Size: size, At: time.Unix(int64(sec), 0).UTC()})
	}
	admproto.SortBackupFiles(list)
	return list, nil
}

/* ── the job ── */

// move renames, or moves across filesystems (/etc and /var may differ).
func (r *runner) move(ctx context.Context, src, dst string) error {
	err := os.Rename(src, dst)
	if errors.Is(err, syscall.EXDEV) {
		return r.cmd(ctx, "mv", "-T", "--", src, dst)
	}
	return err
}

// streamFile copies src to dst through dst.part and a rename, so a store
// never shows a half-copied file under a real copy name.
func streamFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".part"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// backupHost is the name used in copy file names: the node's public host
// name if set, else the machine's host name.
func (r *runner) backupHost() string {
	if in, err := r.o.NodeInfo(); err == nil && in.Host != "" {
		return strings.ToLower(in.Host)
	}
	h, _ := os.Hostname()
	return strings.ToLower(firstNonEmpty(h, "server"))
}

// copyName builds a copy's file name: loft-HOST-YYYYMMDD-HHMMSS[suffix].lpbak.
func copyName(host string, at time.Time, suffix string) string {
	host = regexp.MustCompile(`[^a-z0-9.-]`).ReplaceAllString(host, "-")
	return "loft-" + host + "-" + at.Format("20060102-150405") + suffix + ".lpbak"
}

// makeCopy writes a copy of parts into the local directory, encrypted to k,
// and returns its name and size. Steps: open a hidden .part file (removed
// on any failure), encrypt and archive the parts into it and flush it to
// disk, then rename it to its real name. Both the directory and the result
// are handed to the panel user so the panel can upload the copy.
func (r *runner) makeCopy(parts []string, k backup.Key, suffix string) (string, int64, error) {
	dir := r.path(backupLocal)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", 0, err
	}
	r.chownPanel(dir)
	host := r.backupHost()
	name := copyName(host, time.Now(), suffix)
	tmp := filepath.Join(dir, "."+name+".part")
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", 0, err
	}
	defer os.Remove(tmp)
	w, err := backup.Seal(f, k, backup.Header{Host: host, Created: time.Now().UTC(), Parts: parts})
	if err == nil {
		var m backup.Manifest
		m, err = backup.Write(w, r.o.Root, host, parts)
		if err == nil {
			err = w.Close()
		}
		r.say("%d files", len(m.Files))
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", 0, err
	}
	final := filepath.Join(dir, name)
	if err := os.Rename(tmp, final); err != nil {
		return "", 0, err
	}
	r.chownPanel(final)
	fi, err := os.Stat(final)
	if err != nil {
		return "", 0, err
	}
	return name, fi.Size(), nil
}

// chownPanel gives p to the loft-panel user, if that user exists.
func (r *runner) chownPanel(p string) {
	if u, err := user.Lookup(panelUser); err == nil {
		uid, _ := strconv.Atoi(u.Uid)
		gid, _ := strconv.Atoi(u.Gid)
		os.Chown(p, uid, gid)
	}
}

// Always retain the file just created, including when the system clock
// moved backwards or a second restore followed a hostname change.
func prune(dir string, keep int, current string) {
	const suffix = "-before-restore.lpbak"
	before := strings.HasSuffix(current, suffix)
	left := keep - 1
	for _, c := range listCopies(dir) {
		if c.Name == current || strings.HasSuffix(c.Name, suffix) != before {
			continue
		}
		if left > 0 {
			left--
			continue
		}
		os.Remove(filepath.Join(dir, c.Name))
	}
}

// backup is the job body of a backup: make a copy in the local directory,
// optionally copy it to a directory store and trim that store to Keep
// copies, then trim the local directory to the two newest.
func (r *runner) backup(ctx context.Context, b *admproto.BackupJob) error {
	kp, err := r.o.readBackupKey()
	if err != nil || kp == nil {
		return errors.New("set a recovery phrase first")
	}
	r.step("archive")
	r.say("copy %s", strings.Join(b.Parts, ", "))
	name, size, err := r.makeCopy(b.Parts, backup.Key{Public: kp.Public, Salt: kp.Salt}, "")
	if err != nil {
		return fmt.Errorf("the copy failed: %v", err)
	}
	b.Name, b.Size = name, size
	r.say("%s, %d bytes", name, size)
	if b.Dir != "" {
		r.step("store")
		dst := r.path(filepath.Clean(b.Dir))
		if err := os.MkdirAll(dst, 0o700); err != nil {
			return err
		}
		if err := streamFile(filepath.Join(r.path(backupLocal), name), filepath.Join(dst, name)); err != nil {
			return fmt.Errorf("copy to %s: %v", b.Dir, err)
		}
		prune(dst, b.Keep, name)
	}
	// The local directory keeps the two newest: one to carry away, one
	// to restore from without a download.
	prune(r.path(backupLocal), 2, name)
	r.o.saveJob(*r.j)
	return nil
}

// restoreOwner sets an extracted entry's owner from its names in the archive: the
// same accounts get other numbers on another server.
func restoreOwner(path string, h *tar.Header) error {
	uid, gid := h.Uid, h.Gid
	if h.Uname != "" {
		if u, err := user.Lookup(h.Uname); err == nil {
			uid, _ = strconv.Atoi(u.Uid)
		}
	}
	if h.Gname != "" {
		if g, err := user.LookupGroup(h.Gname); err == nil {
			gid, _ = strconv.Atoi(g.Gid)
		}
	}
	if os.Geteuid() != 0 {
		return nil // tests
	}
	return os.Lchown(path, uid, gid)
}

// units stopped while a part is swapped in.
var partUnits = map[string][]string{"node": {"loft-node"}, "panel": {"loft-panel"}, "mail": {"postfix", "dovecot", "opendkim"}}

// stageHistory runs after archive verification, before any live service is
// stopped. An archive can contain its own still-running backup, or an upload
// from another machine. Neither belongs to the restored panel's work queue.
func stageHistory(stage string, current backup.Run) error {
	root, err := os.OpenRoot(stage)
	if err != nil {
		return err
	}
	defer root.Close()
	const dir = "panel/var/lib/loft-panel"
	parent, err := root.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil // No panel data directory to swap.
	}
	if err != nil {
		return err
	}
	if !parent.IsDir() {
		return errors.New("invalid panel data directory")
	}
	const path = dir + "/backup.json"
	conf := make(map[string]json.RawMessage)
	info, err := root.Lstat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		// Older installations may still be using the panel defaults.
	case err != nil:
		return err
	case !info.Mode().IsRegular():
		return errors.New("invalid backup.json file")
	default:
		data, err := root.ReadFile(path)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(data, &conf); err != nil || conf == nil {
			return errors.New("invalid backup.json")
		}
	}
	var archived []backup.Run
	if data, ok := conf["runs"]; ok {
		if err := json.Unmarshal(data, &archived); err != nil {
			return errors.New("invalid backup history")
		}
	}
	runs := []backup.Run{current}
	for _, run := range archived {
		if !run.Pending() && run.ID != current.ID {
			runs = append(runs, run)
			if len(runs) == backup.HistoryLimit {
				break
			}
		}
	}
	conf["runs"], err = json.Marshal(runs)
	if err != nil {
		return err
	}
	data, err := json.Marshal(conf)
	if err != nil {
		return err
	}
	if err := root.WriteFile(path, append(data, '\n'), 0o600); err != nil {
		return err
	}
	if os.Geteuid() == 0 {
		owner := parent.Sys().(*syscall.Stat_t)
		return root.Chown(path, int(owner.Uid), int(owner.Gid))
	}
	return nil
}

// restore is the job body of a restore. The steps are numbered below:
//  1. decrypt the copy with the recovery phrase and check it holds every
//     part asked for;
//  2. unpack those parts into a staging directory (nothing live changes);
//  3. save a "-before-restore" copy of the current state;
//  4. stop the affected services and swap each part's directories for the
//     restored ones;
//  5. drop the old directories and start the services again;
//  6. let nginx, the panel, the helper and the mail server pick up the
//     restored settings.
//
// If a swap fails half-way, the directories already swapped are put back,
// so the server is never left with a mix of old and restored files.
func (r *runner) restore(ctx context.Context, b *admproto.BackupJob, phrase string) (result error) {
	src, err := r.o.copyPath(b.File)
	if err != nil {
		return err
	}
	f, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("the copy: %v", err)
	}
	defer f.Close()
	r.step("open")
	h, plain, err := backup.Open(f, phrase)
	if err != nil {
		return err
	}
	r.say("copy of %s made %s, parts %s", h.Host, h.Created.Format(time.RFC3339), strings.Join(h.Parts, ", "))
	for _, p := range b.Parts {
		if !slices.Contains(h.Parts, p) {
			return fmt.Errorf("the copy has no %s part", p)
		}
	}
	stage := filepath.Join(r.o.stateDir(), "restore")
	os.RemoveAll(stage)
	if err := os.MkdirAll(stage, 0o700); err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	r.step("unpack")
	if _, err := backup.Extract(plain, stage, b.Parts, restoreOwner); err != nil {
		return err
	}
	if slices.Contains(b.Parts, "panel") {
		run := backup.RestoreRun(r.j.ID, r.j.By, r.j.Started, b.File, b.Parts)
		if err := stageHistory(stage, run); err != nil {
			return fmt.Errorf("restore panel history: %w", err)
		}
	}
	r.say("unpacked and checked")

	// 3. A copy of what is here now, before anything changes.
	r.step("before")
	k := backup.Key{Public: h.Public, Salt: h.Salt}
	if kp, _ := r.o.readBackupKey(); kp != nil {
		k = backup.Key{Public: kp.Public, Salt: kp.Salt}
	}
	pre, _, err := r.makeCopy(b.Parts, k, "-before-restore")
	if err != nil {
		return fmt.Errorf("the copy of the current state failed, nothing was restored: %v", err)
	}
	b.Pre = pre
	r.o.saveJob(*r.j)
	prune(r.path(backupLocal), 1, pre)
	r.say("current state saved as %s", pre)

	// 4. Stop the services that use these parts and swap directories:
	// live -> live.before-restore, staged -> live. done remembers each swap
	// so undo can reverse them in order.
	r.step("swap")
	var units []string
	for _, p := range b.Parts {
		units = append(units, partUnits[p]...)
	}
	// A partial stop or failed swap must not leave the original services down.
	var stopped []string
	defer func() {
		if len(stopped) == 0 {
			return
		}
		recoverCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		for _, u := range stopped {
			if _, err := r.o.Systemctl(recoverCtx, "start", u); err != nil {
				result = errors.Join(result, fmt.Errorf("resume %s: %w", u, err))
			}
		}
	}()
	for _, u := range units {
		if _, err := r.o.Systemctl(ctx, "stop", u); err != nil {
			return fmt.Errorf("stop %s: %w", u, err)
		}
		stopped = append(stopped, u)
	}
	type moved struct {
		live, aside string
		hadOriginal bool
	}
	var done []moved
	type keep struct {
		live, aside string
		moved       bool
	}
	var retained []keep
	undo := func(cause error) error {
		recoverCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		for _, k := range retained {
			if k.moved {
				if err := r.move(recoverCtx, k.live, k.aside); err != nil {
					// Keep both trees rather than risk erasing a retained directory.
					return errors.Join(cause, err)
				}
			}
		}
		for i := len(done) - 1; i >= 0; i-- {
			d := done[i]
			if err := os.RemoveAll(d.live); err != nil {
				cause = errors.Join(cause, err)
				continue
			}
			if d.hadOriginal {
				cause = errors.Join(cause, r.move(recoverCtx, d.aside, d.live))
			}
		}
		return cause
	}
	for _, name := range b.Parts {
		p, _ := backup.PartByName(name)
		for _, root := range p.Roots {
			staged := filepath.Join(stage, name, root)
			if _, err := os.Lstat(staged); errors.Is(err, os.ErrNotExist) {
				continue // not in the copy: left as it is
			} else if err != nil {
				return undo(err)
			}
			live := r.path(root)
			aside := live + ".before-restore"
			if err := os.RemoveAll(aside); err != nil {
				return undo(err)
			}
			_, err := os.Lstat(live)
			hadOriginal := err == nil
			if hadOriginal {
				if err := r.move(ctx, live, aside); err != nil {
					return undo(fmt.Errorf("move %s aside: %w", root, err))
				}
			} else if !errors.Is(err, os.ErrNotExist) {
				return undo(err)
			}
			done = append(done, moved{live, aside, hadOriginal})
			if err := r.move(ctx, staged, live); err != nil {
				return undo(fmt.Errorf("put %s in place: %w", root, err))
			}
			for _, s := range p.Skip {
				if strings.HasPrefix(s, root+"/") {
					rel := strings.TrimPrefix(s, root)
					retained = append(retained, keep{live: live + rel, aside: aside + rel})
				}
			}
		}
	}
	// The panel's backup directory is excluded from its archive. Leave it
	// with the original tree until all swaps succeed, so undo cannot erase it.
	for i, k := range retained {
		if _, err := os.Lstat(k.aside); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return undo(err)
		}
		if err := os.RemoveAll(k.live); err != nil {
			return undo(err)
		}
		if err := r.move(ctx, k.aside, k.live); err != nil {
			return undo(fmt.Errorf("keep %s: %w", k.live, err))
		}
		retained[i].moved = true
	}
	stopped = nil // The restored services are started and verified below.
	r.step("start")
	var failed []error
	service := func(action, unit string) {
		if _, err := r.o.Systemctl(ctx, action, unit); err != nil {
			failed = append(failed, fmt.Errorf("%s %s: %w", action, unit, err))
		}
	}
	for _, u := range units {
		// The panel must read the restored history with the refreshed helper.
		// Restart below also starts a stopped unit.
		if u != "loft-panel" {
			service("start", u)
		}
	}
	if slices.Contains(b.Parts, "panel") || slices.Contains(b.Parts, "node") {
		if changed, err := r.o.WriteSite(); err != nil {
			failed = append(failed, fmt.Errorf("nginx site: %w", err))
		} else if changed {
			if err := r.o.reloadNginx(ctx); err != nil {
				failed = append(failed, err)
			}
		}
		service("restart", "loft-panel-adm")
		service("restart", "loft-panel")
		units = append(units, "loft-panel-adm")
		if !slices.Contains(units, "loft-panel") {
			units = append(units, "loft-panel")
		}
	}
	if (slices.Contains(b.Parts, "panel") || slices.Contains(b.Parts, "mail")) && r.o.mailInstalled() {
		if _, err := r.o.MailApply(ctx); err != nil {
			failed = append(failed, fmt.Errorf("mail configuration: %w", err))
		}
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(r.o.Settle):
	}
	for _, u := range units {
		if state, err := r.o.Systemctl(ctx, "is-active", u); err != nil {
			failed = append(failed, fmt.Errorf("check %s: %w", u, err))
		} else if strings.TrimSpace(state) != "active" {
			failed = append(failed, fmt.Errorf("%s is %s", u, firstNonEmpty(state, "not active")))
		}
	}
	if err := errors.Join(failed...); err != nil {
		return fmt.Errorf("files restored, service checks failed (previous copy %s): %w", pre, err)
	}
	for _, d := range done {
		os.RemoveAll(d.aside)
	}
	r.say("restored %s", strings.Join(b.Parts, ", "))
	return nil
}
