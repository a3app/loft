"""Sign the final Windows package manifest using the release key, or verify it."""
import argparse
import hashlib
from io import BytesIO
from pathlib import Path
import re
import subprocess
import tempfile
from zipfile import ZipFile


def openssl(*args):
    return subprocess.check_output(["openssl", *args])


def release(folder, version, public, private=None, require_all=False):
    if not re.fullmatch(r"(?:0|[1-9]\d{0,4})(?:\.(?:0|[1-9]\d{0,4})){2}", version, re.ASCII) or max(map(int, version.split("."))) > 65535:
        raise ValueError("invalid Windows release version")
    prefix = f"loft-windows-{version}"
    sums = folder / f"{prefix}-SHA256SUMS.txt"
    signature = folder / f"{prefix}-update.sig"
    pem = openssl("pkey", "-pubin", "-in", public, "-pubout")
    manifest = bytearray()
    checksums = sums.read_bytes()
    # Keep the same order as Makefile. Older manifests have only flat ZIPs.
    for suffix, root in (("-portable", "loft-portable/"), ("", "")):
        for arch in ("amd64", "386", "arm64"):
            path = folder / f"{prefix}-{arch}{suffix}.zip"
            if not require_all and path.name.encode("ascii") not in checksums:
                continue
            data = path.read_bytes()
            with ZipFile(BytesIO(data)) as archive:
                if pem not in archive.read(root + "bin/loft-service.exe"):
                    raise ValueError(f"{path.name} does not embed the release public key")
            manifest.extend(f"{hashlib.sha256(data).hexdigest()}  {path.name}\n".encode("ascii"))
    for arch in ("x64", "x86"):
        path = folder / f"{prefix}-{arch}-setup.exe"
        if not require_all and path.name.encode("ascii") not in checksums:
            continue
        digest = hashlib.sha256(path.read_bytes()).hexdigest()
        manifest.extend(f"{digest}  {path.name}\n".encode("ascii"))
    if not manifest or manifest != checksums:
        raise ValueError("SHA256SUMS does not match the final Windows packages")
    with tempfile.TemporaryDirectory() as work:
        source = Path(work) / "manifest"
        source.write_bytes(manifest)
        if private:
            sig = Path(work) / "signature"
            openssl("dgst", "-sha256", "-sign", private, "-out", sig, source)
        else:
            sig = signature
        if sig.stat().st_size != 384:
            raise ValueError("expected an RSA-3072 signature")
        openssl("dgst", "-sha256", "-verify", public, "-signature", sig, source)
        if private:
            signature.write_bytes(sig.read_bytes())
    print(f"{signature.name} verified")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("folder", type=Path)
    parser.add_argument("version")
    parser.add_argument("--public", type=Path, default=Path(__file__).resolve().parents[1] / "res/update-key.pub")
    parser.add_argument("--private", type=Path, help="omit for verification only")
    parser.add_argument("--require-all", action="store_true", help="require all portable and update ZIPs and both installers")
    args = parser.parse_args()
    release(args.folder, args.version, args.public, args.private, args.require_all)
