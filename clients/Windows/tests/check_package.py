"""Check the Windows release layout and embedded resources without running Win32."""
import argparse
from io import BytesIO
from pathlib import Path
import struct
import zipfile


CLIENT = Path(__file__).resolve().parents[1]
BRAND = CLIENT.parents[1] / "docs/brand"
LANG = CLIENT.parent / "macOS/lang"
LANGUAGES = "fr de it pt ru vi zh ja ko".split()
MACHINES = {"amd64": 0x8664, "386": 0x14C, "arm64": 0xAA64}


def check_icon(name: str, data: bytes) -> None:
    icon = (BRAND / "windows" / Path(name).with_suffix(".ico").name).read_bytes()
    _, kind, count = struct.unpack_from("<HHH", icon)
    assert kind == 1 and count, name
    for i in range(count):
        size, offset = struct.unpack_from("<II", icon, 6 + 16 * i + 8)
        assert size and offset + size <= len(icon) and icon[offset:offset + size] in data, (name, i)


def check_setup(path: Path, package: zipfile.ZipFile, root: str, gui: bytes) -> None:
    data = path.read_bytes()
    assert data[-8:] == b"LOFTPK01", path
    size = int.from_bytes(data[-16:-8], "little")
    assert 0 < size < len(data) - 16, path
    stub = data[:-16-size]
    assert stub.startswith(b"MZ") and stub in gui, "embedded uninstaller differs from setup"
    with zipfile.ZipFile(BytesIO(data[-16-size:-16])) as archive:
        files = [item.filename[len(root):] for item in package.infolist() if not item.is_dir()]
        assert sorted(archive.namelist()) == sorted(files + ["bin/loft-setup.exe"])
        assert archive.read("bin/loft-setup.exe") == stub
        for item in archive.infolist():
            assert item.compress_type == zipfile.ZIP_STORED and not (item.flag_bits & 8)
        for name in files:
            assert archive.read(name) == package.read(root + name), name
    print(f"{path.name}: installer, embedded stub and ZIP payload match")


def check_zip(path: Path, setup: bool = False) -> None:
    portable = path.stem.endswith("-portable")
    root = "loft-portable/" if portable else ""
    stem = path.stem.removesuffix("-portable")
    prefix, arch = stem.rsplit("-", 1)
    binaries = {"loft.exe", "bin/loft-core.exe", "bin/loft-service.exe", "bin/wintun.dll"}
    expected = binaries | {f"lang/{code}.lang" for code in LANGUAGES}
    with zipfile.ZipFile(path) as archive:
        files = [entry.filename for entry in archive.infolist() if not entry.is_dir()]
        paths = {root + name for name in expected}
        assert sorted(files) == sorted(paths), (path, set(files) ^ paths)
        dirs = [entry.filename for entry in archive.infolist() if entry.is_dir()]
        assert sorted(dirs) == sorted(filter(None, (root, root + "bin/", root + "lang/"))), dirs
        if portable and setup:
            with zipfile.ZipFile(path.with_name(stem + ".zip")) as update:
                for name in expected:
                    assert archive.read(root + name) == update.read(name), name
        for name in binaries:
            data = archive.read(root + name)
            pe = struct.unpack_from("<I", data, 0x3C)[0]
            assert struct.unpack_from("<4sH", data, pe) == (b"PE\0\0", MACHINES[arch]), name
            if name.endswith(".exe"):
                check_icon(name, data)
        for code in LANGUAGES:
            assert archive.read(root + f"lang/{code}.lang") == (LANG / f"{code}.lang").read_bytes()
        gui = archive.read(root + "loft.exe")
        if arch in ("amd64", "386"):
            assert "IDR_MAINTENANCE".encode("utf-16le") in gui
            if setup:
                target = "x64" if arch == "amd64" else "x86"
                check_setup(path.with_name(f"{prefix}-{target}-setup.exe"), archive, root, gui)
        for helper in ("loft-core.exe", "loft-service.exe"):
            assert f"bin\\{helper}".encode("utf-16le") in gui, helper
        resources = {
            "IDR_ENGLISH": LANG / "en.lang",
            "IDR_WINDOWS": CLIENT / "design/lang/win.lang",
            "IDR_MARK": BRAND / "png/loft-mark-1024.png",
            "IDR_MARK_ON_DARK": BRAND / "png/loft-mark-on-dark-1024.png",
        }
        for theme, variant in (("DARK", ""), ("LIGHT", "-light")):
            for state, suffix in (("OFF", "-off"), ("ON", ""), ("ERR", "-err")):
                for px in (16, 20, 24, 32):
                    key = f"IDR_{theme}_{state}_{px}"
                    resources[key] = BRAND / f"tray/loft-tray{variant}{suffix}-{px}.png"
        for key, source in resources.items():
            assert key.encode("utf-16le") in gui and source.read_bytes() in gui, key
    print(f"{path.name}: {len(files)} files, embedded translations and 24 tray icons OK")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--setup", action="store_true", help="also check x86 and x64 setup packages")
    parser.add_argument("archives", type=Path, nargs="+")
    args = parser.parse_args()
    for arg in args.archives:
        check_zip(arg, args.setup)
