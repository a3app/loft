//go:build linux && mipsle && kn1213_lab

package main

import (
	"strings"
	"syscall"
)

// Only the test geometry is supported (1 KiB blocks, 32-byte group descriptors).
var disk int
var copied int
var files int
var scratch [65536]byte

func number(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return number(n/10) + number(n%10)
}
func stop(m string) { log("ABORT " + m); log("LAB-COMPLETE"); syscall.Exit(2) }
func must(e error, where string) {
	if e != nil {
		stop(where + ": " + e.Error())
	}
}
func guard(ok bool, msg string) {
	if !ok {
		stop(msg)
	}
}
func le16(b []byte) int { return int(b[0]) | int(b[1])<<8 }
func le32(b []byte) int { return le16(b) | le16(b[2:])<<16 }
func readat(off int, b []byte) {
	guard(off >= 0 && off <= (256<<20)-len(b), "outside test medium")
	p, e := syscall.Seek(disk, int64(off), 0)
	must(e, "seek")
	guard(int(p) == off, "offset")
	for len(b) > 0 {
		n, e := syscall.Read(disk, b)
		if e == syscall.EINTR {
			continue
		}
		must(e, "read")
		guard(n > 0, "short disk read")
		b = b[n:]
	}
}
func bytesAt(off, n int) []byte { b := make([]byte, n); readat(off, b); return b }
func inode(ino int) []byte {
	guard(ino >= 1 && ino <= 65536, "inode")
	group, index := (ino-1)/2048, (ino-1)%2048
	table := le32(bytesAt(2048+group*32+8, 4))
	guard(table > 0 && table < 262144-511, "inode table")
	return bytesAt(table*1024+index*256, 256)
}
func extents(h []byte, depth int, visit func(int, int, int)) {
	guard(len(h) >= 12 && le16(h) == 0xf30a && le16(h[6:]) == depth && depth <= 3, "extent header")
	n := le16(h[2:])
	guard(n <= (len(h)-12)/12, "extent count")
	for i := 0; i < n; i++ {
		e := h[12+12*i:]
		if depth > 0 {
			b := le32(e[4:])
			guard(le16(e[8:]) == 0 && b > 0 && b < 262144, "extent index")
			extents(bytesAt(b*1024, 1024), depth-1, visit)
		} else {
			start, size, at := le32(e), le16(e[4:]), le32(e[8:])
			guard(le16(e[6:]) == 0 && at > 0 && at < 262144 && size > 0 && size <= 32768 && at+size <= 262144 && start >= 0 && start < 65536, "bad extent")
			visit(start*1024, at*1024, size*1024)
		}
	}
}
func contents(in []byte, write func(int, []byte)) {
	size := le32(in[4:])
	guard(size >= 0 && size < 24<<20 && le32(in[108:]) == 0, "file size")
	if size == 0 {
		return
	}
	guard(le32(in[32:])&0x80000 != 0, "expected extents")
	last := 0
	extents(in[40:100], le16(in[46:]), func(pos, src, n int) {
		guard(pos >= last && pos < size, "extent order")
		if n > size-pos {
			n = size - pos
		}
		last = pos + n
		for n > 0 {
			k := n
			if k > len(scratch) {
				k = len(scratch)
			}
			readat(src, scratch[:k])
			write(pos, scratch[:k])
			src += k
			pos += k
			n -= k
		}
	})
}
func copytree(ino int, p string, depth int) {
	files++
	guard(depth <= 14 && files <= 2048 && len(p) < 384, "tree size")
	in := inode(ino)
	kind := le16(in) & 0xf000
	mode := uint32(le16(in) & 0777)
	n := le32(in[4:])
	switch kind {
	case 0x4000:
		if depth > 0 {
			must(syscall.Mkdir(p, 0700), "mkdir "+p)
		}
		guard(n > 0 && n <= 65536 && n%1024 == 0, "directory size")
		d := make([]byte, n)
		contents(in, func(at int, b []byte) { copy(d[at:], b) })
		for len(d) >= 8 {
			no, rec, ln := le32(d), le16(d[4:]), int(d[6])
			guard(rec >= 8 && rec%4 == 0 && rec <= len(d) && ln <= rec-8, "directory entry")
			name := string(d[8 : 8+ln])
			d = d[rec:]
			if no == 0 || name == "." || name == ".." || name == "lost+found" {
				continue
			}
			guard(ln > 0 && !strings.ContainsAny(name, "/\x00"), "name")
			if p == "/opt/lab" && (name == "pkg" || name == "loft.ipk" || name == "ui.html") {
				continue
			}
			if recoverTree != nil && p == "/opt/lab" && (name == "tree.a" || name == "tree.b") {
				continue
			}
			if p == "/opt/lab" && (name == "loft.a" || name == "loft.b") {
				register(name, no)
				continue
			}
			copytree(no, p+"/"+name, depth+1)
		}
		guard(len(d) == 0, "dir end")
		if depth > 0 {
			must(syscall.Chmod(p, mode), "directory mode")
		}
	case 0x8000:
		guard(n >= 0 && copied <= 48<<20-n, "copy budget")
		fd, e := syscall.Open(p, syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL|syscall.O_NOFOLLOW, mode)
		must(e, "create "+p)
		contents(in, func(pos int, b []byte) {
			_, e := syscall.Seek(fd, int64(pos), 0)
			must(e, "tmpfs seek")
			for len(b) > 0 {
				m, e := syscall.Write(fd, b)
				if e == syscall.EINTR {
					continue
				}
				must(e, "tmpfs write")
				guard(m > 0, "short write")
				b = b[m:]
			}
		})
		must(syscall.Ftruncate(fd, int64(n)), "truncate")
		must(syscall.Close(fd), "close")
		copied += n
	case 0xa000:
		guard(n > 0 && n < 60, "symlink length")
		dst := string(in[40 : 40+n])
		guard(!strings.ContainsRune(dst, 0), "link target")
		must(syscall.Symlink(dst, p), "symlink "+p)
	default:
		stop("unsupported inode type " + p)
	}
}

var recoverTree func() bool

func stage(node string) {
	var e error
	disk, e = syscall.Open(node, syscall.O_RDWR|syscall.O_EXCL|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	must(e, "exclusive virtual USB")
	var st syscall.Stat_t
	must(syscall.Fstat(disk, &st), "fstat USB")
	guard(st.Mode&syscall.S_IFMT == syscall.S_IFBLK && st.Rdev == 8<<8, "wrong major/minor")
	sb := bytesAt(1024, 1024)
	guard(le16(sb[56:]) == 0xef53 && le16(sb[58:]) == 1 && le32(sb[24:]) == 0 && le32(sb[40:]) == 2048 && le16(sb[88:]) == 256 && le32(sb[4:]) == 262144 && le32(sb[96:])&0x84 == 0 && string(sb[120:127]) == "LOFTLAB", "unexpected EXT4 test format")
	uuid := string(sb[104:120])
	installed := uuid == "\x0d\xd4\x97\x27\x37\xf6\x44\x37\x88\x53\x36\x53\x0b\x6d\x07\x57"
	guard(installed, "unexpected UUID")
	guard(!strings.Contains(read("/proc/mounts"), " /opt "), "already mounted")
	log("Rebuilding /opt in tmpfs from offline EXT4")
	must(syscall.Mount("tmpfs", "/opt", "tmpfs", syscall.MS_NOSUID|syscall.MS_NODEV, "size=56m,mode=0755"), "tmpfs")
	syscall.Umask(0)
	if recoverTree != nil && recoverTree() {
		return
	}
	copytree(2, "/opt", 0)
	guard(read("/opt/lab/id") == "LOFT-EMU-ONLY\n", "no marker")
	log("EXT4 copied " + number(files) + " entries, " + number(copied) + " bytes")
	guard(len(slots[0]) > 0 && len(slots[1]) > 0, "missing reservations")
}
