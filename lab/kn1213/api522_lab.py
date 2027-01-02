"""KN-1213 offline tests. Treat the stock RCI run and the ioctl control separately."""
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import tempfile

import experiment
import stock_lab as stock
import update_lab as u
from config_lab import BANK, ROOTFS, STATE, inside, previous
from media import ROOT, DISK, digest, require

MARKER = 'temp:/LoftLab/roundtrip.txt'
IFACES = ('OpkgTun0', 'OpkgTap0')


def classify(rows):
    """Do not promote a transport-level 200, progress, or an echoed name to success."""
    def events(name):
        return [r for r in rows if r.get('operation') == name and r.get('http') == 200]

    def success(name):
        return [r for r in events(name) if not r.get('continued') and
                not {'warning', 'error'}.intersection(r.get('status', []))]

    status = events('transfer status')
    final = status[-1] if status else {}
    denied = 'error' in final.get('status', []) and '3867704' in final.get('code', [])
    observed = any(r.get('marker') for r in success('more '+MARKER))
    completed = bool(status and final in success('transfer status') and
                     'message' in final.get('status', []))
    transfer = 'inconclusive'
    if observed and denied:
        transfer = 'conflicting'
    elif observed and completed and events('upload marker'):
        transfer = 'verified'
    elif denied and success('ls temp:/LoftLab/') and not any(
            r.get('filename') for r in success('ls temp:/LoftLab/')) and not observed:
        transfer = 'denied'
    out = {}
    for name in IFACES:
        show = success('show interface '+name)
        out[name] = dict(
            registered=any(name in r.get('id', []) and name[:-1] in r.get('type', []) for r in show),
            up=any(name in r.get('id', []) and 'up' in r.get('state', []) for r in show),
            in_proc_net_dev=any(r.get('found') for r in success('Linux device '+name)),
            down_ack=any('message' in r.get('status', []) for r in success('interface '+name+' down')),
            removal_ack=any('6553605' in r.get('code', []) for r in success('no interface '+name)))
    return dict(transfer=transfer, status_code=final.get('code', []), marker_read=observed,
                bundled_iperf_version=any(r.get('version') for r in success('exec /usr/bin/iperf3 --version')),
                interfaces=out)


def stock_results(directory, meta):
    log = stock.console(directory/'serial.log')
    cli = stock.cli_text(log)
    start, end = stock.activated(), (directory/'nor.tmp').read_bytes()
    baseline = Path('committed.nor').read_bytes()
    require(len(start) == len(end) == len(baseline) == 32 << 20 and
            start[BANK] == end[BANK] == baseline[BANK] and
            digest(end[BANK]) == meta['bank_sha256'] and
            digest((directory/'kernel').read_bytes()) == meta['kernel_sha256'], 'stock bank mismatch')
    require(end[STATE].hex() == previous('stock-mdio')['ustate_after_boot'], 'unexpected bank state')
    require('LOFT-LAB' not in log and 'Kernel panic' not in log and all(p in log for p in (
        'RootFS_2) set to be root filesystem', 'Mounted root (squashfs filesystem) readonly',
        'Network Device Manager 5.02.C.2.0-1', 'current firmware image index is 2',
        'committed image 2', 'system ready, core startup', 'tun: Universal TUN/TAP device driver, 1.6',
        'access to "LoftLab/roundtrip.txt" denied.')), 'missing stock boot or transfer evidence')
    require(all(f'Cloud::UhpService: "{s}" component registered.' in log for s in stock.CLOUD),
            'cloud services not registered')
    require(cli.count('/dev/root / squashfs') >= 2 and '200 tun' in cli and
            not re.search(r'(?m)^\S+ /opt ', cli) and 'tmpfs /tmp tmpfs' in cli,
            'unexpected mount state')
    for iface in IFACES:
        require(f'interface "{iface}" removed.' in log and
                iface.lower()+':' not in cli.split('more proc:/net/dev')[-1], 'cleanup '+iface)
    rows = [json.loads(s) for s in (directory/'observations.jsonl').read_text().splitlines()]
    result = classify(rows)
    require(result['transfer'] == 'denied' and result['bundled_iperf_version'] and
            all(all(v.values()) for v in result['interfaces'].values()), 'unexpected RCI result')
    for name in ('roundtrip.log', 'life.log'):
        text = (directory/name).read_text()
        require(text.count('confirmed local 5.2.2') == text.count('empty OPKG') == 2,
                'missing factory panel checks')
    blocks = lambda data: [i >> 16 for i in range(0, len(start), 65536)
                           if start[i:i+65536] != data[i:i+65536]]
    result.update(stock_bank_unchanged=True, local_registration=list(stock.CLOUD),
                  changed_64k_blocks=blocks(end), baseline_changed_64k_blocks=blocks(baseline),
                  mount_checks=cli.count('/dev/root / squashfs'), opt_mounted=False,
                  no_opkg_settings=True, helper_uploaded=False, helper_executed=False,
                  nginx_restart_seen='Service: "Nginx": unexpectedly stopped' in log)
    return result


def control_results(path, meta):
    log = stock.console(path/'serial.log')
    manifest = json.loads((path/'root.json').read_text())
    require(digest((path/'kernel').read_bytes()) == meta['kernel_sha256'], 'different kernel')
    for k, sha in meta['original_files'].items():
        require(manifest['verified'].get(k) == sha, 'different control file '+k)
    require(digest((path/'opt.img').read_bytes()) == previous('full-tree')['sha256'], 'changed disk')
    require('ABORT' not in log and 'Kernel panic' not in log and 'LOFT-LAB LAB-COMPLETE' in log and
            log.count('LOFT-LAB KeeneticOS 5.2.2 before /opt') == 2 and 'tun device 10:200' in log,
            'incomplete ioctl control')
    for name in IFACES:
        for event in ('retained on close', 'reattached same index', 'removed'):
            require('LOFT-LAB '+name.lower()+' '+event in log, 'missing '+name+' '+event)
    return dict(diagnostic_root_sha256=manifest['sha256'], original_kernel=True, usb_unchanged=True,
                retained_after_close=True, reattached_both=True,
                legacy_errno=int(re.search(r'legacy request errno (\d+)', log)[1]))


def control():
    """Build the instrumented control only. No external interface or target parameter."""
    path = Path('attach')
    path.mkdir()
    shutil.copy2('qemu-lab', path/'qemu-lab')
    shutil.copyfile(DISK, path/'opt.img')
    image = Path('committed.nor').read_bytes()
    require(digest(image) == previous('stock-mdio')['committed_nor_sha256'], 'bad inputs')
    with inside(path):
        env = dict(os.environ, GOOS='linux', GOARCH='mipsle', GOMIPS='softfloat', GOMAXPROCS='3',
                   GOTOOLCHAIN='local', GOPROXY='off', CGO_ENABLED='0',
                   GOMODCACHE=str(Path('../gomod').absolute()), GOCACHE=str(Path('../gocache').absolute()))
        subprocess.run(['go', 'build', '-trimpath', '-tags', 'kn1213_lab,kn1213_tun522',
                        '-ldflags=-s -w -buildid=', '-o', Path('labinit').absolute(),
                        './lab/kn1213/guest'], env=env, cwd=ROOT, check=True)
        experiment.extract(experiment.BASE, 'base.pf')
        metadata = experiment.pack(skip_classifier=True)
        Path('root.json').write_text(json.dumps(metadata, indent=2))
        nor = bytearray(image)
        nor[ROOTFS] = experiment.GUEST.read_bytes().ljust(0xdf0000, b'\xff')
        Path('nor.tmp').write_bytes(nor)
        u.run_guest('serial', u.kernel(image[BANK], '522'), 'tun522', limit=1450)


if __name__ == '__main__':
    with tempfile.TemporaryDirectory(prefix='loft-522-control-') as tmp, inside(tmp):
        stock.prepare_board()
        meta = stock.inspect_image()
        control()
        print(json.dumps(control_results(Path('attach'), meta), indent=2))
