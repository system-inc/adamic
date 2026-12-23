"""Exercise compiler selection with real Git refs and small compiled Go drivers."""
import gzip
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest

from report import report_pair


DRIVER = r'''package main
import (
    "encoding/json"
    "fmt"
    "os"
    "path/filepath"
    "strconv"
    "meterprobe/internal/compiler"
)
func main() {
    root, output := os.Args[1], os.Args[2]
    if path := os.Getenv("METER_INVOCATIONS"); path != "" {
        stream, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
        if err != nil { panic(err) }
        fmt.Fprintln(stream, root, "tail="+os.Getenv("LATENT_TAIL"))
        stream.Close()
    }
    if path := os.Getenv("LATENT_TIMES"); path != "" {
        if err := os.WriteFile(path, []byte(""), 0600); err != nil { panic(err) }
    }
    file := filepath.Join(root, "input.a")
    stream, err := os.Create(output)
    if err != nil { panic(err) }
    defer stream.Close()
    encoder := json.NewEncoder(stream)
    fmt.Fprintf(os.Stderr, "compiled with %s\n", compiler.Name)
    if filepath.Base(root) == "tsc.ts" {
        entry := root
        dependency := filepath.Clean(filepath.Join(filepath.Dir(entry), "../executeCommandLine.a"))
        diagnostics := []string{}
        if compiler.Name == "area" { diagnostics = append(diagnostics, dependency+":1:1: error TS2322: entry compiler witness") }
        if LATENT {
            if len(diagnostics) > 0 && os.Getenv("LATENT_FULL")!="1" {
                encoder.Encode(map[string]any{"roots":[]string{entry}, "status":"blocked", "checker_rejected":true, "diagnostics":diagnostics})
            } else {
                label := "measured on a checker-clean entry-root program"
                if len(diagnostics)>0 {label="measured on a checker-rejected entry-root program"}
                encoder.Encode(map[string]any{"roots":[]string{entry}, "status":"measurement", "checker_rejected":len(diagnostics)>0, "latent_mode":map[bool]string{true:"full",false:"first-error"}[os.Getenv("LATENT_FULL")=="1"], "diagnostics":diagnostics, "measurement":label, "sources":[]string{entry,dependency}})
                encoder.Encode(map[string]any{"file":entry, "measurement":label, "findings":[]any{}})
                encoder.Encode(map[string]any{"file":dependency, "measurement":label, "findings":[]any{
                    map[string]any{"measurement":label, "kind":"NotYet", "where":dependency+":1:1", "reason":"compiled with "+compiler.Name, "text":"entry compiler provenance"},
                }})
                // The entry pass's relation trailer, at Lower's measured head unless a test plants another day.
                if os.Getenv("METER_RELATION_TRAILER") != "absent" {
                    sizes := map[string]any{"subtype":0, "strictSubtype":0, "assignable":299624, "comparable":0, "identity":0, "enum":0, "flaggedPairs":0, "ts2859":0}
                    if value := os.Getenv("METER_ASSIGNABLE"); value != "" {
                        assignable, err := strconv.Atoi(value)
                        if err != nil { panic(err) }
                        sizes["assignable"] = assignable
                    }
                    encoder.Encode(map[string]any{"measurement":label, "status":"relation_report", "relation_overflow":map[string]any{"after_load":"", "end":os.Getenv("METER_RELATION_END"), "cache_sizes":sizes}, "findings":[]any{}})
                }
            }
        } else {
            kind := "accepted"
            if len(diagnostics) > 0 { kind = "checker" }
            for index := 0; index < 2; index++ { encoder.Encode(map[string]any{"roots":[]string{entry}, "kind":kind, "diagnostics":diagnostics}) }
        }
        return
    }
    if LATENT {
        encoder.Encode(map[string]any{"measurement":"measured on a checker-rejected program", "status":"measurement", "checker_rejected":true, "latent_mode":map[bool]string{true:"full",false:"first-error"}[os.Getenv("LATENT_FULL")=="1"]})
        findings := []any{
            map[string]any{"measurement":"measured on a checker-rejected program", "kind":"NotYet", "where":file+":1:1", "reason":"compiled with "+compiler.Name, "text":"compiler provenance"},
        }
        // One unit's scoped tail, stopped or panicked at a pass, on a day a test plants one.
        if kind := os.Getenv("METER_TAIL"); kind != "" {
            findings = append(findings, map[string]any{"measurement":"measured on a checker-rejected program", "phase":"tail", "pass":"finishWeakHeapReads", "kind":kind, "unit":file+":1:1", "where":file+":1:1", "reason":"a planted tail", "text":"a planted tail"})
        }
        encoder.Encode(map[string]any{"measurement":"measured on a checker-rejected program", "file":file, "findings":findings})
    } else {
        kind := "accepted"
        diagnostics := []string{}
        if compiler.Name == "area" {
            kind = "checker"
            diagnostics = append(diagnostics, file+":1:1: error TS2322: area compiler witness")
        }
        // Two roots distinguish per-file observations from the aggregate record.
        other := filepath.Join(root, "other.a")
        encoder.Encode(map[string]any{"roots":[]string{file}, "kind":kind, "diagnostics":diagnostics})
        encoder.Encode(map[string]any{"roots":[]string{other}, "kind":kind, "diagnostics":diagnostics})
        encoder.Encode(map[string]any{"roots":[]string{file,other}, "kind":kind, "diagnostics":diagnostics})
    }
}
'''
# Latent coverage must include both source files too.
DRIVER = DRIVER.replace('    } else {\n        kind :=', '''        other := filepath.Join(root, "other.a")
        encoder.Encode(map[string]any{"measurement":"measured on a checker-rejected program", "file":other, "findings":[]any{}})
    } else {
        kind :=''')


@unittest.skipUnless(shutil.which('go'), 'Go is required for real compiler selection probes')
class CompilerSelectionTests(unittest.TestCase):
    def setUp(self):
        self.scratch = tempfile.TemporaryDirectory()
        self.addCleanup(self.scratch.cleanup)
        self.root = Path(self.scratch.name)
        self.repository = self.root / 'repository'
        self.repository.mkdir()
        self.env = dict(os.environ, GIT_CONFIG_NOSYSTEM='1', GIT_CONFIG_GLOBAL=os.devnull,
                        GIT_AUTHOR_NAME='Meter test', GIT_AUTHOR_EMAIL='meter@example.invalid',
                        GIT_COMMITTER_NAME='Meter test', GIT_COMMITTER_EMAIL='meter@example.invalid',
                        GIT_TERMINAL_PROMPT='0', TMPDIR=str(self.root), GOWORK='off')
        self.env.pop('STAGE3_METER_OPEN_TASKS', None)
        self.env.pop('STAGE3_METER_COMPILER', None)
        self.env.pop('STAGE3_METER_RUNS', None)
        self.env.pop('STAGE3_METER_LATENT', None)
        self.env.pop('STAGE3_METER_MAIN_REF', None)
        self.env.pop('STAGE3_METER_AREA_REF', None)
        for name in ('METER_ASSIGNABLE', 'METER_RELATION_END', 'METER_RELATION_TRAILER', 'METER_TAIL'):
            self.env.pop(name, None)
        self.command('git', 'init', '-b', 'main')
        source = Path(__file__).resolve().parent
        for name in ('report.py', 'owners.json', 'box.py', 'node_readiness.py'):
            self.write('go/progress/meter/' + name, (source / name).read_text())
        for name in ('pass_ledger.py', 'pass_ledger.go.txt'):
            self.write('go/progress/census/latent/' + name, (source.parent / 'census/latent' / name).read_text())
        script = Path(os.environ.get('METER_SCRIPT_UNDER_TEST', source / 'twice-daily.sh'))
        self.write('go/progress/meter/twice-daily.sh', script.read_text())
        # twice-daily.sh sources cloud's one reader of cohere's TypeScript path, and per-ref mode reads it from this
        # repository's libraries/cohere/.gitmodules, so the probe carries both: the reader as adamic holds it, and a
        # .gitmodules naming TypeScript at its pinned path, with that path a directory of the tree.
        self.write('go/setup/cohere-typescript-path.sh', (source.parents[2] / 'go/setup/cohere-typescript-path.sh').read_text())
        self.write('libraries/cohere/.gitmodules', '[submodule "TypeScript"]\n\tpath = TypeScript\n\turl = https://github.com/system-inc/TypeScript.git\n')
        self.write('libraries/cohere/TypeScript/README', 'the probe\'s stand-in for cohere\'s TypeScript submodule\n')
        self.write('go.mod', 'module meterprobe\n\ngo 1.21\n')
        self.write('adamic/language/apply.sh', 'set -eu\nmkdir -p "$1/src/compiler" "$1/src/tsc"\nprintf "const x: number = 1;\\n" > "$1/src/compiler/input.a"\nprintf "const y: number = 2;\\n" > "$1/src/compiler/other.a"\nprintf "export {};\\n" > "$1/src/tsc/tsc.ts"\nprintf "export {};\\n" > "$1/src/executeCommandLine.a"\n')
        self.write('go/progress/census/tool/main.go', DRIVER.replace('if LATENT {', 'if false {'))
        self.write('go/progress/census/latent/tool/main.go', DRIVER.replace('if LATENT {', 'if true {'))
        self.write('go/progress/census/latent/make_overlay.py',
                   'import json, pathlib, sys\np=pathlib.Path(sys.argv[2]); p.mkdir(parents=True)\n'
                   '(p/"empty.go").write_text("package main\\n")\n'
                   '(p/"overlay.json").write_text(json.dumps({"Replace":{}, "compiler_root":sys.argv[1]}))\n')
        # A small entry driver provides distinct compiler witnesses in these refs.
        self.write('go/progress/meter/entry_overlay.py',
                   'import json, pathlib, sys\ns=pathlib.Path(sys.argv[1]); p=pathlib.Path(sys.argv[2]); p.mkdir(parents=True)\n'
                   'metadata=json.loads((s/"overlay.json").read_text())\n'
                   '(p/"entry.go").write_text(' + repr(DRIVER.replace('if LATENT {', 'if true {')) + ')\n'
                   '(p/"overlay.json").write_text(json.dumps({"Replace":{str(pathlib.Path(metadata["compiler_root"])/"go/progress/census/latent/tool/main.go"):str(p/"entry.go")}}))\n')
        self.write('internal/compiler/name.go', 'package compiler\nconst Name = "main"\n')
        self.command('git', 'add', '.')
        self.command('git', 'commit', '-m', 'Main compiler witness')
        self.main = self.command('git', 'rev-parse', 'HEAD').strip()
        self.command('git', 'checkout', '-b', 'area/stage3')
        self.write('internal/compiler/name.go', 'package compiler\nconst Name = "area"\n')
        self.command('git', 'commit', '-am', 'Area compiler witness')
        self.area = self.command('git', 'rev-parse', 'HEAD').strip()
        remote = self.root / 'remote.git'
        self.command('git', 'clone', '--bare', str(self.repository), str(remote))
        self.command('git', 'remote', 'add', 'origin', str(remote))
        self.command('git', 'checkout', '-b', 'worker')
        self.write('internal/compiler/name.go', 'package compiler\nconst Name = "checkout"\n')
        self.command('git', 'commit', '-am', 'Checkout compiler witness')
        self.checkout = self.command('git', 'rev-parse', 'HEAD').strip()

    def write(self, name, text):
        path = self.repository / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(text)

    def command(self, *args):
        # All subprocess output is written to a file before reading it.
        with (self.root / 'commands.log').open('w+') as log:
            result = subprocess.run(args, cwd=self.repository, env=self.env,
                                    stdout=log, stderr=log)
            log.seek(0)
            output = log.read()
        self.assertEqual(result.returncode, 0, output)
        return output

    def measure(self, mode=None):
        if mode:
            self.env['STAGE3_METER_COMPILER'] = mode
        invocations = self.root / 'invocations.txt'
        self.env['METER_INVOCATIONS'] = str(invocations)
        self.command('bash', 'go/progress/meter/twice-daily.sh')
        self.assertEqual(len(invocations.read_text().splitlines()), 4, 'main must be measured exactly once')
        run, = (self.repository / 'go/progress/meter/runs').iterdir()
        report = json.loads((run / 'report.json').read_text())
        self.assertEqual(json.loads((run / 'compiler-mode.json').read_text())['measurement_sources'],
                         {'main': 'main', 'area': 'main'})
        self.assertEqual(report['trees']['main']['adapted_tree'], report['trees']['area']['adapted_tree'])
        for relative in ('census.jsonl.gz', 'latent.jsonl.gz', 'latent-times.jsonl.gz',
                         'tsc/census.jsonl.gz', 'tsc/latent.jsonl.gz', 'tsc/latent-times.jsonl.gz'):
            self.assertEqual(gzip.decompress((run / 'main' / relative).read_bytes()),
                             gzip.decompress((run / 'area' / relative).read_bytes()))
        for label in ('main', 'area'):
            tree = report['trees'][label]
            self.assertEqual(tree['tree_commit'], self.main)
        return run, report

    def measure_red(self, code=3):
        """Run a day whose record is whole and whose exit alone is red: 3 for a relation budget that isn't ok."""
        path = self.root / 'meter.log'
        with path.open('w') as log:
            result = subprocess.run(['bash', 'go/progress/meter/twice-daily.sh'], cwd=self.repository,
                                    env=self.env, stdout=log, stderr=log)
        self.assertEqual(result.returncode, code, path.read_text())
        run, = (self.repository / 'go/progress/meter/runs').iterdir()
        for name in ('report.json', 'report.md', 'README.md', 'timing.json'):
            self.assertTrue((run / name).exists(), name + ' missing: the record stopped before the exit')
        self.assertIn('Elapsed:', (run / 'README.md').read_text())
        for label in ('main', 'area'):
            for relative in ('census.jsonl', 'latent.jsonl', 'latent-times.jsonl', 'tsc/census.jsonl', 'tsc/latent.jsonl'):
                self.assertTrue((run / label / (relative + '.gz')).exists(), f'{label}/{relative} not gzipped')
                self.assertFalse((run / label / relative).exists(), f'{label}/{relative} left raw')
        return run, json.loads((run / 'report.json').read_text()), path.read_text()

    def test_daily_forwards_open_task_file_from_callers_directory(self):
        self.write('go/progress/meter/owners.json', json.dumps({'compiled with checkout': '#jobs'}))
        (self.root / 'open tasks.txt').write_text('#jobs\n')
        self.env['STAGE3_METER_OPEN_TASKS'] = 'open tasks.txt'
        with (self.root / 'open-owners.log').open('w') as log:
            result = subprocess.run(['bash', str(self.repository / 'go/progress/meter/twice-daily.sh')],
                                    cwd=self.root, env=self.env, stdout=log, stderr=log)
        self.assertEqual(result.returncode, 0, (self.root / 'open-owners.log').read_text())
        run, = (self.repository / 'go/progress/meter/runs').iterdir()
        result = json.loads((run / 'report.json').read_text())
        for tree in result['trees'].values():
            for summary in (tree['latent_lowering'], tree['tsc_entry']['lowering_census']):
                self.assertEqual(summary['reason_rows'][0]['owner'], '#jobs')
                self.assertEqual(summary['unowned_reasons'], [])

    def test_relation_budget_ok_day_exits_zero(self):
        run, result = self.measure()
        self.assertEqual(result['relation_budget'], {'status': 'ok', 'assignable': 299624, 'threshold': 1000000,
                                                     'overflow_marked': False,
                                                     'why': 'assignable cache 299,624 pairs, within 1,000,000'})
        self.assertIn('Relation budget: ok; assignable 299,624 of 1,000,000 pairs;', (run / 'report.md').read_text())

    def test_relation_budget_red_day_keeps_its_record_and_exits_nonzero(self):
        self.env['METER_ASSIGNABLE'] = '1000001'
        run, result, log = self.measure_red()
        self.assertEqual(result['relation_budget']['status'], 'red')
        self.assertEqual(result['relation_budget']['assignable'], 1000001)
        self.assertIn('relation budget red: assignable 1000001 of 1000000 pairs', log)
        self.assertIn('Relation budget: red; assignable 1,000,001 of 1,000,000 pairs;', (run / 'report.md').read_text())

    def test_relation_budget_unknown_day_without_trailer_exits_nonzero(self):
        self.env['METER_RELATION_TRAILER'] = 'absent'
        run, result, log = self.measure_red()
        self.assertEqual(result['relation_budget']['status'], 'unknown')
        self.assertIsNone(result['relation_budget']['assignable'])
        self.assertIn('relation budget unknown:', log)

    def test_a_panicked_scoped_tail_fails_the_day_s21g570(self):
        self.env['METER_TAIL'] = 'panic'
        run, result, log = self.measure_red(1)
        self.assertEqual(result['trees']['main']['latent_lowering']['scoped_tail_panics'], {'finishWeakHeapReads': 1})
        self.assertIn('scoped tail panicked in the per-file pass: finishWeakHeapReads on 1 units', log)
        self.assertIn('Scoped tail: 0 units stopped; PANICKED on 1 units (finishWeakHeapReads: 1)', (run / 'report.md').read_text())

    def test_a_stopped_scoped_tail_is_counted_and_passes_s21g570(self):
        self.env['METER_TAIL'] = 'NotYet'
        run, result = self.measure()
        self.assertEqual(result['trees']['main']['latent_lowering']['scoped_tail_stops'], {'finishWeakHeapReads': 1})
        self.assertIn('Scoped tail: 1 units stopped (finishWeakHeapReads: 1).', (run / 'report.md').read_text())

    def test_default_uses_checkout_compiler_for_both_trees(self):
        run, result = self.measure()
        self.assertEqual(result['compiler_mode'], 'single')
        for label in ('main', 'area'):
            tree = result['trees'][label]
            self.assertEqual(tree['adamic_commit'], self.checkout)
            self.assertEqual(tree['totals']['checker_own_file'], 2)
            self.assertEqual(tree['latent_lowering']['per_reason'], {'NotYet: compiled with checkout': 1})
            self.assertTrue(tree['tsc_entry']['checker_whole_program'])
            self.assertEqual(tree['tsc_entry']['lowering_census']['per_reason'], {'NotYet: compiled with checkout': 1})
        self.assertTrue((run / 'build.log').exists())
        self.assertIn('Both measured with Adamic ' + self.checkout, (run / 'report.md').read_text())

    def test_daily_runs_both_latent_passes_with_scoped_tail_sx8wdg7(self):
        # The two latent passes take LATENT_TAIL=1 and the two checker censuses don't (#hcxsh1k).
        self.measure()
        tails = sorted(line.rsplit(' ', 1)[1] for line in (self.root / 'invocations.txt').read_text().splitlines())
        self.assertEqual(tails, ['tail=', 'tail=', 'tail=1', 'tail=1'])

    def test_per_ref_builds_and_runs_each_pinned_compiler(self):
        run, result = self.measure('per-ref')
        self.assertEqual(result['compiler_mode'], 'per-ref')
        self.assertEqual(result['adamic_commit'], self.main)
        for label, sha, count in [('main', self.main, 2), ('area', self.main, 2)]:
            tree = result['trees'][label]
            self.assertEqual(tree['adamic_commit'], sha)
            self.assertEqual(tree['totals']['checker_own_file'], count)
            self.assertEqual(tree['latent_lowering']['per_reason'], {'NotYet: compiled with main': 1})
            self.assertIn('compiled with main', (run / label / 'census.log').read_text())
            entry = tree['tsc_entry']
            self.assertEqual(entry['checker_whole_program'], True)
            self.assertEqual(entry['whole_program_diagnostics'], 0)
            if label == 'main':
                self.assertEqual(entry['lowering_census']['source_files'], 2)
            else:
                self.assertEqual(entry['lowering_census']['source_files'], 2)
                self.assertEqual(entry['lowering_census']['measurement'], 'measured on a checker-clean entry-root program')
            self.assertTrue((run / label / 'tsc/census.log').exists())
            self.assertIn('compiled with main', (run / label / 'latent.log').read_text())
            self.assertTrue((run / label / 'build.log').exists())
        self.assertFalse((run / 'build.log').exists())
        text = (run / 'report.md').read_text()
        self.assertEqual(text.splitlines()[:2], ['Whole program: main: 2/2; area: 2/2', 'Own file: main: 2/2; area: 2/2'])
        self.assertIn('tsc entry: main: pass; area: pass', text)
        self.assertIn('tsc entry diagnostics: main: 0; area: 0', text)
        self.assertIn('Main measured with Adamic ' + self.main, text)
        self.assertIn('area measured with Adamic ' + self.main, text)
        # A claimed per-ref compiler must agree with the actual source pin.
        metadata = json.loads((run / 'compiler-mode.json').read_text())
        metadata['commits']['main'] = self.checkout
        (run / 'compiler-mode.json').write_text(json.dumps(metadata))
        with self.assertRaisesRegex(ValueError, 'do not match source pins'):
            report_pair(Path(result['trees']['main']['adapted_tree']),
                        Path(result['trees']['area']['adapted_tree']), run, 'stamp', self.main, self.area, run)

    def test_legacy_latent_mode_and_stale_full_claim(self):
        self.env['STAGE3_METER_LATENT']='first-error'
        run,result=self.measure('per-ref')
        self.assertEqual(result['trees']['main']['latent_lowering']['latent_mode'],'first-error')
        self.assertEqual(result['trees']['area']['tsc_entry']['lowering_census']['latent_mode'], 'first-error')
        for path in run.rglob('*.jsonl.gz'):
            path.with_suffix('').write_bytes(gzip.decompress(path.read_bytes()))
        metadata=json.loads((run/'compiler-mode.json').read_text())
        metadata['latent_mode']='full'
        (run/'compiler-mode.json').write_text(json.dumps(metadata))
        with self.assertRaisesRegex(ValueError,'latent overlay mode does not match requested mode'):
            report_pair(Path(result['trees']['main']['adapted_tree']),
                        Path(result['trees']['area']['adapted_tree']),run,'stamp',self.main,self.main,run)

    def test_invalid_latent_mode_fails_before_creating_a_run(self):
        self.env['STAGE3_METER_LATENT']='typo'
        with (self.root/'invalid-latent.log').open('w') as log:
            result=subprocess.run(['bash','go/progress/meter/twice-daily.sh'],cwd=self.repository,
                                  env=self.env,stdout=log,stderr=log)
        self.assertEqual(result.returncode,2)
        self.assertIn('invalid STAGE3_METER_LATENT',(self.root/'invalid-latent.log').read_text())
        self.assertFalse((self.repository/'go/progress/meter/runs').exists())

    def assert_pin_failure(self, main, area, message):
        self.env.update(STAGE3_METER_MAIN_REF=main, STAGE3_METER_AREA_REF=area)
        path = self.root / 'pin-failure.log'
        with path.open('w') as log:
            result = subprocess.run(['bash', 'go/progress/meter/twice-daily.sh'], cwd=self.repository,
                                    env=self.env, stdout=log, stderr=log)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn(message, path.read_text())
        self.assertNotIn('run:', path.read_text())
        self.assertFalse((self.repository / 'go/progress/meter/runs').exists())

    def test_unreachable_pin_fails_before_output(self):
        self.assert_pin_failure('f' * 40, self.main, 'cannot pin main')

    def test_different_pins_fail_before_output(self):
        self.assert_pin_failure(self.main, self.area, 'different shas')

    def test_explicit_pin_uses_requested_commit(self):
        self.env.update(STAGE3_METER_MAIN_REF=self.main, STAGE3_METER_AREA_REF=self.main)
        self.measure('per-ref')

    def test_missing_local_dependency_transport_retries_recorded_origins(self):
        git = shutil.which('git')
        folder = self.root / 'bin'
        folder.mkdir()
        wrapper = folder / 'git'
        wrapper.write_text('#!/usr/bin/env python3\nimport os,sys\n'
                           'if "submodule" in sys.argv and "update" in sys.argv and any(arg.startswith("url.file://") for arg in sys.argv):\n'
                           ' print("local transport miss witness",file=sys.stderr);sys.exit(1)\n'
                           'if "submodule" in sys.argv and "update" in sys.argv: print("recorded origin retry witness",file=sys.stderr)\n'
                           'os.execv(' + repr(git) + ',[' + repr(git) + ']+sys.argv[1:])\n')
        wrapper.chmod(0o755)
        self.env['PATH'] = str(folder) + os.pathsep + self.env['PATH']
        run, result = self.measure('per-ref')
        for label in ('main', 'area'):
            self.assertIn('local transport miss witness', (run / label / 'submodules.log').read_text())
            self.assertIn('recorded origin retry witness', (run / label / 'submodules.log').read_text())
            self.assertEqual(result['trees'][label]['adamic_commit'], self.main)

    def test_invalid_mode_fails_before_creating_a_run(self):
        self.env['STAGE3_METER_COMPILER'] = 'typo'
        with (self.root / 'invalid.log').open('w') as log:
            result = subprocess.run(['bash', 'go/progress/meter/twice-daily.sh'], cwd=self.repository,
                                    env=self.env, stdout=log, stderr=log)
        self.assertEqual(result.returncode, 2)
        self.assertIn('invalid STAGE3_METER_COMPILER', (self.root / 'invalid.log').read_text())
        self.assertFalse((self.repository / 'go/progress/meter/runs').exists())


if __name__ == '__main__':
    unittest.main()
