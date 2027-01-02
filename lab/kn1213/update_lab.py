"""Offline update via KeeneticOS itself. The emulator has only virtual NOR and USB."""
import gzip
import json
import re
import tempfile
import sys
import lzma
import os
from pathlib import Path
import shutil
import struct
import subprocess
import time
import zipfile

import experiment
import full_media
from experiment import SEP, parse
from media import OLD, ROOT, DISK, digest, require, tool
from switch import add_mdio

REPORT = ROOT / 'reports/kn-1213-opt-update'
REF = json.loads((OLD / 'images.json').read_text())


def source():
    z = ROOT/'reports/kn-1213-519-emulator/inputs/reference.zip'
    with zipfile.ZipFile(z) as archive:
        fw = archive.read('factory.input')
    require(digest(fw) == REF['519']['firmware_sha256'], 'wrong 5.1.9')
    Path('source.bin').write_bytes(fw)


def unpack(name):
    fw = Path(name+'.bin')
    subprocess.run(['unsquashfs', '-processors', '2', '-no-progress', '-o', '1507328',
                    '-pf', name+'.pf', fw], check=True, stdout=subprocess.DEVNULL)
    return parse(Path(name+'.pf'))


def pack_update():
    source()
    rows, data = unpack('source')
    omit = {'lib/modules/4.9-ndm-5/'+s+'.ko' for s in ('mt7628_ap', 'rtsoc_eth')}
    rows = [r for r in rows if r.split()[0] not in omit | {'sbin/init'}]
    rows.extend(['sbin/init S 1794843873 777 0 0 labinit',
                 'sbin/ndminit R 1794843873 755 0 0 0 0 0',
                 'sbin/labinit R 1794843873 755 0 0 0 0 0',
                 'dev/loft-virtual-sda B 1795102237 600 0 0 8 0'])
    data['sbin/ndminit'] = data.pop('sbin/init')
    data['sbin/labinit'] = Path('update-init').read_bytes()
    data['etc/modules.autoload'] += b'\nehci-hcd\nehci-platform\n'
    block = bytearray()
    header = []
    for row in rows:
        t = row.split()
        if t[1] == 'R':
            value = data[t[0]]
            t[6:8] = [str(len(value)), str(len(block))]
            block.extend(value)
            row = ' '.join(t)
        header.append(row)
    Path('test.pf').write_bytes(('\n'.join(header)+'\n#\n').encode()+SEP+block)
    Path('empty').mkdir(exist_ok=True)
    subprocess.run(['mksquashfs', 'empty', 'update.squashfs', '-pf', 'test.pf', '-noappend',
                    '-comp', 'xz', '-b', '131072', '-processors', '3', '-no-progress',
                    '-quiet', '-no-recovery', '-root-mode', '0755', '-root-uid', '0',
                    '-root-gid', '0', '-root-time', '1795102229'], check=True)
    subprocess.run(['unsquashfs', '-processors', '2', '-no-progress', '-pf', 'verify.pf',
                    'update.squashfs'], check=True, stdout=subprocess.DEVNULL)
    _, checked = parse(Path('verify.pf'))
    require(checked == {k: v for k, v in data.items() if k not in omit}, 'wrong source files')


def kernel(fw, version):
    require(digest(fw[:0x170000]) == REF[version]['kernel_prefix_sha256'], 'wrong header')
    size, address, entry = struct.unpack_from('>3I', fw, 12)
    raw = lzma.LZMADecompressor(format=lzma.FORMAT_ALONE).decompress(
        fw[64:64+size], max_length=16 << 20)
    require(address == 0x80000000 and digest(raw) == REF[version]['kernel_sha256'], 'wrong kernel')
    Path('kernel').write_bytes(raw)
    return hex(entry)


def initial(fw):
    require(len(fw) <= 0xf60000, 'firmware too large')
    nor = bytearray(b'\xff'*(32 << 20))
    nor[0x1000000:0x1000008] = b'USTA'+bytes([1, 1, 2, 0])
    nor[0x50000:0x50000+len(fw)] = fw
    return nor


def run_guest(label, entry, usb=False, limit=1200, settle_after_commit=None):
    cmd = [str(Path('qemu-lab').absolute()), '-machine', 'mt7628-lab', '-m', '128M',
           '-cpu', '24KEc', '-nic', 'none', '-nodefaults', '-no-reboot', '-display', 'none',
           '-serial', 'stdio', '-monitor', 'none', '-kernel', 'kernel', '-bios', 'nor.tmp']
    if usb in ('config','observe','gate','ram519','tun522'):
        cmd += ['-drive', 'file=opt.img,if=none,id=stick,format=raw,cache=writethrough',
                '-device', 'usb-storage,drive=stick,serial=LOFT-'+usb.upper()]
    elif usb == 'recovery':
        cmd += ['-drive', 'file=opt.img,if=none,id=stick,format=raw,cache=writethrough',
                '-device', 'usb-storage,drive=stick,serial=LOFT-RESTORE']
    elif usb == 'opt':
        cmd += ['-drive', 'file=opt.img,if=none,id=stick,format=raw,cache=writethrough',
                '-device', 'usb-storage,drive=stick,serial=LOFT-LIVE']
    elif usb:
        cmd += ['-drive', 'file=vendor.img,if=none,id=stick,format=raw,readonly=on',
                '-device', 'usb-storage,drive=stick,serial=LOFT-UPDATE']
    env = dict(PATH=os.environ['PATH'], MT7620_ENTRY=entry, TMPDIR=str(Path.cwd()))
    log = Path(label+'.log')
    with log.open('wb') as out:
        p = subprocess.Popen(cmd, stdin=subprocess.DEVNULL, env=env, stdout=out, stderr=subprocess.STDOUT)
        try:
            end = time.monotonic()+limit
            while p.poll() is None and time.monotonic()<end:
                output = log.read_bytes()
                if b'LAB-COMPLETE' in output:
                    break
                if (settle_after_commit is not None and b'committed image 2' in output
                        and b'[sda] Attached SCSI disk' in output):
                    end = min(end, time.monotonic() + settle_after_commit)
                    settle_after_commit = None
                time.sleep(1)
        finally:
            if p.poll() is None:
                p.terminate()
            try:
                code = p.wait(timeout=6)
            except subprocess.TimeoutExpired:
                p.kill()
                code = p.wait()
    return code


def trial():
    fw = Path('source.bin').read_bytes()
    target = Path('target.bin').read_bytes()
    require(digest(target) == REF['522']['firmware_sha256'], 'wrong target')
    with open('vendor.img', 'wb') as out:
        out.write(target)
        out.truncate(256 << 20)
    before = initial(fw[:0x170000]+Path('update.squashfs').read_bytes())
    Path('nor.tmp').write_bytes(before)
    print('Updating offline', flush=True)
    code = run_guest('update', kernel(fw, '519'), True)
    after = Path('nor.tmp').read_bytes()
    print('Exit', code, 'changed sectors',
          [hex(i) for i in range(0,len(after),65536) if after[i:i+65536]!=before[i:i+65536]][:8])
    print('target located at', after.find(target), 'state',after[0x1000000:0x1000008].hex())
    return code


def nor_report():
    """Never use a reboot message alone as evidence of a firmware update."""
    fw = Path('source.bin').read_bytes()
    target = Path('target.bin').read_bytes()
    before = initial(fw[:0x170000]+Path('update.squashfs').read_bytes())
    after = Path('nor.tmp').read_bytes()
    require(len(before)==len(after)==32<<20, 'NOR length')
    require(digest(target)==REF['522']['firmware_sha256'], 'target mismatch')
    _, files = unpack('target')
    for key, value in REF['522']['source_files'].items():
        require(digest(files[key]) == value, 'different component '+key)
    parts = {'U-Boot': (0,0x30000), 'U-Config': (0x30000,0x40000),
             'RF-EEPROM':(0x40000,0x50000),'Firmware_1': (0x50000,0xfb0000),
             'Config_1':(0xfb0000,0xff0000),'Dump': (0xff0000,0x1000000),
             'U-State':(0x1000000,0x1030000),'D-State': (0x1030000,0x1040000),
             'RF-EEPROM_res':(0x1040000,0x1050000),'Firmware_2': (0x1050000,0x1fb0000),
             'Config_2': (0x1fb0000,0x1ff0000),'Tail': (0x1ff0000,0x2000000)}
    checks={}
    fs_size=struct.unpack_from('<Q', target, 0x170000+40)[0]
    fs_end=0x170000+fs_size
    require(fs_end <= len(target),'root size')
    for part,(start,end) in parts.items():
        checks[part] = dict(before=digest(before[start:end]), after=digest(after[start:end]),
                            changed=before[start:end]!=after[start:end])
        if part.startswith('Firmware_'):
            checks[part]['exact_target']=after[start:start+len(target)]==target
            checks[part]['padded_payload_matches']=after[start:start+len(target)-60]==target[:-60]
            checks[part]['kernel_matches']=after[start:start+0x170000]==target[:0x170000]
            checks[part]['rootfs_matches']=after[start+0x170000:start+fs_end]==target[0x170000:fs_end]
    state=after[0x1000000:0x1000008]
    return dict(model='KN-1213',source='5.01.C.9.0-3',target='5.02.C.2.0-1',
                original_target_sha256=digest(target),ndm_components=REF['522']['source_files'],
                ustate_before=before[0x1000000:0x1000008].hex(),ustate_after=state.hex(),nor=checks,
                guest_helper_in_stock='sbin/labinit' in files,
                ext4_module_in_stock=any(k.endswith('/ext4.ko') for k in files),
                cloud_internet_tested=False, external_network=False)


def console(label):
    text = Path(label+'.log').read_text(errors='replace')
    text = re.sub(r'\x1b\[[0-9;]*m', '', text)
    text = re.sub(r'[\x00-\x09\x0b-\x1f]', '', text)
    # No credentials, response cookies or full device configuration in reports.
    selected = []
    for line in text.splitlines():
        if ('authorization' in line.lower() or 'cookie' in line.lower()
                or 'MII busy wait timed out' in line):
            continue
        if line.startswith(('LOFT-LAB ', 'Linux version ', '0x0000', 'reboot:', 'Machine restart',
                            'usb 1-1:', 'sd 0:0:0:0:', 'init: init process', 'Kernel panic',
                            'VFS: Mounted root', 'mtd: device', 'LAB Loft PID alive', 'loft - ', 'opkg - ',
                            'rtsoc_eth:', 'mt7628_ap:')) or re.fullmatch(
                r'[\w.+-]+ - [^ ]+|[\da-f]{64}  /opt/bin/loft-ndms', line.strip()) or any(
                word in line for word in ('Network Device Manager ', 'Cloud::UhpService:',
                'no serial number found', 'Core::Watchdog: Main holds DRIVER_MANAGER',
                'Core::System::DualImage:', 'Core::System::Firmware:', 'firmware update done',
                'unable to create "WifiMaster0"', 'ntced: using tiny memory model',
                'ntced: plugins are disabled', 'OPKG::', 'Opkg::', 'Service: "Nginx":',
                'Module::Manager: loaded', 'USB Mass Storage device detected',
                'RebootManager:', 'system reboot...', '"flash:firmware": "100"',
                'Core::FileSystem::Flash:', 'Core::FileSystem::Mtd:', 'system ready, core startup',
                'failed to load /lib/modules', 'firmware file', 'firmware image', 'usb-storage.ko',
                'ehci-platform.ko', 'rtsoc_eth.ko', 'mt7628_ap.ko', 'timeout waiting for')):
            selected.append(line.strip())
    mii = text.count('MII busy wait timed out')
    if mii:
        selected.append('rtsoc_eth: MII busy wait timed out (count '+str(mii)+')')
    (REPORT/'logs'/(label+'.txt')).write_text('\n'.join(selected)+'\n')
    return text


def collect_update():
    results = nor_report()
    (REPORT/'logs').mkdir(parents=True,exist_ok=True)
    (REPORT/'inputs').mkdir(exist_ok=True)
    text = console('update')
    results.update(source_ndm_ready='NDM 5.1.9 active' in text,
                   http_file_sent='sent original vendor file 15990844' in text,
                   cli_copy='ndmc copy temp:' in text,
                   guest_reboot='Machine restart' in text,
                   update_done='firmware update done' in text, activated_image_2='activated image 2' in text,
                   guest_cloud_registered='Cloud::UhpService: "cloud" component registered' in text)
    with gzip.open(REPORT/'inputs/target.input.gz','wb',compresslevel=2) as dst:
        dst.write(Path('target.bin').read_bytes())
    (REPORT/'update.json').write_text(json.dumps(results,indent=2)+'\n')
    if results['guest_reboot']:
        shutil.copyfile('nor.tmp','activated.nor')
        save_activated()
    return results


def save_activated():
    # Keep only a private gzip of the emulator's synthetic flash memory.
    data=Path('activated.nor').read_bytes()
    require(len(data)==32<<20, 'virtual NOR length')
    with gzip.open(REPORT/'inputs/activated-nor.qemu.gz','wb',compresslevel=2) as dst:
        dst.write(data)


def check_opt(label):
    with (REPORT/'logs'/(label+'.fsck')).open('wb') as out:
        subprocess.run([tool('e2fsck'), '-fn', 'opt.img'], check=True,
                       stdout=out, stderr=subprocess.STDOUT)


def stock_test(results, mdio=False):
    """Use updated NOR only if NDM actually wrote the target and requested a restart.
    Otherwise boot a distinct, clearly labelled factory control. No forced bank changes.
    """
    target = Path('target.bin').read_bytes()
    require(digest(target)==REF['522']['firmware_sha256'], 'target mismatch')
    saved = json.loads((REPORT/'full-tree.json').read_text())['sha256']
    with gzip.open(REPORT/'inputs/opt.img.gz') as stream, open('opt.img','xb') as out:
        shutil.copyfileobj(stream, out)
    require(Path('opt.img').is_file() and not Path('opt.img').is_symlink() and
            Path('opt.img').stat().st_nlink==1, 'expected a private clone')
    require(digest(Path('opt.img').read_bytes())==saved, 'invalid test USB')
    bank = results['nor']['Firmware_2']
    changed = (bank['rootfs_matches'] and bank['kernel_matches'] and results['activated_image_2']
               and results['update_done'] and results['ustate_before']!=results['ustate_after'])
    label='post-update' if changed and results['guest_reboot'] else 'stock-control'
    if label=='stock-control':
        Path('nor.tmp').write_bytes(initial(target))
    else:
        activated = Path('activated.nor').read_bytes()
        target = activated[0x1050000:0x1fb0000]
        require(len(activated)==32<<20 and digest(target)==bank['after'] and
                activated[0x1000000:0x1000008].hex()==results['ustate_after'], 'bank mismatch')
        Path('nor.tmp').write_bytes(activated)
    if mdio:
        label += '-mdio'
    print('Booting',label,flush=True)
    code=run_guest(label,kernel(target,'522'),'opt',limit=300)
    return stock_results(label,code,saved,mdio)


def stock_results(label,code,saved,mdio=False):
    text=console(label)
    details=dict(test=label, seconds_limit=300, qemu_exit=code,
                 kernel_522='Linux version 4.9-ndm-6' in text,
                 ndm_522='Network Device Manager 5.02.C.2.0-1' in text,
                 ndm_ready='system ready, core startup' in text,
                 rootfs_2='(RootFS_2) set to be root filesystem' in text,
                 second_bank='current firmware image index is 2' in text,
                 committed='committed image 2' in text,
                 kernel_panic='Kernel panic' in text,
                 switch_initialized='MT7628 switch initialized' in text,
                 cloud_registered='Cloud::UhpService: "cloud" component registered' in text,
                 ndns_registered='Cloud::UhpService: "ndns" component registered' in text,
                 ndmp_registered='Cloud::UhpService: "ndmp" component registered' in text,
                 mii_timeouts=text.count('MII busy wait timed out'),
                 usb_seen='LOFT-LIVE' in text, loft_start_seen='LAB Loft PID alive' in text,
                 usb_unchanged=digest(Path('opt.img').read_bytes())==saved)
    details.update(usb_block_device='[sda] Attached SCSI disk' in text,
                   nginx_stop_seen='Service: "Nginx": unexpectedly stopped' in text)
    if label.startswith('post-update'):
        start, end = 0x1050000, 0x1fb0000
        initial_nor = Path('activated.nor').read_bytes()
        observed = Path('nor.tmp').read_bytes()
        details.update(activated_nor_sha256=digest(initial_nor),
                       firmware_2_unchanged=observed[start:end] == initial_nor[start:end],
                       ustate_after_boot=observed[0x1000000:0x1000008].hex(),
                       cloud_connection_tested=False)
        require(details['firmware_2_unchanged'], 'unexpected write to stock bank')
        if details['committed'] and details['ndm_ready'] and not details['kernel_panic']:
            details['committed_nor_sha256'] = digest(observed)
            Path('committed.nor').write_bytes(observed)
            with gzip.open(REPORT/'inputs/committed-nor.qemu.gz','wb',compresslevel=2) as dst:
                dst.write(observed)
    check_opt(label)
    name = 'stock-mdio.json' if mdio else 'stock.json'
    (REPORT/name).write_text(json.dumps(details,indent=2)+'\n')
    return details


def recover(results, stock, expected_disk, expected_root, after_commit=False):
    """Boot an ephemeral diagnostic copy of bank 2, only for this known update.
    Refuse unknown versions, boot failures and any inconsistent geometry.
    The original NOR and the USB source are never opened for writing here.
    """
    require(results['guest_reboot'] and results['update_done'] and results['activated_image_2']
            and stock['ndm_522'] and stock['rootfs_2'] and stock['second_bank'],
            'no confirmed change to the expected OS')
    label = 'after-commit' if after_commit else 'recovery'
    source = Path('committed.nor' if after_commit else 'activated.nor')
    activated=source.read_bytes()
    if after_commit:
        require(stock['committed'] and stock['ndm_ready'] and not stock['kernel_panic']
                and digest(activated)==stock['committed_nor_sha256'], 'no clean stock boot')
    require(len(activated)==32<<20 and digest(activated[0x1050000:0x1fb0000])==
            results['nor']['Firmware_2']['after'], 'unexpected bank 2')
    image=Path('recovery.squashfs').read_bytes()
    require(image[:4]==b'hsqs' and len(image)<=0xdf0000 and digest(image)==expected_root,
            'unexpected recovery root')
    require(Path('opt.img').is_file() and not Path('opt.img').is_symlink()
            and Path('opt.img').stat().st_nlink==1 and digest(Path('opt.img').read_bytes())==expected_disk,
            'unexpected disk')
    temp=bytearray(activated)
    temp[0x11c0000:0x1fb0000]=image.ljust(0xdf0000,b'\xff')
    Path('nor.tmp').write_bytes(temp)
    entry=kernel(activated[0x1050000:0x1fb0000],'522')
    print('Booting separate diagnostic copy of bank 2',flush=True)
    run_guest(label,entry,'recovery',limit=2400)
    return verify_recovery(activated, expected_disk, expected_root, after_commit)


def verify_recovery(activated, expected_disk, expected_root, after_commit=False):
    label = 'after-commit' if after_commit else 'recovery'
    source = Path('committed.nor' if after_commit else 'activated.nor')
    text=console(label)
    expected=['current firmware image index is 2','(RootFS_2) set to be root filesystem',
              'Network Device Manager 5.02.C.2.0-1', 'restored entire /opt generation 2',
              'system ready, core startup',
              'metadata links binary rename deletion and package tree checked before start',
              'dbe8bcb3350b884480f812633f7619718621538b03162c7bca8344e22e05e36a  /opt/bin/loft-ndms',
              'Cloud::UhpService: "cloud" component registered.',
              'Cloud::UhpService: "ndns" component registered.',
              'Cloud::UhpService: "ndmp" component registered.',
              'Loft confirmed profile C disabled','LAB Loft PID alive','GET /api/status HTTP/1.0 200',
              'LAB-COMPLETE']
    if not after_commit:
        expected.append('committed image 2')
    else:
        require(activated[0x1000000:0x1000008] == Path('nor.tmp').read_bytes()[0x1000000:0x1000008],
                'committed boot selection changed')
    for marker in expected:
        require(marker in text,'missing '+marker)
    require('ABORT' not in text and 'POST /api/' not in text and 'Kernel panic' not in text,
            'recovery failed')
    packages = [s.strip() for s in text.splitlines() if re.fullmatch(r'[\w.+-]+ - [^ ]+',s.strip())]
    saved = json.loads((REPORT/'full-tree.json').read_text())
    require(len(packages)==21 and packages==saved['tree']['packages'], 'package mismatch')
    image = Path('recovery.squashfs').read_bytes()
    require(digest(Path('opt.img').read_bytes())==expected_disk and digest(image)==expected_root
            and source.read_bytes()==activated,'unexpected modification')
    check_opt(label)
    if not after_commit:
        with gzip.open(REPORT/'inputs/recovery-root.gz','wb',compresslevel=2) as dst:
            dst.write(image)
    result=dict(mode='emulator-only diagnostic RootFS_2 on temporary NOR copy',
                diagnostic_root_replaced_on_copy=True, source_nor_unchanged=True,
                boot_kernel='KN-1213 5.2.2', image_2_already_committed=after_commit, packages=packages,
                profile='C',generation=2,status=200, cloud_registered=True, cloud_connection_tested=False,
                diagnostic_root_sha256=expected_root, usb_unchanged=True)
    result['committed_nor_sha256' if after_commit else 'activated_nor_sha256'] = digest(activated)
    (REPORT/(label+'.json')).write_text(json.dumps(result,indent=2)+'\n')
    return result


def build_recovery(env, summary):
    """Rebuild the diagnostic helper with the current startup checks."""
    shutil.copyfile('opt.img', DISK)
    require(digest(DISK.read_bytes())==summary['sha256'], 'wrong disk layout')
    subprocess.run(['go', 'build', '-tags', 'kn1213_lab,kn1213_tree', '-trimpath',
                    '-ldflags=-s -w -buildid= '+full_media.linker_flag(),
                    '-o', Path('labinit').absolute(), './lab/kn1213/guest'],
                   cwd=ROOT, env=env, check=True)
    experiment.extract(experiment.BASE, 'base.pf')
    root = experiment.pack(skip_classifier=True)
    experiment.GUEST.rename('recovery.squashfs')
    (REPORT/'logs/recovery-root.json').write_text(json.dumps(root,indent=2)+'\n')
    return root['sha256']


def main():
    os.umask(0o077)
    cwd=Path.cwd()
    with tempfile.TemporaryDirectory(prefix='loft-update-') as tmp:
        os.chdir(tmp)
        try:
            with gzip.open(REPORT/'inputs/target.input.gz') as stream:
                Path('target.bin').write_bytes(stream.read())
            env=dict(os.environ, GOTOOLCHAIN='local', GOPROXY='off', CGO_ENABLED='0',
                     GOMODCACHE=str(Path('gomod').absolute()), GOCACHE=str(Path('gocache').absolute()),
                     EM=os.environ.get('EM',str(ROOT.parent/'ndms-emu')))
            for step in ('adapt','pio','build'):
                subprocess.run([sys.executable,OLD/'tools'/(step+'.py')],env=env,check=True)
            env.update(GOOS='linux', GOARCH='mipsle', GOMIPS='softfloat')
            subprocess.run(['go','build','-trimpath','-tags','kn1213_lab,kn1213_update',
                            '-ldflags=-s -w -buildid=','-o',Path('update-init').absolute(),
                            './lab/kn1213/guest'],env=env,cwd=ROOT,check=True)
            pack_update()
            trial()
            result=collect_update()
            stock=stock_test(result)
            print(stock)
            if stock['test']=='post-update' and stock['second_bank'] and stock['ndm_522']:
                summary=json.loads((REPORT/'full-tree.json').read_text())
                recovery_root = build_recovery(env,summary)
                print(recover(result,stock,summary['sha256'],recovery_root))
                if stock['mii_timeouts']:
                    add_mdio()
                    subprocess.run([sys.executable,OLD/'tools/build.py'],env=env,check=True)
                    Path('opt.img').rename('previous.img')
                    stock = stock_test(result,mdio=True)
                    print(stock)
                require('committed_nor_sha256' in stock, 'stock boot did not commit bank 2')
                print(recover(result,stock,summary['sha256'],recovery_root,after_commit=True))
            else:
                raise RuntimeError('No verified update to bank 2. See update.json and stock.json.')
        finally:
            os.chdir(cwd)


if __name__=='__main__':
    main()
