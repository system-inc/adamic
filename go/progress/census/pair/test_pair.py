import gzip
import hashlib
import json
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import pair

HERE = Path(__file__).resolve().parent
TS = HERE.parents[3] / 'adamic/language/api/node_modules/typescript'
REASON = 'an object refinement using an open numeric enum as a literal tag'
HEADER = dict(status='measurement', latent_mode='first-error')


class PairTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.witnesses = {}
        for label in ('qeanycw', 'kind-predicates'):
            root = HERE / 'tests' / label
            base, head = (pair.load(root / f'{side}.jsonl.gz') for side in ('base', 'head'))
            cls.witnesses[label] = pair.compare(base, head, root / 'tree', TS)

    def test_pass_ledger_is_metadata_not_unit_eligibility_pb47(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root / 'input.ts').write_text('const value = 1;')
            unit = dict(where='input.ts:1:1', kind='KindVariableStatement', status='attempted')
            base = [HEADER, dict(file='input.ts', units=[unit], findings=[])]
            head = [HEADER, dict(file='input.ts', units=[dict(unit, pass_ledger=[
                dict(name='future-step', status='not_run_scoped')])], findings=[])]
            result = pair.compare(base, head, root, TS)
            for view in ('raw_findings', 'distinct_reads'):
                self.assertEqual(result[view]['unit_first_stop_delta'], [])
                self.assertEqual(result[view]['regressions'], [])

    def test_deferred_is_a_unit_first_stop_zb0q0zd(self):
        unit = dict(where='input.ts:1:1', kind='KindVariableStatement', status='attempted')
        result = self.synthetic('const value = 1;', [], [(1, 'written-any relation', 'deferred')], [unit])
        for view in ('raw_findings', 'distinct_reads'):
            changes = result[view]['unit_first_stop_delta']
            self.assertEqual(len(changes), 1)
            self.assertIsNone(changes[0]['base'])
            self.assertEqual(changes[0]['head']['phase'], 'deferred')
            self.assertEqual(result[view]['regressions'][0]['type'], 'previously_finding_free_unit')

    def test_module_deferred_scan_does_not_impersonate_first_unit_zb0q0zd(self):
        unit = dict(where='input.ts:1:1', kind='KindVariableStatement', status='attempted')
        result = self.synthetic('const value = 1;', [], [(1, 'written-any relation', 'deferred_scan')], [unit])
        self.assertEqual(result['raw_findings']['unit_first_stop_delta'], [])

    def test_program_relation_report_is_preserved_without_a_source_location_zb0q0zd(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root / 'input.ts').write_text('const value = 1;')
            unit = dict(where='input.ts:1:1', kind='KindVariableStatement', status='attempted')
            finding = dict(kind='NotYet', where='program', unit='program',
                           phase='relation_overflow_conservative_all_units',
                           reason='checker relation overflow', text='program overflow')
            base = [HEADER, dict(file='input.ts', units=[unit], findings=[])]
            head = base + [dict(status='relation_report', findings=[finding])]
            result = pair.compare(base, head, root, TS)
            for view in ('raw_findings', 'distinct_reads'):
                self.assertEqual(result[view]['unit_first_stop_delta'], [])
                self.assertEqual(result[view]['new_findings'][0]['identity'], ('<program>', '', 0))
                self.assertEqual(result[view]['new_findings'][0]['finding'], finding)

    def test_deferred_caller_metadata_is_not_eligibility_abrq61p(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root / 'input.ts').write_text('function identity<T>(x: T): T { return x; }')
            unit = dict(where='input.ts:1:1', kind='KindFunctionDeclaration',
                        status='deferred_generic_instantiation', instantiated=True,
                        body_start=29, body_end=42)
            witnessed = dict(unit, instantiated_by=[dict(unit='input.ts:1:1',
                              call_site='input.ts:1:1', type_arguments=['number'])])
            rows = lambda value: [HEADER, dict(file='input.ts', units=[value], findings=[])]
            delta = pair.compare(rows(unit), rows(witnessed), root, TS)
            for view in ('raw_findings', 'distinct_reads'):
                self.assertEqual(delta[view]['new_findings'], [])
                self.assertEqual(delta[view]['unit_first_stop_delta'], [])
            with self.assertRaisesRegex(ValueError, 'unit eligibility differs'):
                pair.compare(rows(unit), rows(dict(witnessed, body_end=43)), root, TS)

    def test_caller_metadata_eligibility_mutant_is_red_abrq61p(self):
        source = (HERE / 'pair.py').read_text()
        needle = "('where', 'status', 'instantiated', 'instantiated_by', 'pass_ledger')"
        self.assertEqual(source.count(needle), 1)
        source = source.replace(needle, "('where', 'status', 'instantiated', 'pass_ledger')")
        namespace = {'__file__': str(HERE / 'pair.py'), '__name__': 'pair_mutant'}
        exec(compile(source, namespace['__file__'], 'exec'), namespace)
        positive = unittest.FunctionTestCase(
            self.test_deferred_caller_metadata_is_not_eligibility_abrq61p)
        result = unittest.TestResult()
        with patch.object(pair, 'compare', namespace['compare']):
            positive.run(result)
        self.assertEqual(result.testsRun, 1)
        self.assertEqual(len(result.errors), 1)
        self.assertFalse(result.failures)
        self.assertIn('unit eligibility differs', result.errors[0][1])
        print('pair metadata mutant: unchanged positive test is red\n' + result.errors[0][1])

    def test_qeanycw_distinct_reads_cleared_with_no_new(self):
        d = self.witnesses['qeanycw']['distinct_reads']
        self.assertEqual(len(d['new_sites']), 0)
        self.assertEqual(d['per_reason'][REASON]['lowered'], 70)
        self.assertEqual(sum(d['per_reason'][REASON]['moved_by_reason'].values()), 2)
        self.assertEqual(len(d['new_findings']), 0)
        self.assertEqual(len(d['regressions']), 0)

    def test_kind_predicates_239_lowered_zero_regressions(self):
        witness = self.witnesses['kind-predicates']
        self.assertEqual(witness['raw_findings']['per_reason'][REASON]['lowered'], 239)
        d = witness['distinct_reads']
        self.assertEqual(d['per_reason'][REASON]['lowered'], 181)
        self.assertEqual(len(d['regressions']), 0)

    def test_normalization_off_mutant_turns_qeanycw_zero_new_red_with_54(self):
        root = HERE / 'tests/qeanycw'
        mutant = pair.compare(pair.load(root / 'base.jsonl.gz'), pair.load(root / 'head.jsonl.gz'),
                              root / 'tree', TS, normalize=False)['distinct_reads']
        self.assertEqual(len(mutant['new_sites']), 54)
        # Run the unchanged positive test under the mutant, and require its
        # named zero-new check to fail with the historical 54-site miscount.
        probe = subprocess.run(['python3', '-E', '-S', '-B', '-c', '''
import sys, unittest, pair, test_pair
real_compare = pair.compare
pair.compare = lambda *a, **kw: real_compare(*a, **dict(kw, normalize=False))
suite = unittest.defaultTestLoader.loadTestsFromName(
    'test_pair.PairTests.test_qeanycw_distinct_reads_cleared_with_no_new')
result = unittest.TextTestRunner().run(suite)
sys.exit(not result.wasSuccessful())
'''], cwd=HERE, capture_output=True, text=True)
        self.assertEqual(probe.returncode, 1, probe.stderr)
        self.assertIn('test_qeanycw_distinct_reads_cleared_with_no_new', probe.stderr)
        self.assertIn('54 != 0', probe.stderr)

    def synthetic(self, text, before, after, units=None):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root / 'input.ts').write_text(text)
            def rows(findings):
                fs = [dict(kind='Refused', where=f'input.ts:1:{column}', reason=reason,
                           text=reason, phase=phase, unit='input.ts:1:1')
                      for column, reason, phase in findings]
                return [HEADER, dict(file='input.ts', units=units or [], findings=fs)]
            return pair.compare(rows(before), rows(after), root, TS)

    def test_access_names_chains_elements_utf16_and_separate_reads(self):
        text = '/* 😀 */ a.b["x"].c; other.c;'
        col = lambda token: len(text[:text.index(token)].encode('utf-16-le')) // 2 + 1
        a, b, c, other = (col(token) for token in ('a.b', 'b[', 'c;', 'other'))
        findings = [(a, 'r', 'refusal_scan'), (b, 'r', 'refusal_scan'),
                    (c, 'r', 'refusal_scan'), (other, 'r', 'refusal_scan'),
                    (b, 'different reason', 'refusal_scan')]
        d = self.synthetic(text, findings, findings)
        self.assertEqual(d['raw_findings']['totals']['before'], {'Refused': 5})
        self.assertEqual(d['distinct_reads']['totals']['before'], {'Refused': 3})
        self.assertEqual(d['distinct_reads']['per_reason']['r']['before'], 2)

    def test_element_argument_and_outer_access_are_two_reads(self):
        findings = [(1, 'r', 'refusal_scan'), (3, 'r', 'refusal_scan')]
        d = self.synthetic('a[b.c];', findings, findings)['distinct_reads']
        self.assertEqual(d['per_reason']['r']['before'], 2)
        self.assertEqual(d['per_reason']['r']['after'], 2)

    def test_property_and_element_receiver_chains_still_merge(self):
        for text, columns in [('a.b.c;', (1, 3, 5)), ('a[i].b;', (1, 6))]:
            with self.subTest(text=text):
                findings = [(column, 'r', 'refusal_scan') for column in columns]
                d = self.synthetic(text, findings, findings)['distinct_reads']
                self.assertEqual(d['per_reason']['r']['before'], 1)
                self.assertEqual(d['per_reason']['r']['after'], 1)

    def test_element_argument_name_to_access_move_still_pairs(self):
        for column in (3, 5):
            with self.subTest(column=column):
                d = self.synthetic('a[b.c];', [(column, 'r', 'refusal_scan')],
                                   [(3, 'r', 'refusal_scan')])['distinct_reads']
                self.assertEqual(d['per_reason']['r']['before'], 1)
                self.assertEqual(d['per_reason']['r']['after'], 1)
                for field in ('lowered', 'moved', 'new_findings', 'new_sites', 'regressions'):
                    self.assertEqual(d[field], [])

    def test_new_element_argument_read_is_a_regression(self):
        d = self.synthetic('a[b.c];', [(1, 'r', 'refusal_scan')],
                           [(1, 'r', 'refusal_scan'), (3, 'r', 'refusal_scan')])['distinct_reads']
        self.assertEqual(len(d['new_findings']), 1)
        self.assertEqual(len(d['new_sites']), 1)
        self.assertEqual([r['type'] for r in d['regressions']],
                         ['previously_finding_free_scan_site'])

    def test_old_element_argument_walk_mutant_turns_two_reads_red(self):
        probe = subprocess.run(['python3', '-E', '-S', '-B', '-c', """
import sys, unittest, pair, test_pair
real_run = pair.subprocess.run
def mutant_run(args, **kwargs):
    args = [str(test_pair.HERE / 'normalize-element-argument.mutant.cjs')
            if str(arg).endswith('/normalize.cjs') else arg for arg in args]
    return real_run(args, **kwargs)
pair.subprocess.run = mutant_run
suite = unittest.defaultTestLoader.loadTestsFromName(
    'test_pair.PairTests.test_element_argument_and_outer_access_are_two_reads')
result = unittest.TextTestRunner().run(suite)
sys.exit(not result.wasSuccessful())
"""], cwd=HERE, capture_output=True, text=True)
        self.assertEqual(probe.returncode, 1, probe.stderr)
        self.assertIn('test_element_argument_and_outer_access_are_two_reads', probe.stderr)
        self.assertIn('1 != 2', probe.stderr)

    def test_raw_dedup_across_attempts_and_moves_by_reason(self):
        d = self.synthetic('a.b;', [(1, 'old', 'refusal_scan')] * 2,
                           [(3, 'new', 'refusal_scan')])
        self.assertEqual(d['raw_findings']['totals']['before'], {'Refused': 1})
        self.assertEqual(d['distinct_reads']['per_reason']['old']['moved_by_reason'], {'new': 1})
        self.assertEqual(len(d['distinct_reads']['lowered']), 0)
        self.assertEqual(len(d['distinct_reads']['new_sites']), 0)

    def test_only_lowering_phase_changes_unit_first_stop(self):
        unit = dict(where='input.ts:1:1', kind='function', status='attempted')
        d = self.synthetic('a.b; c.d;', [(1, 'scan', 'refusal_scan'), (6, 'old', 'lowering')],
                           [(1, 'changed scan', 'refusal_scan'), (8, 'new', 'lowering')], [unit])
        stops = d['distinct_reads']['unit_first_stop_delta']
        self.assertEqual(len(stops), 1)
        self.assertEqual(stops[0]['base']['reason'], 'old')
        self.assertEqual(stops[0]['head']['reason'], 'new')
        self.assertEqual(len(d['distinct_reads']['regressions']), 0)

    def test_prepass_changes_unit_first_stop(self):
        unit = dict(where='input.ts:1:1', kind='function', status='attempted')
        d = self.synthetic('a.b;', [], [(1, 'growing view', 'prepass')], [unit])
        stops = d['distinct_reads']['unit_first_stop_delta']
        self.assertEqual(len(stops), 1)
        self.assertEqual(stops[0]['head']['reason'], 'growing view')

    def test_panic_is_retained_when_read_reason_is_unchanged(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root / 'input.ts').write_text('a.b;')
            before = dict(where='input.ts:1:1', kind='Refused', reason='r', text='r',
                          phase='refusal_scan', unit='input.ts:1:1')
            after = dict(before, where='input.ts:1:3', kind='panic')
            rows = lambda f: [HEADER, dict(file='input.ts', units=[], findings=[f])]
            d = pair.compare(rows(before), rows(after), root, TS)['distinct_reads']
            self.assertEqual(d['totals']['after'], {'panic': 1})
            self.assertEqual(len(d['panics']['after']), 1)
            self.assertEqual([r['type'] for r in d['regressions']], ['new_panic'])

    def test_fixture_stream_hashes_match_provenance(self):
        for name in self.witnesses:
            root = HERE / 'tests' / name
            manifest = json.loads((root / 'provenance.json').read_text())
            for side in ('base', 'head'):
                payload = gzip.decompress((root / f'{side}.jsonl.gz').read_bytes())
                self.assertEqual(hashlib.sha256(payload).hexdigest(),
                                 manifest['streams'][side]['fixture_sha256'])

    def test_call_arguments_are_separate_access_chains(self):
        d = self.synthetic('fn(a.b).c;', [(4, 'r', 'refusal_scan'), (1, 'r', 'refusal_scan')],
                           [(6, 'r', 'refusal_scan'), (9, 'r', 'refusal_scan')])
        self.assertEqual(d['distinct_reads']['per_reason']['r']['before'], 2)
        self.assertEqual(d['distinct_reads']['per_reason']['r']['after'], 2)
        self.assertEqual(len(d['distinct_reads']['new_findings']), 0)

    def test_cli_writes_json_and_side_by_side_report(self):
        root = HERE / 'tests/qeanycw'
        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory)
            subprocess.run(['python3', '-B', str(HERE / 'pair.py'), str(root / 'base.jsonl.gz'),
                            str(root / 'head.jsonl.gz'), str(root / 'tree'), '--typescript', str(TS),
                            '--json', str(output / 'delta.json'), '--report', str(output / 'report.md')],
                           check=True, capture_output=True, text=True)
            self.assertIn('| Raw findings | Distinct reads |', (output / 'report.md').read_text())
            delta = json.loads((output / 'delta.json').read_text())
            self.assertEqual(delta['distinct_reads']['per_reason'][REASON]['lowered'], 70)


if __name__ == '__main__':
    unittest.main()
