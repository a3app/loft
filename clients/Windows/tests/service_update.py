"""Exercise the actual SCM, signature verification and file swap on a fresh Windows CI runner."""
import ctypes
import hashlib
import os
from pathlib import Path
import shutil
import struct
import subprocess
import sys
import time
import tempfile
import uuid
import zipfile

from service_tunnel import STATUS, control_pipe, request, running_pid, test_tunnel


def snapshot(root):
    return {p.relative_to(root): hashlib.sha256(p.read_bytes()).digest()
            for p in root.rglob("*") if p.is_file()}


def exchange(version, archive, manifest, signature, *, reject=False, rollback=False):
    # Only the desktop responses are simulated. The production worker must
    # keep this same connection alive across stopping and restarting Loft.
    for _ in range(50):
        with control_pipe() as pipe:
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


def desktop_update(root, protected, version, data, sums, signature, expected):
    # Execute the old GUI fixture from the directory being updated. Its
    # observer outlives that process and reports the final transaction result.
    shutil.copyfile("packages/test-portable.exe", root / "loft.exe")
    (root / "lang/ru.lang").write_bytes(b"old translation\n")
    previous, old_service = snapshot(root), snapshot(protected)
    for result in ("restored", "committed"):
        initial = running_pid()
        with tempfile.TemporaryDirectory(prefix="Loft update ") as folder:
            work = Path(folder).resolve()
            (work / "update.zip").write_bytes(data)
            (work / "update.sums").write_bytes(sums)
            (work / "update.sig").write_bytes(signature)
            env = os.environ.copy()
            if result == "restored":
                env["LOFT_TEST_FAIL_LAUNCH"] = "1"
            subprocess.run([root / "loft.exe", "--submit", work, version], check=True, timeout=90, env=env)
            deadline = time.monotonic() + 90
            # The observer image stays locked until the process exits.
            while True:
                try:
                    if (work / "observer.result").exists():
                        (work / "loft.exe").unlink()
                        break
                except PermissionError:
                    pass
                if time.monotonic() > deadline:
                    raise RuntimeError("portable observer did not finish")
                time.sleep(0.1)
            assert (work / "observer.result").read_text() == result
        current = running_pid()
        assert current != initial and request(STATUS) == (0, 0)
        print(f"Verified control channel with restarted service PID {current} (previously {initial})")
        if result == "restored":
            assert snapshot(root) == previous and snapshot(protected) == old_service
        else:
            assert snapshot(root) == expected
            assert snapshot(protected) == {path: expected.get(path, digest) for path, digest in old_service.items()}
        print(f"Portable desktop closed, {result} all {len(previous)} user files and protected service")


def portable_test(version, archive, data, sums, signature):
    # The fake desktop never changes the portable folder. SYSTEM must only
    # change the two protected files, even across a simulated failed launch.
    protected = Path(os.environ["ProgramFiles"]) / "Loft Tunnel"
    assert not protected.exists()
    with tempfile.TemporaryDirectory(prefix="Loft portable ") as temp:
        root = Path(temp).resolve()
        service = root / "bin/loft-service.exe"
        with zipfile.ZipFile(archive) as package:
            package.extractall(root)
        expected = snapshot(root)
        shutil.copyfile("packages/previous-service.exe", service)
        # Explicit user write access even if the CI temp directory is owned
        # by Administrators. Model the service path used by old clients.
        subprocess.run(["icacls.exe", root, "/grant", os.environ["USERNAME"] + ":(M)"], check=True)
        before = snapshot(root)
        subprocess.run(["sc.exe", "create", "loft", "binPath=", f'"{service}"'], check=True)
        try:
            subprocess.run([service, "--install"], check=True, timeout=60)
            initial = running_pid()
            path = subprocess.check_output(["sc.exe", "qc", "loft"], text=True)
            assert str(protected / "bin/loft-service.exe").lower() in path.lower(), path
            old = snapshot(protected)
            assert set(old) == {Path("owner.dat"), Path("bin/loft-service.exe"), Path("bin/wintun.dll")}
            exchange(version, data, sums, signature, rollback=True)
            assert initial != running_pid() and snapshot(protected) == old
            assert snapshot(root) == before
            exchange(version, data, sums, signature)
            with zipfile.ZipFile(archive) as package:
                for name in ("bin/loft-service.exe", "bin/wintun.dll"):
                    assert (protected / name).read_bytes() == package.read(name)
            assert snapshot(root) == before and snapshot(protected)[Path("owner.dat")] == old[Path("owner.dat")]
        finally:
            subprocess.run([service, "--uninstall"], check=True, timeout=60)
        assert not protected.exists() and snapshot(root) == before
        subprocess.run([service, "--install"], check=True, timeout=60)
        try:
            assert running_pid() and protected.is_dir()
            if os.getenv("LOFT_TEST_DESKTOP_UPDATE") == "1":
                desktop_update(root, protected, version, data, sums, signature, expected)
        finally:
            subprocess.run([service, "--uninstall"], check=True, timeout=60)
        assert not protected.exists()
        print("Portable migration, service-only update, rollback, clean install and removal passed")


def legacy_test(archive):
    """Previous installed layout plus a newer desktop unpacked elsewhere."""
    def wait_for(state):
        for _ in range(150):
            if state in subprocess.check_output(["sc.exe", "query", "loft"], text=True):
                return
            time.sleep(.1)
        raise RuntimeError(f"legacy service did not reach {state}")

    program_files = Path(os.environ["ProgramFiles"])
    old = program_files / "Loft"
    target = program_files / "Loft Tunnel"
    if old.exists() or target.exists() or subprocess.run(["sc.exe", "query", "loft"]).returncode != 1060:
        raise RuntimeError("legacy test requires an empty SCM and unused installation paths")
    old.mkdir()
    try:
        with tempfile.TemporaryDirectory(prefix="Loft legacy ") as temp:
            root = Path(temp)
            with zipfile.ZipFile(archive) as package:
                package.extractall(root)
            svc = root / "bin/loft-service.exe"
            previous = old / "loft-svc.exe"
            shutil.copyfile("packages/previous-service.exe", previous)
            shutil.copyfile(root / "loft.exe", old / "loft.exe")
            shutil.copyfile(root / "bin/loft-core.exe", old / "loft-front.exe")
            original = snapshot(old)
            subprocess.run(["sc.exe", "create", "loft", "binPath=", f'"{previous}"', "start=", "disabled"], check=True)
            migrated = False
            try:
                # A normal install cannot take over, and a failed service
                # start must restore the exact older path and stopped state.
                for flag in ("--install", "--upgrade-legacy"):
                    assert subprocess.run([svc, flag], timeout=60).returncode
                    assert not target.exists() and snapshot(old) == original
                    assert str(previous).lower() in subprocess.check_output(["sc.exe", "qc", "loft"], text=True).lower()
                subprocess.run(["sc.exe", "config", "loft", "start=", "auto"], check=True)
                for busy in ("tun", "hold"):
                    subprocess.run(["sc.exe", "start", "loft", busy], check=True)
                    wait_for("RUNNING")
                    before = running_pid()
                    assert subprocess.run([svc, "--upgrade-legacy"], timeout=60).returncode
                    assert running_pid() == before and not target.exists() and snapshot(old) == original
                    subprocess.run(["sc.exe", "stop", "loft"], check=True)
                    wait_for("STOPPED")
                subprocess.run(["sc.exe", "start", "loft"], check=True)
                wait_for("RUNNING")
                before = running_pid()
                subprocess.run([svc, "--upgrade-legacy"], check=True, timeout=60)
                migrated = True
                assert before != running_pid() and snapshot(old) == original
                assert str(target / "bin/loft-service.exe").lower() in subprocess.check_output(["sc.exe", "qc", "loft"], text=True).lower()
                owner = (target / "owner.dat").read_bytes().decode("utf-16-le")
                assert owner.endswith("\0") and Path(owner[:-1]) == root
                request(STATUS)
                assert subprocess.run([svc, "--upgrade-legacy"], timeout=60).returncode
            finally:
                if migrated:
                    subprocess.run([svc, "--uninstall"], check=True, timeout=60)
                else:
                    subprocess.run(["sc.exe", "stop", "loft"])
                    subprocess.run(["sc.exe", "delete", "loft"])
            assert not target.exists()
        print("Legacy installation, disabled service rollback, migration and restart passed")
    finally:
        shutil.rmtree(old)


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
        if os.getenv("LOFT_TEST_TUNNEL") == "1":
            test_tunnel(backend="registry")
            assert running_pid() == initial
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
            test_tunnel(backend="api")
            assert running_pid() == updated
    finally:
        if registered:
            subprocess.run([service, "--uninstall"], check=True, timeout=60)
        shutil.rmtree(root)
    portable_test(version, archive, data, sums, signature)
    legacy_test(archive)


if __name__ == "__main__":
    main()
