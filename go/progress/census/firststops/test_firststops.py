"""firststops.py says what the scoped tail stopped, and fails a census whose scoped tail panicked (#s21g570).

Each case writes a small census stream, runs firststops.py on it as a process, and reads its lines and its exit.
"""
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

HERE = Path(__file__).resolve().parent


class ScopedTailTests(unittest.TestCase):
    def table(self, *findings, units=1000):
        """The exit and lines for a census of units, whose first units end in findings of (phase, kind)."""
        with tempfile.TemporaryDirectory() as scratch:
            file = f'{scratch}/src/compiler/a.ts'
            where = [f'{file}:{line}:1' for line in range(1, units + 1)]
            row = {'file': file,
                   'units': [{'where': at, 'name': f'f{index}', 'kind': 'KindFunctionDeclaration'} for index, at in enumerate(where)],
                   'findings': [{'unit': at, 'where': at, 'phase': phase, 'kind': kind, 'pass': 'finishAccessors', 'reason': 'some words'}
                                for at, (phase, kind) in zip(where, findings)]}
            Path(scratch, 'entry.jsonl').write_text(json.dumps({'status': 'measurement'}) + '\n' + json.dumps(row) + '\n')
            result = subprocess.run([sys.executable, '-E', '-S', '-B', str(HERE / 'firststops.py'), f'{scratch}/entry', scratch, 'entry'],
                                    capture_output=True, text=True)
        self.assertEqual(result.stderr, '')
        return result.returncode, result.stdout.splitlines()

    def test_a_scoped_stop_is_said_beside_the_first_stops(self):
        code, lines = self.table(('lowering', 'NotYet'), ('tail', 'Refused'))
        self.assertEqual(code, 0)
        self.assertEqual([line for line in lines if line.startswith('FS')],
                         ['FS\tentry\tsrc/compiler/a.ts\tf0\tKindFunctionDeclaration\t1\tNotYet\tsrc/compiler/a.ts:1:1\tsome words'])
        self.assertEqual(lines[-2:], [
            'TAIL\tentry\tsrc/compiler/a.ts\tf1\tKindFunctionDeclaration\tfinishAccessors\tRefused\tsrc/compiler/a.ts:2:1\tsome words',
            'TAILS\tentry\tfinishAccessors\t1'])

    def test_a_scoped_panic_fails_the_table(self):
        code, lines = self.table(('tail', 'panic'), ('tail', 'panic'))
        self.assertEqual(lines[-1], 'FAIL firststops: scoped pass finishAccessors panicked on 2 units in entry, so none after it was measured there')
        self.assertEqual(code, 1)

    def test_a_short_census_still_fails(self):
        code, lines = self.table(units=999)
        self.assertEqual((code, lines[-1]), (1, 'FAIL firststops: 999 units read in entry, under 1,000'))


if __name__ == '__main__':
    unittest.main()
