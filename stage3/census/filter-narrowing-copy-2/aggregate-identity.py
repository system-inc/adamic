"""Reduce observations from the full baseline lane by original filter site."""
import json
import sys
from collections import Counter
from pathlib import Path

inventory, directory = map(Path, sys.argv[1:])
rows = json.loads(inventory.read_text())['rows']
sites = {f"{row['file']}:{row['line']}:{row['column']}" for row in rows
         if 'U extends T' in row['signature'] and 'array: readonly' not in row['signature']}
counts = {site: Counter(calls=0, completed=0, identicalArrays=0, undefinedIdentity=0) for site in sorted(sites)}
hits = {site: Counter() for site in counts}
workers = set()
processes = 0
for file in sorted(directory.glob('*.json')):
    row = json.loads(file.read_text())
    processes += 1
    if len(row['argv']) >= 3 and row['argv'][1].endswith('/run.js') and row['argv'][2].startswith('--config='):
        workers.add(row['argv'][2])
    for site, observed in row['counts'].items():
        counts[site].update(observed)
    for site, observed in row['hits'].items():
        hits[site].update(observed)
assert len(workers) == 8, workers
for site, observed in counts.items():
    assert observed['calls'] >= observed['completed'] >= observed['identicalArrays'] + observed['undefinedIdentity'], site
totals = sum(counts.values(), Counter())
assert totals['identicalArrays'] > 0
print(json.dumps({
    'observedProcesses': processes, 'workers': sorted(workers), 'totals': totals,
    'identityCandidates': sum(sum(row.values()) for row in hits.values()),
    'sites': counts, 'candidatesBySite': hits,
}, indent=2))
