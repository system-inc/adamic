"""Check the entry's imported reach, checker boundary, and independent accounting."""
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

from entry_overlay import prepare
from report import entry_summary, ENTRY_MEASUREMENT


def write_entry(tree, run, diagnostics=(), sources=None, findings=None):
    run.mkdir(parents=True, exist_ok=True)
    entry = (tree / 'src/tsc/tsc.ts').resolve()
    row = {'roots': [str(entry)], 'kind': 'checker' if diagnostics else 'accepted',
           'diagnostics': list(diagnostics)}
    (run / 'census.jsonl').write_text((json.dumps(row) + '\n') * 2)
    header = {'roots': [str(entry)], 'status': 'blocked' if diagnostics else 'measurement',
              'diagnostics': list(diagnostics), 'checker_rejected': bool(diagnostics)}
    records = [header]
    if not diagnostics:
        sources = sources or [entry]
        header.update(measurement=ENTRY_MEASUREMENT, sources=[str(p) for p in sources])
        records += [{'file': str(p), 'measurement': ENTRY_MEASUREMENT,
                     'findings': findings or []} for p in sources]
    (run / 'latent.jsonl').write_text(''.join(json.dumps(row) + '\n' for row in records))


class EntryReportTests(unittest.TestCase):
    def setUp(self):
        self.scratch = tempfile.TemporaryDirectory()
        self.addCleanup(self.scratch.cleanup)
        self.tree = Path(self.scratch.name) / 'tree'
        self.run = Path(self.scratch.name) / 'run'
        self.entry = self.tree / 'src/tsc/tsc.ts'
        self.entry.parent.mkdir(parents=True)
        self.entry.write_text('export {};\n')
        self.dependency = self.tree / 'src/executeCommandLine.a'
        self.dependency.write_text('export {};\n')

    def test_imported_and_global_diagnostics_block_lowering(self):
        diagnostics = [f'{self.dependency}:3:7: error TS2322: imported mismatch',
                       'error TS2318: missing global']
        write_entry(self.tree, self.run, diagnostics=diagnostics)
        result = entry_summary(self.tree, self.run)
        self.assertFalse(result['checker_whole_program'])
        self.assertEqual(result['whole_program_diagnostics'], 2)
        self.assertEqual(result['diagnostics'], diagnostics)
        self.assertFalse(result['lowering_attempted'])
        self.assertIsNone(result['lowering_census'])

    def test_clean_reach_ranks_unique_sites_with_owners(self):
        finding = {'kind': 'NotYet', 'where': f'{self.dependency}:2:1',
                   'reason': '||=', 'text': 'not yet', 'measurement': ENTRY_MEASUREMENT}
        write_entry(self.tree, self.run, sources=[self.entry, self.dependency], findings=[finding, finding])
        result = entry_summary(self.tree, self.run)
        self.assertTrue(result['checker_whole_program'])
        self.assertEqual(result['whole_program_diagnostics'], 0)
        self.assertEqual(result['lowering_census']['source_files'], 2)
        self.assertEqual(result['lowering_census']['totals']['NotYet'], 1)
        self.assertEqual(result['lowering_census']['top_reasons'][0]['owner'], 'OWNER BLANK')

    def test_wrong_root_is_rejected(self):
        write_entry(self.tree, self.run)
        path = self.run / 'census.jsonl'
        rows = [json.loads(line) for line in path.read_text().splitlines()]
        for row in rows:
            row['roots'] = [str(self.dependency)]
        path.write_text(''.join(json.dumps(row) + '\n' for row in rows))
        with self.assertRaisesRegex(ValueError, 'roots or coverage'):
            entry_summary(self.tree, self.run)

    def test_missing_reachable_file_record_is_rejected(self):
        write_entry(self.tree, self.run, sources=[self.entry, self.dependency])
        path = self.run / 'latent.jsonl'
        path.write_text('\n'.join(path.read_text().splitlines()[:-1]) + '\n')
        with self.assertRaisesRegex(ValueError, 'coverage incomplete'):
            entry_summary(self.tree, self.run)

    def test_blocked_stream_cannot_claim_lowering(self):
        write_entry(self.tree, self.run, diagnostics=['error TS2318: missing global'])
        with (self.run / 'latent.jsonl').open('a') as output:
            output.write(json.dumps({'file': str(self.entry), 'findings': []}) + '\n')
        with self.assertRaisesRegex(ValueError, 'ran despite checker diagnostics'):
            entry_summary(self.tree, self.run)

    def test_missing_entry_is_rejected(self):
        write_entry(self.tree, self.run)
        self.entry.unlink()
        with self.assertRaisesRegex(ValueError, 'tsc entry missing'):
            entry_summary(self.tree, self.run)

    def test_checker_and_lowering_diagnostics_must_agree(self):
        write_entry(self.tree, self.run, diagnostics=['error TS2318: missing global'])
        path = self.run / 'latent.jsonl'
        header = json.loads(path.read_text())
        header['diagnostics'] = []
        path.write_text(json.dumps(header) + '\n')
        with self.assertRaisesRegex(ValueError, 'diagnostics disagree'):
            entry_summary(self.tree, self.run)

    def test_clean_reach_cannot_carry_rejected_program_label(self):
        write_entry(self.tree, self.run)
        path = self.run / 'latent.jsonl'
        path.write_text(path.read_text().replace(ENTRY_MEASUREMENT, 'measured on a checker-rejected program'))
        with self.assertRaisesRegex(ValueError, 'invalid latent measurement header'):
            entry_summary(self.tree, self.run)

    def test_overlay_missing_hook_fails_loudly(self):
        source = self.run / 'source'
        source.mkdir(parents=True)
        (source / 'overlay.json').write_text(json.dumps({'Replace': {}}))
        with self.assertRaisesRegex(ValueError, 'compiler/load/latent_hook.go, found 0'):
            prepare(source, self.run / 'overlay')

    def test_overlay_keeps_the_entry_first(self):
        # Lowering reads Files()[0] as the entry, and routes every module identity from it. The
        # checker's resolved order puts dependencies first, so the reach must keep the entry at 0.
        source = self.run / 'source'
        source.mkdir(parents=True)
        hook = source / 'latent_hook.go'
        hook.write_text('package load\n')
        driver = source / 'main.go'
        driver.write_text('package main\n')
        (source / 'overlay.json').write_text(json.dumps({'Replace': {
            '/repository/compiler/load/latent_hook.go': str(hook),
            '/repository/measure/typescript/census/latent/tool/main.go': str(driver)}}))
        prepare(source, self.run / 'overlay')
        text = (self.run / 'overlay' / 'entry_load_hook.go').read_text()
        reach = text[text.index('func (p *Program) LatentEntryReach()'):]
        self.assertIn('p.files = []*ast.SourceFile{entry}', reach)
        self.assertIn('source != entry', reach)
        self.assertLess(reach.index('entry := p.files[0]'), reach.index('p.files = []*ast.SourceFile{entry}'))


@unittest.skipUnless(os.environ.get('ENTRY_CENSUS_BINARY') and os.environ.get('CENSUS_BINARY'),
                     'set ENTRY_CENSUS_BINARY and CENSUS_BINARY for the real entry reach probe')
class EntryCensusTests(unittest.TestCase):
    def test_reach_includes_dependency_outside_compiler_and_excludes_unused_file(self):
        with tempfile.TemporaryDirectory() as scratch:
            tree = Path(scratch) / 'tree'
            entry = tree / 'src/tsc/tsc.ts'
            entry.parent.mkdir(parents=True)
            dependency = tree / 'src/executeCommandLine.a'
            dependency.write_text('export function target(): number { var x = 1; return x; }\n')
            unused = tree / 'src/unused.a'
            unused.write_text('export const value: number = "unused error";\n')
            entry.write_text('import { target } from "../executeCommandLine.a"; target();\n')
            observations = []
            for name in ['clean', 'planted']:
                run = Path(scratch) / name
                run.mkdir()
                if name == 'planted':
                    dependency.write_text('export function target(): number { return "wrong"; }\n')
                with (run / 'census.log').open('w') as log:
                    subprocess.run([os.environ['CENSUS_BINARY'], str(entry), str(run / 'census.jsonl')],
                                   check=True, stdout=log, stderr=log)
                with (run / 'latent.log').open('w') as log:
                    subprocess.run([os.environ['ENTRY_CENSUS_BINARY'], str(entry), str(run / 'latent.jsonl')],
                                   check=True, env=dict(os.environ, LATENT_ASSERT_NO_OUTPUT='1'), stdout=log, stderr=log)
                raw = [json.loads(line) for line in (run / 'latent.jsonl').read_text().splitlines()]
                if name == 'clean':
                    self.assertEqual(raw[-1]['status'], 'relation_report')
                    self.assertEqual(raw[-1]['measurement'], ENTRY_MEASUREMENT)
                    self.assertEqual(raw[-1]['relation_overflow']['after_load'], '')
                    self.assertEqual(raw[-1]['relation_overflow']['end'], '')
                observations.append(entry_summary(tree, run))
            clean, planted = observations
            self.assertTrue(clean['checker_whole_program'])
            self.assertEqual(clean['lowering_census']['source_files'], 2)
            # The entry imports its dependency, so the checker resolves the dependency first. With the
            # entry not kept first, lowering finds no route to it and panics (a0ba9dd5's 2,279).
            self.assertEqual(clean['lowering_census']['totals']['panic'], 0)
            self.assertGreater(clean['lowering_census']['totals']['Refused'], 0)
            self.assertFalse(planted['checker_whole_program'])
            self.assertEqual(planted['whole_program_diagnostics'], 1)
            self.assertFalse(planted['lowering_attempted'])
            self.assertIsNone(planted['lowering_census'])


@unittest.skipUnless(os.environ.get('ENTRY_CENSUS_BINARY') and os.environ.get('CENSUS_BINARY'),
                     'set ENTRY_CENSUS_BINARY and CENSUS_BINARY for the entry route probe')
class EntryRouteTests(unittest.TestCase):
    def test_every_module_in_the_reach_has_a_route_from_the_entry(self):
        # Lowering names a module by its import route from Files()[0]. With two independent
        # dependencies and declarations in all three files, a reach that doesn't start at the entry
        # leaves at least one file unrouted, and naming its declarations panics (a0ba9dd5's 2,279).
        with tempfile.TemporaryDirectory() as scratch:
            tree = Path(scratch) / 'tree'
            entry = tree / 'src/tsc/tsc.ts'
            entry.parent.mkdir(parents=True)
            (tree / 'src/first.a').write_text('export function first(): number { return 1; }\n')
            (tree / 'src/second.a').write_text('export function second(): number { return 2; }\n')
            entry.write_text('import { first } from "../first.a";\nimport { second } from "../second.a";\n'
                             'export function both(): number { return first() + second(); }\nboth();\n')
            run = Path(scratch) / 'run'
            run.mkdir()
            with (run / 'census.log').open('w') as log:
                subprocess.run([os.environ['CENSUS_BINARY'], str(entry), str(run / 'census.jsonl')],
                               check=True, stdout=log, stderr=log)
            with (run / 'latent.log').open('w') as log:
                subprocess.run([os.environ['ENTRY_CENSUS_BINARY'], str(entry), str(run / 'latent.jsonl')],
                               check=True, env=dict(os.environ, LATENT_ASSERT_NO_OUTPUT='1'), stdout=log, stderr=log)
            summary = entry_summary(tree, run)
            self.assertTrue(summary['checker_whole_program'])
            self.assertEqual(summary['lowering_census']['source_files'], 3)
            self.assertEqual(summary['lowering_census']['totals']['panic'], 0,
                             summary['lowering_census'].get('panic_sites'))


@unittest.skipUnless(os.environ.get('ENTRY_CENSUS_BINARY') and os.environ.get('CENSUS_BINARY'),
                     'set ENTRY_CENSUS_BINARY and CENSUS_BINARY for full nested entry measurement')
class FullEntryCensusTests(unittest.TestCase):
    def test_rejected_entry_measures_clean_nested_body_and_catches_first_error_mutant(self):
        with tempfile.TemporaryDirectory() as scratch:
            tree = Path(scratch) / 'tree'
            entry = tree / 'src/tsc/tsc.ts'
            entry.parent.mkdir(parents=True)
            dependency = tree / 'src/executeCommandLine.a'
            dependency.write_text('''export function root(text: string, count: number): void {
 const impossible: number = "wrong";
 function safe(): void { var x = 1; var y = 2; var z = 3; }
}
''')
            entry.write_text('import { root } from "../executeCommandLine.a"; root("x", 1);\n')
            observations = []
            for name, extra in [('full', {}), ('mutant', {'LATENT_MUTANT_FIRST_ERROR_ONLY': '1'})]:
                run = Path(scratch) / name
                run.mkdir()
                with (run / 'census.log').open('w') as log:
                    subprocess.run([os.environ['CENSUS_BINARY'], str(entry), str(run / 'census.jsonl')],
                                   check=True, stdout=log, stderr=log)
                with (run / 'latent.log').open('w') as log:
                    subprocess.run([os.environ['ENTRY_CENSUS_BINARY'], str(entry), str(run / 'latent.jsonl')],
                                   check=True, env=dict(os.environ, LATENT_FULL='1', LATENT_ASSERT_NO_OUTPUT='1', **extra), stdout=log, stderr=log)
                observations.append(entry_summary(tree, run))
            full, mutant = observations
            self.assertFalse(full['checker_whole_program'])
            self.assertEqual(full['whole_program_diagnostics'], 1)
            self.assertFalse(full['lowering_attempted'])
            self.assertTrue(full['measurement_attempted'])
            self.assertEqual(full['lowering_census']['source_files'], 2)
            self.assertEqual(full['lowering_census']['measurement'], 'measured on a checker-rejected entry-root program')
            self.assertEqual(full['lowering_census']['totals']['Refused'], 3)
            self.assertEqual(full['lowering_census']['totals']['panic'], 0)
            with self.assertRaises(AssertionError):
                self.assertEqual(mutant['lowering_census']['totals']['Refused'], 3)


@unittest.skipUnless(os.environ.get('ENTRY_CENSUS_BINARY'), 'set ENTRY_CENSUS_BINARY to the meter entry tool')
class EntryWitnessTests(unittest.TestCase):
    def test_meter_entry_witness_forecast_and_stream_isolation(self):
        with tempfile.TemporaryDirectory() as scratch:
            root = Path(scratch)
            entry = root / 'main.ts'
            dependency = root / 'generic.ts'
            entry.write_text(
                'import { hidden } from "./generic.ts";\n'
                'export function caller(value: number, unsupported: symbol): number {\n'
                '    return hidden<number>(value);\n'
                '}\n'
            )
            dependency.write_text('export function hidden<T>(value: T): T { return value; }\n')
            env = {key: value for key, value in os.environ.items()
                   if not key.startswith('LATENT_') or key == 'LATENT_MUTANT_ENTRY_DROP_WITNESS'}
            env.update(LATENT_ASSERT_NO_OUTPUT='1', LATENT_FULL='1')

            def run(name, *, binary=None, enabled=False, witness_path=None):
                output = root / f'{name}.jsonl'
                options = dict(env)
                if enabled:
                    options['LATENT_WITNESS'] = '1'
                if witness_path is not None:
                    options['LATENT_WITNESS_OUT'] = str(witness_path)
                process = subprocess.run([binary or os.environ['ENTRY_CENSUS_BINARY'], entry, output],
                                         env=options, capture_output=True, text=True, timeout=45)
                return output, process

            custom = root / 'custom.witness.jsonl'
            off, process = run('off', witness_path=custom)
            self.assertEqual(process.returncode, 0, process.stderr)
            self.assertFalse(custom.exists())
            self.assertFalse(off.with_suffix('.jsonl.witness.jsonl').exists())
            baseline = os.environ.get('ENTRY_CENSUS_BASELINE_BINARY')
            if baseline:
                before, process = run('baseline', binary=baseline)
                self.assertEqual(process.returncode, 0, process.stderr)
                self.assertEqual(before.read_bytes(), off.read_bytes())

            on, process = run('on', enabled=True)
            self.assertEqual(process.returncode, 0, process.stderr)
            self.assertEqual(off.read_bytes(), on.read_bytes())
            default = on.with_suffix('.jsonl.witness.jsonl')
            self.assertTrue(default.is_file(), 'entry tool did not publish its witness stream')
            rows = [json.loads(line) for line in off.read_text().splitlines()]
            self.assertFalse(rows[0]['checker_rejected'])
            self.assertEqual(rows[0]['roots'], [str(entry)])
            units = {unit.get('name'): unit for row in rows for unit in row.get('units', [])}
            self.assertEqual(units['hidden']['status'], 'deferred_generic_instantiation')
            self.assertFalse(units['hidden']['instantiated'])
            self.assertTrue(any(finding['unit'] == units['caller']['where'] and
                                finding['reason'].startswith('a value of type symbol')
                                for row in rows for finding in row.get('findings', [])))
            [forecast] = [json.loads(line) for line in default.read_text().splitlines()]
            self.assertEqual(forecast, {
                'file': str(dependency), 'where': units['hidden']['where'], 'name': 'hidden',
                'status': 'forecast', 'call_count': 1, 'skipped_non_concrete': 0,
                'caller': units['caller']['where'], 'call_site': f'{entry}:3:12',
                'type_arguments': ['number'],
            })

            explicit, process = run('explicit', enabled=True, witness_path=custom)
            self.assertEqual(process.returncode, 0, process.stderr)
            self.assertEqual(off.read_bytes(), explicit.read_bytes())
            self.assertEqual(default.read_bytes(), custom.read_bytes())
            self.assertFalse(explicit.with_suffix('.jsonl.witness.jsonl').exists())
            _, process = run('existing', enabled=True, witness_path=custom)
            self.assertNotEqual(process.returncode, 0)
            self.assertIn('file exists', process.stderr)
            self.assertEqual(default.read_bytes(), custom.read_bytes())


if __name__ == '__main__':
    unittest.main()
