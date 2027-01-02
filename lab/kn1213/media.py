"""Private, disposable LOFTLAB image only. No path to a physical device."""
import gzip
import hashlib
import re
from pathlib import Path
import shutil
import struct
import subprocess
import zlib

ROOT = Path(__file__).resolve().parents[2]
OLD = ROOT / 'reports/kn-1213-native-emu'
PRE = ROOT / 'reports/kn-1213-1713-emu'
TOOLS = Path('/usr/local/opt/e2fsprogs/sbin')
DISK = Path('usb.img')
ORIGINAL = '79bfb71b1d797b99d613eb5fd589ebd5ff90521c3a700155e8dc1f4b411608ef'
PAGE = 4096
MAX = 1 << 20
SIZE = PAGE + MAX
NAMES = ('/lab/loft.a', '/lab/loft.b')


def require(ok, reason):
    if not ok:
        raise ValueError(reason)


def digest(data):
    return hashlib.sha256(data).hexdigest()


def tool(name):
    candidate = TOOLS / name
    return str(candidate) if candidate.exists() else name


def debug(command, write=False):
    require(not DISK.is_symlink() and DISK.is_file(), 'need a regular image')
    result = subprocess.run([tool('debugfs'), *(['-w'] if write else []),
                             '-R', command, DISK], capture_output=True, check=True)
    require(len(result.stderr.splitlines()) <= 1, result.stderr.decode())
    return result.stdout


def check_fs(label):
    with open(label + '.fsck', 'wb') as out:
        subprocess.run([tool('e2fsck'), '-fn', DISK], check=True,
                       stdout=out, stderr=subprocess.STDOUT)


def prepare():
    with gzip.open(PRE / 'inputs/installed.img.gz') as stream, DISK.open('xb') as f:
        shutil.copyfileobj(stream, f)
    require(digest(DISK.read_bytes()) == ORIGINAL, 'unexpected Entware image')
    config = debug('cat /etc/loft/client.yaml')
    require(config == (ROOT / 'clients/NDMS/pack/client.yaml.sample').read_bytes(),
            'expected a blank Loft configuration')
    # Nonzero fill ensures debugfs allocates even the unused blocks.
    for seq, name in enumerate(NAMES, 1):
        header = struct.pack('<8sIII', b'LFTUSB01', seq, len(config), zlib.crc32(config))
        header += struct.pack('<I', zlib.crc32(header))
        Path('seed').write_bytes(header.ljust(PAGE, b'\xa5') + config.ljust(MAX, b'\xa5'))
        debug('write seed ' + name, True)
        debug('set_inode_field ' + name + ' mode 0100600', True)
        debug('set_inode_field ' + name + ' uid 0', True)
        print('Allocated', name, len(physical_blocks(name)), 'blocks')
    check_fs('prepared')


def physical_blocks(name):
    """Expand debugfs extents and omit extent-tree metadata blocks."""
    meta = debug('stat ' + name).decode()
    require('Type: regular' in meta and 'Mode:  0600' in meta, 'wrong reservation')
    blocks = []
    for lo, hi, src, end in re.findall(r'\((\d+)(?:-(\d+))?\):(\d+)(?:-(\d+))?', meta):
        require(int(lo) == len(blocks), 'hole in reservation')
        blocks.extend(range(int(src), int(end or src)+1))
        require(len(blocks) == int(hi or lo)+1, 'extent length')
    require(len(blocks)*1024 == SIZE, 'wrong slot length')
    return blocks


def inspect_slots(label, expected):
    """Cross-check logical file data via debugfs, never via guest logs."""
    files, mapped = [], {}
    for i, name in enumerate(NAMES):
        out = Path(label+'-'+name[-1]+'.bin')
        debug('dump '+name+' '+out.name)
        blob = out.read_bytes()
        require(len(blob) == SIZE, 'wrong reservation')
        for index, block in enumerate(physical_blocks(name)):
            require(block not in mapped, 'aliased slot')
            mapped[block] = blob[index*1024:(index+1)*1024]
        magic, seq, n, crc, hcrc = struct.unpack_from('<8sIIII', blob)
        data = blob[PAGE:PAGE+n]
        valid = (magic == b'LFTUSB01' and 0 < n <= MAX and len(data) == n and
                 hcrc == zlib.crc32(blob[:20]) and crc == zlib.crc32(data))
        require((seq, valid) == expected[i], 'wrong slot generation or CRC in '+label)
        if valid and seq in (3, 4):
            marker = b'Loft Lab A' if seq == 3 else b'Loft Lab B'
            require(marker in data and b'lab-cold' in data and b'enabled: false' in data
                    and b'check_updates: true' in data and b'host: router.invalid' in data,
                    'missing test settings')
        files.append(dict(file=name, generation=seq, valid=valid, bytes=n, sha256=digest(data)))
    # Reconstruct the expected disk by replacing only file contents on the
    # pristine clone. This includes every metadata byte and all free space.
    changed = []
    with Path('pristine.img').open('rb') as base, DISK.open('rb') as actual:
        for i in range(256):
            buf = bytearray(base.read(1 << 20))
            for j in range(1024):
                block = i*1024+j
                if block in mapped:
                    start = j*1024
                    if buf[start:start+1024] != mapped[block]:
                        changed.append(block)
                    buf[start:start+1024] = mapped[block]
            require(len(buf) == 1 << 20 and buf == actual.read(1 << 20),
                    'unexpected modification at MiB '+str(i))
        require(not actual.read(1) and not base.read(1), 'image grew')
    return dict(records=files, changed_1k_blocks=len(changed), outside_slots_equal=True,
                sha256=digest(DISK.read_bytes()))


def damage_copy():
    """Inject a one-byte error in the newest file on a separate disposable clone."""
    require(not Path('good.img').exists(), 'preserve clean test result')
    DISK.rename('good.img')
    with Path('good.img').open('rb') as src, DISK.open('xb') as dst:
        shutil.copyfileobj(src, dst)
    offset = physical_blocks(NAMES[1])[PAGE//1024]*1024
    with DISK.open('r+b') as out:
        out.seek(offset)
        byte = out.read(1)
        out.seek(offset)
        out.write(bytes([byte[0] ^ 1]))
    return digest(DISK.read_bytes())
