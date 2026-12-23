# Wave census

Prepare an ordered wave from an Adamic checkout with up-to-date `origin/main`
and all the head commits available locally. Pass a new output directory outside
the checkout. Preparation reads Git and uses a temporary index and object store
to check that the patches stack. Each patch starts at the latest earlier head
that is its ancestor or its merge base with main, whichever is newer. The
manifest records the starting SHA and head number alongside the patch digest
and touched paths. List each commit once, put ancestors first, and keep each
head's earlier ancestors and merge base on a single chain.

```bash
bash go/progress/census/wave/prepare.sh /path/to/probe <base-sha> <head-1> <head-2> ...
```

Then ask a proof job at a commit holding the probe directory as `probe/`, on the base, on a machine with History, at
F64 and a 120 minute ceiling, whose command is:

```bash
source /opt/adamic-block/environment.sh && { [ -e .git ] || { echo "GAP lay: the wave census reads its pinned base's history, which this box didn't lay, and a sealed tree's sandboxed_git commits it as one root with no base, so nothing of the wave ran; its ask needs --needs History"; exit 3; }; } && bash probe/wave.sh entry
```

With `go tool steward prove`, which runs a script the commit tracks, that is a tracked script holding the
command, named by `--script`; prove asks no History today, so that ask waits on a way to name it.

Ask for `directory` in a separate job for the compiler-directory pass, the same command with `directory` for `entry`.
The command names `sandboxed_git` in its guard, so Loom asks it as written rather than writing its own git-laying
step into a sealed probe's command, and the guard ends the job with a `GAP lay:` line and exit 3 on a box that laid no
history, the box's gap rather than the wave's verdict. History
lets the runner archive the pinned base even when Loom lays a probe-only child.
The box lays one cohere pin and one TypeScript source pin. A cohere change is
refused up front. An apply that needs a different TypeScript pin fails at the
stage3 input check.

The whole base and stack use the per-head kit's first-error CommonJSBundle
census with scoped tail enabled. The comparator uses file, name, kind and
ordinal as the unit key. It reports the base and stack readings for newly
stopping, cleared and moved units (U). As in the kit, a changed reason counts as
a move. A position-only shift stays outside U. Added units enter U even when they lower cleanly. A previously present
unit is removed at a head when it disappears and the head changes or deletes
its adapted source file. A disappearance from an untouched file or an
ambiguous count of same-named units fails attribution.

The verdict judges stops in bodies. The scoped tail's stops are said beside it: a `TAIL` line for the base and one for
the stack, each with its units by pass, and the `SITE` lines name every one that was added or removed. A side whose
scoped tail panicked is no reading, so the wave fails instead of comparing it.

The restricted probe uses the kit's `LATENT_FULL=1` and `LATENT_ONLY_FILE` with
an absolute filename. It chooses the first NotYet or Refused in source order
among the kit's stop phases and matches top-level units to the whole pass. A
replay takes a known site and signature, which cannot establish that a unit
cleared or that a different stop now comes first. The restricted base and full stack
must each match their own whole pass on the presence and exact first stop of
every unit in U. Readings produced in first-error mode cannot stand in for
restricted measurements. A disagreement prints both readings and fails the job
before attribution. Every step uses restricted readings, including both
endpoints.

The runner bisects the ordered prefix tables and compares each adjacent pair.
It visits both halves even when the interval endpoints agree, since a unit in
U can change and return to its earlier state inside that interval. At most
seven interior prefixes are needed for eight heads, with one restricted
process per affected file per prefix. A unit whose base and stack stops agree
is outside U, including a unit that changes and changes back. For each unit
cleared at the stack, the runner probes every pair among its observed changing
heads, applying both patches and the heads they were laid from, in wave order. If a unit clears only when
two heads are present and neither alone makes a visible change, the wave shows
one clear when the second head arrives and probes no pair for that unit.
An independent clear after a unit already cleared is also invisible.

The Loom log holds `UNIT` base and stack readings, then `HEAD` and `CHANGE`
records in stack order. A separate `ADDED` section identifies the first head
where each new unit appears and gives its first stop or `none`. A stopping
addition counts toward newly stopping. A separate `REMOVED` section names
the head where a unit disappears. Removals contribute zero newly stopping units. `PAIR` readings include the unit's
presence.
`SITE` records list site changes by unit from the two whole streams. A
position-only change is reported once as `relocated`, with both readings.
Identical occurrences are paired one to one. The `relocated` total has no
effect on the verdict. Totals count distinct units per change category
across the attributed steps. `VERDICT clean` means zero newly stopping units.
`VERDICT newly-stopping <n>` exits nonzero. Cite the pass, job ID, pinned base,
and head SHA for the census gate.

## Runtime and budget

The whole sides start together with separate scratch trees, Go caches and
product stores. The restricted workers share the read-only TypeScript source,
npm install, Go build cache and keyed stage3 product store. A cached adapted tree
or census binary is reused when the corresponding input patches match. Each
cached binary carries its dependencies from `go list -deps` with the same
overlay as the build, so an imported package such as `go/compiler/bridge/typescript_go/spec` can
invalidate reuse. An adapter change needs its own adapted tree. The store can restore a tree when
different patch lists yield the same apply key. The runner measures apply and
build wall times by variant and prints the peak RSS for each whole and
restricted pass. It caps restricted concurrency at four, reserves 16 GiB for
the job, and budgets each slot at the larger of 24 GiB and twice the observed
whole-pass peak. Go's memory target is a soft limit.

On F64, allow about 35 minutes for the longer concurrent whole census plus
14 minutes for setup and builds. Interior probe count is
`(heads - 1) × files holding U`, plus two endpoint probes per file.
Eight heads and two files give 14 interior probes and four endpoint probes.
At four workers and 271 seconds per probe, five batches take about 23 minutes
before pair work and additional build contention.

At ten files, eight heads give 70 interior probes and 20 endpoint probes.
The resulting 23 batches take about 104 minutes, or about 153 minutes with
whole passes and setup, before pair work. That scenario exceeds the two-hour
ceiling at the slower observed rate. Splitting restricted probes across jobs,
or reducing the wave's file count, would be needed at that rate. Pair cost
scales with distinct pair and file combinations.

## Local checks

```bash
cd go/progress/census/wave
python3 -E -S -B -m unittest -v
```

The suite holds `units-compare.py`, the comparator `tables.py` loads and `prepare.py` copies into each probe, with
its own tests. The parallel Go wrapper `TestWaveCensusPython` runs the suite from
`go test ./go/progress/lane -run TestWaveCensusPython`. The fixtures use recorded tables, a simulated
runner and disposable Git repositories. The suite runs each mutant in a
temporary copy and requires its named test to go red.

| Mutant                                              | Named red test                                                                     |
| --------------------------------------------------- | ---------------------------------------------------------------------------------- |
| Always blame the last head                          | `test_one_move_blames_first_head_not_last`                                         |
| Skip the restricted base check                      | `test_restricted_base_disagreement_aborts_attribution`                             |
| Skip the restricted stack check                     | `test_restricted_stack_disagreement_aborts_attribution`                            |
| Substitute the whole base for the restricted base   | `test_attribution_requires_independent_restricted_base_and_runs_the_isolated_pair` |
| Treat an added unit as missing                      | `test_added_stopping_unit_is_attributed_and_fails_verdict`                         |
| Treat every absence as a removal                    | `test_unit_gone_from_untouched_file_aborts_attribution`                            |
| Pair without stripping positions                    | `test_job_sites_collapse_to_68_relocations`                                        |
| Always lay from the merge base with main            | `test_two_head_chain_lays_child_from_parent_and_applies_both_prefixes`             |
| Probe a pair without its prerequisite chain         | `test_pair_probe_lays_stacked_child_ancestors_in_wave_order`                       |
| Check only adjacent heads for out-of-order ancestry | `test_refuses_a_nonadjacent_ancestor_listed_after_its_child`                       |
| Read a first stop moving site as nothing            | `test_a_first_stop_that_moves_site_under_the_same_words_is_listed_apart`           |
