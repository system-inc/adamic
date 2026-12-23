#!/usr/bin/env bash
# Which failed calls name the tree's root. Never landed.
source go/setup/sandboxed-job.sh || exit 1
root=$(pwd -P); export ADAMIC_BUILD_CACHE_DIR="$TMPDIR/products"
strace -f -y -s 1048576 -e trace=%file,fchdir,chdir -o "$TMPDIR/t" go test -count=1 -run 'Keyed|Census|Host|Table' ./go/internal/regexp/ ./go/command/adamic_gate/ 2>&1 | tail -3
echo "EMPTY PATHS"; grep -E '(\(|, )""' "$TMPDIR/t" | grep -- '-1 E' | sed 's/^[0-9]* *//' | sort | uniq -c | sort -rn | head -12 | cut -c1-260
echo "AT THE ROOT"; grep -- '-1 ENOENT' "$TMPDIR/t" | grep -E "\"$root/?\"|\"\\./?\"" | sed 's/^[0-9]* *//' | sort | uniq -c | sort -rn | head | cut -c1-260
