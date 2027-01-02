"""Private KN-1213 5.1.9 guest. Compare NDM's temp:/ handling with a tmpfs control."""
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import tempfile
import xml.etree.ElementTree as ET
import zipfile

import experiment
import full_media
import ram_lab
import stock_lab as stock
import update_lab as u
from config_lab import inside, previous, STATE, BANK
from media import ROOT, OLD, DISK, check_fs, digest, require

REPORT = ROOT/'reports/kn-1213-519-ram-start'
UPGRADE = ROOT/'reports/kn-1213-config-boot'
TAGS = 'kn1213_lab,kn1213_tree,kn1213_ram519'
FIRST = slice(0x50000, 0xfb0000)


def build():
    u.source()
    source = Path('source.bin').read_bytes()
    entry = u.kernel(source, '519')
    require(digest(DISK.read_bytes()) == previous('full-tree')['sha256'], 'wrong EXT4 fixture')
    env = dict(os.environ, GOOS='linux', GOARCH='mipsle', GOMIPS='softfloat', GOMAXPROCS='3',
               GOTOOLCHAIN='local', GOPROXY='off', CGO_ENABLED='0',
               GOMODCACHE=str(Path('gomod').absolute()), GOCACHE=str(Path('gocache').absolute()))
    subprocess.run(['go', 'build', '-trimpath', '-tags', TAGS,
                    '-ldflags=-s -w -buildid= '+full_media.linker_flag(),
                    '-o', Path('labinit').absolute(), './lab/kn1213/guest'],
                   env=env, cwd=ROOT, check=True)
    experiment.extract(OLD/'inputs/519-ram.squashfs', 'base.pf')
    root = experiment.pack(skip_classifier=False, version='519')
    require(root['verified'] == json.loads((UPGRADE/'logs/upgrade-root.json').read_text())['verified'],
            'different 5.1.9 components from the earlier update trial')
    Path('root.json').write_text(json.dumps(root, indent=2)+'\n')
    Path('nor.tmp').write_bytes(u.initial(source[:0x170000] + experiment.GUEST.read_bytes()))
    shutil.copyfile(DISK, 'opt.img')
    return entry


def run():
    code = u.run_guest('serial', build(), 'ram519', limit=1800)
    print('QEMU stopped', code, flush=True)


def direct_cli(p):
    stock.wait_for(p, ('system ready, core startup', 'init: press Enter'), 1500)
    for cmd in ('', 'show rc opkg', 'more proc:/mounts', 'ls', 'mkdir temp:/LoftLab',
                'copy proc:/version temp:/LoftLab/kernel.txt', 'more temp:/LoftLab/kernel.txt',
                'opkg disk temp:/', 'show rc opkg', 'more proc:/mounts',
                'opkg disk temp:', 'show rc opkg', 'opkg disk temp:/LoftLab/',
                'show rc opkg', 'more proc:/mounts',
                'opkg initrc /tmp/LoftLab/loft-restore', 'show rc opkg', 'no opkg initrc',
                'opkg disk LOFTLAB:', 'show rc opkg', 'no opkg disk', 'show rc opkg',
                'more proc:/mounts'):
        pos = len(stock.console('serial.log'))
        stock.send(p, cmd+'\r')
        reply = stock.wait_for(p, ('(config)>',), 180, since=pos)
        if cmd.startswith('opkg disk temp:'):
            require('unsuitable disk type' in reply or '92012623' in reply,
                    'new disk behaviour, inspect before continuing')
        if cmd == 'more proc:/mounts':
            require(' /opt ' not in reply, 'unexpected /opt, inspect before continuing')


def original_fs():
    archive = ROOT/'reports/kn-1213-519-mips-lab/KN-1213-5.1.9-LAB.zip'
    with zipfile.ZipFile(archive) as z:
        fs = z.read('KN-1213-5.1.9-LAB-ONLY.squashfs')
    require(digest(fs) == u.REF['519']['source_squashfs'], 'wrong LAB root')
    return fs


def original():
    fs = original_fs()
    Path('direct').mkdir()
    shutil.copy2('qemu-lab', 'direct/qemu-lab')
    with inside('direct'):
        u.source()
        source = Path('source.bin').read_bytes()
        entry = u.kernel(source, '519')
        Path('nor.tmp').write_bytes(u.initial(source[:0x170000]+fs))
        stock.run_console(entry, direct_cli, usb=False)


def boot_checks(folder, filesystem):
    path = Path(folder)
    log = stock.console(path/'serial.log')
    require(all(word in log for word in ('Linux version 4.9-ndm-5', 'RootFS_1) set',
            'Mounted root (squashfs filesystem) readonly', 'current firmware image index is 1',
            'Network Device Manager 5.01.C.9.0-3', 'system ready, core startup'))
            and not any(word in log for word in ('Kernel panic', 'Out of memory:', 'LOFT-LAB ABORT')),
            'incomplete 519 boot in '+folder)
    layout = (OLD/'logs/layout-stock.txt').read_text().splitlines()
    require(len(layout) == 14 and [s for s in log.splitlines() if s.startswith('0x')] == layout,
            'unexpected partition layout')
    before = u.initial((path/'source.bin').read_bytes()[:0x170000]+filesystem)
    after = (path/'nor.tmp').read_bytes()
    require(len(before) == len(after) and before[STATE] == after[STATE] and
            before[FIRST] == after[FIRST] and before[BANK] == after[BANK],
            'firmware or active bank changed')
    cloud = [name for name in stock.CLOUD if f'Cloud::UhpService: "{name}" component registered.' in log]
    require(tuple(cloud) == stock.CLOUD, 'cloud service registration incomplete')
    return log, dict(kernel_sha256=digest((path/'kernel').read_bytes()),
                     root_sha256=digest(filesystem), layout_entries=len(layout),
                     firmware_1_sha256=digest(after[FIRST]), firmware_2_sha256=digest(after[BANK]),
                     firmware_banks_unchanged=True, ustate=after[STATE].hex(),
                     local_registration=cloud,
                     wifi_unavailable='unable to create "WifiMaster0"' in log,
                     ext4_driver_failed='failed to load /lib/modules/4.9-ndm-5/ext4.ko' in log,
                     nginx_stop_seen='Service: "Nginx": unexpectedly stopped' in log)


def rci_probes(log):
    """Treat the transport and NDM result independently. Only accept complete replies."""
    boundary = 'LOFT-LAB end of OPKG probe, starting independent diagnostic control'
    first, sep, second = log.partition(boundary)
    require(sep and 'Rebuilding /opt' not in first and 'control mount' not in first
            and 'Loft PID alive' not in first, 'unverified boundary between NDM and control')
    results = {}
    states = {}
    for name, http, raw in re.findall(r'(?m)^LOFT-LAB probe (.+?) HTTP (\d+) => (.+)$', first):
        require(http == '200', 'RCI transport error')
        obj = json.loads(raw)
        if name.startswith('rc '):
            states[name[3:]] = obj['show']['rc']['opkg']
        elif name.startswith('opkg disk '):
            status, = obj['parse']['status']
            require(status['ident'] == 'Opkg::Manager' and status['status'] == 'error',
                    'unexpected OPKG status')
            results[name[10:]] = int(status['code'])
    require(results == {p: 92012623 for p in ('temp:/', 'temp:', 'temp:/LoftLab/')},
            'incomplete or different RCI response')
    labels = ['before', 'trial1', 'trial2', 'trial3']
    require(list(states) == labels and not any(states.values())
            and all(f'LOFT-LAB {tag} empty OPKG, /opt absent' in first for tag in labels),
            'missing or nonempty OPKG state')
    return dict(disk_error_codes=results, opkg_states=states, mount_checks=len(labels),
                opt_mount_seen=False), second


def control_result(text):
    tree = previous('full-tree')['slots'][1]
    require(all(item in text for item in (
        'LOFT-LAB Rebuilding /opt in tmpfs from offline EXT4',
        f'LOFT-LAB restored entire /opt generation {tree["seq"]} entries {tree["count"]}',
        'LOFT-LAB metadata links binary rename deletion and package tree checked before start',
        'LOFT-LAB control mount tmpfs /opt tmpfs rw,', 'loft - 1.0.48', 'LAB Loft PID alive',
        'LOFT-LAB NDM 5.1.9 responsive with Loft', 'LOFT-LAB LAB-COMPLETE')),
        'missing RAM control evidence')
    n = text.count('LOFT-LAB GET /api/status HTTP/1.0 200')
    require(n >= 2 and text.count('LOFT-LAB Loft confirmed profile C disabled') == 2,
            'missing API and profile checks')
    ram = {tag: {key: int(val) for key, val in re.findall(
        rf'(?m)^LOFT-LAB {tag} (MemTotal|MemAvailable|Shmem):\s+(\d+) kB', text)}
        for tag in ('before-restore', 'after-start')}
    require(all(len(s) == 3 for s in ram.values()), 'missing RAM readings')
    return dict(snapshot=tree, source='virtual EXT4 snapshot', mounted_by='diagnostic labinit',
                mount='tmpfs /opt', loft='1.0.48', status_http_200=n, profile='C disabled',
                ndm_answered_with_loft=True, memory_kib=ram)


def image_metadata():
    Path('original.squashfs').write_bytes(original_fs())
    experiment.extract('original.squashfs', 'original.pf')
    _, lab = experiment.parse(Path('original.pf'))
    _, factory = u.unpack('source')
    _, control = experiment.parse(Path('check.pf'))
    root = json.loads(Path('root.json').read_text())
    for name, sha in root['verified'].items():
        require(sha == digest(lab[name]) == digest(control[name]), 'different '+name)
    changed = sorted(name for name, data in factory.items() if lab.get(name) != data)
    require(changed == ['bin/sh', 'etc/components.xml', 'etc/modules.autoload'],
            'different changes from factory')
    xml = ET.fromstring(lab['etc/components.xml'])
    components = sorted(c.findtext('name') for c in xml.findall('component'))
    require(xml.get('version') == '5.01.C.9.0-3' and xml.get('model') == 'KN-1213'
            and {'cloudcontrol', 'ndmp', 'ndns', 'opkg', 'storage', 'ext'} <= set(components),
            'different assembly manifest')
    return dict(model=xml.get('model'), version=xml.get('version'), components=components,
                factory_files_changed_in_lab=changed, factory_files_added_in_lab=len(lab)-len(factory),
                differing_regular_files_lab_vs_control=sorted(
                    k for k in lab.keys() | control.keys() if lab.get(k) != control.get(k)),
                verified_sha256=root['verified'], verified_same_as_prior_upgrade_source=True)


def uart(raw):
    """The CLI clears to end of line after each character, even during kernel output."""
    data = stock.cli_text(raw.replace('\r', ''))
    prompt, erase = '(config)> ', '\x1b[K'
    rows = []
    for block in data.split(prompt)[1:-1]:
        typing, sep, body = block.rpartition(erase)
        require(sep, 'missing console echo')
        cmd = ''.join(piece.split('\n')[-1] for piece in typing.split(erase))
        rows.append(prompt+cmd+'\n'+body.lstrip('\n'))
    return ''.join(rows)+prompt


def cli_result(cli):
    result = ram_lab.analyse(cli, kernel='4.9-ndm-5')
    rows = ram_lab.records(cli)
    expected = {p: 'unsuitable_disk_type' for p in ('temp:/', 'temp:', 'temp:/LoftLab/')}
    expected['LOFTLAB:'] = 'setting_accepted'
    require(result['disk_responses'] == expected and result['directory_created']
            and result['kernel_text_read_back'] and result['tmpfs_on_tmp']
            and result['final_opkg_empty'], 'missing direct CLI evidence')
    require(result['initrc_paths'] == {ram_lab.START: '/opt'+ram_lab.START},
            'different initrc resolution')
    for i, (cmd, reply) in enumerate(rows):
        if cmd.startswith('opkg disk temp:'):
            require(rows[i+1][0] == 'show rc opkg' and not rows[i+1][1].strip(),
                    'unexpected OPKG setting')
    mounts = [s for cmd, s in rows if cmd == 'more proc:/mounts']
    require(len(mounts) == 4 and all('tmpfs /tmp tmpfs ' in m and ' /opt ' not in m for m in mounts)
            and 'disk: LOFTLAB:' in cli and 'system configuration save' not in cli,
            'missing mounts or positive control')
    result.update(mount_checks=len(mounts), opt_mount_seen=False, helper_present=False,
                  usb_attached=False)
    return result


def publish():
    meta = image_metadata()
    console, direct = boot_checks('direct', original_fs())
    require('LOFT-LAB' not in console and '[sda]' not in console, 'expected standalone assembly')
    cli = uart(Path('direct/serial.log').read_bytes().decode(errors='replace'))
    direct.update(cli_result(cli))
    log, diagnostic = boot_checks('.', experiment.GUEST.read_bytes())
    require('[sda] Attached SCSI disk' in log and 'Storage::External::Partition: failed to mount.' in log,
            'different USB behaviour')
    probe, control = rci_probes(log)
    diagnostic.update(rci=probe, control=control_result(control), native_ext4_mount_failed=True)
    usb = digest(Path('opt.img').read_bytes())
    require(usb == digest(DISK.read_bytes()) == previous('full-tree')['sha256'], 'USB changed')
    check_fs('usb')
    # Revalidate the bank from the earlier offline update, without booting it.
    target = stock.inspect_image()
    result = dict(direct=direct, diagnostic=diagnostic, usb_sha256_unchanged=usb,
                  external_network=False, cloud_connection_tested=False, update_repeated=False,
                  previous_offline_update=dict(version=target['version'], bank_sha256=target['bank_sha256'],
                                               firmware_sha256=target['firmware_sha256']))
    keep = ('LOFT-LAB probe ', 'LOFT-LAB before ', 'LOFT-LAB trial', 'LOFT-LAB control ',
            'LOFT-LAB before-restore ', 'LOFT-LAB after-start ', 'LOFT-LAB end of OPKG ',
            'LOFT-LAB NDM ', 'LOFT-LAB Rebuilding ', 'LOFT-LAB restored ', 'LOFT-LAB metadata ',
            'LOFT-LAB GET /api/status ', 'LOFT-LAB Loft confirmed ', 'LOFT-LAB LAB-COMPLETE',
            'LAB Loft PID alive', 'loft - ', 'opkg - ', 'LOFT-LAB local dummy0 connected')
    events = [line.rstrip() for line in log.splitlines() if
              (line.startswith(keep) or re.fullmatch(r'[0-9a-f]{64}  /opt/bin/loft-ndms', line)
               or 'Storage::External::Partition: failed to mount.' in line)
              and not re.search('cookie|password|authorization|bearer ', line, re.I)]
    REPORT.mkdir(mode=0o700, parents=True, exist_ok=True)
    for name, data in (('image', meta), ('result', result)):
        (REPORT/(name+'.json')).write_text(json.dumps(data, indent=2)+'\n')
    (REPORT/'boot.txt').write_text(stock.filtered(console))
    (REPORT/'cli.txt').write_text(ram_lab.evidence(cli, ('opkg disk LOFTLAB:', 'no opkg disk')))
    (REPORT/'diagnostic-boot.txt').write_text(stock.filtered(log))
    (REPORT/'ram.txt').write_text('\n'.join(events)+'\n')
    shutil.copyfile('usb.fsck', REPORT/'usb.fsck')
    print('CLI and RCI rejected temp:/, diagnostic Loft API checks passed')


if __name__ == '__main__':
    os.umask(0o077)
    with tempfile.TemporaryDirectory(prefix='loft-ram519-') as tmp, inside(tmp):
        stock.prepare_board()
        original()
        run()
        publish()
