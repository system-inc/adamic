#!/usr/bin/env bash
# What go opens in its settings' folder with telemetry as it comes, switched off by go, and switched off by a file laid
# by hand, and whether what it builds differs. Never landed.
source go/setup/sandboxed-job.sh || exit 1
unset XDG_CONFIG_HOME
go version; echo "HOME $HOME"; ls -laR "$HOME" | head -20
package=./go/command/steward/safe_directory/
for kind in default off laid; do
  home="$TMPDIR/home-$kind"; mkdir -p "$home"
  if [ "$kind" = off ]; then HOME="$home" go telemetry off || echo "FAIL go telemetry off"; fi
  if [ "$kind" = laid ]; then mkdir -p "$home/.config/go/telemetry"; printf off > "$home/.config/go/telemetry/mode"; fi
  echo "=== $kind, before"; (cd "$home" && find . -type f | sort | while read -r f; do echo "$f $(od -c "$f" | head -2 | tr -s ' ' | tr '\n' ' ')"; done)
  echo "mode says $(HOME="$home" go telemetry)"
  cp -r "$home" "$home-start"
  export GOCACHE="$TMPDIR/cache-$kind"; mkdir -p "$GOCACHE"
  for step in list build vet test warm; do
    case $step in
      list) run=(go list -deps -test "$package") ;;
      vet) run=(go vet "$package") ;;
      test) run=(go test -count=1 "$package") ;;
    esac
    if [ "$step" = build ] || [ "$step" = warm ]; then run=(go build -trimpath -buildvcs=false -o "$TMPDIR/$kind-$step" ./go/compiler/build_cache/cmd/find); fi
    HOME="$home" strace -f --seccomp-bpf --decode-fds=path -q -e signal=none -s 4096 -e trace=%file,getdents64 -o "$TMPDIR/$kind-$step.trace" "${run[@]}" > "$TMPDIR/$kind-$step.out" 2>&1; code=$?
    echo "--- $kind $step exit $code, calls naming the home: $(grep -c "$home" "$TMPDIR/$kind-$step.trace")"
    grep "$home" "$TMPDIR/$kind-$step.trace" | grep -oE "(openat|newfstatat|stat|lstat|mkdirat|mkdir|statx|access|faccessat2|renameat|unlinkat|readlinkat|execve|getdents64|chdir)\(.*" |
      awk -v h="$home" '{call=$0; sub(/\(.*/,"",call); path="?"; if (match($0, h "[^\" <>,)]*")) path="~" substr($0, RSTART+length(h), RLENGTH-length(h)); wrote=($0 ~ /O_WRONLY|O_RDWR|O_CREAT|mkdir|rename|unlink/) ? "writes" : "reads"; result=($0 ~ /= -1 /) ? "not there" : "there"; print call, path, wrote, result}' |
      sed -E 's/@go[^ ]*\.count/@....count/' | sort | uniq -c | sort -rn | head -14
  done
  echo "=== $kind, files after that weren't there or changed"; diff -rq "$home-start" "$home" | sed "s#$home#~#g" | head -12
  echo "BUILT $kind $(sha256sum "$TMPDIR/$kind-build" "$TMPDIR/$kind-warm" | cut -c1-16 | tr '\n' ' ') LISTED $(sha256sum < "$TMPDIR/$kind-list.out" | cut -c1-16) VET $(sha256sum < "$TMPDIR/$kind-vet.out" | cut -c1-16)"
done
