# The dry run of who started what: one made-up trace whose test starts git through env, a script that starts sed, and a
# program it built that starts another. Sourced by audit.sh's caller in a Loom job, and never landed.
go build -o "$TMPDIR/started" ./go/command/steward/audit_reads/cmd/started || { echo "FAIL started doesn't build"; exit 1; }
run() { printf '%s execve("%s", 0x0, 0x0) = 0 <executed "%s">\n' "$1" "$2" "$2"; }
fork() { printf '%s clone(child_stack=NULL, flags=CLONE_VM|CLONE_VFORK|SIGCHLD) = %s\n' "$1" "$2"; }
{
	run 100 /usr/local/go/bin/go
	fork 100 201
	printf '201 chdir("/work/adamic/go/internal/flow") = 0\n'
	run 201 /tmp/go-build123456/b001/flow.test
	fork 201 202
	run 202 /usr/bin/env
	run 202 /usr/bin/git
	fork 201 203
	run 203 /bin/sh
	fork 203 204
	run 204 /usr/bin/sed
	fork 201 205
	run 205 /tmp/TestIt987654/001/built
	fork 205 206
	run 206 /usr/bin/true
	printf '206 +++ exited with 0 +++\n205 +++ exited with 0 +++\n204 +++ exited with 0 +++\n203 +++ exited with 0 +++\n202 +++ exited with 0 +++\n201 +++ exited with 0 +++\n100 +++ exited with 0 +++\n'
} | zstd -q -o "$TMPDIR/x.tests.go__internal__flow.a1.trace.zst" || exit 1
"$TMPDIR/started" "$TMPDIR/started.jsonl" 2 "$TMPDIR/x.tests.go__internal__flow.a1.trace.zst" || { echo "FAIL started"; exit 1; }
python3 -I - "$TMPDIR/started.jsonl" << 'PYTHON' || { echo KIT FAIL; exit 1; }
import json, sys
said = {(row["by"], row["program"], row.get("inPlace", False)): (row["times"], row["paths"]) for row in map(json.loads, open(sys.argv[1]))}
flow, built = '/tmp/go-buildN/b001/flow.test', '/tmp/TestItN/001/built'
want = {(flow, '/usr/bin/env', False), ('/usr/bin/env', '/usr/bin/git', True), (flow, '/bin/sh', False),
        ('/bin/sh', '/usr/bin/sed', False), (flow, built, False), (built, '/usr/bin/true', False)}
want = {(by.replace('b001', 'bN'), program.replace('b001', 'bN').replace('/001/', '/N/'), place) for by, program, place in want}
print(*sorted(said), sep='\n')
print('PASS starts' if set(said) == want else 'FAIL starts, wanted %s' % sorted(want))
sys.exit(0 if set(said) == want else 1)
PYTHON
echo STARTS PASS
