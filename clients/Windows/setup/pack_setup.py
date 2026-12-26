#!/usr/bin/env python3
"""Append a stored zip of <payload-dir> to the setup stub.

Usage: pack_setup.py <payload-dir> <stub.exe> <out.exe>
"""

# Part of the Windows installer build (see the Makefile "release" targets).
# The Makefile compiles setup/loft-setup.c into a stub exe; this script turns it
# into the final loft-windows-<version>-<arch>-setup.exe. Resulting layout:
#   [stub exe][zip of payload-dir, stored, no compression][zip size: 8 bytes LE]["LOFTPK01"]
# loft-setup.c reads the footer from the end of its own file to find the zip.
# The zip is stored (not compressed) because the installer's small zip reader
# only handles stored entries.

import pathlib
import sys
import zipfile


# Only setup installs the uninstaller. Store the small executable stub in
# the payload, so uninstall never needs a second copy of the bundled zip.
def main() -> None:
    payload_dir, stub, out = sys.argv[1:]
    root = pathlib.Path(payload_dir)
    z = (root.parent / (root.name + ".stored.zip")).resolve()
    with zipfile.ZipFile(z, "w", compression=zipfile.ZIP_STORED) as archive:
        for path in sorted(root.rglob("*")):
            rel = path.relative_to(root)
            if path.is_file() and not any(part.startswith(".") for part in rel.parts):
                archive.write(path, rel.as_posix())
        archive.write(stub, "bin/loft-setup.exe")
    payload = z.read_bytes()
    blob = pathlib.Path(stub).read_bytes() + payload + len(payload).to_bytes(8, "little") + b"LOFTPK01"
    pathlib.Path(out).parent.mkdir(parents=True, exist_ok=True)
    pathlib.Path(out).write_bytes(blob)
    print(out, len(blob))


if __name__ == "__main__":
    main()
