"""KN-1213 startup-config regression. Only isolated, private QEMU copies."""
from contextlib import contextmanager
import gzip
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile

import experiment
import full_media as disk
import update_lab as u
from media import ROOT, OLD, DISK, debug, digest, check_fs, require, tool
from switch import add_mdio

REPORT = ROOT / 'reports/kn-1213-config-boot'
SRC = Path(__file__).resolve().parent
HOOK = SRC / 'guest/loft-restore'
INIT = '/opt/etc/loft-restore'
WANTED = {'disk': {'disk': 'LOFTLAB:'}, 'initrc': {'path': INIT}}
BANK = slice(0x1050000, 0x1fb0000)
ROOTFS = slice(0x11c0000, 0x1fb0000)
CONFIG = slice(0x1fb0000, 0x1ff0000)
STATE = slice(0x1000000, 0x1000008)


@contextmanager
def inside(path):
    previous = Path.cwd()
    os.chdir(path)
    try:
        yield
    finally:
        os.chdir(previous)


def previous(name):
    return json.loads((u.REPORT / (name + '.json')).read_text())


def restore_inputs():
    for path, dest, sha in (
        ('target.input', 'target.bin', u.REF['522']['firmware_sha256']),
        ('opt.img', 'opt.img', previous('full-tree')['sha256']),
        ('committed-nor.qemu', 'committed.nor', previous('stock-mdio')['committed_nor_sha256']),
    ):
        with gzip.open(u.REPORT/'inputs'/(path+'.gz')) as src, open(dest, 'xb') as dst:
            shutil.copyfileobj(src, dst)
        require(digest(Path(dest).read_bytes()) == sha, 'bad input ' + dest)


def prepare_media():
    Path('media').mkdir()
    shutil.copyfile('opt.img', 'media/usb.img')
    with inside('media'):
        require(digest(DISK.read_bytes()) == previous('full-tree')['sha256'], 'wrong USB image')
        before = disk.maps()
        shutil.copyfile(HOOK, 'loft-restore')
        debug('write loft-restore /etc/loft-restore', True)
        for field, value in [('mode','0100755'), ('uid','0'), ('gid','0')]:
            debug('set_inode_field /etc/loft-restore '+field+' '+value, True)
        require(debug('cat /etc/loft-restore') == HOOK.read_bytes() and disk.maps() == before,
                'bad callback or changed snapshot locations')
        check_fs('prepared')
        return disk.linker_flag()


def build():
    flags = prepare_media()
    env = dict(os.environ, GOTOOLCHAIN='local', GOPROXY='off', CGO_ENABLED='0',
               GOMODCACHE=str(Path('gomod').absolute()), GOCACHE=str(Path('gocache').absolute()),
               EM=str(ROOT.parent/'ndms-emu'))
    for step in ('adapt', 'pio', 'build'):
        if step == 'build':
            add_mdio()
        subprocess.run([sys.executable, OLD/'tools'/(step+'.py')], env=env, check=True)
    env.update(GOOS='linux', GOARCH='mipsle', GOMIPS='softfloat')
    for name in ('upgrade', 'config', 'gate'):
        Path(name).mkdir()
        with inside(name):
            gate = name == 'gate'
            version = '519' if name == 'upgrade' else '522'
            tags = 'kn1213_tree,kn1213_gate' if gate else 'kn1213_update,kn1213_config'
            subprocess.run(['go', 'build', '-trimpath', '-tags', 'kn1213_lab,'+tags,
                            '-ldflags=-s -w -buildid= '+(flags if gate else ''),
                            '-o', Path('labinit').absolute(), './lab/kn1213/guest'],
                           env=env, cwd=ROOT, check=True)
            source = OLD/'inputs/519-ram.squashfs' if version == '519' else experiment.BASE
            experiment.extract(source, 'base.pf')
            root = experiment.pack(skip_classifier=version == '522', version=version)
            Path('root.json').write_text(json.dumps(root))
            if name == 'upgrade':
                experiment.GUEST.rename('update.squashfs')


def boot(name, path, mode, diagnostic=None):
    """A stock boot always uses the exact NOR emitted by NDM."""
    src = Path(path).read_bytes()
    target = Path('target.bin').read_bytes()
    require(len(src) == 32 << 20 and digest(target) == u.REF['522']['firmware_sha256']
            and src[BANK][:len(target)-60] == target[:-60], 'unexpected second bank')
    boot_nor = bytearray(src)
    if diagnostic:
        root = Path(diagnostic, 'guest.squashfs').read_bytes()
        metadata = json.loads(Path(diagnostic, 'root.json').read_text())
        require(len(root) <= 0xdf0000 and digest(root) == metadata['sha256'], 'wrong observer')
        boot_nor[ROOTFS] = root.ljust(0xdf0000, b'\xff')
    require((name == 'stock') == (diagnostic is None), 'wrong guest role')
    Path(name).mkdir(exist_ok=True)
    shutil.copyfile('qemu-lab', name+'/qemu-lab')
    shutil.copymode('qemu-lab', name+'/qemu-lab')
    shutil.copyfile('opt.img' if name == 'config' else 'media/usb.img', name+'/opt.img')
    with inside(name):
        Path('nor.tmp').write_bytes(boot_nor)
        print('Booting', name, flush=True)
        u.run_guest(name, u.kernel(src[BANK], '522'), mode, limit=1200,
                    settle_after_commit=60 if name == 'stock' else None)
        require(Path('nor.tmp').read_bytes()[BANK] == boot_nor[BANK], 'active bank changed')


def run():
    restore_inputs()
    build()
    boot('config', 'committed.nor', 'config', 'config')
    boot('cold', 'config/nor.tmp', 'observe', 'config')
    boot('negative', 'committed.nor', 'gate', 'gate')
    shutil.copy('qemu-lab', 'upgrade/qemu-lab')
    shutil.copyfile('target.bin', 'upgrade/target.bin')
    with inside('upgrade'):
        u.source()
        u.trial()
        validate_update()
    boot('stock', 'upgrade/nor.tmp', 'opt')
    require('committed image 2' in clean('stock'), 'stock boot did not confirm bank')
    boot('observe', 'stock/nor.tmp', 'observe', 'config')
    boot('positive', 'stock/nor.tmp', 'gate', 'gate')
    publish()


def clean(name):
    log = Path(name, ('update' if name == 'upgrade' else name)+'.log')
    return re.sub(r'\x1b\[[0-9;]*m', '', log.read_text(errors='replace')).replace('\r', '')


def validate_update():
    info = u.nor_report()
    text = Path('update.log').read_text(errors='replace')
    require(info['nor']['Firmware_2']['padded_payload_matches'] and
            not info['nor']['Firmware_1']['changed'] and all(s in text for s in (
                'configuration saved.', 'firmware update done.', 'activated image 2',
                'Machine restart', 'sent original vendor file 15990844')), 'update not verified')
    return info


def collect(name):
    text = clean(name)
    require('ABORT' not in text and 'Kernel panic' not in text and
            'system ready, core startup' in text, 'guest not ready '+name)
    cloud = [s for s in ('cloud','ndns','ndmp')
             if f'Cloud::UhpService: "{s}" component registered.' in text]
    require(len(cloud) == 3, 'missing local cloud component '+name)
    prefix = 'LOFT-LAB rc opkg '
    states = [json.loads(line[len(prefix):])['show']['rc']['opkg']
              for line in text.splitlines() if line.startswith(prefix)]
    started = ('LOFT-LAB OPKG entry started' in text or
               'LOFT-LAB OPKG startup callback observed' in text)
    require(name == 'stock' or name == 'upgrade' or 'LOFT-LAB LAB-COMPLETE' in text,
            'incomplete test '+name)
    if name in ('config','upgrade'):
        require(states and states[0] == {} and states[-1] == WANTED
                and 'StartupConfig: configuration saved.' in text, 'configuration save failed')
    else:
        require('config system configuration save' not in text and
                'LOFT-LAB config opkg ' not in text, 'unexpected settings edit '+name)
    if name in ('cold','observe'):
        require(len(states) >= 2 and all(s == WANTED for s in states), 'not retained '+name)
        require(text.count('LOFT-LAB no /opt mount') >= 2 and not started,
                'mount or hook behaviour changed '+name)
    if name == 'stock':
        require('LOFT-LAB init:' not in text and 'committed image 2' in text and
                'current firmware image index is 2' in text and '[sda] Attached SCSI disk' in text,
                'no clean stock boot')
    if name == 'negative':
        require(states == [{}] and 'empty OPKG configuration, no restore' in text
                and 'Rebuilding /opt' not in text and not started, 'empty config launched helper')
    if name == 'positive':
        require(states == [WANTED] and started and all(s in text for s in
                ('diagnostic reader acting on saved OPKG settings', 'restored entire /opt generation 2 entries 710',
                 'LAB Loft PID alive', 'GET /api/status HTTP/1.0 200', 'Loft confirmed profile C disabled')),
                'diagnostic recovery not proven')
        require('POST /api/' not in text and 'saving /opt generation' not in text, 'profile edited')
    keep = ('Network Device Manager ', 'Cloud::UhpService:', 'committed image ', 'activated image ',
            'current firmware image index', 'StartupConfig: configuration saved.', 'firmware update done.',
            'Opkg::Manager:', 'system ready, core startup', '[sda] Attached SCSI disk',
            'MT7628 switch initialized', 'Service: "Nginx":', 'unable to create "WifiMaster0"',
            'set to be root filesystem', 'no serial number found')
    evidence = [line.strip() for line in text.splitlines()
                if (line.startswith(('LOFT-LAB ', 'LAB Loft ', 'Machine restart', 'Linux version ',
                                     'loft - ', 'opkg - ', 'usb 1-1: SerialNumber:'))
                    or any(key in line for key in keep))
                and not any(k in line.lower() for k in ('cookie','authorization','password','bearer '))]
    (REPORT/'logs'/(name+'.txt')).write_text('\n'.join(evidence)+'\n')
    return dict(local_components=cloud, settings=states, callback_seen=started,
                disk_setting_loaded='Opkg::Manager: disk is set to: LOFTLAB:' in text,
                entry_setting_loaded=f'Opkg::Manager: configured init script: "{INIT}"' in text,
                opt_absent_at_checks=text.count('LOFT-LAB no /opt mount'),
                restored='restored entire /opt generation 2' in text,
                api_200='GET /api/status HTTP/1.0 200' in text)


def publish():
    logs = REPORT/'logs'
    logs.mkdir(parents=True, exist_ok=True)
    shutil.copyfile('media/prepared.fsck', logs/'prepared.fsck')
    with inside('upgrade'):
        update = validate_update()
    upgraded = Path('upgrade/nor.tmp').read_bytes()
    committed = Path('stock/nor.tmp').read_bytes()
    require(upgraded[BANK] == committed[BANK], 'changed official firmware')
    require(upgraded[STATE].hex() == update['ustate_after'] and
            committed[STATE].hex() == previous('stock-mdio')['ustate_after_boot']
            and upgraded[STATE] != committed[STATE], 'bank not confirmed')
    require(not update['guest_helper_in_stock'] and not update['ext4_module_in_stock'],
            'reassess boot support on this image')
    original = digest(Path('opt.img').read_bytes())
    prepared = digest(Path('media/usb.img').read_bytes())
    require(original == previous('full-tree')['sha256'], 'prior USB changed')
    with inside('media'):
        require(debug('cat /etc/loft-restore') == HOOK.read_bytes(), 'wrong entry')
        for i, path in enumerate(disk.PATHS):
            debug('dump '+path+' slot-'+str(i))
            slot, manifest = disk.decode(Path('slot-'+str(i)).read_bytes(), i)
            require(slot == previous('full-tree')['slots'][i] and
                    manifest == previous('logs/manifest-'+str(i+1)), 'snapshot changed')
    results = {}
    for name in ('config','cold','upgrade','stock','observe','negative','positive'):
        results[name] = collect(name)
        if name == 'stock':
            require(results[name]['disk_setting_loaded'] and results[name]['entry_setting_loaded'],
                    'OPKG settings not applied on stock boot')
            require(not results[name]['callback_seen'], 'stock launched callback, reassess result')
        if name in ('observe', 'positive'):
            diagnostic = Path(name, 'nor.tmp').read_bytes()
            results[name]['config_2_after_boot_sha256'] = digest(diagnostic[CONFIG])
            require(diagnostic[STATE] == committed[STATE] and
                    diagnostic[BANK.start:ROOTFS.start] == committed[BANK.start:ROOTFS.start],
                    'boot selection or kernel changed')
        if name != 'upgrade':
            usb = Path(name, 'opt.img')
            require(digest(usb.read_bytes()) == (original if name == 'config' else prepared),
                    'USB modified '+name)
            with (logs/(name+'.fsck')).open('wb') as out:
                subprocess.run([tool('e2fsck'), '-fn', usb], check=True,
                               stdout=out, stderr=subprocess.STDOUT)
    for name in ('config', 'gate', 'upgrade'):
        meta = json.loads(Path(name, 'root.json').read_text())
        require(meta['verified'] == u.REF['519' if name == 'upgrade' else '522']['source_files'],
                'component mismatch')
        (logs/(name+'-root.json')).write_text(json.dumps(meta, indent=2)+'\n')
    report = dict(model='KN-1213', source='diagnostic 5.1.9 with OPKG', target='stock 5.2.2',
                  external_network=False, cloud_connection_tested=False, stock_helper_in_image=False,
                  usb_sha256=prepared, hook_sha256=digest(HOOK.read_bytes()), unchanged_usb=True,
                  firmware_sha256=update['original_target_sha256'],
                  stock_bank_sha256=digest(committed[BANK]), activated_state=upgraded[STATE].hex(),
                  committed_state=committed[STATE].hex(), config_2_sha256=digest(committed[CONFIG]),
                  committed_nor_sha256=digest(committed), tests=results)
    (REPORT/'result.json').write_text(json.dumps(report,indent=2)+'\n')
    (REPORT/'update.json').write_text(json.dumps(update,indent=2)+'\n')
    print('Verified config migration, stock boot and diagnostic controls.')


if __name__ == '__main__':
    os.umask(0o077)
    with tempfile.TemporaryDirectory(prefix='loft-config-') as tmp, inside(tmp):
        run()
