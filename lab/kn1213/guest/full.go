//go:build linux && mipsle && kn1213_lab && kn1213_tree

package main

import (
	"slices"
	"syscall"

	cp "github.com/a3app/loft/lab/kn1213"
)

// Pinned at link time using debugfs on the prepared fixture.
var treeLayout string
var trees [2]cp.Tree
var active int
var configuredBoot func(string, string)

func lookup(dir int, name string) int {
	in := inode(dir)
	n := le32(in[4:])
	guard(le16(in)&0xf000 == 0x4000 && n > 0 && n <= 65536, "not a lab directory")
	d := make([]byte, n)
	contents(in, func(at int, b []byte) { copy(d[at:], b) })
	for len(d) >= 8 {
		no, rec, ln := le32(d), le16(d[4:]), int(d[6])
		guard(rec >= 8 && rec%4 == 0 && rec <= len(d) && ln <= rec-8, "directory entry")
		if no != 0 && string(d[8:8+ln]) == name {
			return no
		}
		d = d[rec:]
	}
	stop("reservation absent")
	return 0
}

func loadTree() bool {
	lab := lookup(2, "lab")
	layout := ""
	for i, name := range []string{"tree.a", "tree.b"} {
		no := lookup(lab, name)
		in := inode(no)
		guard(le16(in) == 0100600 && le16(in[26:]) == 1 && le32(in[4:]) == cp.TreeBytes && le32(in[108:]) == 0 && le32(in[32:]) == 0x80000, "wrong tree inode")
		layout += number(no) + ":"
		total := 0
		var spans reservation
		extents(in[40:100], le16(in[46:]), func(pos, src, size int) {
			guard(pos == total, "sparse tree reservation")
			spans = append(spans, extent{src / 1024, size / 1024})
			layout += number(src/1024) + "+" + number(size/1024) + ","
			total += size
		})
		guard(total == cp.TreeBytes, "short tree reservation")
		trees[i].File = spans
	}
	guard(layout != "" && layout == treeLayout, "tree extent mismatch")
	for i, t := range trees {
		r, err := cp.OpenTree(t.File)
		must(err, "read tree slot")
		trees[i] = r
		if !r.Empty && r.Seq == 0 {
			log("damaged tree slot " + number(i))
		}
	}
	var err error
	active, err = cp.Latest(trees[0], trees[1])
	must(err, "tree selection")
	if active < 0 {
		return false
	}
	t := trees[active]
	unpackTree(t)
	log("restored entire /opt generation " + number(int(t.Seq)) + " entries " + number(t.Count))
	return true
}

func saveTree(before []entry) error {
	to, seq := 0, uint32(1)
	if active >= 0 {
		to, seq = 1-active, trees[active].Seq+1
	}
	if seq == 0 {
		return syscall.EOVERFLOW
	}
	log("saving /opt generation " + number(int(seq)))
	stream := cp.Writer(trees[to].File)
	for _, e := range before {
		if err := emit(stream, e); err != nil {
			return err
		}
	}
	after, err := collect()
	if err != nil {
		return err
	}
	if !slices.Equal(before, after) {
		return syscall.EAGAIN
	}
	t, err := stream.Commit(seq, len(before))
	if err != nil {
		return err
	}
	trees[to] = t
	active = to
	log("verified /opt generation " + number(int(seq)) + " entries " + number(t.Count) + " bytes " + number(t.Length))
	return nil
}

// Periodic scan observes renames, links, metadata and changes outside Loft.
// An unstable snapshot never advances the current generation.
func watchTree(last []entry, saved chan<- uint32) {
	for {
		for i := 0; i < 5; i++ {
			delay()
		}
		next, err := collect()
		if err == nil && slices.Equal(last, next) {
			continue
		}
		if err == nil {
			err = saveTree(next)
		}
		if err != nil {
			log("tree retry " + err.Error())
			continue
		}
		last = next
		select {
		case saved <- trees[active].Seq:
		default:
		}
	}
}

func init() {
	extraScenario = func(mode, node string) bool {
		if configuredBoot != nil {
			configuredBoot(mode, node)
			return true
		}
		guard(mode == "LOFT-TREE" || mode == "LOFT-RESTORE" || mode == "LOFT-ROLLBACK" || mode == "LOFT-LIVE", "tree fixture required")
		recoverTree = loadTree
		stage(node)
		if active < 0 {
			guard(mode == "LOFT-TREE" || mode == "LOFT-LIVE", "missing tree")
			p, err := cp.Open(slots[0], slots[1])
			must(err, "initial Loft settings")
			restore(p.Config())
			log("migrated client.yaml from generation " + number(int(p.Generation())))
		} else if mode != "LOFT-LIVE" {
			validateFixture(mode)
		}
		baseline, err := collect()
		must(err, "baseline")
		// A stale PID may have been reassigned by the new kernel.
		if err := syscall.Unlink("/opt/var/run/loft-ndms.pid"); err != nil && err != syscall.ENOENT {
			stop("stale PID")
		}
		launchLoft()
		switch mode {
		case "LOFT-LIVE":
			watchTree(baseline, nil)
		case "LOFT-TREE":
			guard(active < 0, "seed expects blank snapshots")
			exerciseTree(baseline)
		case "LOFT-RESTORE", "LOFT-ROLLBACK":
			if mode == "LOFT-RESTORE" {
				checkName("C")
			} else {
				checkName("B")
			}
			log("LAB-COMPLETE")
		}
		return true
	}
}

const probe = "/opt/loft persistence"

func validateFixture(mode string) {
	guard(active >= 0 && read(probe+"/renamed") == "payload\x00fixture\n", "binary content")
	var a, b syscall.Stat_t
	must(syscall.Stat(probe+"/renamed", &a), "control file")
	must(syscall.Stat(probe+"/hard", &b), "hard link")
	guard(a.Mode&07777 == 0751 && a.Ino == b.Ino && a.Uid == 123 && a.Gid == 321 && a.Mtim.Sec == 1700000012, "file metadata")
	guard(read(probe+"/sym") == "payload\x00fixture\n", "symlink")
	must(syscall.Lstat(probe+"/sym", &b), "lstat")
	guard(b.Mode&syscall.S_IFMT == syscall.S_IFLNK, "lost symlink")
	guard(syscall.Lstat(probe+"/old", &b) == syscall.ENOENT, "rename")
	must(syscall.Lstat(probe+"/empty", &b), "directory")
	guard(b.Mode&syscall.S_IFMT == syscall.S_IFDIR, "missing empty dir")
	must(syscall.Lstat(probe+"/pipe", &b), "fifo")
	guard(b.Mode&syscall.S_IFMT == syscall.S_IFIFO, "missing FIFO")
	if mode == "LOFT-RESTORE" {
		guard(trees[active].Seq == 2 && syscall.Lstat("/opt/lab/mount.ok", &b) == syscall.ENOENT && read(probe+"/new") == "new data", "second tree")
	} else {
		guard(mode == "LOFT-ROLLBACK" && trees[active].Seq == 1 && read("/opt/lab/mount.ok") != "" && syscall.Lstat(probe+"/new", &b) == syscall.ENOENT, "previous tree")
	}
	log("metadata links binary rename deletion and package tree checked before start")
}

func putTestFile(name, data string) {
	fd, err := syscall.Open(probe+name, syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL, 0751)
	must(err, "fixture create")
	must(writeAll(fd, []byte(data)), "fixture write")
	must(syscall.Close(fd), "fixture close")
}

func exerciseTree(baseline []entry) {
	checkName("B")
	must(syscall.Mkdir(probe, 0750), "fixture")
	must(syscall.Mkdir(probe+"/empty", 0701), "fixture directory")
	putTestFile("/old", "payload\x00fixture\n")
	f := probe + "/renamed"
	must(syscall.Rename(probe+"/old", f), "rename")
	must(syscall.Chown(f, 123, 321), "owner")
	stamp := syscall.Timespec{Sec: 1700000012, Nsec: 456}
	must(syscall.UtimesNano(f, []syscall.Timespec{stamp, stamp}), "mtime")
	must(syscall.Link(f, probe+"/hard"), "link")
	must(syscall.Symlink("renamed", probe+"/sym"), "symlink")
	must(syscall.Mkfifo(probe+"/pipe", 0600), "fifo")
	saved := make(chan uint32, 2)
	go watchTree(baseline, saved)
	guard(<-saved == 1, "first tree")
	must(syscall.Unlink("/opt/lab/mount.ok"), "remove original")
	putTestFile("/new", "new data")
	_, err := call(`{"id":"lab-cold","name":"Loft Lab C","enabled":false,"opkg":-1,"mode":"manual","kind":"loft","host":"router.invalid","port":443}`)
	must(err, "panel change")
	guard(<-saved == 2, "second tree")
	checkName("C")
	syscall.Sync()
	log("LAB-REBOOT after two durable /opt snapshots")
	must(syscall.Reboot(syscall.LINUX_REBOOT_CMD_RESTART), "guest reboot")
}
