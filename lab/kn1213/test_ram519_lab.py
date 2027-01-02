"""Offline regression checks for the separation between NDM and the RAM control."""
import json
import unittest

import ram519_lab as lab
from ram_lab import analyse, evidence


def transcript():
    lines = []
    for i, disk in enumerate(('', 'temp:/', 'temp:', 'temp:/LoftLab/')):
        label = 'trial'+str(i) if i else 'before'
        if disk:
            reply = {'parse': {'status': [{'ident': 'Opkg::Manager', 'status': 'error',
                                          'code': '92012623'}]}}
            lines.append('LOFT-LAB probe opkg disk '+disk+' HTTP 200 => '+json.dumps(reply))
        lines.append('LOFT-LAB probe rc '+label+' HTTP 200 => {"show":{"rc":{"opkg":{}}}}')
        lines.append('LOFT-LAB '+label+' empty OPKG, /opt absent')
    lines.append('LOFT-LAB end of OPKG probe, starting independent diagnostic control')
    lines.append('LOFT-LAB control mount tmpfs /opt tmpfs rw,nosuid,nodev 0 0')
    return '\n'.join(lines)


class RAM519Test(unittest.TestCase):
    def test_uart_interleaved_kernel_and_ndm_logs(self):
        raw = ('(config)> \x1b[Ko[I] Jan  1 00:01:02 ndm: notice\r\n\x1b[K'
               'hub 1-0: USB hub found\r\np\x1b[Kkg disk temp:/\x1b[K\r\n'
               'Opkg::Manager error[92012623]: unsuitable disk type.\r\n'
               '(config)> \x1b[Kshow rc opkg\x1b[K\r\n(config)> \x1b[K')
        result = analyse(lab.uart(raw))
        self.assertEqual({'temp:/': 'unsuitable_disk_type'}, result['disk_responses'])
        self.assertTrue(result['final_opkg_empty'])

    def test_http_success_with_disk_error(self):
        result, control = lab.rci_probes(transcript())
        self.assertEqual(92012623, result['disk_error_codes']['temp:/'])
        self.assertFalse(result['opt_mount_seen'])
        self.assertIn('tmpfs /opt', control)

    def test_ambiguous_evidence_stops_the_run(self):
        for old, new in [('HTTP 200', 'HTTP 403'), ('"error"', '"message"'),
                         ('"opkg":{}', '"opkg":{"disk":"temp:"}'),
                         ('trial1 empty', 'trial1 missing'), ('92012623', '123'),
                         ('end of OPKG', 'missing boundary')]:
            with self.subTest(old=old), self.assertRaises(ValueError):
                lab.rci_probes(transcript().replace(old, new, 1))
        with self.assertRaises(ValueError):
            lab.rci_probes('LOFT-LAB Rebuilding /opt in tmpfs\n'+transcript())

    def test_519_console(self):
        data = ('(config)> more temp:/LoftLab/kernel.txt\nLinux version 4.9-ndm-5\n'
                '(config)> opkg disk LOFTLAB:\nOpkg::Manager: Disk is set to: LOFTLAB:\n'
                '(config)> show rc opkg\n(config)> ')
        self.assertTrue(analyse(data, '4.9-ndm-5')['kernel_text_read_back'])
        self.assertFalse(analyse(data)['kernel_text_read_back'])
        self.assertEqual('setting_accepted', analyse(data)['disk_responses']['LOFTLAB:'])
        self.assertIn('opkg disk LOFTLAB:', evidence(data, ('opkg disk LOFTLAB:',)))


if __name__ == '__main__':
    unittest.main()
