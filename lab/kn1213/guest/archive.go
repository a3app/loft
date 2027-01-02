//go:build linux && mipsle && kn1213_lab && kn1213_tree

package main

import (
	"encoding/binary"
	"slices"
	"strings"
	"syscall"

	cp "github.com/a3app/loft/lab/kn1213"
)

// Stream a tree into a bounded reservation without holding a second /opt in RAM.
// Each entry has nine LE32 fields, a relative name, a link target and file data.
type entry struct {
	path, link                string
	mode, uid, gid, sec, nsec uint32
	size                      int
	hard                      bool
	ino                       uint64 // for concurrent replacement detection, not serialized
}

func (e entry) kind() uint32 { return e.mode & syscall.S_IFMT }
func (e entry) full() string {
	if e.path == "." {
		return "/opt"
	}
	return "/opt/" + e.path
}

func children(path string) ([]string, error) {
	fd, err := syscall.Open(path, syscall.O_NOFOLLOW|syscall.O_DIRECTORY|syscall.O_RDONLY, 0)
	if err != nil {
		return nil, err
	}
	defer syscall.Close(fd)
	var buf [8192]byte
	var names []string
	for {
		n, err := syscall.ReadDirent(fd, buf[:])
		if err == syscall.EINTR {
			continue
		}
		if err != nil {
			return nil, err
		}
		if n == 0 {
			break
		}
		_, _, names = syscall.ParseDirent(buf[:n], -1, names)
	}
	slices.Sort(names)
	return names, nil
}

func collect() ([]entry, error) {
	var entries []entry
	var volume uint64
	links := make(map[uint64]string)
	var visit func(string, int) error
	visit = func(path string, depth int) error {
		if len(path) > 4095 || depth > 128 || len(entries) >= 32768 {
			return syscall.EFBIG
		}
		e := entry{path: path}
		var st syscall.Stat_t
		if err := syscall.Lstat(e.full(), &st); err != nil {
			return err
		}
		if depth == 0 {
			volume = uint64(st.Dev)
		}
		if uint64(st.Dev) != volume {
			return syscall.EXDEV
		}
		e.mode, e.uid, e.gid = st.Mode, st.Uid, st.Gid
		e.sec, e.nsec = uint32(st.Mtim.Sec), uint32(st.Mtim.Nsec)
		e.ino = uint64(st.Ino)
		switch e.kind() {
		case syscall.S_IFDIR, syscall.S_IFIFO:
		case syscall.S_IFREG:
			if st.Size < 0 || st.Size > 56<<20 {
				return syscall.EFBIG
			}
			if previous, ok := links[e.ino]; ok {
				e.hard = true
				e.link = previous
			} else {
				e.size = int(st.Size)
				if st.Nlink > 1 {
					links[e.ino] = path
				}
			}
		case syscall.S_IFLNK:
			var b [4096]byte
			n, err := syscall.Readlink(e.full(), b[:])
			if err != nil {
				return err
			}
			if n < 1 || n == len(b) {
				return syscall.EINVAL
			}
			e.link = string(b[:n])
		case syscall.S_IFSOCK:
			// Live Unix sockets must be recreated by their owner.
			return nil
		default:
			return syscall.EOPNOTSUPP
		}
		entries = append(entries, e)
		if e.kind() == syscall.S_IFDIR {
			names, err := children(e.full())
			if err != nil {
				return err
			}
			for _, name := range names {
				if path != "." {
					name = path + "/" + name
				}
				if err := visit(name, depth+1); err != nil {
					return err
				}
			}
		}
		return nil
	}
	err := visit(".", 0)
	return entries, err
}

func emit(s *cp.Stream, e entry) error {
	var h [36]byte
	for i, v := range []uint32{uint32(len(e.path)), uint32(len(e.link)), e.mode, e.uid, e.gid, e.sec, e.nsec, uint32(e.size)} {
		binary.LittleEndian.PutUint32(h[4*i:], v)
	}
	if e.hard {
		h[32] = 1
	}
	if err := s.Put(h[:]); err != nil {
		return err
	}
	if err := s.Put([]byte(e.path + e.link)); err != nil {
		return err
	}
	if e.size == 0 {
		return nil
	}
	fd, err := syscall.Open(e.full(), syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	defer syscall.Close(fd)
	var st syscall.Stat_t
	if err = syscall.Fstat(fd, &st); err != nil {
		return err
	}
	if st.Mode != e.mode || uint64(st.Ino) != e.ino || int64(e.size) != st.Size {
		return syscall.EAGAIN
	}
	for left := e.size; left > 0; {
		n, err := syscall.Read(fd, scratch[:min(left, len(scratch))])
		if err == syscall.EINTR {
			continue
		}
		if err != nil {
			return err
		}
		if n <= 0 {
			return syscall.EIO
		}
		if err = s.Put(scratch[:n]); err != nil {
			return err
		}
		left -= n
	}
	return nil
}

func receive(s *cp.Stream) entry {
	var h [36]byte
	must(s.Get(h[:]), "tree entry")
	a, b := le32(h[:]), le32(h[4:])
	guard(a > 0 && a <= 4095 && b >= 0 && b <= 4095, "tree name length")
	buf := make([]byte, a+b)
	must(s.Get(buf), "tree names")
	guard(!strings.ContainsRune(string(buf), 0), "tree NUL")
	e := entry{path: string(buf[:a]), link: string(buf[a:]), mode: uint32(le32(h[8:])), uid: uint32(le32(h[12:])), gid: uint32(le32(h[16:])), sec: uint32(le32(h[20:])), nsec: uint32(le32(h[24:])), size: le32(h[28:]), hard: le32(h[32:]) == 1}
	guard(e.size >= 0 && e.size <= s.Remaining() && e.nsec < 1e9 && (le32(h[32:]) == 0 || e.hard), "tree record")
	guard((e.kind() == syscall.S_IFREG && (!e.hard || e.size == 0) || e.size == 0 && !e.hard) && ((e.link != "") == (e.hard || e.kind() == syscall.S_IFLNK)) && (!e.hard || e.kind() == syscall.S_IFREG), "tree type")
	return e
}

func unpackTree(t cp.Tree) {
	reader := t.Reader()
	seen := map[string]uint32{}
	dirs := []entry{}
	metadata := func(e entry) {
		p := e.full()
		must(syscall.Lchown(p, int(e.uid), int(e.gid)), "restore owner")
		if e.kind() == syscall.S_IFLNK {
			return
		}
		must(syscall.Chmod(p, e.mode&07777), "restore permissions")
		stamp := syscall.Timespec{Sec: int32(e.sec), Nsec: int32(e.nsec)}
		must(syscall.UtimesNano(p, []syscall.Timespec{stamp, stamp}), "restore mtime")
	}
	for i := 0; i < t.Count; i++ {
		e := receive(reader)
		p := e.full()
		if i == 0 {
			guard(e.path == "." && e.kind() == syscall.S_IFDIR, "root missing")
		} else {
			parent, name := ".", e.path
			if idx := strings.LastIndexByte(name, '/'); idx >= 0 {
				parent, name = name[:idx], name[idx+1:]
			}
			guard(seen[parent] == syscall.S_IFDIR && name != "" && name != "." && name != ".." && seen[e.path] == 0 && !strings.HasPrefix(e.path, "./"), "unsafe tree path")
		}
		seen[e.path] = e.kind()
		switch e.kind() {
		case syscall.S_IFDIR:
			if i > 0 {
				must(syscall.Mkdir(p, 0700), "restore directory")
			}
			dirs = append(dirs, e)
			continue
		case syscall.S_IFLNK:
			must(syscall.Symlink(e.link, p), "restore symlink")
		case syscall.S_IFIFO:
			must(syscall.Mkfifo(p, 0600), "restore fifo")
		case syscall.S_IFREG:
			if e.hard {
				guard(seen[e.link] == syscall.S_IFREG && e.link != e.path, "bad hardlink")
				must(syscall.Link("/opt/"+e.link, p), "restore hardlink")
				continue
			}
			fd, err := syscall.Open(p, syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL|syscall.O_NOFOLLOW, 0600)
			must(err, "restore file")
			for left := e.size; left > 0; {
				part := scratch[:min(len(scratch), left)]
				must(reader.Get(part), "restore payload")
				must(writeAll(fd, part), "restore bytes")
				left -= len(part)
			}
			must(syscall.Close(fd), "restore close")
		default:
			stop("unsupported file type")
		}
		metadata(e)
	}
	guard(reader.Remaining() == 0, "trailing data")
	for i := len(dirs) - 1; i >= 0; i-- {
		metadata(dirs[i])
	}
}
