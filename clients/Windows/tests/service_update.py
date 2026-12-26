"""Exercise the actual SCM, signature verification and file swap on a fresh Windows CI runner."""
import ctypes
import hashlib
import os
from pathlib import Path
import re
import shutil
import struct
import subprocess
import sys
import time
import uuid
import zipfile


def snapshot(root):
    return {p.relative_to(root): hashlib.sha256(p.read_bytes()).digest()
            for p in root.rglob("*") if p.is_file()}


def running_pid():
    output = subprocess.check_output(["sc.exe", "queryex", "loft"], text=True)
    match = re.search(r"PID\s*:\s*([0-9]+)", output)
    if "RUNNING" not in output or not match or not int(match[1]):
        raise RuntimeError(output)
    return int(match[1])


def exchange(version, archive, manifest, signature, *, reject=False, rollback=False):
    # Only the desktop responses are simulated. The production worker must
    # keep this same connection alive across stopping and restarting Loft.
    for _ in range(50):
        with open(r"\\.\pipe\loft-ctl", "r+b", buffering=0) as pipe:
            def expect(value):
                got = pipe.read(1)
                if got != bytes([value]):
                    raise RuntimeError(f"expected update reply {value}, received {got!r}")

            pipe.write(b"update-v1")
            status = pipe.read(1)
            if status == b"\x83":  # previous transfer still exiting
                time.sleep(0.1)
                continue
            if status != b"\x80":
                raise RuntimeError(f"service refused connection {status!r}")
            pipe.write(struct.pack("<II32s384s", len(archive), len(manifest), version.encode(), signature))
            pipe.write(manifest)
            for start in range(0, len(archive), 32768):
                pipe.write(archive[start:start + 32768])
            if reject:
                expect(0x82)
                return
            expect(0x81)
            pipe.write(b"\x80")
            expect(32)  # close old desktop
            pipe.write(b"\x01")
            expect(33)  # start new desktop
            if rollback:
                pipe.write(b"\x00")
                expect(34)  # undo launch
                pipe.write(b"\x01")
                expect(35)  # reopen original desktop
                pipe.write(b"\x01")
                expect(8)   # INSTALL_LAUNCH
            else:
                pipe.write(b"\x01")
                expect(0)
            return
    raise RuntimeError("update worker unavailable")


def main():
    if (sys.platform != "win32" or os.getenv("GITHUB_ACTIONS") != "true"
            or os.getenv("LOFT_TEST_RUNNER") != "github-hosted" or not ctypes.windll.shell32.IsUserAnAdmin()):
        raise RuntimeError("requires an isolated hosted Windows runner")
    if subprocess.run(["sc.exe", "query", "loft"]).returncode != 1060:
        raise RuntimeError("expected a clean runner with no Loft service")
    version = Path("VERSION").read_text().strip()
    prefix = f"packages/loft-windows-{version}"
    archive = Path(prefix + "-amd64.zip")
    data = archive.read_bytes()
    sums = Path(prefix + "-SHA256SUMS.txt").read_bytes()
    signature = Path(prefix + "-update.sig").read_bytes()
    root = Path(os.environ["ProgramFiles"]) / f"Loft test {uuid.uuid4()}"
    root.mkdir()
    service = root / "bin/loft-service.exe"
    registered = False
    try:
        with zipfile.ZipFile(archive) as package:
            package.extractall(root)
        new = snapshot(root)
        shutil.copyfile("packages/previous-service.exe", service)
        (root / "lang/ru.lang").write_bytes(b"old translation\n")
        old = snapshot(root)
        assert old[Path("bin/loft-service.exe")] != new[Path("bin/loft-service.exe")]
        subprocess.run([service, "--install"], check=True, timeout=60)
        registered = True
        initial = running_pid()
        print(f"Previous service running with PID {initial}")
        exchange(version, data, sums, bytes(384), reject=True)
        exchange(version, data[:-1] + bytes([data[-1] ^ 1]), sums, signature, reject=True)
        assert running_pid() == initial and snapshot(root) == old
        print("Invalid signature and modified ZIP rejected without stopping the service")
        exchange(version, data, sums, signature, rollback=True)
        restored = running_pid()
        assert restored != initial and snapshot(root) == old
        print(f"Simulated GUI startup failure restored all {len(old)} files and restarted the previous service with PID {restored}")
        exchange(version, data, sums, signature)
        updated = running_pid()
        assert updated != restored and snapshot(root) == new
        print(f"Installed {version}, verified all {len(new)} files and running service PID {updated}")
        exchange(version, data, sums, signature, reject=True)
        assert running_pid() == updated and snapshot(root) == new
        print("Windows service signature, rollback, restart and replay check passed")
        if os.getenv("LOFT_TEST_TUNNEL") == "1":
            from service_tunnel import test_tunnel
            test_tunnel()
            assert running_pid() == updated
    finally:
        if registered:
            subprocess.run([service, "--uninstall"], check=True, timeout=60)
        shutil.rmtree(root)


if __name__ == "__main__":
    main()
