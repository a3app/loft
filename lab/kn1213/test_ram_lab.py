"""Console interpretation for the offline KN-1213 RAM test."""
import unittest

from ram_lab import START, analyse, evidence, stock


class RAMTest(unittest.TestCase):
    def test_interleaved_output(self):
        reply = ('(config)> opkg dis[I] Jan  1 00:01:23 ndm: notice\nk temp:/\n'
                 'Opkg::Manager error[92012623]: unsuitable disk type.\n'
                 '(config)> show rc opkg\n(config)> ')
        result = analyse(stock.cli_text(reply))
        self.assertEqual({'temp:/': 'unsuitable_disk_type'}, result['disk_responses'])
        self.assertTrue(result['final_opkg_empty'])

    def test_path_is_not_a_disk(self):
        result = analyse('(config)> opkg initrc '+START+'\n(config)> show rc opkg\n'
                         '    path: /opt'+START+'\n(config)> ')
        self.assertEqual({START: '/opt'+START}, result['initrc_paths'])
        self.assertFalse(result['final_opkg_empty'])
        self.assertEqual({}, result['disk_responses'])

    def test_incomplete(self):
        result = analyse('(config)> opkg disk temp:/\n(config)> show rc opkg\n')
        self.assertFalse(result['final_opkg_empty'])
        self.assertEqual('unknown', result['disk_responses']['temp:/'])

    def test_file_round_trip_and_redaction(self):
        cli = ('(config)> ls temp:/\n  name: private.txt\n'
               '(config)> more temp:/LoftLab/kernel.txt\nLinux version 4.9-ndm-6\n'
               '(config)> more proc:/meminfo\nMemAvailable:  40960 kB\n'
               '(config)> more proc:/mounts\ntmpfs /tmp tmpfs rw 0 0\n(config)> ')
        result = analyse(cli)
        self.assertTrue(result['kernel_text_read_back'])
        self.assertTrue(result['tmpfs_on_tmp'])
        self.assertEqual(40960, result['memory_kib']['MemAvailable'])
        self.assertNotIn('private.txt', evidence(cli))


if __name__ == '__main__':
    unittest.main()
