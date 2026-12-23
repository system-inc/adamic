# The first-stop census on a cadence

Every census unit's first stop at one commit of main, read as a table, and the table read against the last run's.
It's the map minds steer by on #bbssdcy (#f2kma1s; measured on #yfemexs).

- `run.sh` is the run: the adapted tree, the census tools, both passes side by side, and the table as `firststops.py`'s
  `FS` lines. Ask it sealed at main's sha, at F16 (both passes peak at about 6.7 GiB; a run is about 25 minutes),
  with `LOOM_CLIENT_TOKEN`, `LOOM_JOBS_URL` and `LOOM_MIND` set:
  `go tool steward prove --task <id> --title "<what it proves>" --script go/progress/census/firststops/run.sh --size F16 --ceiling 90m --at <sha>`
  After them come the scoped tail's `TAIL` and `TAILS` lines, what the later passes stopped on the units that lowered. A
  scoped pass that panicked fails the run, since nothing after it was measured.
- `fsdiff.py <previous log> <current log> [pass]` reads two runs' logs into one diff. A unit is its file, name, kind and
  ordinal, and its family is `families.py`'s. Every unit present in either run is in exactly one kind: lowers now, stops
  newly, moved family, moved site in one family, reworded at the same site, the same stop at a shifted line, or
  unchanged.
- `families.py` is the list of refusal families, the first rule whose regex matches the whole reason. A reason no rule
  takes is its own family, so when a reason is reworded, the diff lists it as reworded until a rule learns the words.

A kingdom watch asks it when a landing touches `go/compiler/lower`, `go/compiler/ir`, `go/compiler/load`, `adamic/language/adapt` or
`go/progress/census/latent`, one at a time, and posts the diff's head on #bbssdcy with the table attached.

## Against the first link

`vsfirstlink.py <first-stop log> <first-link log>` reads this census's entry pass against `go/progress/firstlink`'s
whole-program lowering of the same program, both run at one adamic sha. Some lowering roads read what another unit's
lowering wrote, so a unit lowered alone can stop somewhere other than where the whole program stops it. The tool lists
those places, and a work-queue row whose sites fall there is ranked by the first link, not the census. It reads only
whole logs: this run's `VERDICT PASS` with its entry table hashing to its printed sha256, and the first link's
`VERDICT PASS` with its `firstlink.json` parsed (`--allow-failed-door` takes a failed one with a warning). Sites
compare on file, line and column once the census's `src/` is gone, and a trap counts only when it is neither suspect
nor echo. It prints counts then lists: sites that agree, (a) census-only sites, suspect-only sites, (b) first-link-only
traps behind a census stop or not, the whole-program passes the census never runs, and refusals at no census site.
Ask both runs at one sha, then read the two logs:
`go tool steward prove --task <id> --title "<what it proves>" --script go/progress/census/firststops/run.sh --size F16 --ceiling 90m --at <sha>`
and `go tool steward prove --task <id> --title "<what it proves>" --script go/progress/firstlink/run.sh --size F64 --ceiling 120m --at <sha>`.
