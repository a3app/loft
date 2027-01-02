"""Extend the temporary mt7628-lab board with internal PHY access.

The original emulation uses the MT7620 PIAC interface. The MT7628 uses
PCR0/PCR1. See Linux drivers/net/dsa/mt7628.c for the field layout.
This models the basic MDIO transaction, with no external packet transport.
"""
from pathlib import Path

from media import require


def add_mdio():
    board = Path('mt7628.c')
    source = board.read_text()
    # Move the existing register stub to the integrated radio window of
    # MT7628. There is still no RF, wireless interface or network backend.
    wifi = 'memory_region_add_subregion(sysmem, 0x10180000, wifi);'
    require(source.count(wifi) == 1, 'unexpected radio window')
    source = source.replace(wifi, wifi.replace('0x10180000', '0x10300000'))
    read = '    if (off == GSW_ATC) {'
    write = '    if (off == GSW_PIAC) {'
    require(source.count(read) == source.count(write) == 1, 'unexpected switch model')
    source = source.replace(read, '''    if (off == 0x24) {
        return 4; /* lookup engine idle */
    }
    if (off == 0x28 || off == 0x34) {
        g->reg[off / 4] &= ~(off == 0x28 ? 1u : 2u);
        return val;
    }
    if (off == 0xc4) {
        /* Reading the PHY response acknowledges the completion flags. */
        g->reg[off / 4] &= ~3u;
        return val;
    }
''' + read)
    source = source.replace(write, '''    /* Isolated board, no learned addresses or packet forwarding. */
    if (off == 0x24 && (val & 3)) {
        g->reg[0x28 / 4] = 3; /* ready, end of empty table */
        return;
    }
    if (off == 0x34 && (val & 1)) {
        g->reg[off / 4] = (val & ~1u) | 2;
        return;
    }
    if (off == 0xc0) {
        unsigned port = val & 31;
        unsigned reg = (val >> 8) & 31;
        uint32_t reply = 0;

        if (val & (1u << 14)) {
            reply = ((uint32_t)g->phy[port][reg] << 16) | 2;
        } else if (val & (1u << 13)) {
            g->phy[port][reg] = val >> 16;
            if (reg == 0) {
                g->phy[port][reg] &= ~0x8000u; /* reset completes */
            }
            reply = 1;
        }
        g->reg[0xc4 / 4] = reply;
        g->reg[off / 4] = val;
        return;
    }
''' + write)
    board.write_text(source)
