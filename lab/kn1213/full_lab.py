"""Regression for complete /opt snapshots on the isolated KN-1213."""
import gzip
import json
import os
from pathlib import Path
import re
import shutil
import tempfile

import experiment
import full_media as disk
from media import ROOT, OLD, DISK, digest, require

REPORT = ROOT/'reports/kn-1213-opt-update'


def check_boot(label):
    text = Path(label+'.log').read_text(errors='replace')
    text = re.sub(r'\x1b\[[0-9;]*m', '', text)
    text = re.sub(r'[\x00-\x09\x0b-\x1f]', '', text)
    lines = [line.strip() for line in text.splitlines() if line.strip()]
    layout = [s for s in lines if re.match(r'^0x[0-9a-f]+-0x[0-9a-f]+ :',s)]
    require(layout==(OLD/'logs/layout-stock.txt').read_text().splitlines() and len(layout)==14,
            'partition mismatch')
    packages = [s for s in lines if re.fullmatch(r'[\w.+-]+ - [^ ]+',s)]
    require(len(packages)==21 and 'loft - 1.0.48' in packages, 'package list mismatch')
    required=['Linux version 4.9-ndm-6', 'LAB Loft PID alive', 'GET /api/status HTTP/1.0 200',
              'Cloud::UhpService: "cloud" component registered.',
              'Cloud::UhpService: "ndns" component registered.',
              'dbe8bcb3350b884480f812633f7619718621538b03162c7bca8344e22e05e36a  /opt/bin/loft-ndms']
    if label=='tree':
        required.extend(['migrated client.yaml from generation 4','verified /opt generation 1',
                         'verified /opt generation 2','Machine restart','POST /api/conn HTTP/1.0 200'])
    else:
        require('POST /api' not in text and 'saving /opt generation' not in text
                and 'EXT4 copied' not in text,'unexpected edit or base extraction')
        required.extend(['restored entire /opt generation '+('1' if label=='rollback' else '2'),
                         'metadata links binary rename deletion and package tree checked before start',
                         'LAB-COMPLETE'])
        if label=='rollback':
            required.append('damaged tree slot 1')
    profile = 'B' if label=='rollback' else 'C'
    required.append('Loft confirmed profile '+profile+' disabled')
    for marker in required:
        require(marker in text,'missing '+marker)
    require('ABORT' not in text and 'Kernel panic' not in text,'guest failure')
    selected=[s for s in lines if s in layout or s in packages or
              s.startswith(('LOFT-LAB ', 'LAB Loft ', 'Linux version ', 'usb 1-1:', 'sd 0:0:0:0:',
                            'reboot: Restarting system', 'Machine restart')) or
              'Cloud::UhpService' in s or 'no serial number found' in s or
              'failed to load /lib/modules' in s or '/opt/bin/loft-ndms' in s]
    Path(label+'.txt').write_text('\n'.join(selected)+'\n')
    return dict(profile=profile, packages=packages, partitions=layout, e2fsck_exit=0,
                cloud_components_registered=True, completed_reboot='Machine restart' in text,
                snapshots=text.count('verified /opt generation'), api_status=200)


def archive(result, bad_hash):
    require(digest(Path('clean.img').read_bytes())==result['sha256'], 'changed after restore')
    require(digest(DISK.read_bytes())==bad_hash, 'changed after fallback')
    result.update(kernel=experiment.KERNEL_SHA, root=json.loads(Path('root.json').read_text()),
                  before=digest(Path('pristine.img').read_bytes()), network='-nic none',
                  damaged_copy_sha256=bad_hash, cloud_connection_tested=False)
    for label in ('tree', 'restore', 'rollback'):
        result[label]=check_boot(label)
    require(result['tree']['packages']==result['restore']['packages']==result['rollback']['packages'],
            'package drift')
    logs, inputs=REPORT/'logs',REPORT/'inputs'
    logs.mkdir(parents=True,exist_ok=True)
    inputs.mkdir(exist_ok=True)
    for name in ['prepared.fsck','tree.fsck','restore.fsck','rollback.fsck','unit.log',
                 'tree.txt','restore.txt','rollback.txt','geometry.json',
                 'manifest-1.json','manifest-2.json']:
        shutil.copyfile(name,logs/name)
    with open('clean.img','rb') as src, gzip.open(inputs/'opt.img.gz','wb',compresslevel=3) as out:
        shutil.copyfileobj(src,out)
    with gzip.open(inputs/'opt.img.gz','rb') as stream:
        require(digest(stream.read())==result['sha256'],'archive damaged')
    with gzip.open(inputs/'diagnostic-root.gz','wb',compresslevel=2) as dst:
        dst.write(Path('guest.squashfs').read_bytes())
    (REPORT/'full-tree.json').write_text(json.dumps(result,indent=2)+'\n')


def run():
    disk.prepare()
    experiment.build('kn1213_lab,kn1213_tree', disk.linker_flag(), skip_classifier=True)
    experiment.boot('tree',digest(Path('pristine.img').read_bytes()))
    result=disk.inspect_disk()
    experiment.boot('restore',result['sha256'])
    require(digest(DISK.read_bytes())==result['sha256'],'restore modified image')
    DISK.rename('clean.img')
    shutil.copyfile('clean.img',DISK)
    bad_hash=disk.corrupt()
    experiment.boot('rollback',bad_hash)
    archive(result,bad_hash)


if __name__ == '__main__':
    os.umask(0o077)
    cwd=Path.cwd()
    with tempfile.TemporaryDirectory(prefix='loft-tree-') as tmp:
        os.chdir(tmp)
        try:
            run()
        finally:
            os.chdir(cwd)
