"""Exercise the installed service on a disposable Windows Actions runner.

Use only a host route in the benchmark range. The live WFP rule is
restricted to that peer. Leave system DNS and the default route alone.
"""
from contextlib import contextmanager
import ctypes
import ipaddress
import os
import re
import socket
import struct
import subprocess
import sys
import time

MAGIC = 0x3254464C
STATUS, OPEN, ENDPOINTS, APPLY, CLOSE, RESET, HOLD, CHECK = range(1, 9)
REPLY = struct.Struct("<5I128s")
LOCAL = int(ipaddress.IPv4Address("198.18.6.1"))
PEER = "198.18.6.2"
ROUTE = int(ipaddress.IPv4Address(PEER))


def running_pid():
    output = subprocess.check_output(["sc.exe", "queryex", "loft"], text=True)
    match = re.search(r"PID\s*:\s*([0-9]+)", output)
    if "RUNNING" not in output or not match or not int(match[1]):
        raise RuntimeError(output)
    return int(match[1])


@contextmanager
def control_pipe():
    import msvcrt
    expected = running_pid()
    name = r"\\.\pipe\loft-ctl"
    try:
        channel = open(f"{name}-{expected}", "r+b", buffering=0)
    except FileNotFoundError:
        channel = open(name, "r+b", buffering=0)
    with channel:
        peer = ctypes.c_ulong()
        handle = ctypes.c_void_p(msvcrt.get_osfhandle(channel.fileno()))
        if not ctypes.windll.kernel32.GetNamedPipeServerProcessId(handle, ctypes.byref(peer)):
            raise ctypes.WinError()
        if peer.value != expected:
            raise RuntimeError(f"control pipe belongs to PID {peer.value}, SCM reports {expected}")
        yield channel


def require_runner():
    if (sys.platform != "win32" or os.getenv("GITHUB_ACTIONS") != "true"
            or os.getenv("LOFT_TEST_RUNNER") != "github-hosted"
            or not ctypes.windll.shell32.IsUserAnAdmin()):
        raise RuntimeError("requires an isolated hosted Windows runner")


def request(op, attempt=0, *, prefix=32, pid=None, reject=False):
    apply = op == APPLY
    data = struct.pack("<8I256s", MAGIC, op, attempt, 0, pid if pid is not None else os.getpid(),
                       LOCAL if apply else 0,
                       1280 if apply else 0, int(apply), b"")
    if apply:
        data += struct.pack("<3I", ROUTE, prefix, 1)
    data = data.ljust(8 * 4 + 256 + 512 * 12, b"\0")
    with control_pipe() as pipe:
        if pipe.write(data) != len(data):
            raise RuntimeError("short control write")
        magic, error, owner, held, active, message = REPLY.unpack(pipe.read(REPLY.size))
    if magic != MAGIC or held or bool(error) != reject:
        raise RuntimeError(f"op={op} error={error} owner={owner} held={held} {message.rstrip(bytes(1))!r}")
    return owner, active


def wait_idle():
    for _ in range(80):
        if request(STATUS) == (0, 0):
            return
        time.sleep(0.125)
    raise RuntimeError("service failed to release the tunnel")


def has_route():
    output = subprocess.check_output(["route.exe", "print", "-4", PEER], text=True)
    return any(line.split()[:2] == [PEER, "255.255.255.255"] for line in output.splitlines())


def receive_probe(pipe, *, blocked=False):
    # The only destination is a directly attached /32 on this Wintun.
    # Wait for the new address to become usable and for a complete frame.
    import msvcrt
    handle = ctypes.c_void_p(msvcrt.get_osfhandle(pipe.fileno()))
    marker = os.urandom(24)
    pending = bytearray()
    deadline = time.monotonic() + 10
    with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as sock:
        while True:
            try:
                sock.bind((str(ipaddress.IPv4Address(LOCAL)), 0))
                break
            except OSError:
                if time.monotonic() >= deadline:
                    raise
                time.sleep(0.1)
        try:
            sock.sendto(marker, (PEER, 48100))
        except OSError as exc:
            if blocked and exc.winerror == 10013:  # WSAEACCES
                return
            raise
        deadline = time.monotonic() + (1.5 if blocked else 10)
        while time.monotonic() < deadline:
            available = ctypes.c_ulong()
            if not ctypes.windll.kernel32.PeekNamedPipe(handle, None, 0, None,
                                                       ctypes.byref(available), None):
                raise ctypes.WinError()
            if not available.value:
                time.sleep(0.025)
                continue
            pending.extend(pipe.read(available.value))
            while len(pending) >= 4:
                size, = struct.unpack_from("<I", pending)
                if not 20 <= size <= 65535:
                    raise RuntimeError(f"invalid packet size {size}")
                if len(pending) < size + 4:
                    break
                frame = pending[4:size + 4]
                del pending[:size + 4]
                if (frame[9] == socket.IPPROTO_UDP and frame[16:20] == socket.inet_aton(PEER)
                        and frame.endswith(marker)):
                    if blocked:
                        raise RuntimeError("UDP probe reached Wintun while WFP block was active")
                    return
    if not blocked:
        raise RuntimeError("no local probe on Wintun packet pipe")


def check_wfp(pipe):
    receive_probe(pipe)
    with subprocess.Popen(["packages/test-hold.exe", "--probe"], text=True,
                          stdin=subprocess.PIPE, stdout=subprocess.PIPE) as guard:
        try:
            if guard.stdout.readline().strip() != "READY":
                raise RuntimeError("WFP helper failed to activate the scoped filter")
            receive_probe(pipe, blocked=True)
            if guard.poll() is not None:
                raise RuntimeError("WFP helper exited during probe")
            guard.communicate(input="\n", timeout=10)
            if guard.returncode:
                raise RuntimeError("WFP helper failed to release the filter")
        finally:
            if guard.poll() is None:
                guard.kill()
    receive_probe(pipe)
    print("WFP live UDP check passed: delivered, blocked, delivered after release")


def test_tunnel():
    require_runner()
    assert request(STATUS) == (0, 0) and not has_route()
    # The control connection is short-lived. The monitored GUI owns the
    # adapter even between commands and can die before starting loft-core.
    subprocess.run([sys.executable, __file__, "owner"], check=True, timeout=60)
    wait_idle()
    attempt = 42
    assert request(OPEN, attempt) == (attempt, 0)
    assert request(ENDPOINTS, attempt) == (attempt, 0)
    assert request(APPLY, attempt, reject=True) == (attempt, 0)
    assert not has_route()
    path = rf"\\.\pipe\loft-tun-{os.getpid()}-{attempt}"
    with open(path, "r+b", buffering=0) as pipe:
        assert request(APPLY, attempt, pid=0, reject=True) == (attempt, 0)
        for _ in range(3):
            assert request(APPLY, attempt) == (attempt, 1)
        assert has_route()
        check_wfp(pipe)
        assert request(APPLY, attempt, prefix=33, reject=True) == (attempt, 1)
        assert request(CLOSE, attempt - 1, reject=True) == (attempt, 1)
        subprocess.run([sys.executable, __file__, "other"], check=True, timeout=15)
        assert request(CHECK, attempt) == (attempt, 1) and has_route()
    # A broken packet pipe releases the adapter even with the GUI alive.
    wait_idle()
    assert not has_route()
    assert request(OPEN, 43) == (43, 0)
    assert request(CLOSE, attempt, reject=True) == (43, 0)
    assert request(CLOSE, 43) == (0, 0)
    print("Wintun readiness, local UDP packet, host route, stale commands, owner exit and broken pipe passed")


if __name__ == "__main__":
    require_runner()
    if sys.argv[1:] == ["owner"]:
        assert request(OPEN, 41) == (41, 0)
    elif sys.argv[1:] == ["other"]:
        assert request(CLOSE, 42, reject=True) == (42, 1)
    else:
        raise RuntimeError("run through service_update.py")
