# cloud/gates: the checklist of what an Adamic head owes before it submits

`cloud/submit-gates.py` reads a head's diff against main's tip and prints every gate and row the head owes, with the
evidence it found for each, then a verdict naming every one it couldn't prove (#v3q9ayd). Its input is Compiler's map,
`diff-to-gates.json`. Each gate is a fixed recipe here, `<gate>.sh`, the whole command of a Loom job at the head's sha,
matched by its sha256 against the job's `commandSha256`.

## It is advisory

Adamic ruled on Nov 23 at 14:33Z that the script is the checklist every accept reads, never the authority. It never
authorizes a submit. A gate it shows as met is one the accepter still checks, and the accepter, Compiler or Adamic, is
the authority, whose accept stays a comment on the head's task. Every lane head carries its printout in that accept
comment. A script measured inside the head's own tree can't be the authority, because the head can always reach an
input the judge doesn't list.

Its exit code reports and gates nothing:

- **0:** it found evidence for every owed gate and row.
- **1:** it didn't. Exit 1 is a checklist with items open, never a refusal, and the verdict names each open item.
- **2:** the head, the map or the rows can't be read, or the head is more than one commit on main (One head).

A gate it can't read exactly, such as `stock-js-identical` or the pass ledger row, prints as owed by hand, with what
the accepter checks.

## What it reads, and where

It shows evidence only where it checks it by exact equality: a recipe's command sha256, the repository, the head's
own sha, an exit code, or a fixed line the recipe itself prints. The map, the recipes, `steps.sh` and
`units-compare.py` are read at main's tip, never at the head, and the script stops unless its own bytes are main's
copy of itself.

A job still runs in the head's tree, so a head that changes judging code owes `gates-changed` by hand. Judging code is
this directory, the script, `cloud/sandboxed-job.sh`, and the census tooling `unit-census-entry.sh` and
`unit-census-directory.sh` run from the tree:

- `stage3/census/`
- `stage3/apply.sh`, `stage3/apply.py` and `stage3/caches.py`
- `stage3/meter/entry_overlay.py`
- `stage3/api`'s package files

`JudgePaths` names each one with why. That list is the checklist's reach, not a proof. A head can reach other inputs,
which is why the accepter reads the change itself.

## The map

`diff-to-gates.json` is Compiler's, copied here at version 9 (Compiler on #fj2ca6r, Nov 24, on #hj3ajhz, Nov 26, and
on #bbssdcy and #dkq37g5, Nov 30). Version 9's `wave-census` row lets a stacked `--parent` child count a wave that lays
its whole parent chain. Version 8 adds `waveRecipes`, the wave census's command for each unit census pass, and its
`wave-census` row. Version 7
replaces `unit-census-pair` with `unit-census-entry` and `unit-census-directory`, one census pass a job. Version 6 added
`stage1-gaps-whole` and `stage3-fixtures-whole`, aligns `green` with main's recipe, and records `exposure`.
Adaptations owe directory-local ledgers, an owed-by-hand plant proof and table review, and an `-after` comparison
in every output test, while `mutants-red` is triggered by added or changed `*.mutants.md` files.

## One head

A head is one commit on main: its parent is a main commit. Every recipe reads its base as `HEAD^` (`gate_base` in
`steps.sh`), so on a head of several commits each paired gate measures the last commit alone and reads green on a
change it never compared; family 26's census at 6d87748c measured part (b) alone (#vkg2c9v). A box lays no main ref to
tell the two apart, so the script refuses any other head before it reads anything else, with exit 2 and
`FAIL base: head is N commits on main; squash to one`, N counted from main's tip to the head. A merge of main into a
head is refused too, since its `HEAD^` is the head's own commit. Until a box can name main's tip (a laid main ref or
`LOOM_JOB_MAIN`, asked of Jobs), a head re-cuts onto main's tip as one commit. A merge on main that joins two heads is
two, and the report says so. Several `--head` arguments are each reported on their own.

A stacked head, submitted with `steward submit --parent <change>`, is one commit on its parent instead, and its
paired base is that parent's sha, which is the `HEAD^` its recipes already read (Compiler on #etgb12g, Nov 29). The
script can't read Loom, so `--parent` names every member below the head, nearest first, down to the stack's root.
Every member is one commit on the next, none a merge or already on main, and the root is one commit on main. The stack
is at most five deep counting the head, Loom's limit. Anything else is refused the same way, naming the member and
its count, such as `FAIL base: stack member <sha8> is 2 commits on its parent <sha8>; squash to one`. Naming the
members, rather than walking the commits below the head, is what catches a member of two commits: a walk would read it
as two members.
Without `--parent`, a head is one commit on main as above.

A stack is judged from its root's base on main. Compiler's ruling names the parent as the paired base; the rest is
Seats' proposal to him where the ruling is silent:

- Its rules fire on the stack's whole change, the cumulative code every member's gates run on. Its same-diff rows read
  that whole change too.
- Its paired gates must have measured the head's parent, and each child's admission delta lists only what it admits
  over that parent.
- Freshness and the overlap test are read at the root's base, not the parent. The parent isn't on main, so a diff from
  it to main's tip would count the stack's own changes as main's. A file a member changes that main also changed since
  the root's base is shared, whichever member changed it.

## A stale pair

The paired gates, `admission-delta`, `unit-census-entry` and `unit-census-directory`, compare the head against its
base, and the map's `fresh` holds that base to main's tip or a main commit with no lowering-side change since. When
main has moved past it by a lowering-side change, the pair isn't refused for that alone (Compiler on #vkg2c9v, Nov 29
22:24:49Z). The two censuses count stops, so a stale count is wrong only about cost, and the daily meter recounts every
unit. The Queue's block tests the merge with main whole. The admission delta goes stale only where main changed what
its programs lower through. So the script reads the overlap test and prints it as the `paired-overlap` row:

1. `git merge-tree --write-tree` of main's tip and the head is clean.
2. No file the head changes since its base is among the files main changed since it, both read by name with no rename
   detection, the shared files printed and empty.
3. The admission delta's newly admitted programs, read from its job's tail, are listed by path, 0 when it admitted
   none. The daily agreement run holds them at main's tip the next morning.

When the first two hold, each paired gate shows as passed at its base, stale by N lowering-side files (fresh's count,
the files that make it stale), overlap empty. A conflict or a shared file refuses all three and the row, naming the
files, with a re-cut onto main's tip and every owed gate rerun. A stale admission delta whose tail doesn't list its
programs whole, as when it admitted more than the 40 its recipe prints, is refused too.

## A wave

`unit-census-entry` and `unit-census-directory` have a second recipe, the wave census (Compiler, Nov 30 on #bbssdcy).
One F64 probe job per pass runs `stage3/census/wave` over a stack of heads laid at a main commit by `prepare.sh`, and
attributes every unit's change to the head that made it. Its command is the map's `waveRecipes` entry for the pass,
asked with `--at adamic@<base> --probe <dir> --kind proof --size F64 --ceiling 120m --needs History`.

The command is matched by its sha256 like every recipe. Loom writes its own git-laying step, naming the probe commit's
sha, into a sealed probe's command unless the command already names `sandboxed_git` (ahra's
`loomJobProbeSealedCommand`). The wave README's bare `bash probe/wave.sh entry` therefore hashes differently at every
probe commit; J-87x3s1p's command is 524 bytes. The map's recipe names `sandboxed_git` in its guard, which exits 3 with
a `GAP lay` line when the box laid no history, so Loom asks it as written and its hash is the same at every probe.

A wave job holds a head's census gate in its pass when all of these hold:

- Its stack names the head. The stack is the probe commit's `probe/manifest.json`, read by git at the row's `atSha`,
  which is one commit on the wave's base.
- The head's patch there starts at the head's parent, so the wave measured the head's own commit. A stacked child's
  chain is read instead, as below.
- The probe's code is main's. That code is every name in the `SCRIPTS` tuple of main's
  `stage3/census/wave/prepare.py`, which prepare copies from its own directory, and `units-compare.py`, each held to
  main's bytes. The tuple is read by Python's parser (`ast`), never run, from the file's one top-level
  `SCRIPTS = (...)`; any other assignment to `SCRIPTS` leaves no wave counting. So a script prepare starts copying,
  such as `patches.py`, is checked the day it lands. The probe holds nothing else but the manifest and the patches it
  names, since `wave.py` imports from its own directory first.
- Its whole log is given with `--log <file>`, fetched with `ahra loom job <id> --log --sha256 <logSha256>`. A row
  keeps only a 2 KiB tail, and the attribution's `HEAD`, `CHANGE` and `ADDED` lines are long gone from it. A log
  counts only when its sha256 is the row's `logSha256`.
- That log names the manifest's base and heads, ends on `TOTALS` and `VERDICT`, and attributes 0 units newly stopping
  to the head. Newly stopping means a `CHANGE` of `newly stopping` under its `HEAD` record, or an `ADDED` unit at it
  with a first stop.
- The wave's base is fresh, or stale with the overlap test passing there, as a stack's paired gates are.

The job exits nonzero on any unit newly stopping. That isn't enough alone, since a head below may be the one stopping,
so a wave that exits 1 still holds a head it attributes none to. A wave that attributes a unit newly stopping to the
head refuses the gate, naming the unit, whatever the head's own pair says. The newest wave job naming the head decides.
A head no wave names, or one whose wave can't be read (no log, a probe whose code isn't main's), falls back to its own
pair, and the gate's line says why the wave didn't hold it. The `wave-census` row prints the deciding job's pass, base
and the head's place in the stack for the accept comment. Where the ruling is silent, the patch starting at the
head's parent and the probe's code held to main's are Seats' proposal to him.

A stacked `--parent` child counts a wave when the wave lays the stack cumulatively, each head on the one below, and its
manifest names the child's whole parent chain in order (Compiler, Nov 30 on #dkq37g5). `prepare.py` records, for each
head, `laid_from_head`, the earlier head its patch starts at or null for main's merge base, and `laid_from`, that
commit's sha. The script walks those links down from the child:

- Each link names a head listed before it, and its `laid_from` is that head's sha.
- The last is null, laid from the stack's base on main.
- The heads walked are the chain `--parent` names, every one, the child first.

So each member's patch is its own commit, and the child is judged by its own attribution: a unit newly stopping at its
parent leaves it held, and one at the child refuses it. A chain out of order or incomplete, a member laid from anything
else, or a manifest written before `laid_from_head` existed falls back to the child's pair, with words saying why.

## The bootstrap

The landing that first brings this directory and the script to main is read by code main doesn't hold yet. It runs
with `--gates <directory>` naming the caller's copy, and its report notes that its judging code is the caller's. Every
head after it is read by main's copy.
