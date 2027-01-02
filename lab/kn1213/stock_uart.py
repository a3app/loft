"""Give the temporary QEMU board a one-byte receive buffer on ttyS0.

No changes to the vendor kernel, guest image, boot arguments or login policy.
The output-only UART in the base emulator already models THRE on IP2.
"""
from pathlib import Path

from media import require


def add_rx():
    p = Path("mt7628.c")
    s = p.read_text()

    def repl(a, b, n=1):
        nonlocal s
        require(s.count(a) == n, "unexpected board " + a)
        s = s.replace(a, b)

    repl("    bool uart_thre;", """    bool uart_thre;
        bool rx_full;
        uint8_t rx_char;""")
    repl("s->uart_thre ? (1u << UART_INT_BIT) : 0;", """(s->uart_thre || (s->rx_full && (s->uart[1][1] & 1))) ? (1u << UART_INT_BIT) : 0;""",2)
    repl("static int uart_index(hwaddr addr)", """static int uart_can_read(void *opaque)
    {
        Mt7620SyscState *s = opaque;
        return s->rx_full ? 0 : 1;
    }

    static void uart_rx(void *opaque, const uint8_t *buf, int size)
    {
        Mt7620SyscState *s = opaque;
        if (size == 1) {
            s->rx_char = buf[0];
            s->rx_full = true;
            mt7620_irq_update(s);
        }
    }

    static int uart_index(hwaddr addr)""")
    repl("return LSR_THRE | LSR_TEMT;", "return LSR_THRE | LSR_TEMT | (u == 1 && s->rx_full);")
    repl("if (u == 1 && s->uart_thre) {", """if (u == 1 && s->rx_full && (s->uart[1][1] & 1)) {
                    return 4;
                }
                if (u == 1 && s->uart_thre) {""")
    repl("if (off == 0) {\n            return 0;", """if (off == 0) {
                if (u == 1 && s->rx_full) {
                    uint8_t ch = s->rx_char;
                    s->rx_full = false;
                    mt7620_irq_update(s);
                    qemu_chr_fe_accept_input(&s->chr);
                    return ch;
                }
                return 0;""")
    repl("    s->uart_thre = false;", "    s->rx_full = false;\n    s->uart_thre = false;")
    repl("    sysbus_init_mmio(SYS_BUS_DEVICE(s), &s->mmio);", """    sysbus_init_mmio(SYS_BUS_DEVICE(s), &s->mmio);
        if (qemu_chr_fe_backend_connected(&s->chr)) {
            qemu_chr_fe_set_handlers(&s->chr, uart_can_read, uart_rx, NULL, NULL, s, NULL, true);
        }""")
    p.write_text(s)
