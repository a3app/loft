"""Exercise the installed service on a disposable Windows Actions runner.

Use only host routes in the benchmark range. The live WFP rule is
restricted to the test peer. Exercise DNS only on temporary adapters.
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


def peer_interfaces(peer=PEER):
    output = subprocess.check_output(["route.exe", "print", "-4", peer], text=True)
    return [cols[-2] for line in output.splitlines()
            if (cols := line.split())[:2] == [peer, "255.255.255.255"] and len(cols) >= 5]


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


def check_dns_fallback(pipe, sock, frame, query, local, gateway):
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
    assert reply[12:20] == socket.inet_aton(gateway) + struct.pack("!I", local)
    assert struct.unpack_from("!HH", reply, 20) == (53, sock.getsockname()[1])
    expected = (query[:2] + struct.pack("!5H", 0x8100, 1, 1, 0, 0) + query[12:] +
                struct.pack("!HHHIH4s", 0xc00c, 1, 1, 0, 4, socket.inet_aton("192.0.2.42")))
    assert reply[28:] == expected
    packet = struct.pack("<I", len(reply)) + reply
    if pipe.write(packet) != len(packet):
        raise RuntimeError("short Wintun DNS reply write")
    sock.settimeout(5)
    answer, peer = sock.recvfrom(4096)
    assert peer == (gateway, 53) and answer == expected, (peer, answer)
    print("Wintun DNS round trip passed: simulated 1.1.1.1 timeout, 8.8.8.8 answer delivered to Windows")


def receive_probe(pipe, *, blocked=False, dns=False, local=LOCAL, peer=PEER):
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
                sock.bind((str(ipaddress.IPv4Address(local)), 0))
                break
            except OSError:
                if time.monotonic() >= deadline:
                    raise
                time.sleep(0.1)
        try:
            sock.sendto(marker, (peer, port))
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
                if (frame[9] == socket.IPPROTO_UDP and frame[16:20] == socket.inet_aton(peer)
                        and frame[12:16] == struct.pack("!I", local)
                        and struct.unpack_from("!H", frame, 4 * (frame[0] & 15) + 2)[0] == port
                        and frame.endswith(marker)):
                    if blocked:
                        raise RuntimeError("UDP probe reached Wintun while WFP block was active")
                    if dns:
                        check_dns_fallback(pipe, sock, frame, marker, local, peer)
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


RENAME, FORGET = 9, 10
GROUP_MAGIC = 0x3354464C
GROUP_REPLY = struct.Struct("<5I128s2I")
SECOND = int(ipaddress.IPv4Address("198.18.7.1"))
OTHER = "198.18.7.2"
SERVER = "198.18.8.1"


def group_request(op, attempt, rank, *, reject=False, duplicate=False, label=None, shared=False):
    # Never install a default route or enable live machine-wide blocking here.
    second = rank == 2
    routes, dns, local = [], "", 0
    if op == APPLY:
        local = (LOCAL + 14 if shared else SECOND) if second and not duplicate else LOCAL
        dns = PEER + "," + OTHER if second and not shared else PEER
        routes = [(addr, 1) for addr in dns.split(",")]
    elif op == ENDPOINTS:
        routes = [(SERVER, 2)]
    data = struct.pack("<8I256s", GROUP_MAGIC, op, attempt, 0, os.getpid(), local, 1280,
                       len(routes), dns.encode("ascii"))
    for addr, via in routes:
        data += struct.pack("<3I", int(ipaddress.IPv4Address(addr)), 32, via)
    data = data.ljust(8 * 4 + 256 + 512 * 12, b"\0")
    key = f"ci-profile-{rank}".encode()
    data += struct.pack("<40s128sI", key, label or key, rank)
    data += struct.pack("<4I", 0, 1, 0, 0) + bytes(512 * 12)
    with control_pipe() as pipe:
        assert pipe.write(data) == len(data)
        magic, error, owner, held, active, message, primary, priority = GROUP_REPLY.unpack(pipe.read(GROUP_REPLY.size))
    detail = message.rstrip(b"\0")
    if magic != GROUP_MAGIC or held or bool(error) != reject:
        raise RuntimeError(f"group op={op} attempt={attempt} error={error} owner={owner} {detail!r}")
    if duplicate:
        assert b"duplicate local IPv4" in detail, detail
    if not error and op in (CHECK, APPLY):
        assert active and owner == attempt and rank == priority
    return primary


def group_adapters():
    script = (
        "$ErrorActionPreference='Stop'; "
        "Get-NetAdapter -IncludeHidden | Where-Object {$_.Name -like 'Loft - ci-*' "
        "-and $_.DriverFileName -like '*wintun.sys'} | ForEach-Object {"
        "$_.Name + '|' + $_.InterfaceGuid + '|' + "
        "((Get-DnsClientServerAddress -InterfaceIndex $_.ifIndex -AddressFamily IPv4).ServerAddresses -join ',')}"
    )
    lines = subprocess.check_output(["powershell.exe", "-NoProfile", "-NonInteractive",
                                     "-Command", script], text=True, timeout=30)
    return {name.rsplit(" [", 1)[0]: (guid, dns) for name, guid, dns in
            (line.split("|") for line in lines.splitlines() if line)}


@contextmanager
def group_pipe(attempt, rank, **options):
    group_request(OPEN, attempt, rank, **options)
    try:
        group_request(ENDPOINTS, attempt, rank)
        pipe = open(rf"\\.\pipe\loft-tun-{os.getpid()}-{attempt}", "r+b", buffering=0)
    except Exception:
        group_request(CLOSE, attempt, rank)
        raise
    with pipe:
        try:
            yield pipe
        finally:
            group_request(CLOSE, attempt, rank)


def check_group_wfp(first, second):
    with subprocess.Popen(["packages/test-hold.exe", "--multi"], text=True,
                          stdin=subprocess.PIPE, stdout=subprocess.PIPE) as guard:
        try:
            for a, b in ((True, False), (True, True), (False, True)):
                assert guard.stdout.readline().strip() == "READY", guard.poll()
                receive_probe(first, blocked=not a, dns=a and b)
                receive_probe(second, blocked=not b, dns=a and b, local=SECOND, peer=OTHER)
                assert guard.poll() is None
                guard.stdin.write("\n")
                guard.stdin.flush()
            assert guard.wait(timeout=10) == 0
        finally:
            if guard.poll() is None:
                guard.kill()
    receive_probe(first)
    print("WFP scoped permits passed: A only, both with UDP/53 round trips, B only, released")


def check_multi():
    require_runner()
    assert not group_adapters() and not any(peer_interfaces(p) for p in (PEER, OTHER, SERVER))
    one, two = "Loft - ci-profile-1", "Loft - ci-profile-2"
    log = Path(os.environ["ProgramData"]) / "loft" / "svc.log"
    offset = log.stat().st_size
    # Start in reverse priority order. Hand off a shared DNS host route
    # twice, without touching the surviving Wintun session or its pipe.
    with group_pipe(52, 2) as second:
        assert group_request(APPLY, 52, 2) == 52
        with group_pipe(51, 1) as first:
            assert group_request(APPLY, 51, 1) == 51
            assert group_request(APPLY, 52, 2, duplicate=True, reject=True) == 51
            assert group_request(CHECK, 52, 2) == 51
            assert peer_interfaces() == ["198.18.6.1"] and peer_interfaces(OTHER) == ["198.18.7.1"]
            assert len(peer_interfaces(SERVER)) == 1
            check_group_wfp(first, second)
            active = group_adapters()
            print("Active TUN adapters and DNS:", active)
            assert active[one][0] != active[two][0] and active[one][1] == PEER and active[two][1] == OTHER, active
        assert group_request(CHECK, 52, 2) == 52
        assert peer_interfaces() == ["198.18.7.1"] and len(peer_interfaces(SERVER)) == 1
        receive_probe(second, local=SECOND)
        idle = group_adapters()
        assert idle[one] == (active[one][0], "") and idle[two] == (active[two][0], PEER + "," + OTHER), idle
        group_request(RENAME, 0, 1, label=b"ci-renamed")
        with group_pipe(53, 1, label=b"ci-renamed") as reopened:
            assert group_request(APPLY, 53, 1) == 53
            group_request(CLOSE, 51, 1, reject=True)
            assert group_adapters()["Loft - ci-renamed"] == active[one]
            assert b"adapter reused id=53 " in log.read_bytes()[offset:]
            print("Reused adapter after disconnect and rename:", active[one][0])
            receive_probe(reopened)
        group_request(FORGET, 0, 1)
        assert group_request(CHECK, 52, 2) == 52
        receive_probe(second, local=SECOND, peer=OTHER)
    group_request(FORGET, 0, 2)
    assert not any(peer_interfaces(p) for p in (PEER, OTHER, SERVER))
    assert not group_adapters()
    # Like the two Win7 profiles: different leases in one subnet, identical
    # server and resolver. A standby may have no private peer routes at all.
    # Exercise both creation orders with fresh adapters, not just a warm cache.
    for first, second in ((1, 2), (2, 1)):
        with group_pipe(60, first) as survivor:
            assert group_request(APPLY, 60, first, shared=True) == 60
            original = group_adapters()
            owner = LOCAL if first == 1 else LOCAL + 14
            receive_probe(survivor, local=owner)
            with group_pipe(61, second):
                assert group_request(CHECK, 60, first) == 60
                receive_probe(survivor, local=owner)
                assert group_request(APPLY, 61, second, shared=True) == (60 if first == 1 else 61)
                active = group_adapters()
                assert active[one][1] == PEER and active[two][1] == "", active
                assert peer_source() == str(ipaddress.IPv4Address(LOCAL))
                assert len(peer_interfaces(SERVER)) == 1
            assert group_request(CHECK, 60, first) == 60
            assert peer_source() == str(ipaddress.IPv4Address(owner))
            receive_probe(survivor, local=owner)
            idle = group_adapters()
            assert idle[f"Loft - ci-profile-{first}"] == original[f"Loft - ci-profile-{first}"]
            with group_pipe(62, second):
                assert group_request(APPLY, 62, second, shared=True) == (60 if first == 1 else 62)
                assert group_adapters() == active
        wait_idle()
        group_request(FORGET, 0, first)
        group_request(FORGET, 0, second)
        assert not group_adapters() and not peer_interfaces(SERVER) and not peer_interfaces()
        print(f"Shared subnet TUN order {first} then {second}: survivor packet, "
              "DNS handoff, GUID reuse and deletion passed")
    events = log.read_bytes()[offset:]
    assert b"cleanup pending" not in events and b"stage=profile-busy" not in events, events[-2000:]
    print("Two Wintun adapters, independent packet pipes, DNS promotion, GUID reuse and cleanup passed")


def test_tunnel(*, backend):
    require_runner()
    log = Path(os.environ["ProgramData"]) / "loft" / "svc.log"
    offset = log.stat().st_size if log.is_file() else 0
    try:
        run_tunnel(backend)
    finally:
        if log.is_file():
            print(log.read_bytes()[offset:][-6000:].decode("utf-8", "replace"))


def run_tunnel(backend):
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
    check_multi()
    print("Wintun readiness, local UDP packet, host route, stale commands, owner exit and broken pipe passed")


if __name__ == "__main__":
    require_runner()
    if sys.argv[1:] == ["owner"]:
        assert request(OPEN, 41) == (41, 0)
    elif sys.argv[1:] == ["other"]:
        assert request(CLOSE, 42, reject=True) == (42, 1)
    else:
        raise RuntimeError("run through service_update.py")
