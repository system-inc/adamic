# Which settled products declare a file of build_cache, or hold one that does: their keys move with buildcache.go.
import glob, json, os, sys
seen = {}
for place in sys.argv[1:]:
    for record in glob.glob(place + '/local/*.json'):
        one = json.load(open(record))
        seen[one.get('Name') or one.get('name')] = one
get = lambda one, name: one.get(name) or one.get(name.lower()) or []
file = 'go/compiler/build_cache/buildcache.go'
moved = {n for n, one in seen.items() if any(f == file or f == 'go/compiler/build_cache' for f in get(one, 'Files'))}
direct = len(moved)
while True:
    more = {n for n, one in seen.items() if n not in moved for f in get(one, 'Flags') if f.startswith('product ') and f[8:].rsplit(' ', 1)[0] in moved}
    if not more: break
    moved |= more
print('MOVED', len(moved), 'of', len(seen), 'products,', direct, 'by the file itself')
for n in sorted(moved): print('MOVED', n[:150])
