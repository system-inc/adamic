"""Hold exact case selection, gate schema and executed union to failing witnesses."""
from collections import Counter
from contextlib import ExitStack
import copy
import gzip
import io
import json
import os
import shlex
import shutil
import subprocess
import sys
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch
import artifact
import shard
import shard_plan
import merge_shards

original_input_key = artifact.input_key


class ShardTests(unittest.TestCase):
    maxDiff = 2000
    def test_manifest_exact_schema_and_counts(self):
        plan = shard_plan.load_plan()
        manifest = json.loads((shard_plan.LANE / 'shards.json').read_text())
        self.assertEqual(manifest, shard_plan.gate_manifest(plan))
        self.assertEqual(set(manifest), {'version', 'units'})
        self.assertEqual(len({unit['name'] for unit in manifest['units']}), len(manifest['units']))
        for unit in manifest['units']:
            self.assertEqual(set(unit), {'name', 'command', 'expect'})
            self.assertEqual(set(unit['expect']), {'pass', 'fail', 'skip'})
        self.assertEqual({key: sum(unit['expect'][key] for unit in manifest['units'])
                          for key in ('pass', 'fail', 'skip')}, plan['counts'])
        self.assertEqual([unit['name'] for unit in manifest['units'] if unit['expect']['fail']],
                         ['stage3-lane-byte-comparisons'])

    def test_plan_runtime_is_this_trees_runtime_hash(self):
        # shard.py refuses every unit when the plan's runtime field isn't the tree's runtime_hash(), and RUNTIME holds
        # sanctioned-api.json, so a head that regenerates the sanction must move this field too. 99c's first cut
        # (chg_ynyzx2ka) didn't, and all 48 lane units went red in Loom; this catches it before submit.
        self.assertEqual(shard_plan.load_plan()['runtime'], shard_plan.runtime_hash(),
                         'shard-plan.json runtime differs from shard_plan.runtime_hash(); a RUNTIME file changed, '
                         'so regenerate the plan')

    def test_watcher_grep_selects_exactly_one_case(self):
        plan = shard_plan.load_plan()
        with gzip.open(shard_plan.LANE / 'evidence/case-shards/tests-and-units.jsonl.gz', 'rt') as stream:
            rows = [json.loads(line) for line in stream]
        watcher = [row for row in rows if row['file'] == shard_plan.WATCHER]
        self.assertEqual(len(watcher), 16)
        import re
        for row in watcher:
            grep = shard_plan.exact_grep(row['name'])
            matches = [case['id'] for case in watcher if re.search(grep, shard_plan.title(case['name']))]
            self.assertEqual(matches, [row['id']])
            self.assertIsNone(re.search(grep, shard_plan.title(row['name']) + ' additional case'))
        self.assertEqual(len({row['unit'] for row in watcher}), 16)
        self.assertEqual(len({row['id'] for row in rows}), len(rows))
        self.assertEqual(Counter(row['status'] for row in rows), Counter({'pass': 106366, 'fail': 1}))
        ownership = {}
        for row in rows:
            if row['file'] != shard_plan.WATCHER and row['file'] not in shard_plan.CASE_PARTITIONS:
                ownership.setdefault(row['file'], set()).add(row['unit'])
        self.assertTrue(all(len(units) == 1 for units in ownership.values()))

    def test_generated_plan_preserves_every_execution(self):
        plan = shard_plan.load_plan()
        with gzip.open(shard_plan.LANE / 'evidence/shards/tests-and-shards.jsonl.gz', 'rt') as stream:
            original = [json.loads(line) for line in stream]
        with gzip.open(shard_plan.LANE / 'evidence/case-shards/tests-and-units.jsonl.gz', 'rt') as stream:
            assigned = [json.loads(line) for line in stream]
        self.assertEqual(shard_plan.names_digest(assigned), shard_plan.names_digest(original))
        self.assertEqual(Counter(row['id'] for row in assigned), Counter(row['id'] for row in original))
        self.assertEqual({row['unit'] for row in assigned}, {unit['name'] for unit in plan['units']})
        by_unit = {}
        for row in assigned:
            by_unit.setdefault(row['unit'], []).append(row)
        for unit in plan['units']:
            rows = by_unit[unit['name']]
            self.assertEqual(unit['names_digest'], shard_plan.names_digest(rows))
            self.assertEqual(unit['expect'], {
                'pass': sum(row['status'] == 'pass' for row in rows),
                'fail': sum(row['status'] == 'fail' for row in rows), 'skip': 0})
            tasks = {(task['runner'], task['file']) for task in unit['tasks']}
            self.assertTrue({(row['task']['runner'], row['task']['file']) for row in rows} <= tasks)
            if 'grep' in unit:
                import re
                pattern = re.compile(unit['grep'])
                selected = [row['id'] for row in assigned if row['task']['runner'] == 'unittest'
                            and pattern.search(shard_plan.title(row['name']))]
                self.assertEqual(sorted(selected), sorted(row['id'] for row in rows))
                self.assertIsNone(pattern.search(shard_plan.title(rows[0]['name']) + ' additional case'))
        with gzip.open(shard_plan.LANE / 'evidence/shards/candidate-plan.json.gz', 'rt') as stream:
            candidate = json.load(stream)
        expected = Counter((row['task']['runner'], row['task']['file']) for row in candidate['tasks']
                           if row['file'] != shard_plan.WATCHER and row['file'] not in shard_plan.CASE_PARTITIONS)
        for row in candidate['tasks']:
            if row['file'] in shard_plan.CASE_PARTITIONS:
                expected[(row['task']['runner'], row['task']['file'])] += shard_plan.CASE_GROUPS[row['file']]
        expected.update((row['task']['runner'], row['task']['file']) for row in original
                        if row['file'] == shard_plan.WATCHER)
        self.assertEqual(Counter((task['runner'], task['file']) for unit in plan['units']
                                 for task in unit['tasks']), expected)

    def test_project_reference_split_preserves_old_owners(self):
        plan = shard_plan.load_plan()
        legacy_groups = {file: 3 for file in shard_plan.CASE_PARTITIONS}
        with patch.object(shard_plan, 'CASE_GROUPS', legacy_groups):
            legacy, original = shard_plan.build_plan(plan['api_digest'])
        current, assigned = shard_plan.build_plan(plan['api_digest'])
        prefix = 'stage3-lane-project-reference-cases-'
        unchanged = lambda units: [{key: value for key, value in unit.items() if key != 'inputs_hash'}
                                    for unit in units if not unit['name'].startswith(prefix)]
        self.assertEqual(unchanged(legacy['units']), unchanged(current['units']))
        old_owners = {row['id']: row['unit'] for row in original}
        children = {}
        for row in assigned:
            if row['unit'].startswith(prefix):
                children.setdefault(row['unit'], set()).add(old_owners[row['id']])
        self.assertGreater(len(children), 3)
        self.assertTrue(all(len(owners) == 1 for owners in children.values()))
        for old in (unit for unit in legacy['units'] if unit['name'].startswith(prefix)):
            rows = [row for row in assigned if old_owners[row['id']] == old['name']]
            self.assertEqual(shard_plan.names_digest(rows), old['names_digest'])
        families = {}
        for row in assigned:
            if row['file'] in shard_plan.CASE_PARTITIONS:
                name = row['name'][:-1] if row['file'] in shard_plan.PAIRED_CASE_FILES else row['name']
                families.setdefault((row['file'], shard_plan.title(name)), set()).add(row['unit'])
        self.assertTrue(all(len(owners) == 1 for owners in families.values()))

    def test_case_partitions_reject_invalid_inventory(self):
        for duplicate_task, short_titles, message in [
                (True, False, 'exactly one upstream task'),
                (False, True, 'too few selectable titles')]:
            tasks, records = [], []
            for index, file in enumerate(shard_plan.CASE_PARTITIONS):
                task = dict(runner='unittest', file=f'root-{index}')
                tasks.append(dict(file=file, task=task, seconds=1))
                for case in range(1 if short_titles and index == 0 else shard_plan.CASE_GROUPS[file]):
                    records.append(dict(id=f'{index}/{case}', file=file, task=task,
                                        name=[task['file'], f'family-{case}', f'case-{case}'], status='pass'))
            if duplicate_task:
                tasks.append(dict(file=next(iter(shard_plan.CASE_PARTITIONS)),
                                  task=dict(runner='unittest', file='empty additional root'), seconds=0))
            streams = [io.StringIO(json.dumps(dict(tasks=tasks))),
                       io.StringIO(''.join(json.dumps(row) + '\n' for row in records))]
            with self.subTest(message=message), patch.object(shard_plan.gzip, 'open', side_effect=streams):
                with self.assertRaisesRegex(ValueError, message):
                    shard_plan.build_plan('api')

    def test_product_input_identity_without_npm(self):
        with tempfile.TemporaryDirectory() as scratch:
            root = Path(scratch)
            for name in ('node', 'python3'):
                executable = shutil.which(name)
                self.assertIsNotNone(executable, name)
                (root / name).symlink_to(executable)
            plan = shard_plan.load_plan()
            unit = plan['units'][0]
            plan['runtime'] = shard_plan.runtime_hash()
            with patch.dict(os.environ, PATH=str(root), STAGE3_ADAPTED_TREE=str(root / 'tree')):
                self.assertIsNone(shutil.which('npm'))
                for name in ('node', 'python3'):
                    subprocess.run([name, '--version'], check=True, capture_output=True)
                key, inputs_hash = shard.check_unit_inputs(unit, plan)
                self.assertEqual(key, 'stage3-adapted-tree')
                self.assertEqual(inputs_hash, shard_plan.unit_inputs_hash(
                    unit, plan, key, shard_plan.runtime_hash()))
                with patch.object(shard, 'adapted_inputs', side_effect=ValueError('stop before upstream')):
                    shard.run_unit(unit['name'], root / 'results', plan=plan)
                report = json.loads((root / 'results' / unit['name'] / 'report.json').read_text())
                self.assertEqual(report['artifact'], key)
                self.assertEqual(report['inputs_hash'], inputs_hash)
                self.assertEqual(report['errors'], ['stop before upstream'])

    def test_tree_hash_reports_change_after_adaptation_edit(self):
        with tempfile.TemporaryDirectory() as scratch:
            root = Path(scratch)
            adaptation = root / 'adamic/language/adapt/99-hash-proof/README.md'
            adaptation.parent.mkdir(parents=True)
            adaptation.write_text('before')
            unit, _ = self.valid_observation()
            plan = dict(api_digest='api', runtime='runtime', units=[unit])
            reports = []
            with patch.object(artifact.subprocess, 'check_output', return_value='fixed tool'), patch.object(
                    shard, 'input_key', side_effect=lambda: artifact.input_key(root)), patch.object(
                    shard, 'runtime_hash', return_value='runtime'), patch.object(
                    shard, 'adapted_inputs', side_effect=ValueError('stop before upstream')):
                for index, content in enumerate(('before', 'after')):
                    adaptation.write_text(content)
                    results = root / str(index)
                    shard.run_unit(unit['name'], results, plan=plan)
                    report = json.loads((results / unit['name'] / 'report.json').read_text())
                    key, _ = artifact.input_key(root)
                    self.assertEqual(report['artifact'], key)
                    self.assertEqual(report['inputs_hash'], shard_plan.unit_inputs_hash(unit, plan, key, 'runtime'))
                    reports.append(report)
            self.assertNotEqual(reports[0]['artifact'], reports[1]['artifact'])
            self.assertNotEqual(reports[0]['inputs_hash'], reports[1]['inputs_hash'])

    def test_plan_bytes_ignore_adaptation_edit(self):
        with tempfile.TemporaryDirectory() as scratch:
            root = Path(scratch)
            adaptation = root / 'adamic/language/adapt/99-hash-proof/README.md'
            adaptation.parent.mkdir(parents=True)
            snapshots = []
            with patch.object(artifact.subprocess, 'check_output', return_value='fixed tool'), patch.object(
                    artifact, 'input_key', wraps=lambda: original_input_key(root)):
                for content in ('before', 'after'):
                    adaptation.write_text(content)
                    plan, _ = shard_plan.build_plan('api')
                    manifest = json.dumps(shard_plan.gate_manifest(plan), indent=2) + '\n'
                    snapshots.append((json.dumps(plan, indent=2) + '\n', manifest))
            self.assertEqual(snapshots[0], snapshots[1])
            self.assertNotIn('artifact', set(plan))
            self.assertTrue(all('inputs_hash' not in unit for unit in plan['units']))

    def test_view_keeps_mutable_outputs_and_configuration_private(self):
        from view import make_view
        with tempfile.TemporaryDirectory() as scratch:
            root = Path(scratch); tree = root / 'tree'; tree.mkdir()
            for directory in ('tests/baselines/reference', 'tests/cases', 'built/local'):
                (tree / directory).mkdir(parents=True)
            (tree / 'Herebyfile.mjs').write_text('original build definition')
            (tree / 'test.config').write_text('stale artifact config')
            for name in ('run.js', 'run.js.map'):
                (tree / 'built/local' / name).write_text('immutable build')
            view = root / 'view'; make_view(tree, view)
            self.assertFalse((view / 'Herebyfile.mjs').is_symlink())
            self.assertFalse((view / 'test.config').exists())
            (view / 'test.config').write_text('private config')
            (view / 'built/local/run.js').write_text('private mutant')
            self.assertEqual((tree / 'test.config').read_text(), 'stale artifact config')
            self.assertEqual((tree / 'built/local/run.js').read_text(), 'immutable build')

    def valid_observation(self):
        record = dict(task=dict(runner='compiler', file='one.ts'), name=['', 'compiler', 'one.ts', 'baseline'], status='pass')
        unit = dict(name='one', expect={'pass': 1, 'fail': 0, 'skip': 0},
                    names_digest=shard_plan.names_digest([record]), baseline_diffs=[])
        return unit, record

    def run_observed_unit(self, root, code, grep, limit=30.0, ended=None, cpu_seconds=1.0, quiet_seconds=0.0,
                          error=None):
        """Run unit 'one' with upstream faked: its one case passes, or, given error, a dict of the error and stack
        upstream reports, fails with it."""
        unit, record = self.valid_observation()
        unit.update(tasks=[record['task']])
        if grep:
            unit['grep'] = '^one$'
        plan = dict(artifact='tree', units=[unit])
        clock = [100.0]

        def execute(command, tree, log, env, seconds, budget, quiet):
            self.environment = env
            self.assertEqual(seconds, None if limit is None else limit - 0.5)
            self.assertEqual((budget, quiet), (shard.CPU_FLOOR_SECONDS, shard.QUIET_SECONDS))
            clock[0] = 131.0
            failed = dict(record, status='fail', **error) if error else None
            log.write_text('  0 passing\n  1 failing\n  0 pending\n' if failed else
                           '  1 passing\n  0 failing\n  0 pending\n')
            if code != 124:
                if grep:
                    (log.parent / 'events.jsonl').write_text(json.dumps(failed or record) + '\n')
                else:
                    worker = log.parent / 'worker'; worker.mkdir()
                    (worker / 'tasks.jsonl').write_text(json.dumps(dict(
                        task=record['task'], passes=[] if failed else [record], errors=[failed] if failed else [],
                        passing=0 if failed else 1)) + '\n')
            watch = dict(ended=ended or ('wall' if code == 124 else None), cpu_seconds=cpu_seconds,
                         longest_quiet_seconds=quiet_seconds)
            return code, watch

        with ExitStack() as patches:
            for probe in (patch.object(shard, 'check_unit_inputs', return_value=('tree', 'inputs')),
                          patch.object(shard, 'adapted_inputs', return_value=(root, root, None, None)),
                          patch.object(shard, 'make_view'),
                          patch.object(shard, 'baseline_diff', return_value=([], '')),
                          patch.object(shard, 'read_failures', return_value=[]),
                          patch.object(shard, 'shard_seconds', return_value=limit),
                          patch.object(shard.time, 'monotonic', side_effect=lambda: clock[0]),
                          patch.object(shard, 'execute', side_effect=execute)):
                patches.enter_context(probe)
            result = shard.run_unit(unit['name'], root, plan=plan)
        report = json.loads((root / unit['name'] / 'report.json').read_text())
        return result, report

    def test_run_past_limit_passes_and_records_seconds(self):
        for grep in (False, True):
            with self.subTest(grep=grep), tempfile.TemporaryDirectory() as scratch:
                result, report = self.run_observed_unit(Path(scratch), 0, grep)
                self.assertEqual(report['errors'], [])
                self.assertEqual(result, 0)
                self.assertEqual(report['status'], 'pass')
                self.assertEqual(report['counts'], {'pass': 1, 'fail': 0, 'skip': 0})
                self.assertEqual(report['seconds'], 31.0)

    def test_every_unit_runs_with_the_lanes_test_budgets(self):
        # Every unit's mocha, a file shard's or a grep-selected case's, requires test-budgets.cjs with the lane's
        # test-budgets.json beside observe-errors.cjs, so a test it names keeps its budget on whichever tree the unit
        # runs. Mutant: the require dropped from shard.py.
        for grep in (False, True):
            with self.subTest(grep=grep), tempfile.TemporaryDirectory() as scratch:
                result, report = self.run_observed_unit(Path(scratch), 0, grep)
                self.assertEqual(result, 0, report['errors'])
                self.assertEqual(self.environment['STAGE3_TEST_BUDGETS'], str(shard_plan.LANE / 'test-budgets.json'))
                self.assertIn(' --require=' + str(shard_plan.LANE.parent / 'oracle/test-budgets.cjs'),
                              self.environment['NODE_OPTIONS'])

    def test_unsharded_lane_runs_with_the_lanes_test_budgets(self):
        # The oracle's run.py, the unsharded lane, requires test-budgets.cjs with the lane's test-budgets.json into
        # upstream's tests as shard.py does into every unit, so a test it names keeps its budget there too. npm is a
        # stand-in that passes one test and keeps the environment its tests phase was given. Mutant: the require
        # dropped from the oracle's run.py.
        npm = ('import json, os, sys\nif sys.argv[1] == "test":\n'
               '    keys = ("STAGE3_TEST_BUDGETS", "NODE_OPTIONS")\n'
               '    with open(os.environ["STAGE3_NPM_ENVIRONMENT"], "w") as stream:\n'
               '        json.dump({key: os.environ.get(key) for key in keys}, stream)\n'
               '    print("  1 passing")\n')
        with tempfile.TemporaryDirectory() as scratch:
            root = Path(scratch)
            tools = root / 'tools'; tools.mkdir()
            (tools / 'npm.py').write_text(npm)
            # A shell stand-in that runs this python, whose path may be past a shebang's length.
            (tools / 'npm').write_text(f'#!/bin/sh\nexec {shlex.quote(sys.executable)} -I '
                                       f'{shlex.quote(str(tools / "npm.py"))} "$@"\n')
            (tools / 'npm').chmod(0o755)
            tree = root / 'tree'
            for directory in ('tests/baselines/local', 'tests/baselines/reference'):
                (tree / directory).mkdir(parents=True)
            environment = dict(os.environ, PATH=str(tools) + os.pathsep + os.environ.get('PATH', ''),
                               STAGE3_NPM_ENVIRONMENT=str(root / 'environment.json'))
            command = [sys.executable, '-B', str(shard_plan.LANE.parent / 'oracle/run.py'), str(tree),
                       str(root / 'output')]
            result = subprocess.run(command, capture_output=True, text=True, cwd=scratch, env=environment)
            self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
            given = json.loads((root / 'environment.json').read_text())
        self.assertEqual(given['STAGE3_TEST_BUDGETS'], str(shard_plan.LANE / 'test-budgets.json'))
        self.assertIn(' --require=' + json.dumps(str(shard_plan.LANE.parent / 'oracle/test-budgets.cjs')),
                      given['NODE_OPTIONS'])

    def test_test_budgets_bound_the_one_top_level_watch_test(self):
        # test-budgets.json names one test, the top-level publicAPI watch test that upstream's worker leaves at mocha's
        # 2000 ms, with a budget that bounds it, more than 2000 ms and less than a minute, and its cause and proof.
        budgets = json.loads((shard_plan.LANE / 'test-budgets.json').read_text())['budgets']
        self.assertEqual([budget['title'] for budget in budgets],
                         ['unittests:: tsbuildWatch:: watchMode:: publicAPI:: Public API with custom transformers'])
        for budget in budgets:
            self.assertGreater(budget['timeout_ms'], 2000)
            self.assertLess(budget['timeout_ms'], 60000)
            self.assertIn('2000', budget['cause'])
            self.assertTrue(budget['proof'])

    def test_budget_hook_gives_only_a_named_test_its_timeout(self):
        # test-budgets.cjs sets the timeout of a test its file names, by full title, before the test runs, and leaves
        # every other test's, and a hook's of the same title, as upstream gave them, its run's arguments and result
        # passed through. Mutant: the timeout never set, or set on every runnable.
        script = r"""
const assert = require('node:assert');
const Module = require('node:module');
const calls = [];
function Runnable(type, title) { this.type = type; this.title = title; this.ms = 2000; }
Runnable.prototype.run = function(...args) { calls.push([this.ms, ...args]); return 456; };
Runnable.prototype.titlePath = function() { return ['', this.title]; };
Runnable.prototype.timeout = function(ms) { if(ms === undefined) return this.ms; this.ms = ms; return this; };
const load = Module._load;
Module._load = function(name, ...args) {
    return name === 'mocha' ? {Runnable} : Reflect.apply(load, this, [name, ...args]);
};
process.argv[1] = 'run.js';
process.env.STAGE3_TEST_BUDGETS = process.argv[3];
require(process.argv[2]);
const callback = () => {};
const named = new Runnable('test', 'the budgeted test');
assert.equal(named.run(callback, 'tail'), 456);
assert.deepEqual(calls.at(-1), [7000, callback, 'tail']);
for (const other of [new Runnable('test', 'another test'), new Runnable('hook', 'the budgeted test')]) {
    assert.equal(other.run(callback), 456);
    assert.deepEqual(calls.at(-1), [2000, callback]);
}
"""
        with tempfile.TemporaryDirectory() as scratch:
            budgets = Path(scratch) / 'test-budgets.json'
            budgets.write_text(json.dumps(dict(budgets=[dict(title='the budgeted test', timeout_ms=7000)])))
            # node -e starts argv at index 1; seed its entry point in the script itself.
            command = ['node', '-e', script, 'run.js', str(shard_plan.LANE.parent / 'oracle/test-budgets.cjs'),
                       str(budgets)]
            result = subprocess.run(command, capture_output=True, text=True, cwd=scratch)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_failed_case_reports_its_error_text_bounded(self):
        # A case that fails leaves its title and the top of its error in the report's failure_text, beside the errors
        # and counts it always had, and an error past FAILURE_TEXT_LINES lines is cut there. Mutant: the text dropped.
        message = 'Expected watch output to equal the transformed output'
        stack = '\n'.join(['AssertionError: ' + message] +
                          [f'    at frame{index} (publicApi.ts:{index}:1)' for index in range(40)])
        for grep in (False, True):
            with self.subTest(grep=grep), tempfile.TemporaryDirectory() as scratch:
                result, report = self.run_observed_unit(Path(scratch), 1, grep,
                                                        error=dict(error=message, stack=stack))
                self.assertEqual(result, 1)
                self.assertEqual(report['counts'], {'pass': 0, 'fail': 1, 'skip': 0})
                self.assertIn("counts: expected {'pass': 1, 'fail': 0, 'skip': 0}, observed "
                              "{'pass': 0, 'fail': 1, 'skip': 0}", report['errors'])
                self.assertEqual([row['title'] for row in report['failure_text']], ['compiler one.ts baseline'])
                text = report['failure_text'][0]['error'].splitlines()
                self.assertEqual(text[:1], ['AssertionError: ' + message])
                self.assertEqual(text[1:shard.FAILURE_TEXT_LINES],
                                 stack.splitlines()[1:shard.FAILURE_TEXT_LINES])
                self.assertEqual(text[shard.FAILURE_TEXT_LINES:], [f'(cut from 41 lines, {len(stack)} characters)'])

    def test_failure_text_keeps_a_message_its_stack_lacks_and_bounds_characters(self):
        # A message the stack doesn't hold, as a thrown string's, leads; one long line is cut at
        # FAILURE_TEXT_CHARACTERS. Mutant: the stack alone kept, or the character bound dropped.
        self.assertEqual(shard.failure_text(dict(error='the watcher never fired', stack='undefined')),
                         'the watcher never fired\nundefined')
        long = shard.failure_text(dict(error='x' * 5000, stack=''))
        self.assertEqual(long, 'x' * shard.FAILURE_TEXT_CHARACTERS + '\n(cut from 1 line, 5000 characters)')

    def test_killed_at_limit_fails_naming_unit(self):
        for grep in (False, True):
            with self.subTest(grep=grep), tempfile.TemporaryDirectory() as scratch:
                result, report = self.run_observed_unit(Path(scratch), 124, grep)
                self.assertEqual(result, 1)
                self.assertEqual(report['status'], 'fail')
                self.assertEqual(report['errors'], ['one timed out after 31.0 seconds, past its 30 second limit'])

    def test_killed_by_cpu_budget_or_quiet_fails_naming_unit(self):
        # A unit with no wall limit, as on a whole-suite run, still ends on the CPU it spends or on a quiet stretch, and
        # its error names it and the bound. Mutant: either bound's kill read as upstream's own exit.
        budget, quiet = shard.CPU_FLOOR_SECONDS, shard.QUIET_SECONDS
        cases = (('cpu', budget + 1, 0.0,
                  f'one spent {budget + 1:.1f} CPU seconds, past its {budget:g} CPU second budget'),
                 ('quiet', 2.0, quiet + 1, f'one spent no CPU and wrote no output for {quiet + 1:.1f} seconds, '
                                           f'past its {quiet:g} second quiet limit'))
        for grep in (False, True):
            for ended, cpu_seconds, quiet_seconds, error in cases:
                with self.subTest(grep=grep, ended=ended), tempfile.TemporaryDirectory() as scratch:
                    result, report = self.run_observed_unit(Path(scratch), 124, grep, limit=None, ended=ended,
                                                            cpu_seconds=cpu_seconds, quiet_seconds=quiet_seconds)
                    self.assertEqual(result, 1)
                    self.assertEqual(report['errors'], [error])
                    self.assertEqual(report['watch']['ended'], ended)

    def test_cpu_budget_is_the_measured_seconds_times_the_margin_or_the_floor(self):
        # Mutant: a fixed budget for every unit, or the floor ignored for a unit measured short or not at all.
        heavy = shard.CPU_FLOOR_SECONDS / shard.CPU_MARGIN + 10
        self.assertEqual(shard.cpu_budget(dict(measured_seconds=heavy)), shard.CPU_MARGIN * heavy)
        self.assertEqual(shard.cpu_budget(dict(measured_seconds=1.0)), shard.CPU_FLOOR_SECONDS)
        self.assertEqual(shard.cpu_budget(dict()), shard.CPU_FLOOR_SECONDS)

    def test_execute_ends_a_spin_on_its_cpu_and_a_block_on_its_quiet(self):
        # A spin spends CPU without end and is killed past its CPU budget; a block spends none and is killed past its
        # quiet limit; neither has a wall limit. Mutants: the CPU never read, or the quiet stretch never measured.
        spin = [sys.executable, '-I', '-c', 'while True:\n    pass']
        block = [sys.executable, '-I', '-c', 'import time\ntime.sleep(600)']
        for command, budget, quiet, ended in ((spin, 0.5, 600.0, 'cpu'), (block, 600.0, 1.0, 'quiet')):
            with self.subTest(ended=ended), tempfile.TemporaryDirectory() as scratch:
                code, watch = shard.execute(command, scratch, Path(scratch) / 'log', dict(os.environ), None, budget,
                                            quiet)
                self.assertEqual((code, watch['ended']), (124, ended))
                if ended == 'cpu':
                    self.assertGreater(watch['cpu_seconds'], budget)
                else:
                    self.assertGreater(watch['longest_quiet_seconds'], quiet)

    # A child that counts to BUSY_CHILD_COUNT and prints the CPU seconds it spent, from its own rusage, and a parent
    # that waits on it, as run-tasks.cjs waits on upstream's worker. The child's work is a count, never a span of wall,
    # so a loaded box makes it slower but never smaller. J-7vgk3c3's box counted to 100,000,000 in 1.48 CPU seconds
    # alone, so this count is about 3: past two of execute's one-second reads, long enough for a quiet limit of 1 s to
    # end a group whose leader alone was read.
    BUSY_CHILD_COUNT = 200_000_000
    BUSY_CHILD = ('import resource\nfor _ in range({count}):\n    pass\n'
                  'usage = resource.getrusage(resource.RUSAGE_SELF)\n'
                  'print("child cpu", usage.ru_utime + usage.ru_stime, flush=True)')

    def busy_parent(self):
        child = self.BUSY_CHILD.format(count=self.BUSY_CHILD_COUNT)
        return [sys.executable, '-I', '-c',
                f'import subprocess, sys\nsys.exit(subprocess.run([sys.executable, "-I", "-c", {child!r}]).returncode)']

    def test_execute_counts_a_busy_child_for_its_waiting_parent(self):
        # The leader spends nothing while its child computes: the group's CPU is the child's, so it's never quiet, and
        # the watch counts the CPU the child says it spent. Mutant: the leader's CPU alone read for the group.
        with tempfile.TemporaryDirectory() as scratch:
            log = Path(scratch) / 'log'
            code, watch = shard.execute(self.busy_parent(), scratch, log, dict(os.environ), None, 600.0, 1.0)
            said = log.read_text()
        self.assertEqual((code, watch['ended']), (0, None), said)
        child = float(said.split('child cpu ', 1)[1].split()[0])
        self.assertGreaterEqual(watch['cpu_seconds'], 0.9 * child)

    def test_execute_ends_a_waiting_parent_on_its_busy_childs_cpu(self):
        # The same child's CPU, read while its leader waits, spends a budget smaller than its count costs. Mutant: the
        # leader's CPU alone read for the group, which never spends it.
        with tempfile.TemporaryDirectory() as scratch:
            code, watch = shard.execute(self.busy_parent(), scratch, Path(scratch) / 'log', dict(os.environ), None,
                                        0.5, 600.0)
        self.assertEqual((code, watch['ended']), (124, 'cpu'))
        self.assertGreater(watch['cpu_seconds'], 0.5)

    def test_shard_seconds_reads_unset_a_limit_and_zero(self):
        # Unset is SHARD_CONTRACT's 30 s for a unit run on its own; a TestShard_ test's limit is its own; and 0, which
        # a whole-suite run's test sets with no deadline of its own, is no limit, never a limit of nothing. Mutant: 0
        # read as 0 seconds.
        for supplied, wanted in ((None, 30.0), ('42.5', 42.5), ('0', None)):
            with self.subTest(supplied=supplied):
                variables = {key: value for key, value in os.environ.items() if key != 'STAGE3_SHARD_SECONDS'}
                if supplied is not None:
                    variables['STAGE3_SHARD_SECONDS'] = supplied
                with patch.dict(os.environ, variables, clear=True):
                    self.assertEqual(shard.shard_seconds(), wanted)

    def test_unit_with_no_limit_waits_on_upstream_unbounded(self):
        # A unit with no limit of its own hands upstream no timeout, and passes however long it ran.
        for grep in (False, True):
            with self.subTest(grep=grep), tempfile.TemporaryDirectory() as scratch:
                result, report = self.run_observed_unit(Path(scratch), 0, grep, limit=None)
                self.assertEqual(report['errors'], [])
                self.assertEqual(result, 0)
                self.assertEqual(report['seconds'], 31.0)

    def test_inventory_detects_swapped_case_with_unchanged_counts(self):
        unit, record = self.valid_observation()
        mutant = copy.deepcopy(record); mutant['name'][-1] = 'another baseline'
        self.assertEqual(shard.validate_observation(unit, unit['expect'], [mutant], [], [], 0),
                         ['selected test identities do not equal this unit inventory'])

    def test_input_hash_guard_detects_changed_harness(self):
        unit, _ = self.valid_observation()
        plan = dict(api_digest='api', runtime='original')
        with patch.object(shard, 'runtime_hash', return_value='original'), patch.object(
                shard, 'input_key', return_value=('tree', {})):
            self.assertEqual(shard.check_unit_inputs(unit, plan), ('tree', shard_plan.unit_inputs_hash(
                unit, plan, 'tree', 'original')))
        with patch.object(shard, 'runtime_hash', return_value='changed'):
            with self.assertRaisesRegex(ValueError, 'harness inputs changed'):
                shard.check_unit_inputs(unit, plan)

    def test_merge_rejects_changed_union_despite_equal_counts(self):
        with tempfile.TemporaryDirectory() as scratch:
            root = Path(scratch); whole = root / 'whole'; whole.mkdir()
            (whole / 'oracle').mkdir()
            unit = root / 'one'; unit.mkdir(); (unit / 'oracle').mkdir()
            original = dict(task=dict(runner='compiler', file='one.ts'), name=['baseline'], status='pass')
            mutant = copy.deepcopy(original); mutant['name'] = ['replacement baseline']
            plan_unit = dict(name='one', expect={'pass': 1, 'fail': 0, 'skip': 0},
                             names_digest=shard_plan.names_digest([mutant]))
            plan = dict(api_digest='api', runtime='runtime', units=[plan_unit], counts=plan_unit['expect'])
            (unit / 'observations.json').write_text(json.dumps([mutant]))
            (unit / 'report.json').write_text(json.dumps(dict(name='one', inputs_hash=shard_plan.unit_inputs_hash(plan_unit, plan, 'tree', 'runtime'), artifact='tree',
                status='pass', counts=plan_unit['expect'], seconds=1, failed_tests=[], baseline_diffs=[])))
            (unit / 'oracle/baseline.diff').write_text('')
            (whole / 'execution.json').write_text(json.dumps(dict(artifact='tree')))
            (whole / 'oracle/report.json').write_text(json.dumps(dict(counts=dict(passing=1, failing=0, pending=0))))
            (whole / 'oracle/baseline.diff').write_text('')
            (whole / 'whole-tasks.jsonl').write_text(json.dumps(dict(task=original['task'], passes=[original], errors=[])) + '\n')
            expected = root / 'expected.json'; expected.write_text(json.dumps(dict(failed_tests=[], baseline_diffs=[])))
            with patch.object(merge_shards, 'input_key', return_value=('tree', {})), patch.object(
                    merge_shards, 'runtime_hash', return_value='runtime'), patch.object(
                    merge_shards, 'LANE', root), patch.object(merge_shards, 'check_results', return_value=dict(status='pass')):
                report = merge_shards.merge(root, whole, plan)
            self.assertEqual(report['errors'], ['executed test union differs from the unsharded lane'])
            self.assertEqual(report['status'], 'fail')

    def test_merge_rejects_report_key_from_another_tree(self):
        with tempfile.TemporaryDirectory() as scratch:
            root = Path(scratch)
            whole = root / 'whole'
            (whole / 'oracle').mkdir(parents=True)
            output = root / 'one'
            (output / 'oracle').mkdir(parents=True)
            definition, record = self.valid_observation()
            plan = dict(api_digest='api', runtime='runtime', units=[definition], counts=definition['expect'])
            (output / 'observations.json').write_text(json.dumps([record]))
            report = dict(name='one', artifact='other-tree', inputs_hash=shard_plan.unit_inputs_hash(
                definition, plan, 'tree', 'runtime'), status='pass', counts=definition['expect'],
                seconds=1, failed_tests=[], baseline_diffs=[])
            (output / 'report.json').write_text(json.dumps(report))
            (output / 'oracle/baseline.diff').write_text('')
            (whole / 'execution.json').write_text(json.dumps(dict(artifact='tree')))
            (whole / 'oracle/report.json').write_text(json.dumps(dict(counts=dict(passing=1, failing=0, pending=0))))
            (whole / 'oracle/baseline.diff').write_text('')
            (whole / 'whole-tasks.jsonl').write_text(json.dumps(dict(task=record['task'], passes=[record], errors=[])) + '\n')
            (root / 'expected.json').write_text(json.dumps(dict(failed_tests=[], baseline_diffs=[])))
            with patch.object(merge_shards, 'input_key', return_value=('tree', {})), patch.object(
                    merge_shards, 'runtime_hash', return_value='runtime'), patch.object(
                    merge_shards, 'LANE', root), patch.object(merge_shards, 'check_results', return_value=dict(status='pass')):
                result = merge_shards.merge(root, whole, plan)
            self.assertEqual(result['errors'], ['unit input identity mismatch: one'])
            self.assertEqual(result['status'], 'fail')

    def test_merge_rejects_newline_tampering_with_all_other_checks_green(self):
        with tempfile.TemporaryDirectory() as scratch:
            root = Path(scratch); whole = root / 'whole'; whole.mkdir()
            (whole / 'oracle').mkdir()
            unit = root / 'one'; unit.mkdir(); (unit / 'oracle').mkdir()
            original = dict(task=dict(runner='compiler', file='one.ts'), name=['baseline'], status='pass')
            mutant = copy.deepcopy(original)
            plan_unit = dict(name='one', expect={'pass': 1, 'fail': 0, 'skip': 0},
                             names_digest=shard_plan.names_digest([mutant]))
            plan = dict(api_digest='api', runtime='runtime', units=[plan_unit], counts=plan_unit['expect'])
            (unit / 'observations.json').write_text(json.dumps([mutant]))
            (unit / 'report.json').write_text(json.dumps(dict(name='one', inputs_hash=shard_plan.unit_inputs_hash(plan_unit, plan, 'tree', 'runtime'), artifact='tree',
                status='pass', counts=plan_unit['expect'], seconds=1, failed_tests=[], baseline_diffs=[])))
            (unit / 'oracle/baseline.diff').write_bytes(b'--- reference/api/typescript.d.ts\r\n')
            (whole / 'execution.json').write_text(json.dumps(dict(artifact='tree')))
            (whole / 'oracle/report.json').write_text(json.dumps(dict(counts=dict(passing=1, failing=0, pending=0))))
            (whole / 'oracle/baseline.diff').write_bytes(b'--- reference/api/typescript.d.ts\n')
            (whole / 'whole-tasks.jsonl').write_text(json.dumps(dict(task=original['task'], passes=[original], errors=[])) + '\n')
            expected = root / 'expected.json'; expected.write_text(json.dumps(dict(failed_tests=[], baseline_diffs=[])))
            with patch.object(merge_shards, 'input_key', return_value=('tree', {})), patch.object(
                    merge_shards, 'runtime_hash', return_value='runtime'), patch.object(
                    merge_shards, 'LANE', root), patch.object(merge_shards, 'check_results', return_value=dict(status='pass')):
                report = merge_shards.merge(root, whole, plan)
            self.assertEqual(report['errors'], ['merged baseline bytes differ from the unsharded lane'])
            self.assertEqual(report['status'], 'fail')


class SharedArtifactTests(unittest.TestCase):
    def setUp(self):
        self.scratch = tempfile.TemporaryDirectory(); self.addCleanup(self.scratch.cleanup)
        self.artifact = Path(self.scratch.name)
        (self.artifact / 'tree').mkdir(); (self.artifact / 'api').mkdir()
        (self.artifact / 'tree/compiler.js').write_text('original compiler')
        (self.artifact / 'api/typescript.js').write_text('original stock parser')
        self.inputs = dict(proof='original')
        self.ready = dict(key='tree', inputs=self.inputs,
            payload=shard.payload_digest(self.artifact / 'tree'),
            phases={phase: dict(exit=0) for phase in ('apply', 'install', 'build', 'harness')})
        self.plan = dict(runtime='runtime', api_digest=shard.payload_digest(self.artifact / 'api'))
        self.write_ready()
        for probe in (patch.dict(shard.os.environ, STAGE3_ARTIFACT=str(self.artifact)),
                      patch.object(shard, 'input_key', return_value=('tree', self.inputs)),
                      patch.object(shard, 'runtime_hash', return_value='runtime')):
            probe.start(); self.addCleanup(probe.stop)
        shard.shared_artifact(self.plan)

    def write_ready(self):
        (self.artifact / 'ready.json').write_text(json.dumps(self.ready))

    def test_stock_parser_corruption_is_rejected(self):
        (self.artifact / 'api/typescript.js').write_text('wrong parser')
        with self.assertRaisesRegex(ValueError, 'stock API parser corruption'):
            shard.shared_artifact(self.plan)

    def test_failed_producer_phase_is_rejected(self):
        self.ready['phases']['build']['exit'] = 7; self.write_ready()
        with self.assertRaisesRegex(ValueError, 'producer phase failed'):
            shard.shared_artifact(self.plan)

    def test_ready_key_from_another_tree_is_rejected(self):
        self.ready['key'] = 'other-tree'; self.write_ready()
        with self.assertRaisesRegex(ValueError, 'inputs hash'):
            shard.shared_artifact(self.plan)

    def test_changed_ready_input_identity_is_rejected(self):
        self.ready['inputs'] = dict(proof='changed'); self.write_ready()
        with self.assertRaisesRegex(ValueError, 'inputs hash'):
            shard.shared_artifact(self.plan)

    def test_payload_corruption_is_rejected_before_execution(self):
        (self.artifact / 'tree/compiler.js').write_text('wrong compiler')
        with self.assertRaisesRegex(ValueError, 'payload corruption'):
            shard.shared_artifact(self.plan)


if __name__ == '__main__':
    unittest.main()
