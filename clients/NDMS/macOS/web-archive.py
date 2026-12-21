"""Repack the signed application's IPK payload for NDMS extraction into /opt."""
import hashlib
import io
from pathlib import Path
import sys
import tarfile


def build(path):
    payload = path.read_bytes()
    if hashlib.sha256(payload).hexdigest() != Path(str(path) + ".sha256").read_text().split()[0]:
        raise ValueError(f"Bad IPK checksum: {path}")
    archive = path.with_suffix(".tar.gz")
    with tarfile.open(fileobj=io.BytesIO(payload)) as ipk:
        data = ipk.extractfile("./data.tar.gz").read()
    # Do not ship client.yaml. Seed it only at first launch, preserving updates.
    files = {"bin/loft-ndms", "etc/init.d/S99loft", "etc/loft/client.yaml.sample"}
    with tarfile.open(fileobj=io.BytesIO(data)) as src, tarfile.open(archive, "w:gz", format=tarfile.USTAR_FORMAT, compresslevel=6) as dst:
        for name in sorted(files):
            header = src.getmember("opt/" + name)
            if not header.isfile():
                raise ValueError(name)
            content = src.extractfile(header).read()
            if name == "etc/init.d/S99loft":
                marker = b'start() {\n'
                if content.count(marker) != 1:
                    raise ValueError("Unexpected init script")
                content = content.replace(marker, marker + b"""\tif [ ! -e /opt/etc/loft/client.yaml ]; then
        (umask 077; set -C; cat /opt/etc/loft/client.yaml.sample > /opt/etc/loft/client.yaml) || return 1
    fi
""")
            header.name, header.size = name, len(content)
            dst.addfile(header, io.BytesIO(content))
    digest = hashlib.sha256(archive.read_bytes()).hexdigest()
    Path(str(archive) + ".sha256").write_text(f"{digest}  {archive.name}\n")


if __name__ == "__main__":
    for arg in sys.argv[1:]:
        build(Path(arg))
