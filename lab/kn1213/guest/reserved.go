//go:build linux && mipsle && kn1213_lab

package main

import (
	"syscall"

	checkpoint "github.com/a3app/loft/lab/kn1213"
)

// Pin both inode numbers and every physical extent of the prepared fixture.
// Never follow an arbitrary file mapping for a write. Units here are KiB.
type extent struct{ block, count int }
type reservation []extent

var allowed = [2]reservation{
	{{7988, 205}, {8963, 1}, {8965, 435}, {9405, 1}, {9409, 1}, {9411, 318}, {9735, 67}},
	{{9802, 439}, {10245, 8}, {10256, 1}, {20658, 2}, {20661, 1}, {20663, 161}, {20828, 416}},
}
var slots [2]reservation

func register(name string, no int) {
	idx := 0
	if name == "loft.b" {
		idx = 1
	}
	guard(len(slots[idx]) == 0 && no == [2]int{80, 172}[idx], "unexpected slot inode")
	in := inode(no)
	guard(le16(in) == 0100600 && le16(in[26:]) == 1 && le32(in[4:]) == checkpoint.Size && le32(in[108:]) == 0 && le32(in[32:]) == 0x80000, "slot metadata")
	n, total := 0, 0
	extents(in[40:100], le16(in[46:]), func(pos, src, size int) {
		guard(pos == total && n < len(allowed[idx]) && allowed[idx][n] == (extent{src / 1024, size / 1024}), "slot extent mismatch")
		total += size
		n++
	})
	guard(n == len(allowed[idx]) && total == checkpoint.Size, "slot incomplete")
	slots[idx] = allowed[idx]
}

// All disk I/O after staging is serialized by the one checkpoint worker.
func (s reservation) transfer(buf []byte, off int, write bool) error {
	sizeLimit := 0
	for _, r := range s {
		sizeLimit += r.count * 1024
	}
	if off < 0 || off > sizeLimit-len(buf) {
		return syscall.EINVAL
	}
	for _, r := range s {
		size := r.count * 1024
		if off >= size {
			off -= size
			continue
		}
		addr := int64(r.block*1024 + off)
		actual, err := syscall.Seek(disk, addr, 0)
		if err != nil {
			return err
		}
		if actual != addr {
			return syscall.EIO
		}
		remaining := min(len(buf), size-off)
		for remaining > 0 {
			var n int
			if write {
				n, err = syscall.Write(disk, buf[:remaining])
			} else {
				n, err = syscall.Read(disk, buf[:remaining])
			}
			if err == syscall.EINTR {
				continue
			}
			if err != nil {
				return err
			}
			if n <= 0 {
				return syscall.EIO
			}
			buf = buf[n:]
			remaining -= n
		}
		if len(buf) == 0 {
			return nil
		}
		off = 0
	}
	return syscall.EIO
}

func (s reservation) ReadAt(buf []byte, offset int) error  { return s.transfer(buf, offset, false) }
func (s reservation) WriteAt(buf []byte, offset int) error { return s.transfer(buf, offset, true) }
func (s reservation) Sync() error                          { return syscall.Fsync(disk) }
