# cohere.sh: every finding in a changed file but format, one short line each, then the fix pass as a packed diff.
unset GOFLAGS GOWORK
(cd libraries/cohere && CGO_ENABLED=0 go build -o "$TMPDIR/cohere" ./command/cohere) || { echo "FAIL cohere build"; exit 1; }
"$TMPDIR/cohere" --no-fix --json --cache-directory "$TMPDIR/cache" > "$TMPDIR/cohere.jsonl" 2> "$TMPDIR/cohere.err"; code=$?
echo "cohere exit=$code"
python3 -I - "$TMPDIR/cohere.jsonl" probe/files <<'P'
import json,sys,os
files=set(open(sys.argv[2]).read().split()); fmt=0
for l in open(sys.argv[1],errors='replace'):
    try: r=json.loads(l)
    except ValueError: continue
    if r.get('kind')=='summary': print('PROJECT',r.get('label'),r.get('verdict'),r.get('findings')); continue
    p=os.path.relpath(r.get('path') or '.')
    if r.get('messageId')=='would-change': fmt+=1; continue
    print('IN' if p in files else 'OUT',p.replace('go/tests/oracle/testdata/',''),r.get('line'),r.get('rule'),str(r.get('message'))[:260])
print('would-change',fmt)
P
[ "$code" = 0 ] && exit 0
"$TMPDIR/cohere" --fix --cache-directory "$TMPDIR/cache" > "$TMPDIR/fix.log" 2>&1
echo "=== PACKED"; git diff -- . ':!probe' | gzip -9 | base64 -w 4000; echo "=== END"
exit 1
