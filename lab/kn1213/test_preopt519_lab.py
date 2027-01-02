"""Regression checks for the KN-1213 startup experiment."""
import unittest

import preopt519_lab as lab


class PreOptTest(unittest.TestCase):
    def test_persisted_is_not_applied_at_boot(self):
        state = ('(config)> show rc opkg\n disk: '+lab.VOLUME+'\n path: /opt/etc/initrc\n'
                 '(config)> show rc schedule\n name: LoftLab\n action: start\n action: stop\n')
        self.assertEqual(lab.saved_state(state), dict(applied_before_console=False,
                                                     uuid=True, initrc=True, schedule=True))
        boot = ('Opkg::Manager: disk is set to: '+lab.VOLUME+'\n'
                'Opkg::Manager: configured init script: "/opt/etc/initrc".\n')
        self.assertTrue(lab.saved_state(boot+state)['applied_before_console'])
        self.assertFalse(lab.saved_state(state+boot)['applied_before_console'])

    def test_marker_read_is_not_an_idle_disk(self):
        table = ('/dev/root / squashfs ro 0 0\ntmpfs /tmp tmpfs rw 0 0\n'
                 '   8  0 sda 1 0 128 12 0 0 0 0 0 12 12\n')
        log = (table+'(config)> '+lab.VERSION+'\niperf 3.19\n'
               'Command::Base error[7405600]: no such command: exec.\n'+table)
        trace = 'scsi_disk_dma_command_READ Read (sector 0, count 128)\n'
        self.assertFalse(lab.probe_summary(log, trace, {'init': 150})['opt_mount_seen'])
        for text, io, block in ((log, trace, 127), (log, '', 150), (log+'LOFT-LAB EVENT init', trace, 150),
                                (log+'tmpfs /opt tmpfs rw 0 0', trace, 150), ('iperf 3.19\n'+log, trace, 150)):
            with self.subTest(text=text[-28:], sector=block), self.assertRaises(ValueError):
                lab.probe_summary(text, io, {'init': block})

    def test_manual_requires_evidence_in_order(self):
        log = ('tmpfs /tmp tmpfs rw\n(config)> exec /sbin/labinit\n'
               'Rebuilding /opt in tmpfs\nrestored entire /opt generation 2 entries 710\n'
               'loft - 1.0.48\nLAB Loft PID alive\nGET /api/status HTTP/1.0 200\n'
               'Loft confirmed profile C disabled\nLAB-COMPLETE\ntmpfs /opt tmpfs rw,nodev 0 0\n')
        self.assertEqual(200, lab.manual_result(log)['api_status'])
        for wrong in ('LOFT-LAB init: starting\n'+log, 'tmpfs /opt tmpfs rw\n'+log,
                      log.replace('200', '503'), log.replace('LAB-COMPLETE', 'ABORT')):
            with self.assertRaises(ValueError):
                lab.manual_result(wrong)


if __name__ == '__main__':
    unittest.main()
