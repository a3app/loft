"""Exercise the installed service on a disposable Windows Actions runner.

Use only a host route in the benchmark range. The live WFP rule is
restricted to that peer. Exercise DNS only on the temporary adapter.
Never change DNS on physical interfaces or replace the default route.
"""
from contextlib import contextmanager
import ctypes
import ipaddress
import os
from pathlib import Path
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


def request(op, attempt=0, *, prefix=32, pid=None, reject=False, dns="", via=True, backend=None):
    apply = op == APPLY
    data = struct.pack("<8I256s", MAGIC, op, attempt, 0, pid if pid is not None else os.getpid(),
                       LOCAL if apply else 0,
                       1280 if apply else 0, int(apply), dns.encode("ascii"))
    if apply:
        data += struct.pack("<3I", ROUTE, prefix, int(via))
    data = data.ljust(8 * 4 + 256 + 512 * 12, b"\0")
    with control_pipe() as pipe:
        if pipe.write(data) != len(data):
            raise RuntimeError("short control write")
        magic, error, owner, held, active, message = REPLY.unpack(pipe.read(REPLY.size))
    if magic != MAGIC or held or bool(error) != reject:
        raise RuntimeError(f"op={op} error={error} owner={owner} held={held} {message.rstrip(bytes(1))!r}")
    if apply and not error:
        detail = message.rstrip(bytes(1))
        assert detail.startswith(b"apply tun=") and re.search(rb" wait=[0-9]+[+][0-9]+ms", detail), detail
        assert (b"dns=system" in detail) == (not dns), detail
        assert b"notify=0" in detail.split() and b"flush=0" in detail.split(), detail
        if backend:
            assert f"dns={backend}".encode() in detail.split(), detail
            print(detail.decode("ascii"))
    return owner, active


def wait_idle():
    for _ in range(80):
        if request(STATUS) == (0, 0):
            return
        time.sleep(0.125)
    raise RuntimeError("service failed to release the tunnel")


def peer_interfaces():
    output = subprocess.check_output(["route.exe", "print", "-4", PEER], text=True)
    return [cols[-2] for line in output.splitlines()
            if (cols := line.split())[:2] == [PEER, "255.255.255.255"] and len(cols) >= 5]


def has_route():
    return bool(peer_interfaces())


def peer_source():
    # A UDP connect selects a source address without sending a datagram.
    # route print alone can miss stale paths in the destination cache.
    with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as probe:
        probe.connect((PEER, 443))
        return probe.getsockname()[0]


def check_split(attempt):
    # Only switch the test /32. Never send a packet over the direct route.
    tun = str(ipaddress.IPv4Address(LOCAL))
    assert peer_interfaces() == [tun]
    assert peer_source() == tun
    assert request(APPLY, attempt, via=False) == (attempt, 1)
    direct = peer_interfaces()
    assert len(direct) == 1 and direct[0] != tun, direct
    assert peer_source() != tun
    assert request(APPLY, attempt, via=True) == (attempt, 1)
    assert peer_interfaces() == [tun]
    assert peer_source() == tun
    print("Split /32 switched from Wintun to direct and back without stale entries")


def check_network_repair(attempt, pipe, backend):
    import winreg

    # Match the test lease and adapter before editing its single host route.
    def adapter(action):
        command = (
            "$ErrorActionPreference='Stop'; "
            "$addr = @(Get-NetIPAddress -AddressFamily IPv4 -IPAddress '198.18.6.1'); "
            "if ($addr.Count -ne 1) {throw 'Expected one test IP'}; "
            "$a = Get-NetAdapter -IncludeHidden -InterfaceIndex $addr[0].InterfaceIndex; "
            "if ($a.Name -notlike 'Loft*' -or $a.HardwareInterface -or "
            "$a.DriverFileName -notlike '*wintun.sys') "
            "{throw 'Unexpected interface'}; " + action
        )
        return subprocess.check_output(
            ["powershell.exe", "-NoProfile", "-NonInteractive", "-Command", command],
            text=True, timeout=30
        ).strip()

    guid = adapter(
        "Remove-NetRoute -InterfaceIndex $a.ifIndex -DestinationPrefix '198.18.6.2/32' "
        "-PolicyStore ActiveStore -Confirm:$false; "
        "([guid]$a.InterfaceGuid).ToString('B')"
    )
    deadline = time.monotonic() + 24
    while not has_route() and time.monotonic() < deadline:
        assert request(CHECK, attempt) == (attempt, 1)
        time.sleep(0.25)
    assert has_route(), "watchdog did not recover the host route"
    key = "SYSTEM\\CurrentControlSet\\Services\\Tcpip\\Parameters\\Interfaces\\" + guid

    def current_dns():
        with winreg.OpenKey(winreg.HKEY_LOCAL_MACHINE, key) as handle:
            try:
                return winreg.QueryValueEx(handle, "NameServer")[0]
            except FileNotFoundError:
                return None

    def effective_dns():
        return adapter(
            "(Get-DnsClientServerAddress -InterfaceIndex $a.ifIndex -AddressFamily IPv4)"
            ".ServerAddresses -join ','"
        )

    # No public query is sent. The only configured resolver here is the
    # directly attached test peer. Keep this interval as short as possible.
    previous = current_dns()
    previous_effective = effective_dns()
    log = Path(os.environ["ProgramData"]) / "loft" / "svc.log"
    offset = log.stat().st_size
    # A resolver routed outside the tunnel must be rejected before publication.
    assert request(APPLY, attempt, via=False, dns=PEER, reject=True) == (attempt, 1)
    assert peer_interfaces() == [str(ipaddress.IPv4Address(LOCAL))]
    assert current_dns() == previous
    print("Off-tunnel DNS rejected, previous host route restored")
    try:
        assert request(APPLY, attempt, dns=PEER, backend=backend) == (attempt, 1)
        assert current_dns() == PEER
        assert effective_dns() == PEER, "resolver missing from the Windows DNS client"
        receive_probe(pipe, dns=True)
        print("DNS query to the configured resolver captured on Wintun (UDP/53)")
        assert request(APPLY, attempt, dns="not-an-ip", reject=True) == (attempt, 1)
        assert current_dns() == PEER
        with winreg.OpenKey(winreg.HKEY_LOCAL_MACHINE, key, 0, winreg.KEY_SET_VALUE) as handle:
            winreg.SetValueEx(handle, "NameServer", 0, winreg.REG_SZ, "")
        assert request(APPLY, attempt, dns=PEER, backend=backend) == (attempt, 1)
        assert current_dns() == PEER, "DNS drift not repaired"
    finally:
        assert request(APPLY, attempt) == (attempt, 1)
    assert current_dns() == previous, "original DNS not restored"
    assert effective_dns() == previous_effective, "Windows DNS client settings not restored"
    if backend == "registry":
        # Verify the actual notifications, including any watchdog repair. A
        # default zero in the reply alone does not prove a call took place.
        changes = [line.lower() for line in log.read_bytes()[offset:].splitlines()
                   if b"dns registry " in line]
        suffix = f"adapter={guid} notify=0 flush=0".lower().encode()
        assert len(changes) >= 3 and all(line.endswith(suffix) for line in changes), changes
        assert all(b"registry set " in line for line in changes[:-1]), changes
        assert b"registry restore " in changes[-1], changes
        print(f"Registry DNS on Wintun {guid}: {len(changes)} notifications, notify=0 flush=0")
    print(f"Wintun route repair, invalid DNS, DNS repair and restoration passed ({backend})")


def check_dns_fallback(pipe, sock, frame, query):
    # Give the actual query to the TUN handler. Keep the service pipe in
    # this process since the service checks its owner against the lease.
    output = subprocess.check_output(
        ["packages/test-inbound.exe", "-test.run=^TestWintunDNSFallback$", "-test.timeout=10s"],
        env={**os.environ, "LOFT_TEST_DNS_FRAME": frame.hex()}, stderr=subprocess.STDOUT, text=True, timeout=15,
    )
    assert re.search(r"upstream=1\.1\.1\.1:53 .*event=primary-failed", output), output
    assert re.search(r"upstream=8\.8\.8\.8:53 .*result=ok event=backup-active", output), output
    match = re.search(r"^DNS_FRAME=([0-9a-f]+)$", output, re.MULTILINE)
    assert match, output
    reply = bytes.fromhex(match[1])
    assert reply[12:20] == socket.inet_aton(PEER) + struct.pack("!I", LOCAL)
    assert struct.unpack_from("!HH", reply, 20) == (53, sock.getsockname()[1])
    expected = (query[:2] + struct.pack("!5H", 0x8100, 1, 1, 0, 0) + query[12:] +
                struct.pack("!HHHIH4s", 0xc00c, 1, 1, 0, 4, socket.inet_aton("192.0.2.42")))
    assert reply[28:] == expected
    packet = struct.pack("<I", len(reply)) + reply
    if pipe.write(packet) != len(packet):
        raise RuntimeError("short Wintun DNS reply write")
    sock.settimeout(5)
    answer, peer = sock.recvfrom(4096)
    assert peer == (PEER, 53) and answer == expected, (peer, answer)
    print("Wintun DNS round trip passed: simulated 1.1.1.1 timeout, 8.8.8.8 answer delivered to Windows")


def receive_probe(pipe, *, blocked=False, dns=False):
    # The only destination is a directly attached /32 on this Wintun.
    # Wait for the new address to become usable and for a complete frame.
    import msvcrt
    handle = ctypes.c_void_p(msvcrt.get_osfhandle(pipe.fileno()))
    marker = os.urandom(24)
    port = 48100
    if dns:
        # A unique A query for an isolated .invalid name. No public resolver.
        port = 53
        marker = (os.urandom(2) + struct.pack("!5H", 0x0100, 1, 0, 0, 0) +
                  b"\x10" + os.urandom(8).hex().encode() + b"\x07invalid\0\0\1\0\1")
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
            sock.sendto(marker, (PEER, port))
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
                        and frame[12:16] == struct.pack("!I", LOCAL)
                        and struct.unpack_from("!H", frame, 4 * (frame[0] & 15) + 2)[0] == port
                        and frame.endswith(marker)):
                    if blocked:
                        raise RuntimeError("UDP probe reached Wintun while WFP block was active")
                    if dns:
                        check_dns_fallback(pipe, sock, frame, marker)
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


def test_tunnel(*, backend):
    require_runner()
    print(f"Testing Wintun with DNS backend {backend}")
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
        check_split(attempt)
        check_wfp(pipe)
        check_network_repair(attempt, pipe, backend)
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
