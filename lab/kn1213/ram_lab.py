"""Test whether stock KN-1213 OPKG can start from the volatile volume.

Only a private, known QEMU installation is accepted. No NIC, firmware edits,
system configuration save, uploaded binaries or shell commands.
"""
import json
import os
from pathlib import Path
import re
import tempfile

import stock_lab as stock
from media import ROOT, DISK, check_fs, digest, require

REPORT = ROOT/'reports/kn-1213-ram-start'
PREFIX = 'temp:/LoftLab'
START = '/tmp/LoftLab/loft-restore'
VOLUME_START = PREFIX+'/loft-restore'
CONTROL = '/opt/etc/loft-restore'
BEFORE = (
    'show rc opkg', 'more proc:/mounts', 'more proc:/filesystems', 'more proc:/meminfo',
    'ls', 'ls temp:/', 'opkg disk temp:/', 'show rc opkg',
)
TRIAL = (
    'show rc opkg', 'more proc:/partitions', 'more proc:/diskstats',
    'mkdir '+PREFIX, 'ls '+PREFIX+'/',
    'copy proc:/version '+PREFIX+'/kernel.txt',
    'ls '+PREFIX+'/', 'more '+PREFIX+'/kernel.txt',
    'copy log '+PREFIX+'/check.txt', 'ls '+PREFIX+'/',
    'opkg initrc '+START, 'show rc opkg',
    'opkg disk '+PREFIX+'/', 'show rc opkg', 'more proc:/mounts',
    'opkg disk temp:', 'show rc opkg', 'more proc:/mounts', 'more proc:/diskstats',
    'opkg initrc '+VOLUME_START, 'show rc opkg', 'more proc:/mounts',
    'opkg initrc '+CONTROL, 'show rc opkg',
)
RESTORE = (
    'no opkg initrc', 'show rc opkg', 'more proc:/mounts', 'more proc:/diskstats',
    'ls', 'show rc opkg', 'more proc:/mounts', 'more proc:/diskstats', 'show rc opkg',
)


def probe(p):
    stock.ready(p)
    pos = len(stock.console('serial.log'))
    stock.send(p, '\r')
    stock.wait_for(p, ('(config)>',), 240, since=pos)
    for line in BEFORE + TRIAL + RESTORE:
        pos = len(stock.console('serial.log'))
        stock.send(p, line+'\r')
        reply = stock.wait_for(p, ('(config)>',), 180, since=pos)
        if line.startswith('opkg disk '):
            require('92012623' in reply or 'unsuitable disk type' in reply,
                    'disk behaviour changed, review before continuing')
        if line == 'more proc:/mounts':
            require(' /opt ' not in reply, 'unexpected /opt, review before continuing')


def records(cli):
    """Keep only responses terminated by the return of the CLI prompt."""
    rows = []
    for block in cli.split('(config)> ')[1:-1]:
        line, _, body = block.partition('\n')
        rows.append((line.strip(), body))
    return rows


def evidence(cli, extra_commands=()):
    """Keep only the lab commands and expected readings. Never dump a temp listing."""
    out = []
    allowed = re.compile(
        r'^(?:Opkg::Manager(?: error|:)|Command::Base error|'
        r'Core::FileSystem::(?:Repository: "temp:/LoftLab" created|Repository: Copied "temp:LoftLab/kernel\.txt"|'
        r'Base error\[\d+\]: access to "LoftLab/)|'
        r'Linux version 4\.9-ndm-[56]|(?:MemTotal|MemFree|MemAvailable|Shmem|SwapTotal|SwapFree):|'
        r'\S+ /(?:\S*) \w+ (?:rw|ro)[, ]| *8 +0 +(?:sda |262144 +sda)|'
        r'nodev\s|^\s*squashfs$| +(?:name: \S+:|disk: |path: |name: kernel\.txt|name: LoftLab))')
    for line, body in records(cli):
        if line not in BEFORE + TRIAL + RESTORE + extra_commands:
            continue
        out.append('(config)> '+line)
        out.extend(s.rstrip() for s in body.splitlines() if allowed.match(s)
                   and not re.search(r'password|cookie|authorization|bearer ', s, re.I))
    return '\n'.join(out)+'\n'


def analyse(cli, kernel='4.9-ndm-6'):
    rows = records(cli)
    disks = {}
    requested = None
    paths = {}
    copy_errors = {}
    for line, body in rows:
        if line.startswith('opkg initrc '):
            requested = line.removeprefix('opkg initrc ')
        elif line == 'show rc opkg' and requested:
            path = re.search(r'(?m)^ +path: (\S+)', body)
            if path:
                paths[requested] = path[1]
            requested = None
        if line.startswith('copy '):
            code = re.search(r'error\[(\d+)\]', body)
            if code:
                copy_errors[line] = int(code[1])
        if line.startswith('opkg disk '):
            if 'error[92012623]' in body:
                status = 'unsuitable_disk_type'
            elif 'error[7405602]' in body:
                status = 'invalid_argument'
            elif 'disk is set to:' in body.lower():
                status = 'setting_accepted'
            else:
                status = 'unknown'
            disks[line.split(' ', 2)[2]] = status
    states = [body for line, body in rows if line == 'show rc opkg']
    ram = {k: int(v) for k, v in re.findall(
        r'(?m)^(MemTotal|MemFree|MemAvailable|Shmem|SwapTotal|SwapFree):\s+(\d+) kB', cli)}
    return {
        'disk_responses': disks,
        'directory_created': any(cmd == 'mkdir '+PREFIX and '"temp:/LoftLab" created.' in body
                                 for cmd, body in rows),
        'copy_errors': copy_errors,
        'kernel_text_read_back': any(
            cmd == 'more '+PREFIX+'/kernel.txt' and 'Linux version '+kernel in body
            for cmd, body in rows),
        'initrc_paths': paths,
        'opkg_state_readings': len(states),
        'final_opkg_empty': bool(states and not states[-1].strip()),
        'tmpfs_on_tmp': bool(re.search(r'(?m)^tmpfs /tmp tmpfs ', cli)),
        'memory_kib': ram,
    }


def publish(meta):
    log = stock.console('serial.log')
    cli = stock.cli_text(log)
    trace = Path('usb.trace').read_text(errors='replace')
    boot = stock.examine(log, trace, {}, stock.activated(), Path('nor.tmp').read_bytes())
    report = analyse(cli)
    require(set(report['initrc_paths']) == {START, VOLUME_START, CONTROL}
            and report['final_opkg_empty'], 'missing effective path or final OPKG state')
    require(set(report['disk_responses']) == {'temp:', 'temp:/', PREFIX+'/'}
            and 'unknown' not in report['disk_responses'].values(), 'incomplete disk tests')
    for key in ('mount_checks', 'opt_mount_seen', 'diskstats_sda', 'stock_bank_unchanged',
                'local_registration', 'nginx_config_timeout', 'http_config_updated',
                'wifi_unavailable', 'volume_names', 'filesystems'):
        report[key] = boot[key]
    tree = stock.previous('full-tree')
    usb = digest(DISK.read_bytes())
    require(usb == tree['sha256'] and not boot['write_seen'], 'USB changed')
    require('system configuration save' not in cli and 'system reboot' not in cli,
            'unexpected CLI edits')
    check_fs('usb')
    report['media_sha256'] = usb
    report['saved_tree_bytes'] = tree['slots'][1]['regular_bytes']
    report['saved_tree_entries'] = tree['slots'][1]['count']
    report['ndm_bank_confirmed'] = 'committed image 2' in log
    report['helper_binary_staged'] = False
    report['loft_api_queried'] = False
    report['helper_observed'] = 'LOFT-LAB restored entire /opt' in log
    report['loft_api_observed'] = 'LOFT-LAB GET /api/status HTTP/1.0 200' in log
    REPORT.mkdir(mode=0o700, parents=True, exist_ok=True)
    (REPORT/'image.json').write_text(json.dumps(meta, indent=2)+'\n')
    (REPORT/'result.json').write_text(json.dumps(report, indent=2)+'\n')
    (REPORT/'boot.txt').write_text(stock.filtered(log))
    (REPORT/'cli.txt').write_text(evidence(cli))
    (REPORT/'usb.fsck').write_bytes(Path('usb.fsck').read_bytes())
    print(json.dumps(report, indent=2))


def replay():
    stock.prepare_board()
    meta = stock.inspect_image()
    image = stock.activated()
    entry = stock.u.kernel(image[stock.BANK], '522')
    stock.boot(image, entry, probe)
    publish(meta)


if __name__ == '__main__':
    os.umask(0o077)
    with tempfile.TemporaryDirectory(prefix='loft-ram-') as tmp, stock.inside(tmp):
        replay()
