"""Boundary checks for virtual USB reads, no QEMU or device required."""
import unittest

from stock_media import reads


class USBReads(unittest.TestCase):
    def event(self, sector, count):
        return f'scsi_disk_dma_command_READ Read (sector {sector}, count {count})\n'

    def test_partial_and_adjacent(self):
        for start, count, seen in [(16, 4, False), (22, 2, False), (19, 2, True),
                                   (20, 1, True), (21, 1, True), (0, 40, True)]:
            with self.subTest(start=start, count=count):
                info = reads(self.event(start, count), {'init': 20})
                self.assertEqual(info['marker_data_read']['init'], seen)

    def test_separate_markers(self):
        trace = self.event(0, 8) + self.event(202, 2)
        self.assertEqual(reads(trace, {'init': 200, 'fs': 202})['marker_data_read'],
                         {'init': False, 'fs': True})

    def test_invalid_or_missing(self):
        for trace in ['', self.event(0, 0), self.event(524287, 2), 'Kernel panic']:
            with self.subTest(trace=trace), self.assertRaises(ValueError):
                reads(trace, {'usb': 100})

    def test_idle_only_with_kernel_confirmation(self):
        zero = [0]*11
        self.assertFalse(reads('', {'init': 10}, [zero, zero])['marker_data_read']['init'])
        for rows in ([zero], [zero, [0]*10], [zero, [1]+zero[1:]]):
            with self.assertRaises(ValueError):
                reads('', {'init': 10}, rows)


if __name__ == '__main__':
    unittest.main()
