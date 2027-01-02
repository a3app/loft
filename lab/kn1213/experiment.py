"""Rebuild the diagnostic guest, run cold boots and verify the virtual disk."""
import gzip
import json
import lzma
import os
from pathlib import Path
import re
import shutil
import struct
import subprocess
import sys
import tempfile
import time

from media import ROOT, OLD, DISK, digest, require, prepare, check_fs, inspect_slots, damage_copy

BASE = OLD / 'inputs/522-bridge.squashfs'
BASE_SHA = '16cca5801eff25e608ddf5e1ee435f81299d139a87aa1ac72b3cf6044da21768'
KERNEL_SHA = '5f14042f1278908fcde1d9c582b9ee0c03763c053bb5082878b3f412537dc3bb'
SEP = b'# START OF DATA - DO NOT MODIFY\n#\n'
GUEST = Path('guest.squashfs')


def parse(path):
    head, blob = path.read_bytes().split(SEP, 1)
    rows, data = [], {}
    for line in head.decode().splitlines():
        p = line.split()
        if len(p) < 2:
            continue
        if p[1] == 'R':
            size, start = map(int, p[6:8])
            data[p[0]] = blob[start:start+size]
            p[6:8] = ['0', '0']
            line = ' '.join(p)
        rows.append(line)
    return rows, data


def pack(skip_classifier=False, version='522', *, manual=False):
    require(version in ('519', '522'), 'unexpected diagnostic OS')
    base = BASE if version == '522' else OLD/'inputs/519-ram.squashfs'
    expected = BASE_SHA if version == '522' else 'a98ef32d6b768597b14e1c5a8acb153e1cc90b9d493f94259bee5b842affd07d'
    require(digest(base.read_bytes()) == expected, 'unexpected baseline SquashFS')
    rows, data = parse(Path('base.pf'))
    if manual:
        # The console control must reach the vendor init without starting labinit.
        links = [i for i, row in enumerate(rows) if row.startswith('sbin/init S ')]
        require(version == '519' and len(links) == 1 and rows[links[0]].endswith(' labinit'),
                'different 5.1.9 guest init')
        rows[links[0]] = rows[links[0]].removesuffix(' labinit')+' ndminit'
    if skip_classifier:
        # Diagnostic profile for slow TCG hosts. Only this optional analytics plug-in
        # is omitted. Keep original vendor files for the independent update test.
        analytics = 'lib/libndmNtce.so'
        del data[analytics]
        rows = [r for r in rows if r.split()[0] != analytics]
    data['sbin/labinit'] = Path('labinit').read_bytes()
    out, block = [], bytearray()
    for row in rows:
        t = row.split()
        if t[1] == 'R':
            value = data[t[0]]
            t[6:8] = [str(len(value)), str(len(block))]
            block.extend(value)
            row = ' '.join(t)
        out.append(row)
    Path('guest.pf').write_bytes(('\n'.join(out)+'\n#\n').encode() + SEP + block)
    Path('empty').mkdir(exist_ok=True)
    subprocess.run(['mksquashfs', 'empty', GUEST, '-pf', 'guest.pf', '-noappend',
                    '-comp', 'xz', '-b', '131072', '-processors', '3', '-no-progress',
                    '-quiet', '-no-recovery', '-root-mode', '0755', '-root-uid', '0',
                    '-root-gid', '0', '-root-time', '1795102229'], check=True)
    size = GUEST.stat().st_size
    print('SquashFS', size, 'free', 0xdf0000-size, flush=True)
    require(size <= 0xdf0000, 'RootFS_1 overflow')
    extract(GUEST, 'check.pf')
    checked_rows, checked = parse(Path('check.pf'))
    require(checked == data and sorted(checked_rows) == sorted(rows),
            'unexpected files or metadata in rebuilt rootfs')
    ref = json.loads((OLD / 'images.json').read_text())[version]
    for path, sha in ref['source_files'].items():
        name = 'sbin/ndminit' if path == 'sbin/init' else path
        require(digest(checked[name]) == sha, 'modified '+name)
    return {'size': size, 'free': 0xdf0000-size, 'sha256': digest(GUEST.read_bytes()),
            'only_changed_from_bridge': ['sbin/init', 'sbin/labinit'] if manual else 'sbin/labinit',
            'removed_from_bridge': ['lib/libndmNtce.so'] if skip_classifier else [],
            'verified': ref['source_files']}


def extract(image, out):
    subprocess.run(['unsquashfs', '-processors', '2', '-no-progress', '-pf', out, image],
                   check=True, stdout=subprocess.DEVNULL)


def boot(label, expected_disk):
    require(label in ('seed', 'cold', 'fault', 'tree', 'restore', 'rollback'), 'unknown test')
    require(DISK.is_file() and not DISK.is_symlink() and DISK.stat().st_nlink == 1
            and DISK.stat().st_size == 256 << 20 and digest(DISK.read_bytes()) == expected_disk,
            'unexpected test medium')
    image = GUEST.read_bytes()
    require(len(image) <= 0xdf0000 and digest(image) ==
            json.loads(Path('root.json').read_text())['sha256'], 'wrong guest')
    prefix = (OLD / 'inputs/522.kernel').read_bytes()
    require(len(prefix) == 0x170000 and digest(prefix) ==
            '9ed01a6ec9f666e897c704bae87c0caeffd45bc4119846024cda1d3c325ce916',
            'wrong kernel header')
    n, load, entry = struct.unpack_from('>3I', prefix, 12)
    kernel = lzma.LZMADecompressor(format=lzma.FORMAT_ALONE).decompress(
        prefix[64:64+n], max_length=16 << 20)
    require(load == 0x80000000 and entry == 0x8034409c and digest(kernel) == KERNEL_SHA,
            'unexpected kernel')
    nor = bytearray(b'\xff'*(32 << 20))
    nor[0x1000000:0x1000008] = b'USTA'+bytes([1, 1, 2, 0])
    nor[0x50000:0x1c0000] = prefix
    nor[0x1c0000:0x1c0000+len(image)] = image
    log = Path(label+'.log')
    print('Booting', label, flush=True)
    with tempfile.TemporaryDirectory(dir='.') as tmp:
        w = Path(tmp).resolve()
        (w/'kernel').write_bytes(kernel)
        (w/'nor.tmp').write_bytes(nor)
        cmd = [str(Path('qemu-lab').absolute()), '-machine', 'mt7628-lab', '-m', '128M',
               '-cpu', '24KEc', '-nic', 'none', '-nodefaults', '-no-reboot', '-display',
               'none', '-serial', 'stdio', '-monitor', 'none', '-kernel', 'kernel',
               '-bios', 'nor.tmp', '-drive', 'file=../usb.img,if=none,id=stick,format=raw,cache=writethrough',
               '-device', 'usb-storage,drive=stick,serial=LOFT-'+label.upper()]
        env = dict(PATH=os.environ['PATH'], MT7620_ENTRY=hex(entry), TMPDIR=str(w))
        with log.open('wb') as out:
            proc = subprocess.Popen(cmd, cwd=w, env=env, stdin=subprocess.DEVNULL,
                                    stdout=out, stderr=subprocess.STDOUT)
            try:
                end = time.monotonic() + (3000 if label in ('tree', 'restore', 'rollback') else 720)
                while proc.poll() is None and time.monotonic() < end:
                    if b'LAB-COMPLETE' in log.read_bytes():
                        break
                    time.sleep(.5)
            finally:
                if proc.poll() is None:
                    proc.terminate()
                try:
                    code = proc.wait(timeout=5)
                except subprocess.TimeoutExpired:
                    proc.kill()
                    code = proc.wait()
    text = log.read_text(errors='replace')
    if label in ('seed','tree'):
        complete = 'LAB-REBOOT' in text and 'Machine restart' in text and code == 0
    else:
        complete = 'LAB-COMPLETE' in text
    require(complete, label+' did not finish. Last diagnostics '+str(
        [line for line in text.splitlines() if 'LOFT-LAB' in line][-4:]))
    require('ABORT' not in text and 'Kernel panic' not in text, 'guest failed '+label)
    check_fs(label)
    print(label, 'QEMU exit', code, flush=True)


def summarize(label):
    text = Path(label+'.log').read_text(errors='replace')
    text = re.sub(r'\x1b\[[0-9;]*m', '', text)
    text = re.sub(r'[\x00-\x09\x0b-\x1f]', '', text)
    lines = [line.strip() for line in text.splitlines() if line.strip()]
    layout = [line for line in lines if re.match(r'^0x[0-9a-f]+-0x[0-9a-f]+ :', line)]
    require(layout == (OLD/'logs/layout-stock.txt').read_text().splitlines()
            and len(layout) == 14, 'layout differs')
    packages = [line for line in lines if re.fullmatch(r'[\w.+-]+ - [^ ]+', line)]
    require(len(packages) == 21 and 'loft - 1.0.48' in packages
            and 'opkg - 2025.11.05~80503d94-1' in packages, 'package count/version')
    required = ['Linux version 4.9-ndm-6', 'LAB Loft PID alive', 'USB scenario LOFT-'+label.upper(),
                'LOFT-LAB EXT4 copied 703 entries, 31255294 bytes',
                'dbe8bcb3350b884480f812633f7619718621538b03162c7bca8344e22e05e36a  /opt/bin/loft-ndms',
                'Cloud::UhpService: "cloud" component registered.',
                'Cloud::UhpService: "ndns" component registered.',
                'GET /api/status HTTP/1.0 200']
    generation = {'seed': 2, 'cold': 4, 'fault': 3}[label]
    required.append(f'restored client.yaml generation {generation} before S99loft')
    if label == 'seed':
        required.extend(['USB synced and verified generation 3', 'USB synced and verified generation 4',
                         'Loft confirmed profile A disabled', 'Machine restart',
                         'LAB-REBOOT after durable generation 4'])
        require(text.count('POST /api/conn HTTP/1.0 200') == 2, 'edits failed')
    else:
        required.append('LAB-COMPLETE')
        require('POST /api' not in text and 'USB synced' not in text, 'unexpected edit')
    if label == 'fault':
        required.append('one invalid checkpoint, using intact copy')
    expected_name = 'A' if label == 'fault' else 'B'
    required.append('Loft confirmed profile '+expected_name+' disabled')
    for item in required:
        require(item in text, 'no '+item)
    for item in ['ABORT', 'Kernel panic', 'checkpoint failed', 'snapshot refused']:
        require(item not in text, item)
    selected = [s for s in lines if s in layout or s in packages or
                s.startswith(('LOFT-LAB ', 'LAB Loft ', 'Linux version ', 'usb 1-1:', 'sd 0:0:0:0:',
                              'reboot: Restarting system', 'Machine restart')) or
                'Cloud::UhpService' in s or 'no serial number found' in s or
                'failed to load /lib/modules' in s or '/opt/bin/loft-ndms' in s]
    Path(label+'.txt').write_text('\n'.join(selected)+'\n')
    return dict(generation_at_boot=generation, profile_after_test=expected_name,
                completed_reboot='Machine restart' in text,
                writes=text.count('USB synced and verified generation'),
                loft_api_http_200=text.count('GET /api/status HTTP/1.0 200'),
                partitions=layout, packages=packages, cloud_components_registered=True,
                e2fsck_exit=0)


def build(tags="kn1213_lab", flags="", skip_classifier=False):
    env = dict(os.environ, GOTOOLCHAIN='local', GOPROXY='off', GOMODCACHE=str(Path('gomod').absolute()),
               GOCACHE=str(Path('gocache').absolute()), CGO_ENABLED='0', EM=os.environ.get(
                   'EM', str(ROOT.parent / 'ndms-emu')))
    for tool in ('adapt', 'pio', 'build'):
        subprocess.run([sys.executable, OLD/'tools'/(tool+'.py')], env=env, check=True)
    with open('unit.log', 'wb') as out:
        subprocess.run(['go', 'test', '-v', '-count=1', './lab/kn1213'], cwd=ROOT, env=env,
                       check=True, stdout=out, stderr=subprocess.STDOUT)
    env.update(GOOS='linux', GOARCH='mipsle', GOMIPS='softfloat')
    subprocess.run(['go', 'build', '-tags', tags, '-trimpath', '-ldflags=-s -w -buildid= '+flags,
                    '-o', Path('labinit').absolute(), './lab/kn1213/guest'],
                   cwd=ROOT, env=env, check=True)
    extract(BASE, 'base.pf')
    Path('root.json').write_text(json.dumps(pack(skip_classifier), indent=2)+'\n')


def run_tests():
    shutil.copyfile(DISK, 'pristine.img')
    before = inspect_slots('before', [(1, True), (2, True)])
    boot('seed', before['sha256'])
    verify_reboots()


def verify_reboots():
    intact = [(3, True), (4, True)]
    seed = inspect_slots('seed', intact)
    boot('cold', seed['sha256'])
    cold = inspect_slots('cold', intact)
    require(seed == cold, 'unexpected write after restart')
    corrupt_hash = damage_copy()
    boot('fault', corrupt_hash)
    fault = inspect_slots('fault', [(3, True), (4, False)])
    require(fault['sha256'] == corrupt_hash, 'unexpected write after fallback')
    publish(seed, cold, fault)


def publish(seed, cold, fault):
    require(digest(Path('good.img').read_bytes()) == seed['sha256'] == cold['sha256'],
            'saved USB image differs from the original guest writes')
    require(fault['records'][0] == seed['records'][0], 'fallback record changed')
    results = dict(model='KN-1213', os='5.2.2', kernel='4.9-ndm-6', kernel_sha256=KERNEL_SHA, root=json.loads(Path('root.json').read_text()),
                   base_usb_sha256=digest(Path('pristine.img').read_bytes()),
                   network='-nic none', remote_cloud_tested=False, firmware_update_tested=False)
    for label, disk in [('seed', seed), ('cold', cold), ('fault', fault)]:
        results[label] = dict(disk=disk, **summarize(label))
    require(results['seed']['packages'] == results['cold']['packages'] == results['fault']['packages'],
            'different packages after recovery')
    target = ROOT/'reports/kn-1213-ext4-write'
    logs, inputs = target/'logs', target/'inputs'
    logs.mkdir(parents=True, exist_ok=True)
    inputs.mkdir(exist_ok=True)
    for name in ['seed.txt', 'cold.txt', 'fault.txt', 'unit.log', 'prepared.fsck',
                 'seed.fsck', 'cold.fsck', 'fault.fsck']:
        shutil.copyfile(name, logs/name)
    with open('good.img', 'rb') as src, gzip.open(inputs/'saved.img.gz', 'wb', compresslevel=3) as out:
        shutil.copyfileobj(src, out)
    with gzip.open(inputs/'saved.img.gz', 'rb') as src:
        require(digest(src.read()) == seed['sha256'], 'archive verification failed')
    (target/'results.json').write_text(json.dumps(results, indent=2)+'\n')
    print('Checks passed. Report in', target)


def main():
    os.umask(0o077)
    cwd = Path.cwd()
    with tempfile.TemporaryDirectory(prefix='loft-kn1213-') as tmp:
        os.chdir(tmp)
        try:
            build()
            prepare()
            run_tests()
        finally:
            os.chdir(cwd)


if __name__ == '__main__':
    main()
