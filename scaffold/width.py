import subprocess, sys
T, base = sys.argv[1:]
names = subprocess.run(['git', '-C', T, 'diff', '--name-only', base, '--', '*.go'], capture_output=True, text=True, check=True).stdout.split()
long = [(n, i, len(l.expandtabs(4))) for n in names for i, l in enumerate(open(T + '/' + n).read().split('\n'), 1) if len(l.expandtabs(4)) > 120]
print(len(names), 'files', long); sys.exit(1 if long or not names else 0)
