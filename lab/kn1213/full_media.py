"""Prepare and independently inspect the two /opt reservations on the lab image."""
import gzip
import json
from pathlib import Path
import re
import shutil
import struct
import zlib

from media import ROOT, DISK, check_fs, debug, require, digest

BASE = ROOT / 'reports/kn-1213-ext4-write'
SAVED = '12f4eb2e04f72a6925cbce35460434d4233ba48edd94b8d356158f0edc43d879'
LENGTH = 64 << 20
PATHS = ('/lab/tree.a', '/lab/tree.b')


def maps():
    result = []
    used = set()
    for path in PATHS:
        meta = debug('stat '+path).decode()
        require('Type: regular' in meta and 'Mode:  0600' in meta, 'wrong reservation')
        ino = int(re.search(r'Inode: (\d+)', meta).group(1))
        spans = []
        logical = 0
        for lo, hi, src, end in re.findall(r'\((\d+)(?:-(\d+))?\):(\d+)(?:-(\d+))?', meta):
            count = int(end or src)-int(src)+1
            require(logical == int(lo) and int(hi or lo)+1==logical+count, 'hole')
            require(0 < int(src) <= int(end or src) < 262144, 'bad physical block')
            spans.append((int(src), count))
            for block in range(int(src), int(src)+count):
                require(block not in used, 'overlap')
                used.add(block)
            logical += count
        require(logical*1024 == LENGTH, 'wrong size')
        result.append((ino, spans))
    return result


def prepare():
    with gzip.open(BASE/'inputs/saved.img.gz') as src, DISK.open('xb') as dst:
        shutil.copyfileobj(src, dst)
    allocate()


def allocate():
    require(DISK.is_file() and not DISK.is_symlink() and DISK.stat().st_nlink==1 and
            digest(DISK.read_bytes())==SAVED, 'invalid fixture')
    with open('reserve', 'wb') as f:
        for i in range(64):
            f.write(b'\xa5'*(1<<20))
    for path in PATHS:
        debug('write reserve '+path, True)
        debug('set_inode_field '+path+' mode 0100600', True)
        debug('set_inode_field '+path+' uid 0', True)
    check_fs('prepared')
    layout = maps()
    Path('geometry.json').write_text(json.dumps(layout))
    shutil.copyfile(DISK, 'pristine.img')
    print('Allocated two 64 MiB EXT4 files', [(ino,len(ext)) for ino,ext in layout])


def linker_flag():
    return '-X=main.treeLayout='+''.join(str(ino)+':' + ''.join(
        f'{n}+{m},' for n,m in ext) for ino,ext in maps())


def decode(raw, index):
    """Independent host reader for all entries. No archive paths are extracted."""
    require(len(raw)==LENGTH, 'reservation length')
    magic, seq, size, crc, count, hcrc = struct.unpack_from('<8sIIIII',raw)
    require(magic==b'LFTOPT02' and seq==index+1 and 0<size<=LENGTH-4096 and
            0<count<=32768 and zlib.crc32(raw[:24])==hcrc, 'tree header')
    data = memoryview(raw)[4096:4096+size]
    require(zlib.crc32(data)==crc, 'tree CRC')
    entries = {}
    pos = 0
    for _ in range(count):
        a,b,mode,uid,gid,sec,nsec,length,hard = struct.unpack_from('<9I',data,pos)
        pos += 36
        require(0<a<=4095 and b<=4095 and pos+a+b+length<=size, 'entry size')
        name = bytes(data[pos:pos+a]).decode('utf8','surrogateescape')
        pos += a
        target = bytes(data[pos:pos+b]).decode('utf8','surrogateescape')
        pos += b
        require(name not in entries and not name.startswith('/') and '..' not in name.split('/'),
                'unsafe or duplicate entry')
        entries[name] = dict(mode=oct(mode), uid=uid, gid=gid, seconds=sec, ns=nsec, bytes=length,
                             hard=hard, link=target, sha256=digest(data[pos:pos+length]))
        if name=='etc/loft/client.yaml':
            marker=b'Loft Lab B' if index==0 else b'Loft Lab C'
            require(marker in bytes(data[pos:pos+length]), 'wrong settings')
        pos += length
    require(pos==size, 'archive tail')
    require(entries['bin/loft-ndms']['sha256'] ==
            'dbe8bcb3350b884480f812633f7619718621538b03162c7bca8344e22e05e36a', 'Loft changed')
    require('etc/loft/client.yaml' in entries and 'etc/init.d/S99loft' in entries
            and 'lib/opkg/status' in entries, 'missing application files')
    p='loft persistence/'
    require(entries[p+'sym']['link']=='renamed' and entries[p+'renamed']['link']==p+'hard'
            and entries[p+'renamed']['hard']==1 and p+'old' not in entries, 'broken links')
    control=entries[p+'hard']
    require(control['sha256']==digest(b'payload\x00fixture\n') and control['uid']==123 and
            control['gid']==321 and control['seconds']==1700000012 and control['mode']=='0o100751',
            'wrong metadata')
    require((p+'new' in entries)==bool(index) and ('lab/mount.ok' in entries)==(not index),
            'incorrect deletion')
    require(entries[p+'pipe']['mode']=='0o10600' and entries[p+'empty']['mode']=='0o40701',
            'missing special entries')
    return dict(seq=seq, size=size, count=count, regular_bytes=sum(e['bytes'] for e in entries.values()),
                checksum=hex(crc), payload_sha256=digest(data)), entries


def inspect_disk():
    expected = bytearray(Path('pristine.img').read_bytes())
    reports=[]
    for i,(_,extents) in enumerate(maps()):
        name = f'slot-{i}.bin'
        debug('dump '+PATHS[i]+' '+name)
        blob=Path(name).read_bytes()
        offset=0
        for block,n in extents:
            expected[block*1024:(block+n)*1024] = blob[offset:offset+1024*n]
            offset += 1024*n
        record, entries = decode(blob,i)
        Path(f'manifest-{i+1}.json').write_text(json.dumps(entries,indent=1)+'\n')
        reports.append(record)
    require(expected == DISK.read_bytes(), 'external modification of EXT4')
    return dict(slots=reports, sha256=digest(expected), outside_reservations_equal=True)


def corrupt():
    offset = maps()[1][1][0][0]*1024+4096+29
    with DISK.open('r+b') as out:
        out.seek(offset)
        b=out.read(1)
        out.seek(offset)
        out.write(bytes([b[0]^1]))
    return digest(DISK.read_bytes())
