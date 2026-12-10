#!/usr/bin/env python3
"""Validate census coverage and emit the morning/evening checker/lowering meter."""
import json
from collections import Counter
from html import escape
import re
from pathlib import Path
import os
import sys

from node_readiness import run_roots


MEASUREMENT = 'measured on a checker-rejected program'
ENTRY_MEASUREMENT = 'measured on a checker-clean entry-root program'
REJECTED_ENTRY_MEASUREMENT = 'measured on a checker-rejected entry-root program'

# Shared readers take required steps from the overlay's one Go table, not a second list.
sys.path.insert(0, str(Path(__file__).resolve().parents[1] / 'census/latent'))
from pass_ledger import coverage as pass_coverage, coverage_line, whole_passes_measured, tail_line

# The tsc entry pass's ceiling on the checker's assignable cache: 3.3 times the 299,624 pairs measured at Lower's
# record-sources head on Nov 9 (#ny0c3gb), and well under the checker's 16M cap. A relation call's step budget is
# (16M - size) / 8, so a cache that grows toward the cap starves every later relation until they overflow.
ASSIGNABLE_THRESHOLD = 1_000_000
# The relation report's cache_sizes: each cache's pairs, then flaggedPairs (pairs marked as having spent their budget)
# and ts2859 (the checker's TS2859 diagnostics), either of which past 0 is red (#ferqs8v). Each must be readable.
RELATION_CACHES = ('subtype', 'strictSubtype', 'assignable', 'comparable', 'identity', 'enum', 'flaggedPairs', 'ts2859')


def task_id(value):
    value = value.removeprefix('#')
    # Generated Crockford IDs, or the store's letter-first pretty names.
    return value if re.fullmatch(r'(?:[0-9a-hjkmnp-tv-z]{6,7}|[a-z][a-z0-9]{1,8})', value) else None


def open_task_ids():
    """The caller exports store state; sealed reports never contact the store."""
    path = os.environ.get('STAGE3_METER_OPEN_TASKS')
    if path is None:
        return None
    tasks = set()
    for number, line in enumerate(Path(path).read_text().splitlines(), 1):
        if not line.strip():
            continue
        task = task_id(line.strip())
        if task is None:
            raise ValueError(f'invalid open task ID at {path}:{number}')
        tasks.add(task)
    # An empty file is an authoritative empty set; unreadable files fail loudly.
    return tasks


def reason_owner(reason, owners, open_tasks=None):
    owner = mapped_owner(reason, owners)
    task = task_id(owner.split(' (', 1)[0])
    if task is None:
        return 'OWNER BLANK'
    if open_tasks is None:
        return owner + ' (unchecked)'
    if task not in open_tasks:
        return 'OWNER BLANK'
    return owner


def mapped_owner(reason, owners):
    # Exact assignments override broad families, including variance. Otherwise
    # variance wins over generic prefixes when it occurs inside the reason.
    if reason in owners:
        return owners[reason]
    if ' seen as ' in reason and 'seen as' in owners:
        return owners['seen as']
    for prefix in sorted(owners, key=lambda key: (-len(key), key)):
        if prefix != 'seen as' and reason.startswith(prefix):
            return owners[prefix]
    return 'OWNER BLANK'


def latent_summary(tree, run):
    records = [json.loads(line) for line in (run / 'latent.jsonl').read_text().splitlines()]
    expected = {str(path.resolve()) for path in (tree / 'src/compiler').rglob('*')
                if path.is_file() and path.suffix in ('.ts', '.a')}
    return lowering_summary(records, expected, MEASUREMENT)


def site_where(where):
    # The run's scratch tree sits in front of the source path, so a site reads the same on every box from src/ on.
    # The last src/ is the tree's own: the box's prefix may hold a src directory, the adapted tree nests none.
    return where[where.rindex('/src/') + 1:] if '/src/' in where else where


def latent_time_summary(run):
    path = run / 'latent-times.jsonl'
    if not path.exists():
        return None
    units = [json.loads(line) for line in path.read_text().splitlines()]
    files = {}
    for unit in units:
        name = site_where(unit['file'])
        row = files.setdefault(name, {'file': name, 'wall_seconds': 0, 'cpu_seconds': 0})
        for key in ('wall_seconds', 'cpu_seconds'):
            row[key] += unit[key]
    return {'wall_seconds': sum(unit['wall_seconds'] for unit in units),
            'cpu_seconds': sum(unit['cpu_seconds'] for unit in units),
            'files': sorted(files.values(), key=lambda row: (-row['wall_seconds'], row['file'])),
            'slowest_units': [{'where': site_where(unit['where']),
                               'wall_seconds': unit['wall_seconds'], 'cpu_seconds': unit['cpu_seconds']}
                              for unit in sorted(units, key=lambda row: (-row['wall_seconds'], row['where']))[:10]]}


def latent_time_lines(summary):
    if summary is None:
        return ['', 'no unit times recorded']
    lines = ['', "This box's times, not comparable across boxes: "
             f"{summary['wall_seconds']:.3f} wall seconds; {summary['cpu_seconds']:.3f} CPU seconds.",
             '', '| Slowest files | Wall seconds | CPU seconds |', '| --- | ---: | ---: |']
    for row in summary['files'][:5]:
        lines.append(f"| {row['file']} | {row['wall_seconds']:.3f} | {row['cpu_seconds']:.3f} |")
    return lines


def box_line(box):
    if box is None:
        return 'Box: not recorded.'
    return (f"Box: {box['hostname']}; {box['nproc']} CPUs; quota {box['cpu_quota']}; "
            f"memory {box['total_memory']}; load start {box['loadavg_start']}; "
            f"load end {box.get('loadavg_end', 'not recorded')}.")


def kind_sites(sites, kind):
    return sorted(({'where': site_where(where), 'reason': reason, 'text': text}
                   for site_kind, where, reason, text in sites if site_kind == kind),
                  key=lambda site: (site['where'], site['reason'], site['text']))


def measured_format(records):
    # Historical records predate the declaration; preserve their actual ES default.
    values = {record.get('module_format', 'EcmaScript') for record in records}
    if len(values) != 1 or not values <= {'EcmaScript', 'CommonJSBundle'}:
        raise ValueError('inconsistent or invalid census module_format')
    return values.pop()


def site_lines(summary):
    lines = []
    for kind in ('panic', 'error'):
        for site in summary[kind + '_sites']:
            text = (site['reason'] + ', ' + site['text']).replace('\n', ' ')
            lines.append(f"- {kind} `{site['where']}`: {text}")
    return lines


def lowering_summary(records, expected, measurement):
    if not records or records[0].get('measurement') != measurement or records[0].get('status') != 'measurement':
        raise ValueError('invalid latent measurement header')
    reports = [i for i, row in enumerate(records) if row.get('status') == 'relation_report']
    trailer = None
    if reports:
        if reports != [len(records) - 1]:
            raise ValueError('relation_report must occur exactly once, at the end')
        trailer = records[-1]
        relation = trailer.get('relation_overflow', {})
        if trailer.get('measurement') != measurement or any(not isinstance(relation.get(key), str) for key in ('after_load', 'end')):
            raise ValueError('invalid latent relation report')
        records = records[:-1]
    seen = set()
    sites = set()
    events = 0
    for record in records[1:]:
        name = str(Path(record['file']).resolve())
        if name not in expected or name in seen or record.get('measurement') != measurement:
            raise ValueError('invalid or duplicate latent census file')
        seen.add(name)
    for record in [*records[1:], *([trailer] if trailer else [])]:
        for finding in record.get('findings') or []:
            if finding.get('measurement') != measurement or finding['kind'] not in ('NotYet', 'Refused', 'SkippedDependency', 'error', 'panic', 'Boundary'):
                raise ValueError('invalid latent finding')
            if finding.get('phase') == 'tail':
                continue # Separate partial-tail observations never change body-lowering totals.
            sites.add(tuple(finding[key] for key in ('kind', 'where', 'reason', 'text')))
            events += 1
    if seen != expected:
        raise ValueError('latent census coverage incomplete' + ('' if trailer else '; relation report missing: run did not complete; end answer unavailable'))
    counts = Counter(site[0] for site in sites)
    reasons = Counter((site[0], site[2]) for site in sites if site[0] in ('NotYet', 'Refused'))
    ranked = sorted(reasons, key=lambda key: (-reasons[key], key))
    owners = json.loads(Path(__file__).with_name('owners.json').read_text())
    open_tasks = open_task_ids()
    groups = {}
    for (kind, reason), count in reasons.items():
        row = groups.setdefault(reason, {'reason': reason, 'owner': reason_owner(reason, owners, open_tasks),
                                         'NotYet': 0, 'Refused': 0, 'count': 0})
        row[kind] += count
        row['count'] += count
    reason_rows = sorted(groups.values(), key=lambda row: (-row['count'], row['reason']))
    return {
        'measurement': measurement,
        'module_format': measured_format(records[:1]),
        **pass_coverage(records[1:]),
        'relation_report_complete': trailer is not None,
        'relation_overflow': trailer['relation_overflow'] if trailer else None,
        'checker_rejected': records[0]['checker_rejected'],
        'count_definition': 'unique (kind, where, reason, text) sites across all attempts',
        'totals': {kind: counts[kind] for kind in ('NotYet', 'Refused', 'SkippedDependency', 'error', 'panic')},
        'per_reason': {kind + ': ' + reason: reasons[kind, reason] for kind, reason in sorted(reasons)},
        # The per-site records stay out of committed runs, so the report names each site the totals count.
        'panic_sites': kind_sites(sites, 'panic'),
        'error_sites': kind_sites(sites, 'error'),
        'reason_rows': reason_rows,
        'unowned_reasons': [row for row in reason_rows if row['owner'] == 'OWNER BLANK'],
        'top_reasons': [{'kind': kind, 'reason': reason, 'count': reasons[kind, reason], 'owner': reason_owner(reason, owners, open_tasks)}
                        for kind, reason in ranked[:10]],
        'source_files': len(seen),
        'recorded_events': events,
        'latent_mode': records[0].get('latent_mode', 'first-error'),
        'boundaries': counts['Boundary'],
        'excluded_nested_functions': [dict(unit, file=record['file'], bytes=unit.get('body_end',0)-unit.get('body_start',0))
                                      for record in records[1:] for unit in record.get('units',[])
                                      if unit.get('depth',0)>0 and unit['status']=='split_checker_body'],
    }


def entry_summary(tree, run):
    entry = (tree / 'src/tsc/tsc.ts').resolve()
    if not entry.is_file():
        raise ValueError(f'tsc entry missing: {entry}')
    records = [json.loads(line) for line in (run / 'census.jsonl').read_text().splitlines()]
    # A single file produces its ordinary per-file and aggregate observations.
    if len(records) != 2 or any(record.get('roots') != [str(entry)] for record in records):
        raise ValueError('invalid tsc entry census roots or coverage')
    comparable = [{key: value for key, value in record.items() if key != 'seconds'} for record in records]
    if comparable[0] != comparable[1]:
        raise ValueError('tsc entry observations disagree')
    record = records[-1]
    if record.get('kind') not in ('accepted', 'checker', 'NotYet', 'Refused'):
        raise ValueError('invalid tsc entry checker outcome: ' + str(record.get('kind')))
    checked = record['kind'] != 'checker'
    diagnostics = record.get('diagnostics', [])
    if (checked and diagnostics) or (not checked and not diagnostics):
        raise ValueError('tsc entry checker outcome disagrees with diagnostics')
    latent = [json.loads(line) for line in (run / 'latent.jsonl').read_text().splitlines()]
    if not latent or latent[0].get('roots') != [str(entry)]:
        raise ValueError('invalid tsc entry lowering roots')
    header = latent[0]
    module_format = measured_format([*records, header])
    if header.get('checker_rejected') != (not checked) or sorted(header.get('diagnostics', [])) != sorted(diagnostics):
        raise ValueError('tsc entry checker and lowering diagnostics disagree')
    result = {'module_format': module_format, 'root': 'src/tsc/tsc.ts', 'checker_whole_program': checked,
              'whole_program_diagnostics': len(diagnostics), 'diagnostics': diagnostics,
              'outcome': record['kind'], 'lowering_attempted': checked, 'lowering_census': None}
    if not checked and header.get('latent_mode') != 'full':
        if len(latent) != 1 or header.get('status') != 'blocked':
            raise ValueError('tsc entry lowering ran despite checker diagnostics')
        return result
    sources = header.get('sources', [])
    expected = {str(Path(name).resolve()) for name in sources}
    if len(expected) != len(sources) or str(entry) not in expected or any(not Path(name).is_file() for name in expected):
        raise ValueError('invalid tsc entry resolved reach')
    measurement = ENTRY_MEASUREMENT if checked else REJECTED_ENTRY_MEASUREMENT
    result['lowering_census'] = lowering_summary(latent, expected, measurement)
    result['measurement_attempted'] = True
    return result


def relation_budget(entry):
    """The tsc entry pass's relation caches against the budget. Only a complete, readable report under it is ok."""
    summary = entry['lowering_census']
    verdict = {'status': 'unknown', 'assignable': None, 'threshold': ASSIGNABLE_THRESHOLD, 'overflow_marked': False}
    if summary is None:
        return dict(verdict, why='entry lowering blocked by checker diagnostics, so no relation report')
    if not summary['relation_report_complete']:
        return dict(verdict, why='relation report missing: run limited or did not complete')
    relation = summary['relation_overflow']
    sizes = relation.get('cache_sizes')
    verdict['overflow_marked'] = relation['end'] != ''
    red = ['the checker holds an overflowed relation at the end: ' + relation['end']] if verdict['overflow_marked'] else []
    if isinstance(sizes, dict) and sizes:
        # A cache the driver couldn't read is -1; one missing or malformed reads the same, which fails closed.
        unread = [name for name in RELATION_CACHES if type(sizes.get(name)) is not int or sizes[name] < 0]
        if unread:
            red.append('unreadable relation caches: ' + ', '.join(unread))
        if 'assignable' not in unread:
            verdict['assignable'] = sizes['assignable']
            if sizes['assignable'] > ASSIGNABLE_THRESHOLD:
                red.append(f"assignable cache {sizes['assignable']:,} pairs, past {ASSIGNABLE_THRESHOLD:,}")
        for name, what in (('flaggedPairs', 'pairs flagged as overflowed'), ('ts2859', 'TS2859 diagnostics')):
            if name not in unread and sizes[name] > 0:
                red.append(f'{sizes[name]:,} {what}')
    if red:
        return dict(verdict, status='red', why='; '.join(red))
    if not isinstance(sizes, dict) or not sizes:
        return dict(verdict, why='relation report has no cache sizes')
    return dict(verdict, status='ok', why=f"assignable cache {sizes['assignable']:,} pairs, within {ASSIGNABLE_THRESHOLD:,}")


def relation_budget_line(entry):
    verdict = relation_budget(entry)
    assignable = 'unread' if verdict['assignable'] is None else f"{verdict['assignable']:,}"
    return f"Relation budget: {verdict['status']}; assignable {assignable} of {verdict['threshold']:,} pairs; {verdict['why']}.".replace('\n', ' ')


def relation_lines(summary):
    return [] if summary['relation_report_complete'] else ['Relation report missing: run did not complete; end answer unavailable.']


def entry_table(label, entry):
    summary = entry['lowering_census']
    if summary is None:
        return ['', relation_budget_line(entry), f'tsc entry body lowering, {label}: blocked by checker diagnostics.']
    lines = ['', relation_budget_line(entry), f"tsc entry body lowering, {label}: {summary['measurement']}.", f"Module format: {summary.get('module_format', 'EcmaScript')}.", *relation_lines(summary), coverage_line(summary), tail_line(summary),
             f"Resolved source files: {summary['source_files']}; "
             f"NotYet: {summary['totals']['NotYet']}; Refused: {summary['totals']['Refused']}.",
             f"Errors: {summary['totals']['error']}; panics: {summary['totals']['panic']}; "
             f"skipped dependencies: {summary['totals']['SkippedDependency']}.", *site_lines(summary), '',
             '| Reason | Owner | NotYet | Refused | Total |', '| --- | --- | ---: | ---: | ---: |']
    for row in summary['reason_rows'][:10]:
        reason = escape(row['reason']).replace('|', '&#124;').replace('\n', ' ')
        lines.append(f"| {reason} | {row['owner']} | {row['NotYet']} | {row['Refused']} | {row['count']} |")
    if not summary['reason_rows']:
        lines.append('| No NotYet or Refused findings | | 0 | 0 | 0 |')
    lines += ['', 'Counts cover the entry root and its resolved implementation dependencies, excluding declarations.',
              'Errors and panics are retained separately in JSON. This census does not establish native output.']
    return lines


def latent_table(label, summary):
    totals = summary['totals']
    lines = ['', f"Latent body lowering, {label}: {MEASUREMENT}. Module format: {summary.get('module_format', 'EcmaScript')}.", *relation_lines(summary), coverage_line(summary), tail_line(summary),
             f"NotYet: {totals['NotYet']}; Refused: {totals['Refused']}.",
             f"Recovery boundaries: {summary['boundaries']}; named nested checker exclusions: {len(summary['excluded_nested_functions'])}.",
             f"Errors: {totals['error']}; panics: {totals['panic']}.", *site_lines(summary), '',
             '| Reason | Owner | NotYet | Refused | Total |', '| --- | --- | ---: | ---: | ---: |']
    for item in summary['reason_rows'][:10]:
        reason = escape(item['reason']).replace('|', '&#124;').replace('\n', ' ')
        lines.append(f"| {reason} | {item['owner']} | {item['NotYet']} | {item['Refused']} | {item['count']} |")
    if not summary['top_reasons']:
        lines.append('| No NotYet or Refused findings | | 0 | 0 | 0 |')
    lines += ['', 'Counts are unique finding sites, not attempt events. Skipped dependencies, errors and panics',
              'are retained separately in JSON. This measurement does not establish successful lowering or native output.']
    return lines


def unowned_table(trees):
    rows = {}
    for label, tree in trees.items():
        for item in tree['latent_lowering']['unowned_reasons']:
            row = rows.setdefault(item['reason'], {'reason': item['reason'], 'owner': 'OWNER BLANK',
                                                  'main_NotYet': 0, 'main_Refused': 0,
                                                  'area_NotYet': 0, 'area_Refused': 0})
            for kind in ('NotYet', 'Refused'):
                row[label + '_' + kind] = item[kind]
    def count(row):
        return max(row['main_NotYet'] + row['main_Refused'], row['area_NotYet'] + row['area_Refused'])
    ordered = sorted(rows.values(), key=lambda row: (-count(row), row['reason']))
    visible = [row for row in ordered if count(row) >= 10]
    tail = [row for row in ordered if count(row) < 10]
    lines = ['', '### Unowned', '', MEASUREMENT + '.',
             'OWNER BLANK rows go to @system_adamic. Counts are grouped by exact reason.', '']
    def table(items):
        result = ['| Reason | Owner | Main NotYet | Main Refused | Area NotYet | Area Refused |',
                  '| --- | --- | ---: | ---: | ---: | ---: |']
        for row in items:
            reason = escape(row['reason']).replace('|', '&#124;').replace('\n', ' ')
            result.append(f"| {reason} | OWNER BLANK | {row['main_NotYet']} | {row['main_Refused']} | {row['area_NotYet']} | {row['area_Refused']} |")
        return result
    if visible:
        lines += table(visible)
    else:
        lines.append('No unowned reasons with at least 10 sites on either tree.')
    tail_sites = sum(row[key] for row in tail for key in
                     ('main_NotYet', 'main_Refused', 'area_NotYet', 'area_Refused'))
    lines += ['', f'{len(tail)} more unowned reasons, {tail_sites} sites in all']
    return ordered, lines


READINESS_REASONS = {
    'reading an enum before its runtime initialization; move the call after the enum declaration',
    'a namespace read before runtime initialization, directly or through a reachable call; move that read or call after the namespace declaration',
}


def stop_file(where):
    return str(Path(where.rsplit(':', 2)[0]).resolve())


def root_order_checks(tree, run, records):
    """Use the entry's attempted units and all its finding locations, never root attribution."""
    path = run / 'tsc/latent.jsonl'
    if not path.exists():
        return []
    entry = entry_summary(tree, run / 'tsc')
    if entry['lowering_census'] is None:
        return []
    latent = [json.loads(line) for line in path.read_text().splitlines()]
    attempted = {str(Path(row['file']).resolve()) for row in latent[1:]
                 if any(unit['status'] in ('attempted', 'panic', 'speculative')
                        for unit in row.get('units', []))}
    readiness = {stop_file(finding['where']) for row in latent[1:]
                 for finding in row.get('findings') or []
                 if finding.get('phase') != 'tail' and finding['reason'] in READINESS_REASONS}
    candidates = [row for row in records if len(row['roots']) == 1
                  and row['kind'] in ('NotYet', 'Refused') and row.get('reason') in READINESS_REASONS
                  and stop_file(row['where']) in attempted - readiness]
    probes = run_roots(tree, [row['roots'][0] for row in candidates], run / 'node-readiness')
    checks = []
    for row in candidates:
        root = str(Path(row['roots'][0]).resolve())
        probe = probes[root]
        program = {str(Path(name).resolve()) for name in probe.get('program_files', [])}
        complete = probe.get('program_files_complete', False) and root in program
        # A source-file list is not an ES-module evaluation order. Use the allowed
        # fallback explicitly: source path, numeric line/column, then stream order.
        findings = [finding for record in latent[1:] for finding in record.get('findings') or []
                    if record.get('status') == 'relation_report' or stop_file(finding['where']) in program]
        tail_findings = [finding for finding in findings if finding.get('phase') == 'tail']
        findings = [finding for finding in findings if finding.get('phase') != 'tail']
        findings.sort(key=lambda finding: ('', 0, 0) if finding['where'] == 'program' else
                      (site_where(stop_file(finding['where'])),
                       *map(int, finding['where'].rsplit(':', 2)[1:])))
        first = findings[0] if findings else None
        program_units = [unit for record in latent[1:] if record.get('file') in program
                         for unit in record.get('units', [])
                         if unit.get('status') in ('attempted', 'panic', 'speculative')]
        checks.append({'root': site_where(root), 'where': site_where(row['where']),
                       'reason': row['reason'], 'node': probe,
                       'entry_program_attempted': complete and program <= attempted,
                       'entry_unattempted_sources': sorted(site_where(name) for name in program - attempted),
                       'entry_whole_program_passes_measured': complete and program <= attempted
                           and bool(program_units) and all(whole_passes_measured(unit) for unit in program_units),
                       'entry_next_stop': None if first is None else {
                           'kind': first['kind'], 'where': site_where(first['where']),
                           'reason': first['reason'], 'source': 'entry census',
                           'order': 'program relation report' if first['where'] == 'program' else 'source order'}})
        if tail_findings:
            checks[-1]['entry_tail_stops'] = [dict(kind=finding['kind'], pass_name=finding.get('pass', 'unknown'),
                                                   where=site_where(finding['where']), reason=finding['reason'])
                                               for finding in tail_findings]
    return checks


def artifact_lowers_body(artifact):
    return artifact['entry_program_attempted'] and artifact['entry_next_stop'] is None


def artifact_lowers_whole(artifact):
    return (artifact_lowers_body(artifact) and not artifact.get('entry_tail_stops')
            and artifact.get('entry_whole_program_passes_measured', False))


def root_order_table(label, result):
    totals = result['totals']
    lines = ['', f"Lowering, {label}: {totals['lowering']}/{totals['source_files']}; "
             f"root-order artifacts: {len(result.get('root_order_artifacts', []))}.",
             '', '| Root | Stop | Reason | Node result | Classification | Program result from entry census |',
             '| --- | --- | --- | --- | --- | --- |']
    for row in result.get('readiness_node_checks', []):
        node = row['node']
        outcome = ('Node throws here as well' if node['throws'] else
                   'Node runs clean' if node['exit'] == 0 else 'Node probe inconclusive')
        outcome += f"; exit {node['exit']}; {node['first_error']}"
        classification = 'root-order artifact' if node['throws'] else 'counts against root file'
        entry_result = ''
        if node['throws']:
            stop = row['entry_next_stop']
            if stop is not None:
                entry_result = f"{stop['kind']} {stop['where']}: {stop['reason']} (read from the entry census; {stop['order']})"
            elif row['entry_program_attempted'] and row.get('entry_tail_stops'):
                tail = row['entry_tail_stops'][0]
                entry_result = (f"body lowering only; scoped tail stop {tail['pass_name']}: {tail['reason']}; "
                                'whole-program passes unmeasured')
            elif row['entry_program_attempted']:
                entry_result = ('all program files attempted; no findings; lowers whole' if artifact_lowers_whole(row)
                                else 'all program files attempted; no findings; body lowering only; whole-program passes unmeasured')
            else:
                entry_result = 'program reach unavailable or units not attempted; lowering unproven'
        cells = [row['root'], row['where'], row['reason'], outcome, classification, entry_result]
        lines.append('| ' + ' | '.join(escape(cell).replace('|', '&#124;').replace('\n', ' ')
                                      for cell in cells) + ' |')
    if not result.get('readiness_node_checks', []):
        lines.append('| No qualifying readiness stops | | | | | |')
    return lines


def report(tree, run, stamp, compiler_commit=None):
    compiler_commit = compiler_commit or os.environ.get('STAGE3_METER_COMMIT')
    if not compiler_commit or not re.fullmatch(r'[0-9a-f]{40}', compiler_commit):
        raise ValueError('a full compiler commit is required (argument or STAGE3_METER_COMMIT)')
    compiler = tree / 'src/compiler'
    expected = {str(path.resolve()): path for path in compiler.rglob('*') if path.is_file()}
    records = [json.loads(line) for line in (run / 'census.jsonl').read_text().splitlines()]
    # A root imports other files. Attribute diagnostics to their primary location,
    # never to the root that happened to load them or to an elaboration line.
    located = {}
    unlocated = set()
    external = set()
    for record in records:
        for diagnostic in record.get('diagnostics', []):
            match = re.match(r'^(.+?):[0-9]+:[0-9]+: error TS[0-9]+:', diagnostic)
            if match is None:
                if not diagnostic.startswith('error TS'):
                    raise ValueError(f'unrecognized diagnostic format: {diagnostic}')
                unlocated.add(diagnostic)
                continue
            name = str(Path(match[1]).resolve())
            if name in expected:
                located.setdefault(name, set()).add(diagnostic)
            else:
                external.add(diagnostic)
    rows = {}
    whole = None
    sources = sorted(name for name in expected if Path(name).suffix in ('.ts', '.a'))
    for record in records:
        roots = [str(Path(root).resolve()) for root in record['roots']]
        if len(roots) != 1:
            if whole is not None or sorted(roots) != sources:
                raise ValueError('invalid or duplicate whole-program census record')
            whole = record
            continue
        name = roots[0]
        if name not in expected or name in rows:
            raise ValueError(f'unexpected or duplicate census file: {name}')
        kind = record['kind']
        if kind not in ('accepted', 'checker', 'Refused', 'NotYet', 'error'):
            raise ValueError(f'unknown census kind: {kind}')
        checked = kind in ('accepted', 'Refused', 'NotYet')
        rows[name] = {
            'file': str(expected[name].relative_to(tree)),
            'source': Path(name).suffix in ('.ts', '.a'),
            'checker': checked,
            'checker_whole_program': checked,
            'checker_own_file': Path(name).suffix in ('.ts', '.a') and kind != 'error' and name not in located,
            'own_file_diagnostics': len(located.get(name, set())),
            'lowering': kind == 'accepted',
            'lowering_attempted': checked,
            'outcome': kind,
        }
    if set(rows) != set(expected) or whole is None:
        raise ValueError('census coverage incomplete: per-file or whole-program rows missing')
    checks = root_order_checks(tree, run, records)
    artifacts = [row for row in checks if row['node']['throws']]
    artifact_roots = {row['root']: row for row in artifacts}
    for row in rows.values():
        if row['file'] in artifact_roots:
            artifact = artifact_roots[row['file']]
            # An ordinary root's row is production lower.Lower whole (measure/typescript/census/tool/main.go).
            # An artifact root's comes from the entry census, so it needs its whole-program passes too.
            row['lowering'] = artifact_lowers_whole(artifact)
            row['lowering_stop'] = artifact['entry_next_stop']
            row['lowering_evidence'] = 'entry census'
    files = [rows[name] for name in sorted(rows)]
    totals = {
        'files': len(files),
        'source_files': sum(row['source'] for row in files),
        'checker': sum(row['checker'] for row in files),
        'lowering': sum(row['lowering'] for row in files),
        'checker_whole_program': sum(row['checker_whole_program'] for row in files),
        'checker_own_file': sum(row['checker_own_file'] for row in files),
    }
    result = {
        'module_format': measured_format(records),
        'timestamp_utc': stamp,
        'adamic_commit': compiler_commit,
        'profile': 'unmodified stage 0 checker options and prelude',
        'adapted_tree': str(tree),
        'unlocated_diagnostics': len(unlocated),
        'external_diagnostics': len(external),
        'files': files,
        'root_order_artifacts': artifacts,
        'readiness_node_checks': checks,
        'totals': totals,
        'whole_program': {key: value for key, value in whole.items() if key != 'diagnostics'},
        'whole_program_diagnostics': len(whole.get('diagnostics', [])),
    }
    (run / 'report.json').write_text(json.dumps(result, indent=2) + '\n')
    lines = [f"Whole program: {totals['checker_whole_program']}/{totals['source_files']}",
             f"Own file: {totals['checker_own_file']}/{totals['source_files']}", f"Module format: {result['module_format']}", '',
             f'Stage 3 meter {stamp}', '', '| File | Whole program | Own file | Lowering |',
             '| --- | --- | --- | --- |']
    for row in files:
        lowering = 'pass' if row['lowering'] else 'fail' if row['lowering_attempted'] else 'blocked'
        lines.append(f"| {row['file']} | {'pass' if row['checker'] else 'fail'} | {'pass' if row['checker_own_file'] else 'fail'} | {lowering} |")
    lines += ['', f"Checker: {totals['checker']}/{totals['source_files']} source files. "
              f"Lowering: {totals['lowering']}/{totals['source_files']} source files.",
              f"All files: {totals['files']}; JSON inputs fail the source-extension gate.",
              'Blocked means lowering was not attempted because the checker/input gate failed.', '']
    lines += root_order_table('file roots', result)
    # The file ends on its last table row's newline, so report_pair's appended section opens on a blank line
    # rather than continuing the table.
    (run / 'report.md').write_text('\n'.join(lines) + '\n')
    return result


def write_readme(run, result, committed_runs):
    """Compare against the latest earlier paired report in the supplied snapshot."""
    committed_runs = Path(committed_runs)
    if not committed_runs.is_dir():
        raise ValueError('committed runs directory is required')
    candidates = []
    for path in committed_runs.rglob('report.json'):
        if path.parent.resolve() == run.resolve() or path.parent.name >= run.name:
            continue
        old = json.loads(path.read_text())
        if 'trees' in old:
            candidates.append((path.parent.name, old))
    previous = max(candidates, default=None, key=lambda item: item[0])
    lines = ['# Stage 3 meter ' + result['timestamp_utc'], '',
             'The area label repeats the pinned main tree for reporter compatibility.', '',
             '| Run | Main SHA | Whole program | Own file | Lowering | tsc entry diagnostics |',
             '| --- | --- | ---: | ---: | ---: | ---: |']
    observations = [('Current', result)]
    if previous:
        observations.append((previous[0], previous[1]))
    for label, observation in observations:
        tree = observation['trees']['main']
        totals = tree['totals']
        counts = [str(totals[key]) + '/' + str(totals['source_files'])
                  for key in ('checker_whole_program', 'checker_own_file', 'lowering')]
        lines.append('| ' + ' | '.join([label, tree['tree_commit'], *counts,
                                      str(tree['tsc_entry']['whole_program_diagnostics'])]) + ' |')
    if not previous:
        lines += ['', 'No previous committed paired run was found.']
    lines += root_order_table('main', result['trees']['main'])
    lines += ['', 'For artifact roots, lowering requires attempted units in every program source, no entry-census finding in the program, and the whole-program passes of every unit measured. No native output is claimed.', '']
    (run / 'README.md').write_text('\n'.join(lines))


def report_pair(main_tree, area_tree, run, stamp, main_commit, area_commit, committed_runs, compiler_commit=None):
    metadata_path = run / 'compiler-mode.json'
    metadata = json.loads(metadata_path.read_text()) if metadata_path.exists() else None
    mode = metadata['mode'] if metadata else 'single'
    if mode not in ('single', 'per-ref'):
        raise ValueError('invalid compiler mode')
    if metadata:
        commits = metadata['commits']
        if set(commits) != {'main', 'area'} or any(not re.fullmatch(r'[0-9a-f]{40}', sha) for sha in commits.values()):
            raise ValueError('invalid compiler commits')
        if mode == 'per-ref' and commits != {'main': main_commit, 'area': area_commit}:
            raise ValueError('per-ref compiler commits do not match source pins')
        if mode == 'single' and commits['main'] != commits['area']:
            raise ValueError('single compiler commits differ')
    trees = {}
    for label, tree, commit in [('main', main_tree, main_commit), ('area', area_tree, area_commit)]:
        trees[label] = report(tree, run / label, stamp, metadata['commits'][label] if metadata else compiler_commit)
        trees[label]['tree_ref'] = 'origin/main' if main_commit == area_commit or label == 'main' else 'origin/area/stage3'
        trees[label]['tree_commit'] = commit
        trees[label]['latent_lowering'] = latent_summary(tree, run / label)
        trees[label]['latent_time'] = latent_time_summary(run / label)
        trees[label]['tsc_entry'] = entry_summary(tree, run / label / 'tsc')
        formats = {trees[label]['module_format'], trees[label]['latent_lowering']['module_format'], trees[label]['tsc_entry']['module_format']}
        if len(formats) != 1:
            raise ValueError('ordinary, latent and entry census module_format disagree')
        if metadata and 'latent_mode' in metadata:
            if trees[label]['latent_lowering']['latent_mode'] != metadata['latent_mode']:
                raise ValueError('latent overlay mode does not match requested mode')
            entry_census=trees[label]['tsc_entry']['lowering_census']
            if entry_census and entry_census['latent_mode'] != metadata['latent_mode']:
                raise ValueError('entry overlay mode does not match requested mode')
        with (run / label / 'report.md').open('a') as output:
            output.write('\n'.join(entry_table(label, trees[label]['tsc_entry']) +
                                   latent_table(label, trees[label]['latent_lowering']) +
                                   latent_time_lines(trees[label]['latent_time'])) + '\n')
        (run / label / 'report.json').write_text(json.dumps(trees[label], indent=2) + '\n')
    # Preserve the existing area's single-tree fields for JSON consumers.
    unowned, unowned_lines = unowned_table(trees)
    box_path = run / 'box.json'
    box = json.loads(box_path.read_text()) if box_path.exists() else None
    # Main is the measured tree; twice-daily.sh's exit reads this verdict once the record is whole.
    result = dict(trees['area'], trees=trees, unowned_reasons=unowned, compiler_mode=mode, box=box,
                  relation_budget=relation_budget(trees['main']['tsc_entry']))
    (run / 'report.json').write_text(json.dumps(result, indent=2) + '\n')
    lines = []
    for key, title in [('checker_whole_program', 'Whole program'), ('checker_own_file', 'Own file')]:
        values = [f"{label}: {trees[label]['totals'][key]}/{trees[label]['totals']['source_files']}" for label in trees]
        lines.append(f"{title}: " + '; '.join(values))
    lines.append('Module format: ' + '; '.join(f"{label}: {tree['module_format']}" for label, tree in trees.items()))
    lines.append('tsc entry: ' + '; '.join(f"{label}: {'pass' if tree['tsc_entry']['checker_whole_program'] else 'fail'}"
                                        for label, tree in trees.items()))
    lines.append('tsc entry diagnostics: ' + '; '.join(f"{label}: {tree['tsc_entry']['whole_program_diagnostics']}"
                                                    for label, tree in trees.items()))
    if mode == 'single':
        compilers = f"Both measured with Adamic {result['adamic_commit']} and ordinary stage 0 options."
    else:
        compilers = (f"Main measured with Adamic {trees['main']['adamic_commit']}; "
                     f"area measured with Adamic {trees['area']['adamic_commit']}. "
                     'Each compiler is built from its pinned ref with ordinary stage 0 options.')
    lines += ['', f'Stage 3 meter {stamp}', box_line(box), '',
              f'Main: origin/main at {main_commit}. Area compatibility label at {area_commit}.',
              compilers, '',
              '| File | Main whole program | Main own file | Area whole program | Area own file |',
              '| --- | --- | --- | --- | --- |']
    rows = {label: {row['file']: row for row in tree['files']} for label, tree in trees.items()}
    for name in sorted(set(rows['main']) | set(rows['area'])):
        cells = []
        for label in trees:
            row = rows[label].get(name)
            for key in ['checker_whole_program', 'checker_own_file']:
                cells.append('absent' if row is None else 'pass' if row[key] else 'fail')
        lines.append('| ' + ' | '.join([name, *cells]) + ' |')
    for label in trees:
        lines += root_order_table(label, trees[label])
        lines += entry_table(label, trees[label]['tsc_entry'])
    lines += unowned_lines
    for label in trees:
        lines += latent_table(label, trees[label]['latent_lowering'])
        lines += latent_time_lines(trees[label]['latent_time'])
    lines += ['', 'Whole program includes imported diagnostics. Own file uses the primary diagnostic location.',
              'Global and external diagnostics are counted separately in JSON; they have no compiler-file location.',
              'Non-source inputs fail the extension gate and are excluded from source denominators.', '']
    (run / 'report.md').write_text('\n'.join(lines))
    write_readme(run, result, committed_runs)
    return result


if __name__ == '__main__':
    if len(sys.argv) == 4 and sys.argv[1] == '--root-order-only':
        tree, run = (Path(value).resolve() for value in sys.argv[2:])
        records = [json.loads(line) for line in (run / 'census.jsonl').read_text().splitlines()]
        checks = root_order_checks(tree, run, records)
        artifacts = [row for row in checks if row['node']['throws']]
        roots = [row for row in records if len(row['roots']) == 1
                 and Path(row['roots'][0]).suffix in ('.ts', '.a')]
        result = {'readiness_node_checks': checks, 'root_order_artifacts': artifacts,
                  'totals': {'lowering': sum(row['kind'] == 'accepted' for row in roots)
                                         + sum(artifact_lowers_whole(row) for row in artifacts),
                             'source_files': len(roots)}}
        (run / 'root-order.json').write_text(json.dumps(result, indent=2) + '\n')
        lines = ['Recorded roots only; census coverage is not asserted.'] + root_order_table('recorded roots', result)
        (run / 'root-order.md').write_text('\n'.join(lines) + '\n')
        print('\n'.join(lines))
    elif len(sys.argv) in (4, 5):
        report(Path(sys.argv[1]).resolve(), Path(sys.argv[2]).resolve(), sys.argv[3],
               sys.argv[4] if len(sys.argv) == 5 else None)
    else:
        report_pair(Path(sys.argv[1]).resolve(), Path(sys.argv[2]).resolve(),
                    Path(sys.argv[3]).resolve(), *sys.argv[4:8], compiler_commit=os.environ.get('STAGE3_METER_COMMIT'))
