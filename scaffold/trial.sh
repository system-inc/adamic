#!/usr/bin/env bash
# Builds the counter and tries it on a small made-up trace in the tracer's own form. Never landed.
source go/setup/sandboxed-job.sh || exit 1
go vet ./go/command/steward/receipts/... || exit 1
CGO_ENABLED=0 go build -trimpath -buildvcs=false -o "$TMPDIR/live_count" ./go/command/steward/receipts/cmd/live_count || exit 1
tree=$(pwd -P); T="$TMPDIR/try"; mkdir -p "$T/out"; cd "$T" || exit 1
cat > lines <<'L'
50 openat(AT_FDCWD</>, "/run/systemd/mount-rootfs/etc/hosts", O_RDONLY) = 3</run/systemd/mount-rootfs/etc/hosts>
50 execve("/usr/bin/tar", 0x0, 0x0) = 0 <executed "/usr/bin/tar">
50 openat(AT_FDCWD</var/lib/private/loomjob/J-1>, "/var/lib/private/loomjob/J-1/go.mod", O_WRONLY|O_CREAT, 0644) = 3</var/lib/private/loomjob/J-1/go.mod>
50 +++ exited with 0 +++
60 execve("/usr/bin/bash", 0x0, 0x0) = 0 <executed "/usr/bin/bash">
60 chdir("/run/loom-job") = 0
60 clone(child_stack=NULL, flags=SIGCHLD <unfinished ...>
70 execve("/opt/adamic-block/tools/go/bin/go", 0x0, 0x0) = 0 <executed "/opt/adamic-block/tools/go/bin/go">
60 <... clone resumed>) = 70
70 clone(child_stack=NULL, flags=CLONE_VM|CLONE_VFORK|SIGCHLD <unfinished ...>
71 chdir("/run/loom-job/go/internal/json_format") = 0
71 execve("/run/loom-scratch/go-tmp/go-build1/b001/json_format.test", 0x0, 0x0) = 0 <executed "/run/loom-scratch/go-tmp/go-build1/b001/json_format.test">
70 <... clone resumed>) = 71
71 openat(AT_FDCWD</run/loom-job/go/internal/json_format>, "only-the-first-run", O_RDONLY) = -1 ENOENT (No such file or directory)
71 +++ exited with 0 +++
70 clone(child_stack=NULL, flags=CLONE_VM|CLONE_VFORK|SIGCHLD) = 72
72 chdir("/run/loom-job/go/internal/json_format") = 0
72 execve("/run/loom-scratch/go-tmp/go-build2/b001/json_format.test", 0x0, 0x0) = 0 <executed "/run/loom-scratch/go-tmp/go-build2/b001/json_format.test">
72 openat(AT_FDCWD</run/loom-job/go/internal/json_format>, "../../../go.mod", O_RDONLY|O_CLOEXEC) = 3</run/loom-job/go.mod>
72 newfstatat(AT_FDCWD</run/loom-job/go/internal/json_format>, "/run/package.json", 0x7f, 0) = -1 ENOENT (No such file or directory)
72 openat(AT_FDCWD</run/loom-job/go/internal/json_format>, "/tmp/home/.config/go/telemetry/mode", O_RDONLY) = -1 ENOENT (No such file or directory)
72 openat(AT_FDCWD</run/loom-job/go/internal/json_format>, "/run/loom-scratch/adamic-build/local/1111111111111111111111111111111111111111111111111111111111111111/out", O_RDONLY) = 3</run/loom-scratch/adamic-build/local/1111111111111111111111111111111111111111111111111111111111111111/out>
72 openat(AT_FDCWD</run/loom-job/go/internal/json_format>, "/dev/stderr", O_WRONLY|O_CREAT|O_TRUNC, 0666) = 4<pipe:[77]>
72 +++ exited with 0 +++
70 clone(child_stack=NULL, flags=CLONE_VM|CLONE_VFORK|SIGCHLD) = 73
73 chdir("/run/loom-job/go/internal/silent") = 0
73 execve("/run/loom-scratch/go-tmp/go-build2/b002/silent.test", 0x0, 0x0) = 0 <executed "/run/loom-scratch/go-tmp/go-build2/b002/silent.test">
73 truncate("/proc/self/fd/3", 0) = 0
73 newfstatat(AT_FDCWD</run/loom-job/go/internal/silent>, "/proc/self/cwd/silent.go", 0x7f, 0) = 0
73 +++ exited with 0 +++
70 clone(child_stack=NULL, flags=SIGCHLD <unfinished ...>
80 execve("/usr/bin/true", 0x0, 0x0) = 0 <executed "/usr/bin/true">
80 +++ exited with 0 +++
70 <... clone resumed>) = 80
70 clone(child_stack=NULL, flags=SIGCHLD) = 80
80 execve("/usr/bin/true", 0x0, 0x0) = 0 <executed "/usr/bin/true">
80 +++ exited with 0 +++
70 +++ exited with 0 +++
60 +++ exited with 0 +++
L
mkdir trace; cp lines trace/0123456789ab.lines; : > trace/0123456789ab.lost; echo '{"produced":39,"drained":39,"lost":0,"socketsRefused":false}' > trace/0123456789ab.flow
tar -cf - -C trace 0123456789ab.lines 0123456789ab.lost 0123456789ab.flow | zstd -q -o trace.tar.zst
printf '%s\t%s\t%s\n' go/internal/json_format open /run/loom-job/go.mod go/internal/json_format stat /run/package.json go/internal/json_format open /run/loom-job/go/never-heard go/internal/json_format open /run/loom-scratch/tmp/x | gzip > heard.tsv.gz
echo '{"1111111111111111111111111111111111111111111111111111111111111111":{"Name":"made up","Files":["go/internal/json_format"],"Flags":null,"NamesModules":false}}' > products.json
: > untracked
printf '%s\n' go/internal/json_format go/internal/silent go/internal/never-ran > packages
zstd -dc trace.tar.zst | "$TMPDIR/live_count" -repository "$tree" -commit HEAD -cache /run/loom-scratch/adamic-build -gocache /run/loom-scratch/cache/go-build \
  -machine /usr,/lib,/lib64,/bin,/sbin,/etc,/opt,/proc,/sys,/dev -temporary /run/loom-scratch/tmp,/run/loom-scratch/go-tmp,/tmp \
  -products products.json -untracked untracked -logs heard.tsv.gz -packages packages -out out; echo "TRIED exit $?"
echo "--- runs"; cat out/runs.jsonl; echo "--- every"; cat out/every.tsv; echo "--- missed"; cat out/missed.tsv
echo "--- a trace that lost something"; mkdir -p out2; echo "3 records dropped" > trace/0123456789ab.lost
tar -cf - -C trace 0123456789ab.lines 0123456789ab.lost 0123456789ab.flow | zstd -q -o broken.tar.zst
zstd -dc broken.tar.zst | "$TMPDIR/live_count" -repository "$tree" -commit HEAD -cache /run/loom-scratch/adamic-build -gocache /run/loom-scratch/cache/go-build \
  -machine /usr,/opt -temporary /run/loom-scratch/tmp,/run/loom-scratch/go-tmp,/tmp -products products.json -untracked untracked -logs heard.tsv.gz -packages packages -out out2; echo "BROKEN exit $?, $(ls out2 | wc -l) answers written"
echo "--- the same trace cut after line 15"; mkdir -p out3 cut; head -15 lines > cut/0123456789ab.lines; : > cut/0123456789ab.lost; cp trace/0123456789ab.flow cut/
tar -cf - -C cut 0123456789ab.lines 0123456789ab.lost 0123456789ab.flow | zstd -q -o cut.tar.zst
zstd -dc cut.tar.zst | "$TMPDIR/live_count" -repository "$tree" -commit HEAD -cache /run/loom-scratch/adamic-build -gocache /run/loom-scratch/cache/go-build \
  -machine /usr,/opt -temporary /run/loom-scratch/tmp,/run/loom-scratch/go-tmp,/tmp -products products.json -untracked untracked -logs heard.tsv.gz -packages packages -out out3; echo "CUT exit $?, $(ls out3 | wc -l) answers written"
cd "$tree" || exit 1
gzip -9c "$TMPDIR/live_count" > live_count.gz; ls -la live_count.gz; sha256sum "$TMPDIR/live_count" live_count.gz
