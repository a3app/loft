package ndms

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"os"
)

// IPKMeta is one Entware package. Arch is the opkg architecture
// (aarch64-3.10, armv7-3.2, mipsel-3.4), not the asset name.
type IPKMeta struct {
	Version  string
	Arch     string
	Bin      []byte
	Init     []byte
	Sample   []byte
	Prerm    []byte
	Postinst []byte
}

// WriteIPK writes one Entware package. The outer file is a gzip tar of
// ./debian-binary, ./data.tar.gz and ./control.tar.gz, the same shape as
// the packages on bin.entware.net. Entware opkg on KeeneticOS 5.1 rejects
// a Debian ar with "Malformed package file".
func WriteIPK(path string, m IPKMeta) error {
	if m.Version == "" || m.Arch == "" || len(m.Bin) == 0 {
		return fmt.Errorf("ipk: version, arch and binary")
	}
	ctrl := tarGzip([]tarFile{
		{Name: "control", Mode: 0o644, Body: []byte(controlText(m))},
		// conffiles lists the paths opkg treats as user settings: on an
		// upgrade it keeps a file the operator has edited instead of
		// overwriting it (the package's version lands beside it as
		// .ipk-new). Without this, every upgrade would wipe client.yaml.
		{Name: "conffiles", Mode: 0o644, Body: []byte("/opt/etc/loft/client.yaml\n")},
		{Name: "prerm", Mode: 0o755, Body: m.Prerm},
		{Name: "postinst", Mode: 0o755, Body: m.Postinst},
	})
	data := tarGzip([]tarFile{
		{Name: "opt/", Mode: 0o755, Dir: true},
		{Name: "opt/bin/", Mode: 0o755, Dir: true},
		{Name: "opt/etc/", Mode: 0o755, Dir: true},
		{Name: "opt/etc/init.d/", Mode: 0o755, Dir: true},
		{Name: "opt/etc/loft/", Mode: 0o755, Dir: true},
		{Name: "opt/bin/loft-ndms", Mode: 0o755, Body: m.Bin},
		{Name: "opt/etc/init.d/S99loft", Mode: 0o755, Body: m.Init},
		// The tracked config itself, seeded from the sample. opkg writes
		// it on first install and preserves the operator's edits on every
		// later upgrade (see the conffiles entry above). 0600 because it
		// holds connection tokens.
		{Name: "opt/etc/loft/client.yaml", Mode: 0o600, Body: m.Sample},
		// The sample stays as a plain, readable reference copy.
		{Name: "opt/etc/loft/client.yaml.sample", Mode: 0o644, Body: m.Sample},
	})
	outer := tarGzip([]tarFile{
		{Name: "./debian-binary", Mode: 0o644, Body: []byte("2.0\n")},
		{Name: "./data.tar.gz", Mode: 0o644, Body: data},
		{Name: "./control.tar.gz", Mode: 0o644, Body: ctrl},
	})
	return os.WriteFile(path, outer, 0o644)
}

// controlText is the opkg control file. The description's second line
// is indented: that is the continuation opkg's RFC 822 parser requires.
// Maintainer is a name only. The package has no Depends line.
func controlText(m IPKMeta) string {
	return fmt.Sprintf(`Package: loft
Version: %s
Architecture: %s
Maintainer: A3
Section: net
Source: https://github.com/a3app/loft
Description: loft client for KeeneticOS
 Each connection is an OpkgTun. The LAN page listens on port 8090.
`, m.Version, m.Arch)
}

// tarFile is one member of control.tar.gz or data.tar.gz.
// Directory members have a trailing slash and no body. Paths have no
// leading slash; opkg extracts them under the filesystem root.
type tarFile struct {
	Name string
	Mode int64
	Body []byte
	Dir  bool
}

// tarGzip is a gzip-compressed ustar archive. Directory entries are
// written before the files that live in them.
func tarGzip(files []tarFile) []byte {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, f := range files {
		mode := f.Mode
		if mode == 0 {
			mode = 0o644
		}
		h := &tar.Header{Name: f.Name, Mode: mode}
		if f.Dir {
			h.Typeflag = tar.TypeDir
		} else {
			h.Typeflag = tar.TypeReg
			h.Size = int64(len(f.Body))
		}
		_ = tw.WriteHeader(h)
		if !f.Dir {
			_, _ = tw.Write(f.Body)
		}
	}
	_ = tw.Close()
	_ = gz.Close()
	return buf.Bytes()
}
