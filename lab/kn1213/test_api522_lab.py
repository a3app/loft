"""Regression cases for evidence from the isolated KN-1213 admin session."""
import unittest

from api522_lab import MARKER, classify


def event(name, **kwargs):
    return dict(operation=name, http=200, **kwargs)


class StockPanel(unittest.TestCase):
    def test_initial_ack_and_upload_are_inconclusive(self):
        rows = [event('put marker', continued=True), event('upload marker'),
                event('transfer status', continued=True)]
        self.assertEqual(classify(rows)['transfer'], 'inconclusive')

    def test_final_error_wins_over_http_200(self):
        rows = [event('upload marker'), event('transfer status', status=['error'], code=['3867704']),
                event('ls temp:/LoftLab/'), event('more '+MARKER, status=['error'])]
        self.assertEqual(classify(rows)['transfer'], 'denied')
        rows.append(event('more '+MARKER, marker=True))
        self.assertEqual(classify(rows)['transfer'], 'conflicting')

    def test_require_readback(self):
        rows = [event('upload marker'), event('transfer status', status=['message']),
                event('ls temp:/LoftLab/', filename=True)]
        self.assertEqual(classify(rows)['transfer'], 'inconclusive')
        rows.append(event('more '+MARKER, marker=True))
        self.assertEqual(classify(rows)['transfer'], 'verified')

    def test_command_ack_does_not_demonstrate_output(self):
        op = 'exec /usr/bin/iperf3 --version'
        rows = [event(op, continued=True), event(op, status=['message'])]
        self.assertFalse(classify(rows)['bundled_iperf_version'])
        self.assertTrue(classify([event(op, version=True)])['bundled_iperf_version'])

    def test_up_is_separate_from_creation_and_kernel_state(self):
        row = event('show interface OpkgTun0', id=['OpkgTun0'], type=['OpkgTun'], state=['down'])
        result = classify([row])['interfaces']['OpkgTun0']
        self.assertTrue(result['registered'])
        self.assertFalse(result['up'])
        self.assertFalse(result['in_proc_net_dev'])
