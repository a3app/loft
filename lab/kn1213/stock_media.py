"""Prepare and measure a disposable copy of the KN-1213 test USB disk."""
import re
from pathlib import Path

from config_lab import DISK, debug, digest, previous, require, check_fs

ENTRIES = {
    'init': '/etc/initrc',
    'usb': '/etc/ndm/usb.d/01-loft.sh',
    'fs': '/etc/ndm/fs.d/01-loft.sh',
    'schedule': '/etc/ndm/schedule.d/01-loft.sh',
}


def prepare():
    require(digest(DISK.read_bytes()) == previous('full-tree')['sha256'], 'expected lab disk')
    require(b'Block size:               1024' in debug('stats'), 'wrong block size')
    locations = {}
    for name, path in ENTRIES.items():
        marker = Path(name + '.sh')
        marker.write_text('#!/opt/bin/sh\nprintf "%s\\n" "LOFT-LAB EVENT ' + name + '" > /dev/console\n')
        debug(f'write {marker} {path}', True)
        for key, value in [('mode','0100755'), ('uid','0'), ('gid','0')]:
            debug(f'set_inode_field {path} {key} {value}', True)
        require(debug('cat '+path) == marker.read_bytes(), 'wrong marker')
        blocks = debug('blocks '+path).split()
        require(len(blocks) == 1, 'expected a single block')
        locations[name] = int(blocks[0])*2  # 1 KiB EXT4 block, 512-byte sectors
    check_fs('prepared')
    return locations


def reads(trace, locations, counters=()):
    commands = [(int(a), int(b)) for a,b in re.findall(
        r'scsi_disk_dma_command_READ Read \(sector (\d+), count (\d+)\)', trace)]
    require(len(commands) == trace.count('scsi_disk_dma_command_READ')
            and all(n and a+n <= 524288 for a,n in commands), 'invalid trace')
    if not commands:
        # A USB inquiry and READ CAPACITY don't imply any block reads. An empty
        # trace alone is inconclusive. Require independent kernel counters.
        require(len(counters) >= 2 and all(len(row) >= 11 and not any(row)
                                         for row in counters), 'unconfirmed empty trace')
    return dict(reads=commands, marker_sectors=locations,
                marker_data_read={k: any(a < sector+2 and a+n > sector for a,n in commands)
                                  for k,sector in locations.items()})
