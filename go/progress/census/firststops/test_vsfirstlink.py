"""vsfirstlink.py puts every census first-stop site and every firm trap in its one kind, and reads only whole logs.

Each case builds a first-stop log and a first-link log in their runners' shapes, run.sh's FS table with its printed
sha256 and firstlink/run.sh's firstlink.json between its section lines, runs vsfirstlink.py on them as a process, and
reads its count lines. Mutants, each applied to a copy of the tool by MutantTests, which runs the named case on the
copy and asserts it fails:
  count suspect and echo traps as firm (firm reads Echo alone): test_suspect_only_never_agrees goes red;
  skip the src/ normalization (siteOf returns the census site as written): test_agree_is_a_firm_trap_at_the_site goes red;
  compare file and line only, dropping the column (siteOf cuts the last :column): test_census_only_keeps_the_column
  goes red.
"""

from hashlib import sha256
import json
import re
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent
COMMIT = 'bf7f2872c3d5a810fb76d936db2e15f39cff04cd'
# The first link's Unit starts with an opaque module prefix, spaces and slashes in it, as the door writes it.
MODULE = 'imported:///["\\"import:false:* as ts\\"/0" "\\"export:false\\"/0" "\\"export:false\\"/12"]/'
CAST = "a cast the runtime can't check"

# The census's entry pass: (file, name, kind, ordinal, finding kind, where, reason).
STOPS = [
    ('src/compiler/x.ts', 'agreeing', 'KindFunctionDeclaration', '1', 'Refused', 'src/compiler/x.ts:1:1', CAST),
    ('src/compiler/x.ts', 'censusOnly', 'KindFunctionDeclaration', '1', 'NotYet', 'src/compiler/x.ts:10:5',
     'a case whose type differs from the switch\'s'),
    ('src/compiler/x.ts', 'suspected', 'KindFunctionDeclaration', '1', 'NotYet', 'src/compiler/x.ts:20:1',
     'writing a possibly absent optional own field'),
    ('src/compiler/y.ts', 'alone', 'KindFunctionDeclaration', '1', 'Refused', 'src/compiler/y.ts:3:3', CAST),
    ('src/compiler/z.ts', 'outer', 'KindFunctionDeclaration', '1', 'Refused', 'src/compiler/z.ts:1:1', CAST),
    ('src/compiler/utilities.ts', 'twin', 'KindFunctionDeclaration', '1', 'NotYet', 'src/compiler/utilities.ts:2:2',
     'an array of any'),
]


def trap(site, unit, phase='Body', suspect=False, echo=False, reason='a union or optional field read in a program with record storage'):
    return {'Kind': 'NotYet', 'Reason': reason, 'Fix': '', 'Site': site, 'Unit': MODULE + unit if unit else '',
            'Phase': phase, 'Suspect': suspect, 'Echo': echo}


TRAPS = [
    trap('compiler/x.ts:1:1', 'x.ts agreeing'),
    # The same line as censusOnly's stop at another column: no agreement, and a firm trap in the same unit.
    trap('compiler/x.ts:10:9', 'x.ts censusOnly'),
    # In censusOnly's unit at a site in another file, so its unit is matched on the Unit's base name.
    trap('compiler/core.ts:5:1', 'x.ts censusOnly', 'Signature'),
    trap('compiler/x.ts:20:1', 'x.ts suspected', suspect=True),
    trap('compiler/x.ts:20:1', 'x.ts suspected', 'Statement', suspect=True, echo=True),
    # Its Unit's last dotted name is inner, not the census's outer.
    trap('compiler/z.ts:5:5', 'z.ts outer.anonymous_1.inner', 'Statement'),
    # utilities.ts by base name, but the Site puts it in factory/utilities.ts, not the census's compiler/utilities.ts.
    trap('compiler/factory/utilities.ts:9:9', 'utilities.ts twin'),
    trap('compiler/x.ts:30:1', 'x.ts agreeing', 'findCycles'),
    trap('compiler/x.ts:31:1', 'x.ts agreeing', 'checkSlotWrites', suspect=True),
    trap('compiler/w.ts:7:7', 'w.ts refused', 'Refusal'),
    trap('compiler/w.ts:8:8', '', 'Refusal', suspect=True),
]


def censusLog(stops=STOPS, verdict='VERDICT PASS', units=True, tamper=False):
    def table(name):
        rows = ''.join('\t'.join(('FS', name) + stop) + '\n' for stop in stops)
        return rows + (f'UNITS\t{name}\t4596\n' if units else '')
    entry, directory = table('entry'), table('directory')
    printed = entry.replace(CAST, 'a cast') if tamper else entry
    return (f'PHASE setup 59\nCENSUS-SHA {COMMIT}\nPHASE checkout 61\nPEAK entry 8.21 GiB\nPEAK directory 8.16 GiB\n'
            f'PHASE table 2456\nAGREE the entry and directory passes stop the same units at the same sites\n'
            f'{printed}{directory}'
            f'{sha256(b"directory").hexdigest()}  ./directory.jsonl\n{sha256(b"entry").hexdigest()}  ./entry.jsonl\n'
            f'{sha256(directory.encode()).hexdigest()}  ./directory.firststops.tsv\n'
            f'{sha256(entry.encode()).hexdigest()}  ./entry.firststops.tsv\n'
            f'CPU (user and system, this shell then its children):\n0m0.003s 0m0.012s\nPHASE done 2456\n{verdict}\n')


def firstLinkLog(traps=TRAPS, verdict='VERDICT PASS', commit=COMMIT, cut=False):
    digest = sha256(json.dumps(traps).encode()).hexdigest()
    report = {'findings': 'leads only; reproduce without FirstLinkTraps before filing', 'traps': traps,
              'total': len(traps), 'suspect': sum(t['Suspect'] for t in traps), 'echo': sum(t['Echo'] for t in traps),
              'rewrites_skipped': [], 'sha256': digest, 'unknown_top_level_keys': []}
    body = json.dumps(report, indent=2)
    if cut:
        body = body[:len(body) // 2]
    failed = 'FAIL door exit 2, no completed report read\n' if verdict == 'VERDICT FAIL' else ''
    return (f'WORK /run/loom-scratch/firstlink.HTpu5X\nPHASE setup wall 5.307 s peak 432332 KiB exit 0\n'
            f'ADAMIC-SHA {commit}\nPHASE door wall 1660.516 s peak 8661048 KiB exit 0\nREPORT-SHA256 {digest}\n'
            f'== firstlink.md\n# First link over tsc\nDoor report SHA256 `{digest}`.\n'
            f'== firstlink.json\n{body}\n== traps.md\n# First-link traps\n{failed}{verdict}\n')


class VsFirstLinkTests(unittest.TestCase):
    tool = HERE / 'vsfirstlink.py'

    def run_tool(self, census=None, firstLink=None, *flags):
        with tempfile.TemporaryDirectory() as scratch:
            censusPath, firstLinkPath = Path(scratch) / 'fs.log', Path(scratch) / 'fl.log'
            censusPath.write_text(censusLog() if census is None else census)
            firstLinkPath.write_text(firstLinkLog() if firstLink is None else firstLink)
            return subprocess.run([sys.executable, '-I', '-B', str(self.tool), *flags, str(censusPath), str(firstLinkPath)],
                                  capture_output=True, text=True)

    def counts(self, *flags, **logs):
        result = self.run_tool(logs.get('census'), logs.get('firstLink'), *flags)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.output = result.stdout
        counts = {}
        for line in result.stdout.split('\n\n', 1)[0].splitlines():
            label, _, rest = line.partition(': ')
            counts[label] = [int(number) for number in re.findall(r'\b(\d+)\b', rest)]
        return counts

    def refused(self, census=None, firstLink=None, *flags):
        result = self.run_tool(census, firstLink, *flags)
        self.assertNotEqual(result.returncode, 0, result.stdout)
        return result.stderr

    def test_agree_is_a_firm_trap_at_the_site(self):
        self.assertEqual(self.counts()['agree'], [1, 1])

    def test_census_only_keeps_the_column(self):
        counts = self.counts()
        # Sites x.ts:10:5, y.ts:3:3, z.ts:1:1 and utilities.ts:2:2, one unit each, and only censusOnly has a firm trap
        # in its own unit: z.ts's trap is in inner, and utilities.ts's sits in factory/utilities.ts.
        self.assertEqual(counts['(a) census-only'], [4, 4, 1])
        self.assertIn('compiler/x.ts:10:5 src/compiler/x.ts censusOnly: a case whose type differs from the switch\'s; '
                      'same unit in the first link: firm Body at compiler/x.ts:10:9, firm Signature at compiler/core.ts:5:1',
                      self.output)
        self.assertIn('compiler/y.ts:3:3 src/compiler/y.ts alone: a cast the runtime can\'t check; same unit in the first '
                      'link: no firm trap', self.output)

    def test_suspect_only_never_agrees(self):
        counts = self.counts()
        self.assertEqual(counts['suspect-only'], [1, 1])
        self.assertEqual(counts['agree'], [1, 1])

    def test_first_link_only_splits_by_unit(self):
        counts = self.counts()
        self.assertEqual(counts['(b) first-link-only'], [4, 2, 2])
        behind = self.output.split('(b) first-link-only, behind-a-census-stop: ')[1].split('\n\n')[0]
        clear = self.output.split('(b) first-link-only, census-reads-clear-or-unmatched: ')[1].split('\n\n')[0]
        self.assertIn('compiler/core.ts:5:1 Signature', behind)
        self.assertIn('the census stops src/compiler/x.ts censusOnly at compiler/x.ts:10:5', behind)
        self.assertIn('compiler/z.ts:5:5 Statement', clear)
        self.assertIn('compiler/factory/utilities.ts:9:9 Body', clear)

    def test_whole_program_passes_are_apart(self):
        counts = self.counts()
        self.assertEqual(counts['whole-program passes'], [1, 1])
        self.assertIn('whole-program passes: 1 firm traps, findCycles 1', self.output)

    def test_refusals_at_no_census_site_are_counted(self):
        self.assertEqual(self.counts()['refusal'], [1])

    def test_a_census_log_without_verdict_pass_is_refused(self):
        self.assertIn('not one VERDICT PASS', self.refused(census=censusLog(verdict='VERDICT FAIL at 2456 s')))

    def test_a_census_log_without_an_entry_units_line_is_refused(self):
        self.assertIn('0 UNITS lines for the entry pass', self.refused(census=censusLog(units=False)))

    def test_a_census_table_off_its_sha256_is_refused(self):
        self.assertIn('does not hash to its printed sha256', self.refused(census=censusLog(tamper=True)))

    def test_a_first_link_json_that_does_not_parse_is_refused(self):
        self.assertIn('firstlink.json does not parse', self.refused(firstLink=firstLinkLog(cut=True)))

    def test_a_failed_door_is_refused_without_the_flag(self):
        failed = firstLinkLog(verdict='VERDICT FAIL')
        self.assertIn('--allow-failed-door', self.refused(None, failed))
        counts = self.counts('--allow-failed-door', firstLink=failed)
        self.assertTrue(self.output.startswith('WARNING '), self.output)
        self.assertEqual(counts['agree'], [1, 1])

    def test_two_commits_are_refused_without_the_flag(self):
        other = firstLinkLog(commit='b7fc8584904f6faa0d568145618506c50ac7cca5')
        self.assertIn('--allow-other-commits', self.refused(None, other))
        self.counts('--allow-other-commits', firstLink=other)
        self.assertTrue(self.output.startswith('WARNING the census is at adamic '), self.output)


class MutantTests(unittest.TestCase):
    def assertRed(self, before, after, case):
        source = VsFirstLinkTests.tool.read_text()
        self.assertEqual(source.count(before), 1, f'the mutant\'s line {before!r} is not in the tool once')
        with tempfile.TemporaryDirectory() as scratch:
            mutant = Path(scratch) / 'vsfirstlink.py'
            mutant.write_text(source.replace(before, after))
            mutated = type('Mutated', (VsFirstLinkTests,), {'tool': mutant})(case)
            result = unittest.TestResult()
            mutated.run(result)
        self.assertEqual(result.testsRun, 1)
        self.assertEqual(result.errors, [], f'{case} errored on the mutant instead of failing')
        self.assertEqual(len(result.failures), 1, f'{case} stayed green on the mutant')

    def test_suspect_counted_as_firm_is_red(self):
        self.assertRed("return not trap['Suspect'] and not trap['Echo']", "return not trap['Echo']",
                       'test_suspect_only_never_agrees')

    def test_skipping_the_src_normalization_is_red(self):
        self.assertRed("return where.removeprefix('src/')", 'return where', 'test_agree_is_a_firm_trap_at_the_site')

    def test_dropping_the_column_is_red(self):
        self.assertRed("return where.removeprefix('src/')", "return where.removeprefix('src/').rsplit(':', 1)[0]",
                       'test_census_only_keeps_the_column')


if __name__ == '__main__':
    unittest.main()
