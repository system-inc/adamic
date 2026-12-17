#!/usr/bin/env python3
"""Run one manifest unit cold against the adapted tree: go/progress/adapted_tree's product, or a verified shared
artifact."""
import argparse
from collections import Counter
import difflib
import json
import os
from pathlib import Path
import resource
import shutil
import signal
import subprocess
import sys
import time
from artifact import input_key, payload_digest
from check import api_check, test_counts
from checkout import STAGE
from shard_plan import LANE, load_plan, names_digest, runtime_hash, title, unit_inputs_hash
from view import make_view
sys.path.append(str(LANE.parent / 'oracle'))
from failure_details import read_failures, markdown
sys.path.append(str(STAGE))
from caches import cache_root


def shared_artifact(plan):
    key, inputs = input_key()
    supplied = os.environ.get('STAGE3_ARTIFACT')
    artifact = Path(supplied) if supplied else cache_root() / 'adamic-stage3-artifacts' / key
    if not (artifact / 'ready.json').is_file():
        raise ValueError('shared artifact missing; run prepare_shards.py before the gate and set STAGE3_ARTIFACT')
    ready = json.loads((artifact / 'ready.json').read_text())
    if key != ready['key'] or ready['inputs'] != inputs:
        raise ValueError('shared artifact inputs hash does not match this checkout and toolchain')
    if any(ready['phases'][phase]['exit'] != 0 for phase in ('apply', 'install', 'build', 'harness')):
        raise ValueError('shared artifact producer phase failed')
    if ready['payload'] != payload_digest(artifact / 'tree'):
        raise ValueError('shared artifact payload corruption')
    if payload_digest(artifact / 'api') != plan['api_digest']:
        raise ValueError('shared stock API parser corruption')
    if runtime_hash() != plan['runtime']:
        raise ValueError('shard harness inputs changed; regenerate the manifest')
    return artifact.resolve(), ready


def adapted_inputs(plan):
    """The adapted tree a unit runs against, the stock API parser, the producer's phases, and the packages the view links
    in as node_modules (None when the tree holds its own). With STAGE3_ADAPTED_TREE, the tree is
    go/progress/adapted_tree's TestProduct_Stage3AdaptedTree product, whose key is its identity, so none of the shared
    artifact's identity checks apply; the parser is adamic/language/api's install, checked against the manifest's digest, and
    the packages are adamic/language/typescript's install, the tree's devDependencies, which the product leaves out."""
    supplied = os.environ.get('STAGE3_ADAPTED_TREE')
    if not supplied:
        artifact, ready = shared_artifact(plan)
        return artifact / 'tree', artifact / 'api', ready['phases'], None
    tree = Path(supplied).resolve()
    if not (tree / 'built/local/run.js').is_file():
        raise ValueError('the adapted tree product holds no built harness: ' + str(tree))
    api = STAGE / 'api/node_modules/typescript'
    if payload_digest(api) != plan['api_digest']:
        raise ValueError('adamic/language/api\'s stock API parser differs from the manifest\'s')
    if runtime_hash() != plan['runtime']:
        raise ValueError('shard harness inputs changed; regenerate the manifest')
    return tree, api, None, STAGE / 'typescript/node_modules'


def baseline_diff(tree):
    differences, parts = [], []
    local, reference = tree / 'tests/baselines/local', tree / 'tests/baselines/reference'
    for file in sorted(local.rglob('*')):
        if not file.is_file():
            continue
        relative = file.relative_to(local)
        deleted = file.name.endswith('.delete')
        refname = Path(str(relative)[:-7]) if deleted else relative
        ref = reference / refname
        old = ref.read_bytes() if ref.exists() else b''
        new = b'' if deleted else file.read_bytes()
        if old != new or deleted or not ref.exists():
            differences.append(str(relative))
            parts.extend(difflib.unified_diff(old.decode('utf-8', errors='backslashreplace').splitlines(True),
                new.decode('utf-8', errors='backslashreplace').splitlines(True),
                fromfile='reference/' + str(refname), tofile='local/' + str(relative)))
    return differences, ''.join(parts)


# A unit's bound is the CPU its process group spends, never the wall: on a loaded box the unit gets less CPU each
# second, so its wall grows while its CPU holds. J-pyzem2m ran stage3-lane-file-000 alone and beside 2, 4 and 8 busy
# loops a CPU: wall 7.3, 21.1, 39.1 and 77.3 s, CPU 8.7, 13.0, 13.3 and 13.3 s. A unit may spend CPU_MARGIN times its
# measured seconds (shard-plan.json), and never less than CPU_FLOOR_SECONDS. J-mpagde3 ran every unit, 64 at once
# beside 4 busy loops a CPU: none spent more than 2.71 times its measured seconds (stage3-lane-file-080, 9.2 s of 3.4),
# and 4 leaves half again that. The 49 units the plan holds no time for, the grep-selected case groups and watcher
# cases, spent at most 9.2 s (stage3-lane-async-function-cases-00); 30, more than three times that, is their whole
# budget and the least any unit has.
CPU_MARGIN = 4
CPU_FLOOR_SECONDS = 30.0
# A group that spends no CPU and writes no output for QUIET_SECONDS waits on something that will never come, a hang
# that spends nothing, which a CPU budget alone would never end. The quietest honest units are the symlink watcher
# cases, which sleep 500 ms on each verify, 1000 ms with CI set (upstream's symlinkWatching.ts): J-mpagde3, reading
# once a second, saw their longest quiet stretch at 4.0 s alone and 3.1 s loaded. 30 is more than three times the 8 s
# those waits would make with CI set.
QUIET_SECONDS = 30.0
# How often execute reads the group's CPU and the log's size.
POLL_SECONDS = 1.0


def cpu_budget(unit):
    """The CPU seconds unit may spend: CPU_MARGIN times its measured seconds, at least CPU_FLOOR_SECONDS. Units selected
    by grep (case groups, watcher cases) hold no measured seconds, and have the floor."""
    return max(CPU_FLOOR_SECONDS, CPU_MARGIN * unit.get('measured_seconds', 0))


def group_cpu_seconds(group):
    """The CPU seconds the processes in process group `group` have spent, each one's own and its reaped children's,
    read from Linux's /proc, as the manifest is Linux's. A worker the group's leader forked is in the group, and once
    its parent reaps it, its time moves into that parent's, so a parent waiting on a busy child is never read as
    idle."""
    ticks = 0
    for entry in os.scandir('/proc'):
        if not entry.name.isdigit():
            continue
        try:
            text = Path(entry.path, 'stat').read_text()
        except OSError:
            # The process ended between the listing and the read.
            continue
        # The fields after the command's closing parenthesis, from field 3, state: field 5 is the process group, and 14
        # to 17 are utime, stime, cutime and cstime, in clock ticks.
        fields = text.rsplit(')', 1)[1].split()
        if int(fields[2]) == group:
            ticks += sum(int(value) for value in fields[11:15])
    return ticks / os.sysconf('SC_CLK_TCK')


def execute(command, tree, log, env, seconds, budget, quiet):
    """Run command in its own process group, its output to log, until it exits or a bound ends it: seconds of wall (None
    for no wall limit), budget CPU seconds spent by the group, or quiet seconds with no CPU spent and no output written.
    Returns upstream's exit, 124 when a bound killed it, and the watch: which bound ended it (None when upstream exited
    on its own), the CPU seconds the group spent, and its longest quiet stretch."""
    watch = dict(ended=None, cpu_seconds=0.0, longest_quiet_seconds=0.0)
    before = resource.getrusage(resource.RUSAGE_CHILDREN)
    with log.open('w') as stream:
        started = time.monotonic()
        child = subprocess.Popen(command, cwd=tree, env=env, stdout=stream,
                                 stderr=subprocess.STDOUT, start_new_session=True)
        try:
            deadline = None if seconds is None else started + max(.01, seconds)
            spent, size, active = 0.0, 0, started
            while True:
                now = time.monotonic()
                wait = POLL_SECONDS if deadline is None else min(POLL_SECONDS, max(0, deadline - now))
                try:
                    code = child.wait(timeout=wait)
                    break
                except subprocess.TimeoutExpired:
                    pass
                now = time.monotonic()
                cpu, written = group_cpu_seconds(child.pid), log.stat().st_size
                if cpu > spent or written != size:
                    active = now
                spent, size = max(spent, cpu), written
                watch['cpu_seconds'] = spent
                watch['longest_quiet_seconds'] = max(watch['longest_quiet_seconds'], now - active)
                if deadline is not None and now >= deadline:
                    watch['ended'] = 'wall'
                elif spent > budget:
                    watch['ended'] = 'cpu'
                elif now - active > quiet:
                    watch['ended'] = 'quiet'
                if watch['ended']:
                    code = 124
                    break
        finally:
            try:
                os.killpg(child.pid, signal.SIGKILL)
            except ProcessLookupError:
                pass
            child.wait()
    # Once upstream's leader is reaped, its time and that of every child it reaped are this process's children's, a
    # truer count than the last poll.
    after = resource.getrusage(resource.RUSAGE_CHILDREN)
    reaped = after.ru_utime + after.ru_stime - before.ru_utime - before.ru_stime
    watch['cpu_seconds'] = max(watch['cpu_seconds'], reaped)
    return code, watch


def shard_seconds():
    """A unit's wall limit, or None when it has none of its own: SHARD_CONTRACT's 30 s for a unit run on its own, with
    STAGE3_SHARD_SECONDS unset; or, when a TestShard_ test runs it, what that test sets there. On the line the runner
    bounds each test unit, and the test sets its own deadline less a margin for teardown, so the child is always killed
    before the test is. On a whole-suite run its go test has no deadline and the test sets 0: the unit has no wall
    limit, and its CPU budget and quiet limit (execute) end a hang. A shard measured at 24.7 s alone on 4 CPUs runs
    past 30 s with seven others at an 8-CPU share, so a bound a box hands in would judge the box, never the unit (Adamic
    Loom's ruling on #vrtg2dq)."""
    supplied = os.environ.get('STAGE3_SHARD_SECONDS')
    if not supplied:
        return 30.0
    seconds = float(supplied)
    return None if seconds == 0 else seconds


def remaining(limit, started):
    """What upstream may still run of limit since started, less half a second for the kill, or None, no bound, for a
    unit with no limit of its own."""
    return None if limit is None else limit - 0.5 - (time.monotonic() - started)


def validate_observation(unit, counts, records, paths, failures, code):
    errors = []
    if counts != unit['expect']:
        errors.append(f"counts: expected {unit['expect']}, observed {counts}")
    if names_digest(records) != unit['names_digest']:
        errors.append('selected test identities do not equal this unit inventory')
    if paths != unit['baseline_diffs']:
        errors.append(f"baseline paths: expected {unit['baseline_diffs']}, observed {paths}")
    expected = json.loads((LANE / 'expected.json').read_text())
    wanted = expected['failed_tests'] if unit['expect']['fail'] else []
    if failures != wanted:
        errors.append(f'failure titles: expected {wanted}, observed {failures}')
    if code != (1 if unit['expect']['fail'] else 0):
        errors.append(f'upstream exit: {code}')
    return errors


def ended_early(name, watch, started, limit, budget, quiet):
    """Upstream killed by a bound is an error naming the unit and the bound, before anything reads what it left half
    written."""
    if watch['ended'] == 'wall':
        raise ValueError(f'{name} timed out after {time.monotonic() - started:.1f} seconds, past its {limit:g} second limit')
    if watch['ended'] == 'cpu':
        raise ValueError(f"{name} spent {watch['cpu_seconds']:.1f} CPU seconds, past its {budget:g} CPU second budget")
    if watch['ended'] == 'quiet':
        raise ValueError(f"{name} spent no CPU and wrote no output for {watch['longest_quiet_seconds']:.1f} seconds, "
                         f'past its {quiet:g} second quiet limit')


def check_unit_inputs(unit, plan):
    runtime = runtime_hash()
    if runtime != plan['runtime']:
        raise ValueError('shard harness inputs changed; regenerate the manifest')
    if os.environ.get('STAGE3_ADAPTED_TREE'):
        # The gate owns this product's identity and keys the unit by its reads.
        # Unit sandboxes have node and Python, but need not have npm.
        key = 'stage3-adapted-tree'
    else:
        key, _ = input_key()
    return key, unit_inputs_hash(unit, plan, key, runtime)


# A failed test's error as the report's failure_text carries it, and runManifestShard prints it when the shard fails:
# its message and the top of its stack, so a red that never recurs still says why it failed, while a baseline diff
# thousands of lines long never buries the shard's other failures.
FAILURE_TEXT_LINES = 20
FAILURE_TEXT_CHARACTERS = 2000


def failure_text(record):
    """record's error, a failed test's as upstream's worker or mocha's fail event gives it, cut to FAILURE_TEXT_LINES
    lines and FAILURE_TEXT_CHARACTERS characters, its last line saying so when it's cut."""
    message, stack = record.get('error') or '', record.get('stack') or ''
    # A stack opens with its error's name and message, so a stack holding the message says both.
    lines = (stack if message in stack else message + '\n' + stack).strip().splitlines()
    text = '\n'.join(lines)
    cut = '\n'.join(lines[:FAILURE_TEXT_LINES])[:FAILURE_TEXT_CHARACTERS]
    if cut == text:
        return text
    return cut + f"\n(cut from {len(lines)} {'line' if len(lines) == 1 else 'lines'}, {len(text)} characters)"


def run_unit(name, results, plan=None, mutant_case=None, mutant_content=None, mutant_runner=None):
    started = time.monotonic()
    limit = shard_seconds()
    plan = plan or load_plan()
    unit = next(row for row in plan['units'] if row['name'] == name)
    budget = cpu_budget(unit)
    output = results / name
    output.mkdir(parents=True, exist_ok=False)
    report = dict(name=name, counts={}, errors=[], status='fail')
    try:
        key, inputs_hash = check_unit_inputs(unit, plan)
        report.update(artifact=key, inputs_hash=inputs_hash)
        source, api, phases, modules = adapted_inputs(plan)
        tree = output / 'adapted-tree'
        if mutant_case is not None:
            if mutant_case.is_absolute() or '..' in mutant_case.parts or not mutant_case.is_relative_to('tests/cases'):
                raise ValueError('mutant case must be a relative tests/cases path')
            if mutant_content is None:
                raise ValueError('mutant case requires content')
        make_view(source, tree, mutant_case)
        if modules is not None:
            (tree / 'node_modules').symlink_to(modules, target_is_directory=True)
            # node's ESM loader resolves a module by its real path, so scripts/build/options.mjs reached through the
            # view's link would look for minimist above the product, never in the view's node_modules: the watcher
            # cases' run-prepared.mjs imports from scripts/, so it's the view's own copy.
            (tree / 'scripts').unlink()
            shutil.copytree(source / 'scripts', tree / 'scripts', symlinks=True)
            # A runner holds products read-only, and copytree copies a directory's mode, so the copy's directories are
            # made writable again, or the test's cleanup couldn't remove what's in them.
            for directory, _, _ in os.walk(tree / 'scripts'):
                os.chmod(directory, 0o755)
        if mutant_case is not None:
            import hashlib
            content = mutant_content.read_bytes()
            (tree / mutant_case).write_bytes(content)
            report['mutant'] = dict(case=str(mutant_case), sha256=hashlib.sha256(content).hexdigest())
        if mutant_runner is not None:
            import hashlib
            content = mutant_runner.read_bytes()
            (tree / 'built/local/run.js').write_bytes(content)
            report['mutant'] = dict(case='built/local/run.js', sha256=hashlib.sha256(content).hexdigest())
        oracle = output / 'oracle'
        oracle.mkdir()
        observations = oracle / 'mocha-errors'
        observations.mkdir()
        env = dict(os.environ, NODE_DISABLE_COMPILE_CACHE='1', STAGE3_ERROR_DIR=str(observations),
                   STAGE3_TEST_BUDGETS=str(LANE / 'test-budgets.json'))
        # test-budgets.cjs gives each test test-budgets.json names its own timeout, the same on every tree.
        env['NODE_OPTIONS'] = (env.get('NODE_OPTIONS', '') + ' --require=' + str(LANE.parent / 'oracle/observe-errors.cjs')
                               + ' --require=' + str(LANE.parent / 'oracle/test-budgets.cjs'))
        if 'grep' in unit:
            env['STAGE3_TEST_EVENTS'] = str(oracle / 'events.jsonl')
            env['NODE_OPTIONS'] += ' --require=' + str(LANE.parent / 'oracle/observe-tests.cjs')
            command = ['node', str(LANE.parent / 'oracle/run-prepared.mjs'), str(tree),
                       '--workers=1', '--light=false', '--no-colors',
                       '--runners=unittest', '--tests=' + unit['grep']]
            code, watch = execute(command, tree, oracle / 'tests.log', env, remaining(limit, started), budget,
                                  QUIET_SECONDS)
            report['watch'] = watch
            ended_early(name, watch, started, limit, budget, QUIET_SECONDS)
            events = [json.loads(line) for line in (oracle / 'events.jsonl').read_text().splitlines()]
            records = [dict(row, task=unit['tasks'][0]) for row in events]
            counts = {'pass': sum(row['status'] == 'pass' for row in records),
                      'fail': sum(row['status'] == 'fail' for row in records),
                      'skip': sum(row['status'] == 'pending' for row in records)}
            reporter = test_counts((oracle / 'tests.log').read_text())
            if reporter != dict(passing=counts['pass'], failing=counts['fail'], pending=counts['skip']):
                raise ValueError('upstream reporter and case observation counts disagree')
        else:
            tasks = output / 'tasks.json'
            tasks.write_text(json.dumps(unit['tasks']))
            command = ['node', str(LANE.parent / 'oracle/run-tasks.cjs'), str(tree), str(tasks), str(oracle / 'worker'), '1']
            code, watch = execute(command, tree, oracle / 'tests.log', env, remaining(limit, started), budget,
                                  QUIET_SECONDS)
            report['watch'] = watch
            ended_early(name, watch, started, limit, budget, QUIET_SECONDS)
            rows = [json.loads(line) for line in (oracle / 'worker/tasks.jsonl').read_text().splitlines()]
            if Counter((row['task']['runner'], row['task']['file']) for row in rows) != Counter(
                    (task['runner'], task['file']) for task in unit['tasks']):
                raise ValueError('upstream task union differs from assigned tasks')
            records = [dict(record, task=row['task'], status=status) for row in rows
                       for status, key in [('pass', 'passes'), ('fail', 'errors')] for record in row[key]]
            counts = {'pass': sum(row['passing'] for row in rows), 'fail': sum(len(row['errors']) for row in rows), 'skip': 0}
        (output / 'observations.json').write_text(json.dumps(records) + '\n')
        paths, diff = baseline_diff(tree)
        (oracle / 'baseline.diff').write_text(diff)
        failures = [title(row['name']) for row in records if row['status'] == 'fail']
        report['failure_text'] = [dict(title=title(row['name']), error=failure_text(row))
                                  for row in records if row['status'] == 'fail']
        # Native IPC does not print a reporter summary. Keep original errors and
        # a conventional summary for the unchanged diagnostic parser.
        if 'grep' not in unit:
            text = '\n' + f"  {counts['pass']} passing\n  {counts['fail']} failing\n  {counts['skip']} pending\n"
            for index, row in enumerate(record for record in records if record['status'] == 'fail'):
                text += f"\n  {index + 1}) {title(row['name'])}:\n\n{row['error']}\n{row['stack']}\n"
            with (oracle / 'tests.log').open('a') as stream:
                stream.write(text)
        errors = []
        if name == 'stage3-lane-byte-comparisons':
            os.environ['TSC_ADAPT_TYPESCRIPT'] = str(api)
            sanctioned = json.loads((LANE / 'sanctioned-api.json').read_text())
            errors, report['api'] = api_check(output, sanctioned,
                                             printer_deadline=None if limit is None else started + limit)
        errors += validate_observation(unit, counts, records, paths, failures, code)
        report.update(counts=counts, failed_tests=failures, baseline_diffs=paths,
                      upstream_exit=code, errors=errors, status='fail' if errors else 'pass',
                      producer_phases=phases, command=command)
        details = read_failures((oracle / 'tests.log').read_text(), diff, observations)
        report['failures'] = details
        (output / 'failures.md').write_text(markdown(details))
    except (OSError, ValueError, KeyError, subprocess.CalledProcessError) as error:
        report['errors'].append(str(error))
    report['seconds'] = time.monotonic() - started
    (output / 'report.json').write_text(json.dumps(report, indent=2) + '\n')
    (output / 'verdict.json').write_text(json.dumps(report, indent=2) + '\n')
    said = ['name', 'status', 'counts', 'seconds', 'errors', 'watch']
    print(json.dumps({key: report[key] for key in said if key in report}), flush=True)
    return 0 if report['status'] == 'pass' else 1


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('name')
    parser.add_argument('results')
    parser.add_argument('--mutant-case', type=Path, help='real private case input for failure proofs only')
    parser.add_argument('--mutant-content', type=Path)
    parser.add_argument('--mutant-runner', type=Path, help='private built test input for case-level failure proofs only')
    args = parser.parse_args()
    results = Path(os.path.expandvars(args.results)).resolve()
    if '$' in str(results):
        parser.error('STAGE3_RESULTS is unset')
    raise SystemExit(run_unit(args.name, results, mutant_case=args.mutant_case, mutant_content=args.mutant_content, mutant_runner=args.mutant_runner))
