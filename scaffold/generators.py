"""The product order's runtime generators, run over the tree as it is and over a planted owner. Never landed."""
import json
import subprocess
import sys
from pathlib import Path

root = Path.cwd()
policy = root / 'go/command/steward/policy'
path = policy / 'product-order.json'
kept = path.read_bytes()
want = json.loads(kept)
failed = 0
def check(name, passed, said=''):
    global failed
    failed += not passed
    print('PASS' if passed else 'FAIL', name, said)
def run(script):
    return subprocess.run([sys.executable, '-B', '-s', str(policy / script)], capture_output=True, text=True)
scripts = ['command-runtime-order.py', 'program-runtime-order.py', 'json-product-order.py', 'stdout-product-order.py',
           'fswatch-product-order.py', 'watchfile-product-order.py']
for script in scripts:
    ran = run(script)
    got = json.loads(path.read_bytes())
    moved = sorted(k for k in set(got['waits']) | set(want['waits']) if got['waits'].get(k) != want['waits'].get(k))
    check(script + ' writes the order the tree holds', ran.returncode == 0 and got == want and
          path.read_bytes() != kept, 'exit %d %s %s' % (ran.returncode, ran.stderr.strip()[-200:], moved[:6]))
    path.write_bytes(kept)
for script in scripts[:2]:
    old = subprocess.run(['git', 'show', 'HEAD~2:go/command/steward/policy/' + script], capture_output=True)
    current = (policy / script).read_bytes()
    if old.returncode:
        old = subprocess.run(['cat', 'scaffold/' + script + '.old'], capture_output=True)
    (policy / script).write_bytes(old.stdout)
    ran = run(script)
    check('main\'s ' + script + ' refuses', bool(old.stdout) and ran.returncode != 0 and path.read_bytes() == kept,
          'exit %d %s' % (ran.returncode, ran.stderr.strip()[-120:]))
    (policy / script).write_bytes(current)
    path.write_bytes(kept)
declared = root / 'go/command/adamic/runtimes_test.go'
source = declared.read_text()
declared.write_text(source.replace('go/tests/oracle TestProduct_NativeRuntimes', 'go/tests/planted TestProduct_NativeRuntimes'))
ran = run(scripts[0])
waits = json.loads(path.read_bytes())['waits']
rows = {k: v for k, v in waits.items() if k.startswith('go/command/adamic TestProduct_CommandRuntime')}
check('a moved owner replaces the old one', ran.returncode == 0 and len(rows) == 6 and
      sum(len(v) for v in rows.values()) == 5 and all(w.startswith('go/tests/planted ') for v in rows.values() for w in v),
      str(rows)[:200])
declared.write_text(source)
path.write_bytes(kept)
suite = subprocess.run([sys.executable, '-B', '-s', '-m', 'unittest', 'product_order_test'], cwd=policy, capture_output=True, text=True)
check('product_order_test', suite.returncode == 0, suite.stderr.strip().splitlines()[-1])
print('KIT FAIL' if failed else 'KIT PASS')
sys.exit(1 if failed else 0)
