"""Public OPKG startup interfaces, on the pinned stock offline image only."""
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile
import time
import xml.etree.ElementTree as ET

from config_lab import BANK, STATE, inside, previous, restore_inputs
from media import DISK, OLD, ROOT, check_fs, digest, require
import stock_media
from stock_uart import add_rx
from switch import add_mdio
import update_lab as u

REPORT = ROOT/'reports/kn-1213-stock-start'
CLOUD = ('cloud', 'ndns', 'ndmp')


def prepare_board():
    restore_inputs()
    env = dict(os.environ, EM=str(ROOT.parent/'ndms-emu'))
    for step in ('adapt', 'pio', 'build'):
        if step == 'build':
            add_mdio()
            add_rx()
        subprocess.run([sys.executable, OLD/'tools'/(step+'.py')], env=env, check=True)
    Path('opt.img').rename(DISK)


def build():
    prepare_board()
    return stock_media.prepare()


def inspect_image():
    image = Path('committed.nor').read_bytes()
    target = Path('target.bin').read_bytes()
    ref = u.REF['522']
    require(digest(target) == ref['firmware_sha256'] and
            digest(image) == previous('stock-mdio')['committed_nor_sha256'] and
            image[BANK].startswith(target[:-60]), 'not the pinned 5.2.2 payload')
    _, files = u.unpack('target')
    for key, sha in ref['source_files'].items():
        require(digest(files[key]) == sha, 'different stock file ' + key)
    manifest = ET.fromstring(files['etc/components.xml'])
    components = sorted(c.findtext('name') for c in manifest.findall('component'))
    require(manifest.get('model') == 'KN-1213' and manifest.get('version') == '5.02.C.2.0-1'
            and {'opkg', 'usblte'} <= set(components) and 'sbin/labinit' not in files,
            'unexpected guest')
    return dict(model=manifest.get('model'), version=manifest.get('version'),
                components=components, firmware_sha256=digest(target),
                bank_sha256=digest(image[BANK]), kernel_sha256=ref['kernel_sha256'],
                original_files=ref['source_files'], external_network=False,
                cloud_connection_tested=False, firmware_update_repeated=False)


def console(path):
    raw = Path(path).read_bytes().decode(errors='replace')
    return re.sub(r'\x1b\[[\d;?]*[a-zA-Z]|[\x00-\x07\x0b-\x1f]', '', raw)


def cli_text(log):
    """Drop interleaved NDM syslog lines and apply terminal backspaces."""
    data = log.split('system ready, core startup')[-1]
    data = re.sub(r'\[[A-Z]\] [A-Za-z]{3} +\d+ [\d:]+ [^\n]*\n', '', data)
    while '\b' in data:
        data = re.sub(r'[^\n\b]?\x08', '', data)
    return data


def examine(log, trace, locations, original, after):
    require(original[BANK] == after[BANK] and len(original) == len(after) == 32 << 20,
            'active bank changed')
    require(after[STATE] == bytes.fromhex(previous('stock-mdio')['ustate_after_boot']),
            'wrong active bank')
    require('Kernel panic' not in log and all(s in log for s in (
        'RootFS_2) set to be root filesystem', 'Mounted root (squashfs filesystem) readonly',
        'Network Device Manager 5.02.C.2.0-1', 'current firmware image index is 2',
        'system ready, core startup', '[sda] Attached SCSI disk')), 'stock boot incomplete')
    require(all(f'Cloud::UhpService: "{s}" component registered.' in log for s in CLOUD),
            'cloud services not registered')
    require('committed image 2' in log, 'no update confirmation')
    cli = cli_text(log)
    counters = [list(map(int, row.split())) for row in
                re.findall(r'(?m)^ *8 +0 +sda +([\d ]+)$', cli)]
    require(re.search(r'(?m)^ *8 +0 +262144 +sda *$', cli), 'missing USB in partitions')
    result = stock_media.reads(trace, locations, counters)
    result['diskstats_sda'] = counters
    result['mount_checks'] = cli.count('/dev/root / squashfs')
    require(result['mount_checks'] >= 2 and 'nodev\tsysfs' in cli and
            'more proc:/filesystems' in cli and 'show rc opkg' in cli, 'missing CLI checks')
    result['opt_mount_seen'] = bool(re.search(r'(?m)^\S+ /opt ', cli))
    result['volume_names'] = sorted(set(re.findall(r'(?m)^ +name: (\S+:) *$', cli)))
    result['driver_missing'] = '/ext4.ko": no such file or directory' in log
    result['rejected_disks'] = cli.count('Opkg::Manager error[92012623]')
    result['nginx_config_timeout'] = 'Http::Nginx::Config: timeout' in log
    result['http_config_updated'] = 'Http::Manager: updated configuration.' in log
    result['schedule_next'] = re.findall(r'action, type = (start|stop), left = \d+, next = yes', cli)
    result['filesystems'] = re.findall(r'(?m)^(?:nodev)?\t(\w+)$', cli)
    result['url_option_tested'] = 'opkg disk LOFTLAB: http://127.0.0.1:48999/test.tar.gz' in cli
    result['label_only_tested'] = 'opkg disk LOFTLAB:\n' in cli
    result['initrc_setting_applied'] = 'path: /opt/etc/initrc' in cli
    result.update(local_registration=list(CLOUD), stock_bank_unchanged=True,
                  wifi_unavailable='unable to create "WifiMaster0"' in log,
                  nginx_stop_seen='Service: "Nginx": unexpectedly stopped' in log,
                  write_seen='scsi_disk_dma_command_WRITE' in trace,
                  events=re.findall(r'LOFT-LAB EVENT (\w+)', log))
    return result


def filtered(log):
    """Keep the boot facts and OPKG state, never a configuration dump."""
    keep = ('Kernel command line:', 'Mounted root (squashfs', 'RootFS_2) set',
            'Network Device Manager ', 'current firmware image index', 'Cloud::UhpService:',
            'no serial number found', 'unable to create "WifiMaster0"', 'Service: "Nginx":',
            'system ready, core startup', 'committed image 2', 'Opkg::Manager:',
            'StartupConfig: configuration saved.', '[sda] Attached SCSI disk',
            'USB Mass Storage device detected', 'LOFT-LAB EVENT ', 'usb-storage.ko.',
            'ext4.ko', 'Core::Schedule::Manager:', 'Http::Nginx::Config: timeout',
            'Http::Manager: updated configuration', 'ohci-platform: probe of',
            'ehci-platform: EHCI', 'ndm: Service: "Nginx":')
    return '\n'.join(re.sub(r'^.*?(?=\[[A-Z]\] [A-Za-z]{3} +\d+ \d\d:)', '', line.strip())
                     for line in log.splitlines() if any(k in line for k in keep)
                     and not re.search(r'password|cookie|authorization|bearer ', line, re.I))+'\n'


def evidence(log):
    allowed = re.compile(
        r'^(?:\(config(?:-sched)?\)> (?:show |more proc:|ls|schedule |action |opkg disk |'
        r'opkg initrc |system drivers load |no schedule |no opkg )|Opkg::Manager|Core::Schedule::|'
        r'Command::Base error\[7405602\]|error: failed to load a driver| +(?:name: \S+:|'
        r'disk: |path: |schedule, name|action, type|dow: |time: |active: |state: )|'
        r' *8 +0 +(?:sda |262144 +sda)|nodev\s|^\s*squashfs$|'
        r'\S+ /(?:\S*) \w+ (?:rw|ro)[, ]| +[\w-]+ - | +(?:disk|initrc|action|drivers) [({])')
    # Kernel messages can interrupt even the echo of a command. Drop incomplete
    # or mixed command lines instead of treating them as actual commands.
    commands = re.compile(
        r'\(config(?:-sched)?\)> (?:show (?:schedule|rc opkg)|more proc:/\w+|'
        r'ls(?: (?:storage|LOFTLAB):/)?|schedule LoftLab|action (?:start|stop) \d+ \d+ \*|'
        r'opkg disk (?:temp:/|storage:/|flash:/|LOFTLAB:)(?: http://127\.0\.0\.1:48999/test\.tar\.gz)?|'
        r'no opkg disk|opkg initrc /opt/etc/initrc|system drivers load ext4)')
    return '\n'.join(line.rstrip() for line in cli_text(log).splitlines()
                     if allowed.match(line) and not re.search(
                         r'password|cookie|authorization|bearer ', line, re.I)
                     and (not line.startswith('(config') or commands.fullmatch(line.rstrip())))+'\n'


def wait_for(p, expected, limit=1200, since=0):
    end = time.monotonic() + limit
    while time.monotonic() < end and p.poll() is None:
        text = console('serial.log')[since:]
        require('Kernel panic' not in text, 'guest panic')
        if all(token in text for token in expected):
            return text
        time.sleep(0.5)
    raise RuntimeError('missing stock console response ' + str(expected))


def send(p, data):
    # The emulated 16550 has a one-byte buffer. Keep the console human-paced.
    for ch in data.encode('ascii'):
        p.stdin.write(bytes([ch]))
        p.stdin.flush()
        time.sleep(.09)


def boot(image, entry, scenario):
    require(image[BANK] == Path('committed.nor').read_bytes()[BANK], 'non-stock bank')
    Path('nor.tmp').write_bytes(image)
    run_console(entry, scenario, usb=True)


def run_console(entry, scenario, *, usb, serial='LOFT-LIVE'):
    cmd = ['./qemu-lab', '-machine', 'mt7628-lab', '-m', '128M', '-cpu', '24KEc',
           '-nic', 'none', '-nodefaults', '-no-reboot', '-display', 'none',
           '-serial', 'stdio', '-monitor', 'none', '-kernel', 'kernel', '-bios', 'nor.tmp']
    if usb:
        require(serial in ('LOFT-LIVE', 'LOFT-RESTORE'), 'unknown test disk')
        cmd += ['-drive', 'file=usb.img,if=none,id=stick,format=raw,cache=writethrough',
                '-device', 'usb-storage,drive=stick,serial='+serial,
                '-trace', 'enable=scsi_disk_dma_command_*,file=usb.trace']
    env = dict(PATH=os.environ['PATH'], MT7620_ENTRY=entry, TMPDIR=str(Path.cwd()))
    with open('serial.log', 'wb') as log:
        p = subprocess.Popen(cmd, stdin=subprocess.PIPE, stdout=log,
                             stderr=subprocess.STDOUT, env=env)
        try:
            scenario(p)
        finally:
            if p.poll() is None:
                p.terminate()
            try:
                p.wait(timeout=10)
            except subprocess.TimeoutExpired:
                p.kill()
                p.wait()
            p.stdin.close()


def publish(name, image, labels, expected_usb, serial='serial.log', events='usb.trace'):
    log = console(serial)
    trace = Path(events).read_text(errors='replace')
    data = examine(log, trace, labels, image, Path('nor.tmp').read_bytes())
    require(not data['write_seen'] and digest(DISK.read_bytes()) == expected_usb,
            'USB was written, inspect the new state')
    check_fs(name)
    data['usb_sha256'] = expected_usb
    data['opkg_disk_setting_applied'] = 'Opkg::Manager: disk is set to: LOFTLAB:' in log
    data['committed_this_boot'] = 'committed image 2' in log
    logs = REPORT/'logs'
    logs.mkdir(parents=True, exist_ok=True)
    (logs / (name+'.txt')).write_text(filtered(log))
    (logs / (name+'-cli.txt')).write_text(evidence(log))
    (logs / (name+'.scsi')).write_text('\n'.join(
        a for a in trace.splitlines() if a.startswith('scsi_disk_dma_command_'))+'\n')
    shutil.copyfile(name+'.fsck', logs/(name+'.fsck'))
    (REPORT/(name+'.json')).write_text(json.dumps(data, indent=2)+'\n')
    print(name, 'USB reads', len(data['reads']), 'markers', data['marker_data_read'])
    return data


def activated():
    import gzip
    with gzip.open(u.REPORT/'inputs/activated-nor.qemu.gz') as stream:
        image = stream.read()
    require(digest(image) == previous('stock-mdio')['activated_nor_sha256'],
            'expected a snapshot immediately after the offline update')
    return image


def ready(p):
    wait_for(p, ('system ready, core startup', 'committed image 2', '[sda] Attached SCSI disk'), 2700)
    print('NDM confirmed the new bank and enumerated the virtual disk.', flush=True)


def probe(p):
    ready(p)
    if '(config)>' not in console('serial.log'):
        send(p, '\r')
    wait_for(p, ('(config)>',), 120)

    def command(line, prompt='(config)>'):
        pos = len(console('serial.log'))
        send(p, line+'\r')
        return wait_for(p, (prompt,), 120, since=pos)

    def help_for(topic):
        pos = len(console('serial.log'))
        send(p, topic+'?')
        wait_for(p, ('(config)>',), 120, since=pos)
        send(p, '\x7f'*(len(topic)+4))

    for topic in ('', 'opkg ', 'opkg initrc ', 'opkg disk ', 'system ',
                  'system configuration ', 'system drivers ', 'system usb '):
        help_for(topic)
    url = ' http://127.0.0.1:48999/test.tar.gz'
    for line in ('show rc opkg', 'ls', 'ls storage:/', 'ls LOFTLAB:/',
                 'opkg disk temp:/', 'opkg disk flash:/', 'opkg disk storage:/',
                 'show rc opkg', 'ls storage:/', 'system drivers load ext4',
                 'opkg disk temp:/'+url, 'show rc opkg', 'opkg disk LOFTLAB:'+url,
                 'opkg initrc /opt/etc/initrc', 'show rc opkg', 'ls LOFTLAB:/',
                 'more proc:/filesystems', 'more proc:/mounts'):
        command(line)
    sched = '(config-sched)>'
    command('schedule LoftLab', sched)
    timestamps = re.findall(r'(\d\d):(\d\d):\d\d ndm:', console('serial.log'))
    hour, minute = map(int, timestamps[-1])
    for action, offset in (('start', 3), ('stop', 5)):
        h, m = divmod((hour*60+minute+offset) % 1440, 60)
        command(f'action {action} {m} {h} *', sched)
    command('exit')
    for line in ('show schedule', 'more proc:/diskstats', 'more proc:/partitions', 'ls'):
        command(line)
    time.sleep(185)
    for line in ('show schedule', 'show rc opkg', 'more proc:/mounts', 'more proc:/diskstats',
                 'no opkg disk', 'opkg disk LOFTLAB:', 'opkg initrc /opt/etc/initrc',
                 'show rc opkg', 'more proc:/mounts', 'more proc:/diskstats'):
        command(line)


def run():
    labels = build()
    metadata = inspect_image()
    REPORT.mkdir(mode=0o700, parents=True, exist_ok=True)
    (REPORT/'logs').mkdir(exist_ok=True)
    shutil.copyfile('prepared.fsck', REPORT/'logs/prepared.fsck')
    (REPORT/'image.json').write_text(json.dumps(metadata, indent=2)+'\n')
    image = activated()
    sha = digest(DISK.read_bytes())
    entry = u.kernel(image[BANK], '522')
    print('Booting the original second bank in offline QEMU', flush=True)
    boot(image, entry, probe)
    publish('stock', image, labels, sha)


if __name__ == '__main__':
    os.umask(0o077)
    with tempfile.TemporaryDirectory(prefix='loft-stock-') as tmp, inside(tmp):
        run()
