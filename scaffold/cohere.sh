# cohere.sh: a kit's cohere mode, sourced from the tree's root. It builds cohere, says each part and sets failed=1 on a red.
(cd libraries/cohere && env -u GOFLAGS -u GOWORK CGO_ENABLED=0 go build -trimpath -buildvcs=false -o "$TMPDIR/cohere" ./command/cohere) || { echo "FAIL cohere build"; exit 1; }
env -u GOFLAGS -u GOWORK "$TMPDIR/cohere" --no-fix --json --cache-directory "$TMPDIR/cohere-cache" > "$TMPDIR/cohere.json" 2> "$TMPDIR/cohere.err"
echo "cohere exit=$?"
python3 -I scaffold/cohere_parts.py "$TMPDIR/cohere.json" || { failed=1; tail -n 20 "$TMPDIR/cohere.err"; }
