# The system files one traced package read, ran or looked at, each once, with what was done to it.
import collections, re, subprocess, sys

places = ('/usr', '/lib', '/lib32', '/lib64', '/bin', '/sbin', '/etc', '/var')
landed = re.compile(r' = \d+<([^>]+)>')
quoted = re.compile(r'"((?:[^"\\]|\\.)*)"')
seen, inside = collections.defaultdict(set), set()
lines = subprocess.Popen(['zstd', '-dc', sys.argv[2]], stdout=subprocess.PIPE, text=True, errors='replace').stdout
for line in lines:
    pid, _, call = line.partition(' ')
    call = call.strip()
    fork = re.match(r'(?:clone3?|v?fork)\(.* = (\d+)', call) or re.match(r'<\.\.\. (?:clone3?|v?fork) resumed.* = (\d+)', call)
    if fork and pid in inside:
        inside.add(fork[1])
    ran = re.match(r'execve\("([^"]+)"', call)
    if ran and ran[1].endswith('.test'):
        inside.add(pid)
    if pid not in inside or ' = -1 ' in call:
        continue
    if call.startswith('getdents'):
        name = re.search(r'\(\d+<([^>]+)>', call)
        kind, name = 'listed', name and name[1]
    elif call.startswith('open'):
        name = landed.search(call)
        kind, name = 'read', name and name[1]
    elif ran:
        kind, name = 'ran', ran[1]
    else:
        name = quoted.search(call)
        kind, name = 'looked', name and name[1]
    if name and name.startswith(tuple(p + '/' for p in places)):
        seen[name].add(kind)
for name in sorted(seen):
    print('SYSTEM', sys.argv[1], '+'.join(sorted(seen[name])), name, sep='\t')
