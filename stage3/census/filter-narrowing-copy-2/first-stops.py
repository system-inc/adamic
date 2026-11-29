"""Print each census unit's first stop in the baseline and candidate."""
import json
import re
import sys
from collections import defaultdict
from difflib import SequenceMatcher
from pathlib import Path

scratch = Path(sys.argv[1]).resolve()
line_maps = {}

def position(side, where):
    prefix = str(scratch / side) + "/"
    if not where.startswith(prefix):
        return where
    file, line, col = where.removeprefix(prefix).rsplit(":", 2)
    if side == "after":
        if file not in line_maps:
            before = (scratch / "before" / file).read_text().splitlines()
            after = (scratch / "after" / file).read_text().splitlines()
            line_map = {}
            for tag, i, j, k, l in SequenceMatcher(None, before, after, autojunk=False).get_opcodes():
                if tag == "equal" or (tag == "replace" and j - i == l - k):
                    line_map.update(zip(range(k + 1, l + 1), range(i + 1, j + 1)))
            line_maps[file] = line_map
        line = line_maps[file].get(int(line), f"new-{line}")
    return f"{file}:{line}:{col}"

def read(side, file):
    records = [json.loads(line) for line in (scratch / f"{side}-{file}.jsonl").read_text().splitlines()]
    record, = [item for item in records if "file" in item]
    assert any(item.get("status") == "relation_report" for item in records)
    findings = defaultdict(list)
    for finding in record["findings"] or []:
        findings[position(side, finding["unit"])].append(finding)
    units = {position(side, unit["where"]): unit for unit in record["units"]}
    return units, findings

def stop(side, finding):
    if not finding:
        return "clear"
    reason = re.sub(rf"{re.escape(str(scratch))}/(?:before|after)/", "", finding["reason"])
    where = position(side, finding["where"])
    return f"{where} {finding['phase']} {finding['kind']} {reason}"

for file in ("core.ts", "commandLineParser.ts", "factory_utilities.ts"):
    try:
        before_units, before = read("before", file)
        after_units, after = read("after", file)
    except (OSError, ValueError, AssertionError) as error:
        print(f"INCOMPLETE {file}: {error or 'missing completion record'}", file=sys.stderr)
        continue
    new_stops = sorted(set(after) - set(before))
    print(f"{file}: {len(new_stops)} newly stopping units", file=sys.stderr)
    for key in new_stops:
        print(f"  {key}", file=sys.stderr)
    for key in dict.fromkeys([*before_units, *after_units, *before, *after]):
        previous = next(iter(before[key]), None)
        current = next(iter(after[key]), None)
        unit = after_units.get(key, before_units.get(key, {}))
        print(f"{key} {unit.get('name', '')}\t{stop('before', previous)}\t{stop('after', current)}")
