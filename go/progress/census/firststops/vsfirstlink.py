"""Where the first-stop census and the first link disagree: one commit's two measures of tsc, read site by site.

Usage: python3 -I vsfirstlink.py [--allow-failed-door] [--allow-other-commits] <first-stop log> <first-link log>

The first-stop log is run.sh's beside this file, read in its entry pass only, since that pass lowers the same program
as the first link, rooted at src/tsc/tsc.ts. It is read only whole: one VERDICT PASS line, one UNITS line for the entry
pass, and the FS lines right before that UNITS line, with it, hash to the sha256 run.sh printed for
entry.firststops.tsv.

The first-link log is go/progress/firstlink/run.sh's. Its firstlink.json is the JSON object on the lines after the line
`== firstlink.json`, read only when it parses, its total counts its traps, and its sha256 is the log's REPORT-SHA256.
The log must end VERDICT PASS. --allow-failed-door takes a VERDICT FAIL log whose firstlink.json parsed, with a
warning line first. Both logs must be from one adamic commit, CENSUS-SHA and ADAMIC-SHA; --allow-other-commits reads
two commits' logs with a warning line, so the numbers check the format and nothing else.

Rules. A site loses a leading src/, so the census's src/compiler/x.ts:1:2 reads as the first link's compiler/x.ts:1:2,
and two sites agree only on file, line and column alike. A trap is firm when it is neither Suspect nor Echo. A trap's
unit is its Unit's last dotted name in its Unit's file. The Unit names its file by base name only, so the file is read
with the Site's directories when the Site sits in a file of that name, and matched by base name when not. A census unit
with no name (a variable statement) matches no trap.
Every census first-stop site is in exactly one of: agree, a firm trap sits there; suspect-only, only suspect or echo
traps sit there, which never counts as agreement; (a) census-only, no trap sits there. Each (a) row says whether a firm
trap sits anywhere in the same unit. A firm trap at no census site is sorted by its phase: (b) first-link-only for
Signature, Statics, Body and Statement (report.py's body phases but Refusal), split into behind-a-census-stop when its
unit is a census stopping unit and census-reads-clear-or-unmatched when not; a Refusal is counted on its own line.
Whole-program passes are every firm trap in any other phase, wherever it sits, counted by phase and listed apart: the
census lowers one unit at a time and runs none of them, so they are its known blind spots.
"""

import argparse
import collections
from hashlib import sha256
import json
from pathlib import Path
import re
import sys

sys.dont_write_bytecode = True

# report.py's BODY_PHASES less Refusal: the phases one unit's lowering reaches, which the census runs too.
unitPhases = {'Signature', 'Statics', 'Body', 'Statement'}
trapText = ('Kind', 'Reason', 'Site', 'Unit', 'Phase')
sitePattern = re.compile(r'(.*):(\d+):(\d+)')


def siteOf(where):
    """A site as compared: file, line and column, without the census's leading src/."""
    return where.removeprefix('src/')


def firm(trap):
    return not trap['Suspect'] and not trap['Echo']


def siteOrder(site):
    match = sitePattern.fullmatch(site)
    return (match[1], int(match[2]), int(match[3])) if match else (site, 0, 0)


def fileOf(site):
    match = sitePattern.fullmatch(site)
    return match[1] if match else site


def censusLog(path):
    """The entry pass's first stops, as (file, name, kind, ordinal, finding kind, site, reason), and the commit."""
    raw = Path(path).read_bytes().splitlines(keepends=True)
    lines = [line.decode('utf-8', 'replace').rstrip('\r\n') for line in raw]
    verdicts = [line for line in lines if line.startswith('VERDICT ')]
    if verdicts != ['VERDICT PASS']:
        sys.exit(f'{path}: verdict lines {verdicts}, not one VERDICT PASS; not a whole census run')
    units = [index for index, line in enumerate(lines) if line.startswith('UNITS\tentry\t')]
    if len(units) != 1:
        sys.exit(f'{path}: {len(units)} UNITS lines for the entry pass, not one; not a census table')
    end = start = units[0]
    while start > 0 and lines[start - 1].startswith('FS\tentry\t'):
        start -= 1
    # run.sh cats entry.firststops.tsv whole, its FS lines then its UNITS line, and prints the file's sha256 after.
    printed = [match[1] for line in lines if (match := re.fullmatch(r'([0-9a-f]{64})  \./entry\.firststops\.tsv', line))]
    if len(printed) != 1:
        sys.exit(f'{path}: {len(printed)} sha256 lines for entry.firststops.tsv, not one')
    if sha256(b''.join(raw[start:end + 1])).hexdigest() != printed[0]:
        sys.exit(f'{path}: the entry table on lines {start + 1} to {end + 1} does not hash to its printed sha256 {printed[0]}')
    if sum(line.startswith('FS\tentry\t') for line in lines) != end - start:
        sys.exit(f'{path}: entry FS lines outside the hashed table')
    stops = []
    for line in lines[start:end]:
        parts = line.split('\t')
        if len(parts) != 9:
            sys.exit(f'{path}: an entry FS line with {len(parts)} fields, not 9: {line[:200]}')
        stops.append(tuple(parts[2:7]) + (siteOf(parts[7]), parts[8]))
    return stops, commitOf(path, lines, 'CENSUS-SHA')


def firstLinkLog(path, allowFailedDoor):
    """The firstlink.json traps, the commit, and a warning when the door's run failed."""
    text = Path(path).read_text(encoding='utf-8', errors='replace')
    lines = text.splitlines()
    verdicts = [line for line in lines if line.startswith('VERDICT ')]
    warning = None
    if allowFailedDoor and verdicts == ['VERDICT FAIL']:
        warning = (f'WARNING {path} ended VERDICT FAIL: its firstlink.json parsed whole and is read, but the run '
                   'failed, so these numbers are a lead to rerun, not a reading')
    elif verdicts != ['VERDICT PASS']:
        sys.exit(f'{path}: verdict lines {verdicts}, not one VERDICT PASS'
                 + ('' if allowFailedDoor else ' (--allow-failed-door reads a VERDICT FAIL log whose firstlink.json parsed)'))
    heads = [match.end() for match in re.finditer(r'^== firstlink\.json\n', text, re.MULTILINE)]
    if len(heads) != 1:
        sys.exit(f'{path}: {len(heads)} == firstlink.json lines, not one')
    try:
        report, end = json.JSONDecoder().raw_decode(text, heads[0])
    except json.JSONDecodeError as error:
        sys.exit(f'{path}: firstlink.json does not parse: {error}')
    if end != len(text) and text[end] != '\n':
        sys.exit(f'{path}: firstlink.json runs on past its closing brace')
    traps = report.get('traps') if isinstance(report, dict) else None
    if not isinstance(traps, list):
        sys.exit(f'{path}: firstlink.json holds no traps list')
    for index, trap in enumerate(traps):
        if (not isinstance(trap, dict) or any(not isinstance(trap.get(key), str) for key in trapText)
                or type(trap.get('Suspect')) is not bool or type(trap.get('Echo')) is not bool):
            sys.exit(f'{path}: trap {index} lacks a text Kind, Reason, Site, Unit or Phase, or a true or false Suspect or Echo')
    if report.get('total') != len(traps):
        sys.exit(f'{path}: firstlink.json total {report.get("total")} is not its {len(traps)} traps')
    hashes = [match[1] for line in lines if (match := re.fullmatch(r'REPORT-SHA256 ([0-9a-f]{64})', line))]
    if len(hashes) != 1 or report.get('sha256') != hashes[0]:
        sys.exit(f'{path}: firstlink.json sha256 {report.get("sha256")} is not the one REPORT-SHA256 line {hashes}')
    return traps, commitOf(path, lines, 'ADAMIC-SHA'), warning


def commitOf(path, lines, label):
    commits = [line.split(' ', 1)[1] for line in lines if line.startswith(label + ' ')]
    if len(commits) != 1:
        sys.exit(f'{path}: {len(commits)} {label} lines, not one')
    return commits[0]


def unitOf(trap):
    """A trap's unit as (file, name): the file a path when the Site gives one, a base name when not. None unplaced."""
    if ' ' not in trap['Unit']:
        return None
    module, path = trap['Unit'].rsplit(' ', 1)
    base = module.rsplit('/', 1)[-1]
    siteFile = fileOf(siteOf(trap['Site']))
    return (siteFile if siteFile.rsplit('/', 1)[-1] == base else base, path.rsplit('.', 1)[-1])


def sameUnit(trapUnit, file, name):
    """Whether a trap's unit is the census unit in file (a census path, src/ removed) named name."""
    if trapUnit is None or not name or trapUnit[1] != name:
        return False
    return trapUnit[0] == file if '/' in trapUnit[0] else trapUnit[0] == file.rsplit('/', 1)[-1]


def main():
    parser = argparse.ArgumentParser(description=__doc__.split('\n', 1)[0])
    parser.add_argument('census', help="go/progress/census/firststops/run.sh's log")
    parser.add_argument('firstlink', help="go/progress/firstlink/run.sh's log")
    parser.add_argument('--allow-failed-door', action='store_true',
                        help='read a VERDICT FAIL first-link log whose firstlink.json parsed, with a warning line')
    parser.add_argument('--allow-other-commits', action='store_true',
                        help="read two commits' logs with a warning line, to check the format only")
    arguments = parser.parse_args()
    stops, censusCommit = censusLog(arguments.census)
    traps, firstLinkCommit, warning = firstLinkLog(arguments.firstlink, arguments.allow_failed_door)
    if warning:
        print(warning)
    if censusCommit != firstLinkCommit:
        if not arguments.allow_other_commits:
            sys.exit(f'the census is at adamic {censusCommit} and the first link at {firstLinkCommit}; sites move between '
                     'commits (--allow-other-commits reads them anyway, to check the format)')
        print(f'WARNING the census is at adamic {censusCommit} and the first link at {firstLinkCommit}: sites move '
              'between commits, so these numbers check the format and nothing else')

    stopsAt = collections.defaultdict(list)
    for stop in stops:
        stopsAt[stop[5]].append(stop)
    trapsAt = collections.defaultdict(list)
    for trap in traps:
        trapsAt[siteOf(trap['Site'])].append(trap)
    firmTraps = [trap for trap in traps if firm(trap)]

    def firmInUnit(stop):
        file = siteOf(stop[0])
        return [trap for trap in firmTraps if sameUnit(unitOf(trap), file, stop[1])]

    def censusStopOf(trap):
        unit = unitOf(trap)
        return next((stop for stop in stops if sameUnit(unit, siteOf(stop[0]), stop[1])), None)

    agree, suspectOnly, censusOnly = [], [], []
    for site in sorted(stopsAt, key=siteOrder):
        here = trapsAt.get(site, [])
        (agree if any(map(firm, here)) else suspectOnly if here else censusOnly).append(site)
    unitCount = lambda sites: sum(len(stopsAt[site]) for site in sites)
    censusOnlyUnits = [stop for site in censusOnly for stop in stopsAt[site]]
    seen = {stop: firmInUnit(stop) for stop in censusOnlyUnits}

    away = sorted((trap for trap in firmTraps if siteOf(trap['Site']) not in stopsAt), key=lambda t: siteOrder(siteOf(t['Site'])))
    unitOnly = [trap for trap in away if trap['Phase'] in unitPhases]
    behind = [(trap, stop) for trap in unitOnly if (stop := censusStopOf(trap))]
    clear = [trap for trap in unitOnly if not censusStopOf(trap)]
    refusals = [trap for trap in away if trap['Phase'] == 'Refusal']
    wholeProgram = sorted((trap for trap in firmTraps if trap['Phase'] not in unitPhases and trap['Phase'] != 'Refusal'),
                          key=lambda t: (t['Phase'], siteOrder(siteOf(t['Site']))))
    phases = collections.Counter(trap['Phase'] for trap in wholeProgram)

    print(f'census entry pass at adamic {censusCommit}: {len(stops)} first stops at {len(stopsAt)} sites; '
          f'first link at adamic {firstLinkCommit}: {len(traps)} traps, {len(firmTraps)} firm')
    print(f'agree: {len(agree)} sites, {unitCount(agree)} units')
    print(f'(a) census-only: {len(censusOnly)} sites, {len(censusOnlyUnits)} units, '
          f'{sum(bool(found) for found in seen.values())} of them with a firm trap in the same unit')
    print(f'suspect-only: {len(suspectOnly)} sites, {unitCount(suspectOnly)} units')
    print(f'(b) first-link-only: {len(unitOnly)} firm traps, {len(behind)} behind-a-census-stop, '
          f'{len(clear)} census-reads-clear-or-unmatched')
    print(f'whole-program passes: {len(wholeProgram)} firm traps'
          + ''.join(f', {phase} {count}' for phase, count in sorted(phases.items(), key=lambda item: (-item[1], item[0]))))
    print(f'refusal: {len(refusals)} firm traps at no census site')

    def unitName(stop):
        return f'{stop[0]} {stop[1] or f"{stop[2]}#{stop[3]}"}'

    def trapName(trap):
        return f'{trap["Site"]} {trap["Phase"]} {trap["Kind"]} in {trap["Unit"].rsplit("/", 1)[-1] or "no unit"}'

    print(f'\nagree: {len(agree)}')
    for site in agree:
        found = [trap for trap in trapsAt[site] if firm(trap)]
        print(f'  {site} ({len(stopsAt[site])} units): {", ".join(sorted({trap["Phase"] for trap in found}))}, '
              f'{stopsAt[site][0][6][:110]}')
    print(f'\n(a) census-only: {len(censusOnlyUnits)}')
    for stop in censusOnlyUnits:
        found = seen[stop]
        print(f'  {stop[5]} {unitName(stop)}: {stop[6][:120]}; same unit in the first link: '
              + (', '.join(f'firm {trap["Phase"]} at {trap["Site"]}' for trap in found[:3]) if found else 'no firm trap'))
    print(f'\nsuspect-only: {len(suspectOnly)}')
    for site in suspectOnly:
        flags = sorted({f'{trap["Phase"]} {"echo" if trap["Echo"] else "suspect"}' for trap in trapsAt[site]})
        print(f'  {site} ({len(stopsAt[site])} units): {", ".join(flags)}; {stopsAt[site][0][6][:110]}')
    print(f'\n(b) first-link-only, behind-a-census-stop: {len(behind)}')
    for trap, stop in behind:
        print(f'  {trapName(trap)}: {trap["Reason"][:110]}; the census stops {unitName(stop)} at {stop[5]}')
    print(f'\n(b) first-link-only, census-reads-clear-or-unmatched: {len(clear)}')
    for trap in clear:
        print(f'  {trapName(trap)}: {trap["Reason"][:120]}')
    print(f'\nwhole-program passes: {len(wholeProgram)}')
    for trap in wholeProgram:
        at = ' (at a census first-stop site)' if siteOf(trap['Site']) in stopsAt else ''
        print(f'  {trapName(trap)}{at}: {trap["Reason"][:110]}')


if __name__ == '__main__':
    main()
