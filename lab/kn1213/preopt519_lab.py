"""Public CLI and OPKG event order on KN-1213. Offline QEMU only."""
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import tempfile
import time

import experiment
import full_media
import ram519_lab as ram
import stock_lab as stock
import stock_media
import update_lab as u
from config_lab import inside, BANK
from media import ROOT, DISK, check_fs, digest, require

REPORT = ROOT/'reports/kn-1213-519-preopt-start'
VOLUME = '0dd49727-37f6-4437-8853-36530b6d0757:'
VERSION = 'exec /usr/bin/iperf3 --version'
CHECKS = ('show rc opkg', 'more proc:/mounts', 'more proc:/diskstats')
READY = ('system ready, core startup', 'init: press Enter', '[sda] Attached SCSI disk')
SAVED = 'StartupConfig: configuration saved.'
OPKG = 'opkg disk '+VOLUME
INIT = 'opkg initrc /opt/etc/initrc'


def cmd(p, line, prompt='(config)>'):
    pos = len(stock.console('serial.log'))
    stock.send(p, line+'\r')
    return stock.wait_for(p, (prompt,), 200, since=pos)


def start(p):
    stock.wait_for(p, READY, 2400)
    cmd(p, '')


def cold_session(p):
    start(p)
    for line in ('show rc opkg', 'show rc schedule', 'show rc exec', 'show schedule',
                 'more proc:/mounts', 'more proc:/diskstats', 'more proc:/filesystems',
                 'show media Media0', 'ls', 'ls storage:/', 'ls '+VOLUME+'/', VERSION):
        cmd(p, line)
    for line in CHECKS:
        cmd(p, line)


def cold():
    info = json.loads(Path('media.json').read_text())
    require(SAVED in stock.console('serial.log') and
            digest(DISK.read_bytes()) == info['sha256'], 'expected saved lab system')
    path = Path('cold')
    path.mkdir()
    for name in ('source.bin', 'qemu-lab', 'nor.tmp', 'usb.img'):
        shutil.copy2(name, path/name)
    with inside(path):
        image = Path('nor.tmp').read_bytes()
        source = Path('source.bin').read_bytes()
        require(digest(source) == u.REF['519']['firmware_sha256'] and
                image[ram.FIRST] == u.initial(source[:0x170000]+ram.original_fs())[ram.FIRST],
                'expected unchanged QEMU LAB assembly')
        entry = u.kernel(source, '519')
        stock.run_console(entry, cold_session, usb=True)


def diagnostic(manual):
    tags = "kn1213_lab,kn1213_tree" if manual else "kn1213_lab,kn1213_update,kn1213_preopt"
    flags = " "+full_media.linker_flag() if manual else ""
    env = dict(os.environ, GOOS='linux', GOARCH='mipsle', GOMIPS='softfloat', GOMAXPROCS='3',
               GOTOOLCHAIN='local', GOPROXY='off', CGO_ENABLED='0',
               GOMODCACHE=str(Path('../gomod').absolute()), GOCACHE=str(Path('../gocache').absolute()))
    subprocess.run(['go', 'build', '-trimpath', '-tags', tags,
                    '-ldflags=-s -w -buildid='+flags, '-o', Path('labinit').absolute(),
                    './lab/kn1213/guest'], env=env, cwd=ROOT, check=True)
    experiment.extract(u.OLD/'inputs/519-ram.squashfs', 'base.pf')
    root = experiment.pack(skip_classifier=False, version='519', manual=manual)
    Path('root.json').write_text(json.dumps(root, indent=2)+'\n')


def upgrade():
    """Replay the saved Config_1. Change only the test instrumentation on the source bank."""
    old = Path('nor.tmp').read_bytes()
    source = Path('source.bin').read_bytes()
    target = Path('target.bin').read_bytes()
    require(digest(target) == u.REF['522']['firmware_sha256'] and
            digest(source) == u.REF['519']['firmware_sha256'] and
            old[ram.FIRST] == u.initial(source[:0x170000]+ram.original_fs())[ram.FIRST],
            'expected known emulator images')
    path = Path('upgrade')
    path.mkdir()
    for name in ('source.bin', 'qemu-lab', 'target.bin'):
        shutil.copy2(name, path/name)
    with inside(path):
        diagnostic(manual=False)
        experiment.GUEST.rename('update.squashfs')
        before = bytearray(old)
        before[ram.FIRST] = u.initial(source[:0x170000]+Path('update.squashfs').read_bytes())[ram.FIRST]
        Path('nor.tmp').write_bytes(before)
        with open('vendor.img', 'xb') as disk:
            disk.write(target)
            disk.truncate(256 << 20)
        u.run_guest('update', u.kernel(source, '519'), True, limit=1800)
        after = Path('nor.tmp').read_bytes()
        log = stock.console('update.log')
        require(before[ram.FIRST] == after[ram.FIRST] and after[BANK].startswith(target[:-60]) and
                all(x in log for x in ('saved disk, initrc and LoftLab schedule found before upgrade',
                    'firmware update done.', 'activated image 2', 'Machine restart')), 'incomplete offline update')
        print('NDM activated original 5.2.2 in bank 2', flush=True)


def manual_session(p):
    start(p)
    for line in CHECKS:
        cmd(p, line)
    log = stock.console('serial.log')
    require('LOFT-LAB' not in log and ' /opt ' not in log and 'tmpfs /tmp tmpfs' in log,
            'unexpected early start')
    pos = len(log)
    stock.send(p, 'exec /sbin/labinit\r')
    response = stock.wait_for(p, ('LOFT-LAB LAB-COMPLETE',), 950, since=pos)
    require('LOFT-LAB ABORT' not in response, 'diagnostic helper failed')
    stock.wait_for(p, ('(config)>',), 120, since=pos)
    for line in CHECKS:
        cmd(p, line)


def manual():
    """Positive control on a separate diagnostic filesystem. No init hook."""
    from config_lab import restore_inputs
    path = Path('manual')
    path.mkdir()
    shutil.copy2('qemu-lab', path/'qemu-lab')
    with inside(path):
        restore_inputs()
        Path('opt.img').rename(DISK)
        u.source()
        diagnostic(manual=True)
        source = Path('source.bin').read_bytes()
        Path('nor.tmp').write_bytes(u.initial(source[:0x170000]+experiment.GUEST.read_bytes()))
        stock.run_console(u.kernel(source, '519'), manual_session, usb=True, serial='LOFT-RESTORE')


def post_session(p):
    stock.ready(p)
    cmd(p, '')
    for line in ('show rc opkg', 'show rc schedule', 'show schedule', 'show rc exec', 'ls',
                 'more proc:/partitions', 'more proc:/filesystems', 'more proc:/mounts',
                 'more proc:/diskstats', VERSION, *CHECKS):
        cmd(p, line)


def post():
    image = Path('upgrade/nor.tmp').read_bytes()
    target = Path('target.bin').read_bytes()
    require(digest(target) == u.REF['522']['firmware_sha256'] and
            image[BANK].startswith(target[:-60]) and 'Machine restart' in stock.console('upgrade/update.log'),
            'expected a completed upgrade')
    root = Path('post')
    root.mkdir()
    for name in ('qemu-lab', 'usb.img','committed.nor'):
        shutil.copy2(name, root/name)
    with inside(root):
        stock.boot(image, u.kernel(image[BANK], '522'), post_session)


def configure_session(p):
    start(p)

    def usage(topic, prompt='(config)>'):
        pos = len(stock.console('serial.log'))
        stock.send(p, topic+'?')
        stock.wait_for(p, (prompt,), 120, since=pos)
        stock.send(p, '\x7f'*(len(topic)+16))

    for topic in ('', 'opkg ', 'opkg disk ', 'opkg initrc ', 'system ', 'system configuration ',
                  'service ', 'exec ', 'schedule ', 'system mount ', 'system zram ',
                  'system usb ', 'system button ', 'system drivers ', 'show media ', 'media Media0 '):
        usage(topic)
    for line in (*CHECKS, 'exec sh', 'show media', VERSION, 'ls', 'show rc exec', 'show rc opkg',
                 'more proc:/filesystems', 'ls storage:/', 'system mount '+VOLUME,
                 'show media Media0', 'ls '+VOLUME+'/', 'opkg disk storage:/',
                 'show rc opkg', 'more proc:/mounts', 'no opkg disk'):
        cmd(p, line)
    sched = '(config-sched)>'
    cmd(p, 'schedule LoftLab', sched)
    usage('', sched)
    usage('action ', sched)
    timestamps = re.findall(r'(\d\d):(\d\d):\d\d ndm:', stock.console('serial.log'))
    hour, minute = map(int, timestamps[-1])
    for action, offset in (('start', 2), ('stop', 4)):
        h, m = divmod((hour*60+minute+offset) % 1440, 60)
        cmd(p, f'action {action} {m} {h} *', sched)
    cmd(p, 'exit')
    require('type = start' in cmd(p, 'show schedule'), 'schedule unavailable')
    for line in ('system mount '+VOLUME[:-1], OPKG, INIT, 'show rc opkg',
                 'show rc schedule', 'more proc:/mounts', 'more proc:/diskstats'):
        cmd(p, line)
    pos = len(stock.console('serial.log'))
    cmd(p, 'system configuration save')
    stock.wait_for(p, (SAVED,), 200, since=pos)
    for _ in range(35):
        if re.search(r'type = stop, left = \d+, next = yes', cmd(p, 'show schedule')):
            break
        time.sleep(8)
    else:
        raise RuntimeError('did not observe the scheduling boundary')
    for line in CHECKS:
        cmd(p, line)
    stock.send(p, 'system reboot\r')
    p.wait(timeout=350)
    require('Machine restart' in stock.console('serial.log'), 'incomplete guest reboot')


def configure():
    locations = stock.build()
    Path('media.json').write_text(json.dumps(dict(labels=locations,sha256=digest(DISK.read_bytes()))))
    u.source()
    source = Path('source.bin').read_bytes()
    Path('nor.tmp').write_bytes(u.initial(source[:0x170000]+ram.original_fs()))
    stock.run_console(u.kernel(source,'519'), configure_session, usb=True)


def cli_text(log):
    """Two known boot messages can split a console command between characters."""
    data = stock.cli_text(log).replace('nginx: no NDM ACL support\n', '')
    return data.replace("capability: warning: `nginx' uses 32-bit capabilities (legacy support in use)\n", '')


def probe_summary(log, trace, labels):
    cli = cli_text(log)
    stats = [list(map(int, row.split())) for row in
             re.findall(r'(?m)^ *8 +0 +sda +([\d ]+)$', cli)]
    info = stock_media.reads(trace, labels, stats)
    require(len(stats) >= 2 and 'scsi_disk_dma_command_WRITE' not in trace and
            not any(info['marker_data_read'].values()) and 'LOFT-LAB EVENT' not in log,
            'check USB traffic and events')
    require(cli.count('/dev/root / squashfs') >= 2 and not re.search(r'(?m)^\S+ /opt ', cli),
            'cannot confirm absent /opt')
    # The kernel can log during command echo. Do not equate help text with execution.
    before, found, after = cli.partition('(config)> '+VERSION)
    require(found and 'tmpfs /tmp tmpfs' in before and 'iperf 3.19' not in before and
            'iperf 3.19' in after and 'no such command: exec.' in cli,
            'manual command not verified')
    info.update(diskstats_sda=stats, pre_mount_version='iperf 3.19',
                mount_checks=cli.count('/dev/root / squashfs'), opt_mount_seen=False,
                schedule_next=re.findall(r'type = (start|stop), left = \d+, next = yes', cli),
                exec_setting_found=False)
    return info


def saved_state(log):
    cli = cli_text(log)
    ready = log.split('(config)>', 1)[0]
    applied = 'Opkg::Manager: disk is set to: '+VOLUME in ready and (
        'Opkg::Manager: configured init script: "/opt/etc/initrc".' in ready)
    return dict(applied_before_console=applied, uuid=('disk: '+VOLUME in cli),
                initrc='path: /opt/etc/initrc' in cli,
                schedule=all(key in cli for key in ('LoftLab', 'action: start', 'action: stop')))


def manual_result(log):
    pre, sep, after = cli_text(log).partition('(config)> exec /sbin/labinit')
    require(sep and 'LOFT-LAB' not in pre and ' /opt ' not in pre and 'tmpfs /tmp tmpfs' in pre
            and 'LOFT-LAB init:' not in log and 'LOFT-LAB ABORT' not in log, 'early diagnostic activity')
    expected = ['Rebuilding /opt in tmpfs', 'restored entire /opt generation 2 entries 710',
                'loft - 1.0.48', 'LAB Loft PID alive', 'GET /api/status HTTP/1.0 200',
                'Loft confirmed profile C disabled', 'LAB-COMPLETE', 'tmpfs /opt tmpfs rw,']
    for event in expected:
        _, found, after = after.partition(event)
        require(found, 'incomplete manual control at '+event)
    return dict(trigger='manual console', early_start=False, tmpfs_opt=True, snapshot_entries=710,
                loft='1.0.48', api_status=200, profile_enabled=False)


def extract_evidence(log):
    cli = cli_text(log)
    allowed = re.compile(
        r'^(?:\(config(?:-sched)?\)> (?:show (?:schedule|rc (?:schedule|exec|opkg)|media)|'
        r'more proc:/\w+|opkg (?:disk \S+|initrc /\S+) *$|no opkg disk|system (?:mount [0-9a-f]|configuration save|reboot)|exec (?:/|sh)|'
        r'action (?:start|stop)|schedule LoftLab|ls )|'
        r'Opkg::Manager|Command::Base error|Core::Schedule::|Core::System::(?:RebootManager|StartupConfig)|'
        r' +(?:name: (?:LoftLab|Media0|\S+:)|disk: |path: |action: |(?:min|hour): |dow: \*|state: ACTIVE|'
        r'action, type = \w+, left = \d+, next = yes|\w[\w-]* - |(?:initrc|exec|mount|action) [{(]|'
        r'(?:start|stop) *$)| *8 +0 +sda |/dev/root / |tmpfs /(?:tmp|opt) |iperf 3\.19|'
        r'LOFT-LAB (?:Rebuilding|restored|metadata |GET /api/status|Loft confirmed|LAB-COMPLETE)|'
        r'LAB Loft PID alive|loft - |opkg - )')
    return '\n'.join(s.rstrip() for s in cli.splitlines() if allowed.match(s)
                     and not re.search('cookie|password|authorization|bearer ', s, re.I))+'\n'


def publish():
    meta = json.loads(Path('media.json').read_text())
    target = stock.inspect_image()
    source = ram.original_fs()
    Path('assembly.squashfs').write_bytes(source)
    experiment.extract('assembly.squashfs','assembly.pf')
    expected = ('lib/libndmExec.so', 'lib/libndmOpkg.so', 'usr/bin/iperf3')
    components = {}
    for version, path in (('519','assembly.pf'), ('522','target.pf')):
        _, binaries = experiment.parse(Path(path))
        require('sbin/labinit' not in binaries and not any('loft' in f for f in binaries),
                'unexpected helper in main guest')
        components[version] = {name: digest(binaries[name]) for name in expected}
    report = dict(model='KN-1213', network='-nic none', cloud_connection_tested=False,
                  sha256_test_usb=meta['sha256'], target=target['version'],
                  components_sha256=components, helper_in_target=False)
    files = {'prepared.fsck': Path('prepared.fsck').read_text()}
    for folder, label in (('.', 'setup'), ('cold', 'cold'), ('post', 'post')):
        with inside(folder):
            trace = Path('usb.trace').read_text()
            if label == 'post':
                log = stock.console('serial.log')
                before = Path('../upgrade/nor.tmp').read_bytes()
                after = Path('nor.tmp').read_bytes()
                boot = stock.examine(log, trace, meta['labels'], before, after)
                data = dict(bank_confirmed=True, local_registration=boot['local_registration'],
                            firmware_2_sha256=digest(after[BANK]), wifi_unavailable=boot['wifi_unavailable'],
                            nginx_stop_seen=boot['nginx_stop_seen'])
                require(data['firmware_2_sha256'] == target['bank_sha256'], 'different stock bank')
            else:
                log, data = ram.boot_checks('.', source)
                require('ext4 filesystem not supported' in log, 'different storage support')
            data.update(probe_summary(log, trace, meta['labels']))
            if label == 'setup':
                require(SAVED in log and 'Machine restart' in log and
                        data['schedule_next'][:2] == ['start', 'stop'], 'missing schedule or reboot')
            else:
                data['saved_settings'] = saved_state(log)
                require(all(data['saved_settings'].values()), 'saved state changed, inspect '+label)
            require(digest(DISK.read_bytes()) == meta['sha256'], 'USB image changed')
            check_fs(label)
            files[label+'.fsck'] = Path(label+'.fsck').read_text()
            files[label+'.scsi'] = trace
            files[label+'.txt'] = stock.filtered(log) + '\n'.join(line for line in log.splitlines()
                if 'ext4 filesystem not supported' in line or 'Machine restart' in line)+'\n'
            files[label+'-cli.txt'] = extract_evidence(log)
            report[label] = data
    with inside('manual'):
        log, data = ram.boot_checks('.', experiment.GUEST.read_bytes())
        rows, _ = experiment.parse(Path('check.pf'))
        require(any(s.startswith('sbin/init S ') and s.endswith(' ndminit') for s in rows)
                and digest(DISK.read_bytes()) == stock.previous('full-tree')['sha256'],
                'unexpected diagnostic init or USB')
        data.update(manual_result(log))
        files['manual.txt'] = stock.filtered(log)+extract_evidence(log)
        report['manual'] = data
        check_fs('manual')
        files['manual.fsck'] = Path('manual.fsck').read_text()
    update = stock.console('upgrade/update.log')
    require(all(line in update for line in ('saved disk, initrc and LoftLab schedule found before upgrade',
            'sent original vendor file 15990844', 'firmware update done.', 'activated image 2', 'Machine restart')),
            'missing update confirmation')
    files['update.txt'] = '\n'.join(s.strip() for s in update.splitlines() if any(
        key in s for key in ('Cloud::UhpService:', 'saved disk, initrc', 'sent original vendor file',
                             'firmware update done.', 'activated image 2', 'Machine restart',
                             'Opkg::Manager:', 'Network Device Manager ', 'NDM upload complete')))+'\n'
    report['official_update_sha256'] = target['firmware_sha256']
    files['result.json'] = json.dumps(report,indent=2)+'\n'
    REPORT.mkdir(mode=0o700,parents=True,exist_ok=True)
    for name, text in files.items():
        (REPORT/name).write_text(text)
    print('Validated QEMU boots, probe traces, local program output and NDM update', flush=True)


if __name__ == '__main__':
    os.umask(0o077)
    with tempfile.TemporaryDirectory(prefix='loft-preopt519-') as tmp, inside(tmp):
        configure()
        cold()
        manual()
        upgrade()
        post()
        publish()
