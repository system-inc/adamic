"""Compare calls by file, traversal order, owner, callee, call text and signature."""
import json
import sys
from collections import Counter
from pathlib import Path

before, after = [json.loads(Path(name).read_text()) for name in sys.argv[1:]]
known_signatures = [
    f'export function filter<T{generic}>(array: {array}, f: (x: T) => {predicate}): {result};'
    for optional in (False, True)
    for readonly, narrowing in ((False, True), (False, False), (True, True), (True, False))
    for generic in (', U extends T' if narrowing else '',)
    for predicate in ('x is U' if narrowing else 'boolean',)
    for modifier in ('readonly ' if readonly else '',)
    for tail in (' | undefined' if optional else '',)
    for array in (modifier + 'T[]' + tail,)
    for result in (modifier + ('U[]' if narrowing else 'T[]') + tail,)
]
moved = {1: 'filterNarrowed', 5: 'filterNarrowedOptional'}
counts = Counter()
remaining = Counter()
assert before['roots'] == after['roots']
for old, new in zip(before['rows'], after['rows'], strict=True):
    assert old['name'] == 'filter', old
    ordinal = known_signatures.index(old['signature']) + 1
    counts[ordinal] += 1
    assert (old['file'], old['owners']) == (new['file'], new['owners']), (old, new)
    if ordinal in moved:
        assert new['name'] == moved[ordinal], (old, new)
        assert old['call'] == 'filter' + new['call'][len(moved[ordinal]):], (old, new)
    else:
        assert old['signature'] == new['signature'] and old['call'] == new['call'] and new['name'] == 'filter', (old, new)
        remaining[ordinal] += 1
assert all(counts[ordinal] > 0 for ordinal in moved)
print(json.dumps({'roots': before['roots'], 'before': counts, 'afterFilter': remaining,
                  'rewritten': {ordinal: counts[ordinal] for ordinal in moved}}, indent=2))
