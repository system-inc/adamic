"""First-stop tables and attribution for a single census pass."""
from collections import Counter, defaultdict
from dataclasses import dataclass, field
import importlib.util
from itertools import combinations
import json
from pathlib import Path
import re

comparator = Path(__file__).resolve().with_name("units-compare.py")
spec = importlib.util.spec_from_file_location("units_compare", comparator)
kit = importlib.util.module_from_spec(spec)
spec.loader.exec_module(kit)

PHASES = {"lowering", "deferred", "prepass"}
SITE = re.compile(r"^(.*):(\d+):(\d+)$")


@dataclass
class Reading:
    mode: str
    stops: dict
    sites: dict = field(default_factory=dict)
    sources: dict = field(default_factory=dict)
    tail: dict = field(default_factory=dict)


def require_restricted(reading, label):
    if reading.mode != "full":
        raise ValueError(f"{label}: expected a restricted full-mode reading, got {reading.mode}")
    return reading.stops


def sites_by_unit(records, tree):
    sites = defaultdict(Counter)
    for row in records:
        file = kit.strip(row["file"], str(tree))
        counts = Counter()
        owners = {}
        for unit in row.get("units") or []:
            name = (file, unit.get("name", ""), unit.get("kind", ""))
            counts[name] += 1
            owners[unit["where"]] = (*name, counts[name])
        for finding in row.get("findings") or []:
            owner = kit.strip(finding["unit"], str(tree))
            unit = owners.get(finding["unit"], (file, f"<unlisted: {owner}>", "", 0))
            reason, words = (kit.strip(finding.get(key, ""), str(tree))
                             for key in ("reason", "text"))
            sites[unit][(finding["kind"], kit.strip(finding["where"], str(tree)),
                         reason, words, finding["phase"])] += 1
    return sites


def tail_units(records, panicked):
    """How many units each scoped pass stopped, or with panicked, how many it panicked on, by the pass's name."""
    units = defaultdict(set)
    for row in records:
        for finding in row.get("findings") or []:
            if finding["phase"] == "tail" and (finding["kind"] == "panic") == panicked:
                units[finding["pass"]].add(finding["unit"])
    return {name: len(units[name]) for name in sorted(units)}


def relocation_key(site):
    kind, where, reason, text, _ = site
    return kind, *(kit.position.sub(r"\1", value) for value in (where, reason, text))


def site_changes(base, stack):
    added, removed, relocated = [], [], []
    for unit in sorted(base.sites.keys() | stack.sites.keys()):
        before = base.sites.get(unit, Counter())
        after = stack.sites.get(unit, Counter())
        buckets = defaultdict(list)
        # Match identical occurrences first, then pair residuals one to one
        # in deterministic order. Keep the original positions in the report.
        for site in sorted((before - after).elements(), reverse=True):
            buckets[relocation_key(site)].append(site)
        for site in sorted((after - before).elements()):
            candidates = buckets.get(relocation_key(site))
            if candidates:
                relocated.append(("relocated", unit, (candidates.pop(), site)))
            else:
                added.append(("added", unit, site))
        for sites in buckets.values():
            removed.extend(("removed", unit, site) for site in reversed(sites))
    yield from added
    yield from removed
    yield from relocated


def source_order(finding):
    match = SITE.fullmatch(finding["where"])
    if match is None:
        raise ValueError(f"restricted finding has no source position: {finding}")
    file, line, column = match.groups()
    return file, int(line), int(column)


def read_table(stream, tree, selected, file=None):
    with stream.open() as source:
        rows = [json.loads(line) for line in source]
    mode = "full" if file else "first-error"
    if (len(rows) < (2 if file else 3) or rows[0].get("status") != "measurement"
            or rows[-1].get("status") != "relation_report"
            or rows[0].get("checker_rejected") or rows[0].get("diagnostics")
            or rows[0].get("latent_mode") != mode
            or rows[0].get("module_format") != "CommonJSBundle"):
        raise ValueError(f"incomplete or wrong-mode {mode} census: {stream}")
    header = rows[0]
    if selected == "entry":
        target = str(tree / "src/tsc/tsc.ts")
        sources = header.get("sources")
        if header.get("roots") != [target] or not sources or len(set(sources)) != len(sources) or target not in sources:
            raise ValueError(f"wrong entry roots or sources: {stream}")
        expected = set(sources)
    else:
        if "roots" in header or "sources" in header:
            raise ValueError(f"expected a directory pass: {stream}")
        expected = {str(path) for path in (tree / "src/compiler").rglob("*")
                    if path.is_file() and path.suffix in {".ts", ".a"}}
    if file:
        expected &= {str(tree / file)}
    records = [row for row in rows[1:-1] if "file" in row]
    actual = {row["file"] for row in records}
    if actual != expected or len(records) != len(actual) or (not file and not actual):
        raise ValueError(f"wrong census file coverage in {stream}: missing {sorted(expected - actual)}, "
                         f"unexpected {sorted(actual - expected)}")
    # A pass that panicked measured nothing past itself on that unit, so its side is no reading at all (#s21g570).
    panics = tail_units(records, True)
    if panics:
        raise ValueError(f"the scoped tail panicked in {stream}, by pass and units: {panics}")
    if file:
        for row in records:
            # Whole first-error units are top-level statements. Full mode also
            # reports nested units, which must not shift the kit's ordinals.
            row["units"] = [unit for unit in row["units"] if not unit.get("parent")]
            owners = {unit["where"] for unit in row["units"]}
            row["findings"] = sorted(
                (finding for finding in row["findings"] or []
                 if finding["unit"] in owners and finding["kind"] in {"NotYet", "Refused"}
                 and finding["phase"] in PHASES),
                key=source_order)
    units, stops = kit.side(records, str(tree))
    if not file and len(units) < 1000:
        raise ValueError(f"whole census has only {len(units)} units: {stream}")
    reading = Reading(header["latent_mode"], {unit: stops.get(unit) for unit in units})
    if file:
        reading.sources[file] = tree / file
    else:
        reading.sites = sites_by_unit(records, tree)
        reading.tail = tail_units(records, False)
    return reading


def change(before, after):
    if before is None:
        return "newly stopping" if after is not None else None
    if after is None:
        return "cleared"
    # The per-head comparator treats a reason change as moved. The report
    # retains positions, but line shifts alone do not enter U.
    if before[2] != after[2]:
        return "moved"
    return None


def changed_units(base, stack):
    base_names = Counter(unit[:3] for unit in base)
    stack_names = Counter(unit[:3] for unit in stack)
    for unit, stop in stack.items():
        name = unit[:3]
        if stop is not None and base_names[name] and base_names[name] != stack_names[name]:
            raise ValueError(f"cannot attribute changing number of same-name units: {name}")
    return (base.keys() ^ stack.keys()) | {unit for unit in base.keys() & stack.keys()
                                           if change(base[unit], stack[unit])}


def check_endpoint(label, whole, restricted, units):
    # Absence and a present unit with no stop are distinct for validation.
    disagreements = []
    for unit in sorted(units):
        if (unit in whole) != (unit in restricted) or whole.get(unit) != restricted.get(unit):
            disagreements.append(f"{unit}: whole={whole.get(unit)!r} (present={unit in whole}), "
                                 f"restricted={restricted.get(unit)!r} (present={unit in restricted})")
    if disagreements:
        raise ValueError(f"restricted {label} disagrees with whole {label}:\n" + "\n".join(disagreements))


def file_changed(file, before, after):
    # Adapter patches edit the materialized TypeScript tree indirectly.
    old_path, new_path = before.sources.get(file), after.sources.get(file)
    if old_path is None or new_path is None or old_path == new_path or not old_path.is_file():
        return False
    return not new_path.exists() or (new_path.is_file() and old_path.read_bytes() != new_path.read_bytes())


def attribute(base, stack, prefixes, restricted_base, restricted_stack):
    """Return an ordered list of (head number, change, unit, before, after)."""
    units = changed_units(base, stack)
    start = require_restricted(restricted_base, "restricted base")
    end = require_restricted(restricted_stack, "restricted stack")
    check_endpoint("base", base, start, units)
    check_endpoint("stack", stack, end, units)
    if not units:
        return []
    readings = [restricted_base, *prefixes, restricted_stack]
    tables = [require_restricted(reading, f"prefix {i}") for i, reading in enumerate(readings)]
    names = {unit[:3] for unit in units}
    counts = [Counter(unit[:3] for unit in table if unit[:3] in names) for table in tables]
    for name in sorted(names):
        instances = {table[name] for table in counts}
        if len(instances) > 1 and max(instances) > 1:
            raise ValueError(f"cannot attribute changing number of same-name units: {name}")
    result = []

    def bisect(left, right):
        if right - left > 1:
            middle = (left + right) // 2
            # Equal interval endpoints can hide two transitions, even for
            # units in U. Inspect both halves to preserve those changes.
            bisect(left, middle)
            bisect(middle, right)
            return
        for unit in sorted(units):
            before = tables[left].get(unit)
            after = tables[right].get(unit)
            if unit not in tables[left]:
                if unit in tables[right]:
                    result.append((right, "added", unit, None, after))
                continue
            if unit not in tables[right]:
                if not file_changed(unit[0], readings[left], readings[right]):
                    raise ValueError(f"missing unit at prefix {right} without a change to its source file: {unit}")
                result.append((right, "removed", unit, before, None))
                continue
            label = change(before, after)
            if label:
                result.append((right, label, unit, before, after))

    bisect(0, len(tables) - 1)
    return result


def pair_units(base, stack, attribution):
    """Group cleared units by two changing heads, in stack order."""
    heads = defaultdict(list)
    for head, label, unit, _, _ in attribution:
        if label not in {"added", "removed"}:
            heads[unit].append(head)
    pairs = defaultdict(set)
    for unit in changed_units(base, stack):
        if unit in base and unit in stack and stack[unit] is None:
            for pair in combinations(heads[unit], 2):
                pairs[pair].add(unit)
    return pairs
