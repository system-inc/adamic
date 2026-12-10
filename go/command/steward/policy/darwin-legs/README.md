# Darwin legs

The gate boxes never build for darwin. A change touching a path whose first rule in `cloud/fast-gate/executors.txt` is
`darwin` (today `internal/apple/*` and `examples/apple/*`) is tested on a pool Mac, Shackler, and the gate passes its
darwin executor on that leg's record here: phase `darwin` and coverage's darwin half pass on it, and a-check judges a
darwin .a that stops only because the box has no darwin platform (the typed PlatformMissing stop, exit 5) on what the
leg recorded `adamic c` saying for it on the Mac (`aCheck`, below). Without a matching green record phase `darwin` and
coverage fail with "needs a darwin leg on a pool Mac (Shackler)", naming the darwinPaths digest they looked for, and
a-check stays red as it always was. When the gate can't compute the candidate's darwinPaths (below), they fail with "no
darwin leg can match", naming why, and a-check stays red the same way; no record can pass a digest that doesn't exist.

Whose a miss is (#ycqnr4b, Adamic Loom's ruling): when the gate's only failures are a record missing for the candidate
(no record at its darwinPaths, or one there whose tools differ from `tools.json` or that's out of shape), it exits 4, and
the judge reads that phase as void darwinRecordMissing, Loom's and uncharged. The Queue parks the change until a line plan
names other gate tools, which promoting its record does, so the same sha comes back with its record. A record at the
candidate's darwinPaths whose `exit` or `counts.failed` isn't 0, a darwinPaths that can't be computed, and any other
failure beside the miss stay exit 1, the change's red. A change still never lands without a green record at its own
digest, so the miss only moves the charge.

The gate reads these records from its tools checkout, never from the candidate's tree and never fetched, so a change
can't vouch for itself.

## tools.json

A leg's verdict depends on the Mac's Xcode build, SDK, go and Node as much as on the tree (Adamic Loom's ruling), and
the gate runs on Linux and can't read the pool Mac's row in Loom, so `tools.json` here declares them:

```
{"xcode": "Xcode 27.2 (27B52)", "sdk": "macOS 27.2 (26B118)", "go": "go1.27.1 darwin/arm64", "node": "v24.19.0"}
```

It mirrors the pool Mac's row, in the spellings the records carry, and moves only through promote, like a record. The
gate reads it from its tools checkout, never the candidate's tree, and it must be a JSON object of exactly those four
keys, each a non-empty string; anything else, the file missing among it, leaves no record green, and phase `darwin`
fails naming why. A record's `tools` must equal it exactly, so a re-tooled Mac needs a fresh record at its new tools,
and changing `tools.json` retires every record at once. It's not a record: the gate never reads it as one.

## Entering a record

Records enter only through promote, Node's reviewed act; nothing else writes here. One leg is one file, `<tip>.json`,
named by the full sha of the tip the leg ran at. Promote checks, before a record lands:

- the tip resolves in adamic;
- its darwinPaths recomputes equal with `--darwin-paths-digest`, run in a clean checkout at the tip, `git status --porcelain` printing nothing, since go list reads the working tree and a tracked file edited by hand would be digested as the commit's (below);
- its `aCheck` names every darwin .a in the tip's tree, the list `--darwin-a-paths` prints at the tip;
- its `tools` equals `tools.json` (below) key for key.

## The record

```
{
  "tip": "<40 lowercase hex, equal to the file name>",
  "host": "Shackler",
  "claim": "<claim id>",
  "log": {"sha256": "<64 lowercase hex>", "kept": "<where the log is kept>"},
  "command": "<the exact command the leg ran>",
  "tools": {"go": "...", "node": "...", "xcode": "...", "sdk": "..."},
  "counts": {"passed": <N above 0>, "failed": 0, "skipped": <N>},
  "exit": 0,
  "darwinPaths": "<64 lowercase hex>",
  "aCheck": {"<path>": {"exit": <adamic c's exit>, "errors": "<adamic c's stderr, whole up to 16384 characters>"}}
}
```

A record names exactly one of `claim` or `job` (`"job": "J-..."`). The claim form stands in for a door job only until
the macOS runner (#ez7qyry) ships; after that a leg names its job.

## Green

A record is green only when all of these hold:

- `tip` is 40 lowercase hex and equals the file name without `.json`;
- exactly one of `claim` and `job` is present, and it is a non-empty string;
- `log.sha256` is 64 lowercase hex;
- `exit` is the number 0;
- `counts.failed` is the number 0 and `counts.passed` is a number above 0;
- `darwinPaths` is 64 lowercase hex;
- `tools` is an object equal to `tools.json` exactly: the same four keys, `xcode`, `sdk`, `go` and `node`, each the same
  string, and no other key (the order of keys in either file doesn't matter). A record that differs isn't green, naming
  the key ("tools.sdk is ..., the gate tools declare ...");
- `aCheck`, when present, is an object whose every value is an object holding a whole number `exit` and a string
  `errors`. A leg of a change with no darwin .a may leave `aCheck` out.

Anything else, a file that isn't JSON, or a field of the wrong type, is not green, and a record that isn't green never
makes the gate pass. `host`, `command`, `counts.skipped` and `log.kept` are for the reader; the gate keeps
`host` beside the record's name in its result (`darwin_leg`).

## darwinPaths

The gate can't see a change's own tip: a candidate is rebased onto main with one parent. So it matches a record by
content, every input the leg's `go test ./internal/apple/...` builds from, so an equal digest means equal inputs (Adamic
Loom's ruling). darwinPaths is the sha256 of the sorted lines

```
dir <path> <object sha>\n
file <path> <blob sha>\n
<mode> <object sha> <path>\n
```

- `dir`: one for every directory inside the checkout that
  `GOOS=darwin GOARCH=arm64 CGO_ENABLED=1 GOFLAGS=-mod=readonly go list -deps -test -f '{{.Dir}}' ./internal/apple/... <compilers>`
  names, the Mac's build of the package with its tests' imports, so its whole in-module dependency closure
  (compiler/lower, compiler/ir, compiler/native and more). `<compilers>` are the declared compilers of internal/apple:
  every directory `cloud/fast-gate/compiler-dependencies.json` declares for internal/apple or a package below it, read
  as the gate's census reads the map (the tools checkout's, with the checkout's entries laid over it), each as
  `./<dir>`, sorted. They're there because the leg's tests build `./command/adamic` at run time and run `adamic c`
  (internal/apple/generate's tests, through buildcache.Adamic), and command/adamic is a main package that go list of
  `./internal/apple/...` never names, so an edit to command/adamic, or to what only it imports, would otherwise move the
  binary the leg runs and no line. A map that can't be read is refused, never a digest without them; a map that
  declares no internal/apple package lists `./internal/apple/...` alone. Each listed directory is the path relative to
  the checkout, listed once, and `git rev-parse <commit>:<path>`, its tree object. A directory at or inside a gitlink (a
  submodule) is the gitlink's path and its commit object instead. The standard library and modules outside the checkout
  drop out; the module files pin those. A tree object takes the directory's subdirectories too, conservatively: a main
  that moved a listed package's testdata, or a package below one, moves the digest though go may read neither.
- `file`: one for each of `go.mod`, `go.sum`, `go.work` and `go.work.sum` present at the commit's root.
- `<mode>`: one for every entry of `git ls-tree -r --full-tree <commit>` whose first rule in the tools checkout's
  `executors.txt` is `darwin`.

A record matches a candidate when it is green and its darwinPaths equals the candidate's. A main that moved outside the
leg's inputs still matches; a main that moved inside them, a darwin path or any directory of the closure, doesn't, and
the leg runs again at the new content.

go list reads the files on disk, so the digest is computed only in a checkout at the commit: `git rev-parse HEAD` there
must be the full sha of the commit `--sha` names, or it's refused. The gate's tree is the candidate's checkout, so this
holds there. A go list that fails, names nothing, names no directory inside the checkout, or names one the commit's tree
doesn't hold (an untracked one) is refused too, never a digest.

Compute it in a checkout at the leg's tip with the gate's own code, never by hand:

```sh
git -C <checkout> checkout --detach <tip>
python3 cloud/fast-gate/run.py --darwin-paths-digest --tree <checkout> --sha <tip> --tools <tools checkout>
```

It prints the digest and exits 0, or prints nothing and exits 1 saying why on stderr. When several records match, the
gate takes the first green one in file name order.

## aCheck

The PlatformMissing stop comes at load, before the checker and the refusal pass run, so a gate box never learns what a
darwin .a's types are, and the leg's `go test ./internal/apple/...` never checks `examples/apple/*.a`. The Mac does it:
at the tip it builds `go build -o adamic ./command/adamic`, then runs `adamic c <path>` for every path

```sh
python3 cloud/fast-gate/run.py --darwin-a-paths --tree <checkout> --sha <tip> --tools <tools checkout>
```

prints (each darwin .a no `a-check-exempt` line names), recording each run's exit and stderr under its path. a-check
judges a recorded run by its own rules and the file's `// a-check:` header, exactly as a run on the box: a clean result
or a "can't lower ... yet" stop is checked, a header's refusal or type error must be met. A path the record's `aCheck`
leaves out stays red ("the darwin leg <record> recorded no adamic c for this path"), and so does a recorded exit 5,
the Mac lacking the platform too. a-check's results row names the record as `source`.
