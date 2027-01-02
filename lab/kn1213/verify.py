"""Recheck the private KN-1213 evidence without booting QEMU or accessing a device."""
import gzip
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile

from full_media import PATHS, decode
from media import DISK, debug, digest, require, tool
from update_lab import REPORT, REF


def load(name):
    return json.loads((REPORT / (name + '.json')).read_text())


def image(name, sha):
    with gzip.open(REPORT / 'inputs' / (name + '.gz')) as archive:
        data = archive.read()
    require(digest(data) == sha, 'archive mismatch ' + name)
    return data


def check_snapshots(tree):
    with gzip.open(REPORT / 'inputs/opt.img.gz') as src, DISK.open('xb') as dst:
        shutil.copyfileobj(src, dst)
    require(digest(DISK.read_bytes()) == tree['sha256'], 'USB mismatch')
    subprocess.run([tool('e2fsck'), '-fn', DISK], check=True)
    snapshots = []
    for i, name in enumerate(PATHS):
        blob = Path(f'copy-{i}')
        debug(f'dump {name} {blob}')
        record, entries = decode(blob.read_bytes(), i)
        require(record == tree['slots'][i], 'bad slot')
        require(entries == load(f'logs/manifest-{i+1}'), 'manifest mismatch')
        snapshots.append(entries)
    old, new = snapshots
    require(old.keys() - new.keys() == {'lab/mount.ok'}, 'unexpected deletion')
    require(new.keys() - old.keys() == {'loft persistence/new'}, 'unexpected creation')
    changes = {k for k in old.keys() & new.keys() if old[k]['sha256'] != new[k]['sha256']}
    require(changes == {'etc/loft/client.yaml'}, 'unexpected content change')
    print('Verified both EXT4 snapshots and manifests', len(old), len(new))


def check_update(tree):
    update, recovery, stock = load('update'), load('recovery'), load('stock')
    target = image('target.input', REF['522']['firmware_sha256'])
    nor = image('activated-nor.qemu', recovery['activated_nor_sha256'])
    require(len(nor) == 32 << 20 and nor[0x1000000:0x1000008].hex() == update['ustate_after'],
            'wrong NOR geometry or U-State')
    bank = nor[0x1050000:0x1fb0000]
    require(digest(bank) == update['nor']['Firmware_2']['after'] and
            bank[:len(target)-60] == target[:-60], 'wrong bank payload')
    require(update['update_done'] and update['activated_image_2'] and update['guest_reboot']
            and stock['rootfs_2'] and stock['second_bank'] and stock['ndm_522']
            and stock['usb_unchanged'], 'missing evidence of switch to 5.2.2')
    final = load('stock-mdio') if stock['mii_timeouts'] else stock
    require(final['ndm_ready'] and final['committed'] and not final['kernel_panic']
            and final['firmware_2_unchanged'] and final['usb_unchanged']
            and final['cloud_registered'] and final['ndns_registered'] and final['ndmp_registered']
            and final['activated_nor_sha256'] == digest(nor), 'incomplete stock boot')
    committed = image('committed-nor.qemu', final['committed_nor_sha256'])
    require(committed[0x1050000:0x1fb0000] == bank and
            committed[0x1000000:0x1000008].hex() == final['ustate_after_boot'],
            'committed bank mismatch')
    later = load('after-commit')
    require(later['committed_nor_sha256'] == digest(committed) and later['usb_unchanged']
            and later['image_2_already_committed'] and later['packages'] == recovery['packages']
            and later['diagnostic_root_sha256'] == recovery['diagnostic_root_sha256'],
            'wrong input to diagnostic boot after commit')
    image('diagnostic-root', tree['root']['sha256'])
    image('recovery-root', recovery['diagnostic_root_sha256'])
    require(load('logs/recovery-root')['verified'] == tree['root']['verified'] ==
            update['ndm_components'] == REF['522']['source_files'], 'component mismatch')
    require(tree['tree']['packages'] == tree['restore']['packages'] == tree['rollback']['packages']
            == recovery['packages'] and recovery['usb_unchanged'], 'recovery mismatch')
    for label, profile in [('restore', 'C'), ('rollback', 'B'), ('recovery', 'C'), ('after-commit', 'C')]:
        log = (REPORT / 'logs' / (label + '.txt')).read_text()
        require('GET /api/status HTTP/1.0 200' in log and 'LAB-COMPLETE' in log and
                f'Loft confirmed profile {profile} disabled' in log and 'ABORT' not in log,
                'missing API confirmation ' + label)
    print('Bank 2 payload and diagnostic autostart verified. No online cloud check.')


if __name__ == '__main__':
    os.umask(0o077)
    previous = Path.cwd()
    with tempfile.TemporaryDirectory(prefix='loft-verify-') as tmp:
        os.chdir(tmp)
        try:
            summary = load('full-tree')
            check_snapshots(summary)
            check_update(summary)
        finally:
            os.chdir(previous)
